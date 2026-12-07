// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
	"oblikovati.org/elmer/elmer/equations"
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
	faces, explicit, err := e.studyBoundaryInputs(s)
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

func (e *Engine) studyBoundaryInputs(s StudySettings) ([]string, []femmodel.BoundaryObject, error) {
	allExplicit := e.explicitBoundaries()
	if err := validateExplicitPrerequisites(s, allExplicit); err != nil {
		return nil, nil, err
	}
	explicit := activeExplicitBoundaries(allExplicit)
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
	out, err := e.renderStudy(s, mesh, groups, faces, res)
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
	bodyMats := e.resolveBodyMaterials(solids, s.Material)
	mesh, err := e.meshSolidBodies(*s, solids, dir)
	if err != nil {
		return nil, nil, err
	}
	groups, err := e.buildFaceGroups(faces, mesh, solids)
	if err != nil {
		return nil, nil, err
	}
	if err := writeDeckAndMesh(dir, s, mesh, groups, faces, explicit, len(solids), bodyMats); err != nil {
		return nil, nil, err
	}
	return mesh, groups, nil
}

func writeDeckAndMesh(
	dir string, s *StudySettings, mesh *TetMesh, groups *FaceGroups, faces []string,
	explicit []femmodel.BoundaryObject, bodyCount int, bodyMats map[int]femmodel.MaterialObject,
) error {
	bound := boundFacesFrom(faces)
	meshOut, bcs, err := exportMesh(mesh, groups, bound)
	if err != nil {
		return err
	}
	if err := meshfmt.Write(dir, meshOut); err != nil {
		return err
	}
	resolved := resolveAllConstraints(s, bcs, groups, faces, explicit)
	resolved.BodyMaterials = bodyMats
	b, err := buildDeck(*s, bodyIDs(bodyCount), bcs, resolved)
	if err != nil {
		return err
	}
	return writeDeckFiles(dir, b)
}

func resolveAllConstraints(s *StudySettings, bcs map[string]int, groups *FaceGroups, faces []string, explicit []femmodel.BoundaryObject) resolvedConstraints {
	if len(explicit) == 0 {
		r := resolveConstraints(s.Load, bcs, faces)
		r.HeatAreaM2 = sumFaceAreas(groups, faces[1:])
		return r
	}
	var resolved resolvedConstraints
	for _, bc := range explicit {
		ids := boundaryIDsForRefs(bc.FaceRefs, bcs)
		if len(ids) == 0 {
			continue
		}
		applyExplicitBCToResolved(&resolved, bc, ids)
	}
	return resolved
}

func sumFaceAreas(groups *FaceGroups, keys []string) float64 {
	if groups == nil || len(groups.Areas) == 0 {
		return 0
	}
	var total float64
	for _, k := range keys {
		total += groups.Areas[k]
	}
	return total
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

func applyExplicitBCToResolved(r *resolvedConstraints, bc femmodel.BoundaryObject, ids []int) {
	if applyThermalOrElectroBC(r, bc, ids) {
		return
	}
	switch bc.Kind {
	case "fixed":
		r.Fixed = append(r.Fixed, ids...)
	case "pressure":
		r.PressureLoads = append(r.PressureLoads, equations.PressureBC{BIDs: ids, PressurePa: MPaToPa(bc.PressureMPa), Reversed: bc.Reversed})
	case "displacement", "roller":
		r.DisplacementBCs = append(r.DisplacementBCs, equations.DisplacementBC{BIDs: ids, X: bc.DispX, Y: bc.DispY, Z: bc.DispZ, NormalTangential: bc.NormalTangential || bc.Kind == "roller"})
	case "spring":
		r.SpringBCs = append(r.SpringBCs, equations.SpringBC{BIDs: ids, Stiffness: bc.SpringStiffness})
	default:
		r.ForceLoads = append(r.ForceLoads, equations.ForceBC{BIDs: ids, ForceN: bcForceVector(bc)})
	}
}

func applyThermalOrElectroBC(r *resolvedConstraints, bc femmodel.BoundaryObject, ids []int) bool {
	if applyThermalBC(r, bc, ids) {
		return true
	}
	return applyElectroBC(r, bc, ids)
}

func applyThermalBC(r *resolvedConstraints, bc femmodel.BoundaryObject, ids []int) bool {
	switch bc.Kind {
	case "temperature":
		r.TempBCs = append(r.TempBCs, equations.TemperatureBC{BIDs: ids, TemperatureK: bc.TemperatureK})
	case "heat_flux":
		r.HeatFluxBCs = append(r.HeatFluxBCs, equations.HeatFluxBC{BIDs: ids, PowerW: bc.HeatPowerW, FluxWM2: bc.HeatFluxWM2})
	case "convection":
		r.ConvectionBCs = append(r.ConvectionBCs, equations.ConvectionBC{BIDs: ids, HTC: bc.ConvectionHTC, ExternalTempK: bc.ExternalTempK})
	case "radiation":
		r.RadiationBCs = append(r.RadiationBCs, equations.RadiationBC{BIDs: ids, Emissivity: bc.Emissivity, ExternalTempK: bc.ExternalTempK, Mode: bc.RadiationMode})
	default:
		return false
	}
	return true
}

func applyElectroBC(r *resolvedConstraints, bc femmodel.BoundaryObject, ids []int) bool {
	switch bc.Kind {
	case "ground":
		r.Ground = append(r.Ground, ids...)
	case "potential":
		r.PotentialBCs = append(r.PotentialBCs, equations.PotentialBC{BIDs: ids, PotentialV: bc.PotentialV})
	case "electric_flux":
		r.ElectricFluxBCs = append(r.ElectricFluxBCs, equations.ElectricFluxBC{BIDs: ids, FluxCM2: bc.ElectricFlux})
	case "surface_charge":
		r.SurfaceChargeBCs = append(r.SurfaceChargeBCs, equations.SurfaceChargeBC{BIDs: ids, ChargeCM2: bc.SurfaceCharge})
	case "infinity":
		r.InfinityBIDs = append(r.InfinityBIDs, ids...)
	default:
		return false
	}
	return true
}

func bcForceVector(bc femmodel.BoundaryObject) [3]float64 {
	dir := bc.ForceDir
	if dir == [3]float64{} {
		return [3]float64{0, 0, -bc.ForceN}
	}
	u := normalize(dir)
	return [3]float64{u[0] * bc.ForceN, u[1] * bc.ForceN, u[2] * bc.ForceN}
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

func (e *Engine) renderStudy(s StudySettings, mesh *TetMesh, groups *FaceGroups, faces []string, res *vtu.Result) (StudyResult, error) {
	field := defaultResultFieldFor(s, e.resultFieldKind())
	result, err := e.renderResult(mesh, res, field)
	if err != nil {
		return StudyResult{}, fmt.Errorf("elmer: render result: %w", err)
	}
	if err := e.renderConstraints(mesh, groups, faces, s.Load); err != nil {
		return StudyResult{}, fmt.Errorf("elmer: render constraints: %w", err)
	}
	return result, nil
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
	case "ground":
		r.Ground = append(r.Ground, bid)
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
	sort.Slice(matches, func(i, j int) bool {
		return vtuStepLess(matches[i], matches[j])
	})
	return matches[len(matches)-1], nil
}

func vtuStepLess(a, b string) bool {
	sa, oka := vtuStepNumber(filepath.Base(a))
	sb, okb := vtuStepNumber(filepath.Base(b))
	if oka && okb && sa != sb {
		return sa < sb
	}
	return a < b
}

func vtuStepNumber(base string) (int, bool) {
	name := strings.TrimSuffix(base, ".vtu")
	idx := strings.LastIndex(name, "_t")
	if idx < 0 {
		return 0, false
	}
	n, err := strconv.Atoi(name[idx+2:])
	return n, err == nil
}
