// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/meshfmt"
	"oblikovati.org/elmer/elmer/vtu"
)

// StudyResult summarizes one Elmer study: the rendered field's label, engineering display
// unit, and value range painted over the model.
type StudyResult struct {
	FieldLabel string
	Unit       string
	Min, Max   float64
}

// Summary renders the one-line status message for the completed study.
//
// Example:
//
//	msg := res.Summary()
func (r StudyResult) Summary() string {
	return fmt.Sprintf("Elmer: %s %.4g..%.4g %s", r.FieldLabel, r.Min, r.Max, r.Unit)
}

const faceRefPrefix = "face/"

func (e *Engine) runStudy() (StudyResult, error) {
	e.setScratchDir("")
	s := e.study()
	if err := validateStudySettings(s); err != nil {
		return StudyResult{}, err
	}
	faces, explicit, err := e.studyBoundaryInputs()
	if err != nil {
		return StudyResult{}, err
	}
	dir, err := os.MkdirTemp("", "elmer-study-")
	if err != nil {
		return StudyResult{}, fmt.Errorf("elmer: create study scratch dir: %w", err)
	}
	e.setScratchDir(dir)
	return e.executeStudyInDir(dir, s, faces, explicit)
}

func (e *Engine) executeStudyInDir(dir string, s StudySettings, faces []string, explicit []femmodel.BoundaryObject) (StudyResult, error) {
	keepScratch := os.Getenv("OBK_ELMER_KEEP_SCRATCH") == "1"
	if !keepScratch {
		defer func() { _ = os.RemoveAll(dir) }()
	}
	result, err := e.runStudyIn(dir, s, faces, explicit)
	if err != nil && keepScratch {
		return StudyResult{}, fmt.Errorf("%w (scratch dir kept for inspection: %s)", err, dir)
	}
	return result, err
}

func (e *Engine) studyBoundaryInputs() ([]string, []femmodel.BoundaryObject, error) {
	explicit := activeExplicitBoundaries(e.explicitBoundaries())
	if len(explicit) > 0 {
		faces := uniqueExplicitFaceKeys(explicit)
		if len(faces) == 0 {
			return nil, nil, fmt.Errorf("elmer: explicit boundary conditions have 0 valid face references")
		}
		return faces, explicit, nil
	}
	faces, err := e.selectedFaces()
	return faces, nil, err
}

func activeExplicitBoundaries(bcs []femmodel.BoundaryObject) []femmodel.BoundaryObject {
	var out []femmodel.BoundaryObject
	for _, bc := range bcs {
		if !bc.Suppressed && len(bc.FaceRefs) > 0 {
			out = append(out, bc)
		}
	}
	return out
}

func uniqueExplicitFaceKeys(bcs []femmodel.BoundaryObject) []string {
	seen := make(map[string]bool)
	var out []string
	for _, bc := range bcs {
		for _, ref := range bc.FaceRefs {
			key := decodeOrRawFaceKey(ref)
			if key != "" && !seen[key] {
				seen[key] = true
				out = append(out, key)
			}
		}
	}
	return out
}

func decodeOrRawFaceKey(ref string) string {
	if key, ok := decodeFaceRef(ref); ok {
		return key
	}
	if strings.Contains(ref, "/") {
		return ""
	}
	return ref
}

func (e *Engine) runStudyIn(dir string, s StudySettings, faces []string, explicit []femmodel.BoundaryObject) (StudyResult, error) {
	e.appendMonitorLines(true, wire.LogLineSpec{Text: "Starting Elmer multiphysics study...", Severity: types.SeverityInfo})
	e.updateMonitorProgress(0.15, "Meshing solid bodies (Gmsh)...")
	mesh, groups, err := e.meshAndWriteStudy(dir, &s, faces, explicit)
	if err != nil {
		return StudyResult{}, err
	}
	e.appendMonitorLines(false, wire.LogLineSpec{
		Text:     fmt.Sprintf("Mesh ready: %d nodes, %d tets. Running ElmerSolver...", len(mesh.Nodes), len(mesh.Elements)),
		Severity: types.SeverityInfo,
	})
	e.updateMonitorProgress(0.55, "Solving equations (ElmerSolver)...")
	res, err := e.solveAndRead(dir)
	if err != nil {
		return StudyResult{}, err
	}
	e.cacheSolvedArtifacts(mesh, res)
	out, err := e.renderStudy(mesh, groups, faces, s.Load, res)
	if err == nil {
		e.updateMonitorProgress(1.0, out.Summary())
	}
	return out, err
}

func (e *Engine) meshAndWriteStudy(dir string, s *StudySettings, faces []string, explicit []femmodel.BoundaryObject) (*TetMesh, *FaceGroups, error) {
	solids, err := e.solidBodies()
	if err != nil {
		return nil, nil, err
	}
	mesh, err := e.meshSolidBodies(*s, solids, dir)
	if err != nil {
		return nil, nil, err
	}
	groups, err := e.buildFaceGroups(faces, mesh, solids)
	if err != nil {
		return nil, nil, err
	}
	if err := writeDeckAndMesh(dir, s, mesh, groups, faces, explicit, len(solids)); err != nil {
		return nil, nil, err
	}
	return mesh, groups, nil
}

func writeDeckAndMesh(dir string, s *StudySettings, mesh *TetMesh, groups *FaceGroups, faces []string, explicit []femmodel.BoundaryObject, bodyCount int) error {
	bound := boundFacesFrom(faces)
	meshOut, bcs, err := exportMesh(mesh, groups, bound)
	if err != nil {
		return err
	}
	if err := meshfmt.Write(dir, meshOut); err != nil {
		return err
	}
	resolved := resolveAllConstraints(s, bcs, faces, explicit)
	b, err := buildDeck(*s, bodyIDs(bodyCount), bcs, resolved)
	if err != nil {
		return err
	}
	return writeDeckFiles(dir, b)
}

func resolveAllConstraints(s *StudySettings, bcs map[string]int, faces []string, explicit []femmodel.BoundaryObject) resolvedConstraints {
	if len(explicit) == 0 {
		return resolveConstraints(s.Load, bcs, faces)
	}
	var resolved resolvedConstraints
	for _, bc := range explicit {
		ids := boundaryIDsForRefs(bc.FaceRefs, bcs)
		applyExplicitBCToResolved(&resolved, &s.Load, bc, ids)
	}
	return resolved
}

func boundaryIDsForRefs(refs []string, bcs map[string]int) []int {
	var ids []int
	for _, ref := range refs {
		if id, ok := bcs[decodeOrRawFaceKey(ref)]; ok {
			ids = append(ids, id)
		}
	}
	return ids
}

func applyExplicitBCToResolved(r *resolvedConstraints, load *femmodel.LoadDefaults, bc femmodel.BoundaryObject, ids []int) {
	switch bc.Kind {
	case "fixed":
		r.Fixed = append(r.Fixed, ids...)
	case "pressure":
		r.Pressure = append(r.Pressure, ids...)
		load.PressureMPa = bc.PressureMPa
	case "temperature":
		r.Temperature = append(r.Temperature, ids...)
		load.TemperatureK = bc.TemperatureK
	case "heat_flux":
		r.HeatFlux = append(r.HeatFlux, ids...)
		load.HeatPowerW = bc.HeatPowerW
	case "potential":
		r.Potential = append(r.Potential, ids...)
		load.PotentialV = bc.PotentialV
	default:
		r.Force = append(r.Force, ids...)
		load.LoadN = bc.ForceN
	}
}

func (e *Engine) solveAndRead(dir string) (*vtu.Result, error) {
	stdout, err := e.runSolverInDir(dir)
	if err != nil {
		return nil, err
	}
	if err := checkSolverOutput(stdout, dir); err != nil {
		return nil, err
	}
	path, err := latestVTUFile(dir)
	if err != nil {
		return nil, err
	}
	res, err := vtu.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if err := res.NaNCheck(); err != nil {
		return nil, fmt.Errorf("elmer: study diverged: %w", err)
	}
	return res, nil
}

func (e *Engine) runSolverInDir(dir string) (string, error) {
	e.mu.Lock()
	customSolve := e.solve
	timeout := e.solveTimeout
	e.mu.Unlock()
	if customSolve != nil {
		stdout, err := customSolve(dir)
		e.appendMonitorLines(false, parseSolverLogLines(stdout)...)
		return stdout, err
	}
	return runElmerSolverContext(e.engineContext(), dir, timeout, func(line string) {
		if spec, ok := solverLineSpec(line); ok {
			e.appendMonitorLines(false, spec)
		}
	})
}

func (e *Engine) renderStudy(mesh *TetMesh, groups *FaceGroups, faces []string, load femmodel.LoadDefaults, res *vtu.Result) (StudyResult, error) {
	result, err := e.renderResult(mesh, res, e.resultFieldKind())
	if err != nil {
		return StudyResult{}, fmt.Errorf("elmer: render result: %w", err)
	}
	if err := e.renderConstraints(mesh, groups, faces, load); err != nil {
		return StudyResult{}, fmt.Errorf("elmer: render constraints: %w", err)
	}
	return result, nil
}

func validateStudySettings(s StudySettings) error {
	if !s.ElasticityEnabled() && !s.HeatEnabled && !s.ElectrostaticsEnabled {
		return fmt.Errorf("elmer: no coupled equations enabled, want at least one active equation")
	}
	if s.Mesh.Order != 1 && s.Mesh.Order != 2 {
		return fmt.Errorf("elmer: mesh element order %d is invalid, want 1 (linear) or 2 (quadratic)", s.Mesh.Order)
	}
	if s.Mesh.MaxSizeMM <= 0 {
		return fmt.Errorf("elmer: mesh element size %v mm is invalid, want a positive value", s.Mesh.MaxSizeMM)
	}
	if s.Material.YoungGPa <= 0 {
		return fmt.Errorf("elmer: material Young's modulus %v GPa is invalid, want a positive value", s.Material.YoungGPa)
	}
	if s.Material.Poisson < 0 || s.Material.Poisson >= 0.5 {
		return fmt.Errorf("elmer: material Poisson's ratio %v is invalid, want 0 <= v < 0.5", s.Material.Poisson)
	}
	return nil
}

func (e *Engine) selectedFaces() ([]string, error) {
	sel, err := e.api.Model().Selection()
	if err != nil {
		return nil, fmt.Errorf("elmer: read selection: %w", err)
	}
	faces := decodeSelectedFaces(sel.Refs)
	if len(faces) < 2 {
		return nil, fmt.Errorf("elmer: select at least 2 faces (the first is fixed, the rest carry the load); "+
			"got %d face(s) among %d selected entities", len(faces), len(sel.Refs))
	}
	return faces, nil
}

func decodeSelectedFaces(refs []string) []string {
	out := make([]string, 0, len(refs))
	for _, ref := range refs {
		if key, ok := decodeFaceRef(ref); ok {
			out = append(out, key)
		}
	}
	return out
}

func decodeFaceRef(ref string) (string, bool) {
	if !strings.HasPrefix(ref, faceRefPrefix) {
		return "", false
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(ref, faceRefPrefix))
	if err != nil {
		return "", false
	}
	return string(raw), true
}

func boundFacesFrom(faces []string) []BoundFace {
	out := make([]BoundFace, len(faces))
	for i, key := range faces {
		out[i] = BoundFace{Key: key}
	}
	return out
}

func resolveConstraints(load femmodel.LoadDefaults, bcs map[string]int, faces []string) resolvedConstraints {
	resolved := resolvedConstraints{Fixed: []int{bcs[faces[0]]}}
	for _, key := range faces[1:] {
		appendTemplateConstraint(&resolved, load.LoadType, bcs[key])
	}
	return resolved
}

func appendTemplateConstraint(r *resolvedConstraints, kind string, bid int) {
	switch kind {
	case "fixed":
		r.Fixed = append(r.Fixed, bid)
	case "pressure":
		r.Pressure = append(r.Pressure, bid)
	case "temperature":
		r.Temperature = append(r.Temperature, bid)
	case "heat_flux":
		r.HeatFlux = append(r.HeatFlux, bid)
	case "potential":
		r.Potential = append(r.Potential, bid)
	default:
		r.Force = append(r.Force, bid)
	}
}

func bodyIDs(n int) []int {
	ids := make([]int, n)
	for i := range ids {
		ids[i] = i + 1
	}
	return ids
}

func meshOptionsFrom(s StudySettings) MeshOptions {
	return MeshOptions{SizeM: MMToM(s.Mesh.MaxSizeMM), Order: s.Mesh.Order}
}

func latestVTUFile(dir string) (string, error) {
	matches, err := filepath.Glob(filepath.Join(dir, "case*.vtu"))
	if err != nil {
		return "", fmt.Errorf("elmer: glob %s/case*.vtu: %w", dir, err)
	}
	if len(matches) == 0 {
		return "", fmt.Errorf("elmer: no case*.vtu result file found in %s", dir)
	}
	sort.Strings(matches)
	return matches[len(matches)-1], nil
}
