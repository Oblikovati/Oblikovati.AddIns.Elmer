// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"fmt"
	"strings"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/vtu"
)

func (e *Engine) setDraftFaceRefs(refs []string) {
	e.mu.Lock()
	cp := make([]string, len(refs))
	copy(cp, refs)
	e.draftFaceRefs = cp
	e.mu.Unlock()
}

// SyncConditionalControls patches conditional BC and material inputs on the Study Panel via
// DockableWindows().PatchControls without replacing the entire window.
//
// Example:
//
//	err := eng.SyncConditionalControls()
func (e *Engine) SyncConditionalControls() error {
	if e.host == nil {
		return nil
	}
	_, err := e.api.DockableWindows().PatchControls(PanelID, bcVisibilityPatches(e.uiSnapshot()))
	return err
}

func (e *Engine) asyncSyncUI(controlID string) {
	if e.host == nil {
		return
	}
	e.goRun(func() {
		_ = e.SyncConditionalControls()
		_, _ = e.ShowTree()
		if controlID == "result_field" {
			e.rerenderCachedField()
		}
	})
}

func (e *Engine) rerenderCachedField() {
	e.mu.Lock()
	mesh, res, field := e.lastMesh, e.lastVTU, e.resultField
	e.mu.Unlock()
	if mesh == nil || res == nil {
		return
	}
	out, err := e.renderResult(mesh, res, field)
	if err != nil {
		e.reportStatus("Elmer: " + err.Error())
		return
	}
	// Preserve e.resultState (do NOT flip BrowserStatusStale back to BrowserStatusValid).
	e.mu.Lock()
	cp := out
	e.lastResult = &cp
	e.mu.Unlock()
	e.refreshPostSolveSurfaces(out)
}

// AddBoundaryFromPanel creates an explicit face-scoped BoundaryObject from the Study Panel's
// current BC kind, magnitudes, and picked face references (falling back to viewport selection
// when the panel's reference list is empty).
//
// Example:
//
//	err := eng.AddBoundaryFromPanel()
func (e *Engine) AddBoundaryFromPanel() error {
	refs, err := e.resolvePanelBoundaryRefs()
	if err != nil {
		return err
	}
	e.appendBoundaryObject(refs)
	if e.host == nil {
		return nil
	}
	if _, err := e.ShowTree(); err != nil {
		return err
	}
	_, err = e.ShowPanel()
	return err
}

func (e *Engine) resolvePanelBoundaryRefs() ([]string, error) {
	e.mu.Lock()
	refs := append([]string(nil), e.draftFaceRefs...)
	e.mu.Unlock()
	if len(refs) > 0 || e.host == nil {
		return filterFaceRefs(refs), nil
	}
	sel, err := e.api.Model().Selection()
	if err != nil {
		return nil, fmt.Errorf("elmer: read selection for boundary condition: %w", err)
	}
	return filterFaceRefs(sel.Refs), nil
}

func filterFaceRefs(refs []string) []string {
	out := make([]string, 0, len(refs))
	for _, r := range refs {
		if strings.HasPrefix(r, faceRefPrefix) {
			out = append(out, r)
		}
	}
	return out
}

func (e *Engine) appendBoundaryObject(faceRefs []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.nextBCSeq++
	id := fmt.Sprintf("bc-%d", e.nextBCSeq)
	load := e.analysis.LoadDefaults()
	kind := e.activeBCKind
	if kind == "" {
		kind = defaultBCKindFromLoad(load.LoadType)
	}
	name := fmt.Sprintf("BC %d: %s (%s)", e.nextBCSeq, kindTitle(kind), formatBCKindSummary(kind, load))
	e.analysis.AddBoundary(femmodel.BoundaryObject{
		ID: id, Name: name, Kind: kind, FaceRefs: faceRefs,
		ForceN: load.LoadN, PressureMPa: load.PressureMPa,
		TemperatureK: load.TemperatureK, HeatPowerW: load.HeatPowerW, PotentialV: load.PotentialV,
	})
	e.draftFaceRefs = nil
	e.markResultsStaleLocked()
}

func kindTitle(kind string) string {
	switch kind {
	case "fixed":
		return "Fixed Support"
	case "pressure":
		return "Pressure"
	case "temperature":
		return "Temperature"
	case "heat_flux":
		return "Heat Load"
	case "potential":
		return "Potential"
	default:
		return "Force"
	}
}

// ResetStudy restores default multiphysics equations, steel material, 5 mm quadratic mesh,
// and boundary templates, clearing any active viewport legend.
//
// Example:
//
//	err := eng.ResetStudy()
func (e *Engine) ResetStudy() error {
	e.mu.Lock()
	if e.running {
		e.mu.Unlock()
		return fmt.Errorf("elmer: cannot reset study while solver is running")
	}
	e.resetActiveStateLocked()
	e.mu.Unlock()
	if e.host == nil {
		return nil
	}
	e.clearAllOverlays()
	_, _ = e.ShowTree()
	_, err := e.ShowPanel()
	return err
}

func (e *Engine) recordSolveSuccess(res StudyResult) {
	e.mu.Lock()
	cp := res
	e.lastResult = &cp
	e.resultState = types.BrowserStatusValid
	e.mu.Unlock()
	e.refreshPostSolveSurfaces(res)
}

func (e *Engine) recordSolveFailure(err error) {
	e.mu.Lock()
	e.resultState = types.BrowserStatusError
	e.mu.Unlock()
	e.appendMonitorLines(false, wire.LogLineSpec{Text: "ERROR:: " + err.Error(), Severity: types.SeverityError})
	e.updateMonitorProgress(0, "Solve failed")
	if e.host != nil {
		_, _ = e.ShowTree()
	}
}

func (e *Engine) cacheSolvedArtifacts(mesh *TetMesh, res *vtu.Result) {
	e.mu.Lock()
	e.lastMesh = mesh
	e.lastVTU = res
	e.mu.Unlock()
}

func (e *Engine) refreshPostSolveSurfaces(res StudyResult) {
	if e.host == nil {
		return
	}
	_, _ = e.ShowTree()
	_, _ = e.api.DockableWindows().PatchControls(PanelID, []wire.PanelControlSpec{{
		Kind:  types.PanelReadout,
		ID:    "readout_peak",
		Text:  "Peak field",
		Value: formatNum(res.Max),
		Unit:  res.Unit,
	}})
}

func (e *Engine) toggleEquationFromBrowser(kind string) {
	e.mu.Lock()
	on := !e.analysis.HasEquation(kind)
	_ = e.analysis.SetEquationEnabled(kind, on)
	e.markResultsStaleLocked()
	e.mu.Unlock()
	e.asyncSyncUI("eq_" + kind)
}

func (e *Engine) toggleBoundarySuppressed(id string) {
	e.mu.Lock()
	for _, bc := range e.analysis.Boundaries() {
		if bc.ID == id {
			_ = e.analysis.SetBoundarySuppressed(id, !bc.Suppressed)
			e.markResultsStaleLocked()
			break
		}
	}
	e.mu.Unlock()
	e.asyncSyncUI("bcs")
}

func (e *Engine) deleteBoundaryByID(id string) {
	e.mu.Lock()
	_ = e.analysis.RemoveBoundary(id)
	e.markResultsStaleLocked()
	e.mu.Unlock()
	e.asyncSyncUI("bcs")
}

func (e *Engine) toggleNodeVisibility(nodeID string) {
	e.mu.Lock()
	var supVis, loadVis, resVis bool
	switch nodeID {
	case "bcs":
		next := !e.supportsVis || !e.loadsVis
		e.supportsVis, e.loadsVis = next, next
	case "bc:supports":
		e.supportsVis = !e.supportsVis
	case "bc:loads":
		e.loadsVis = !e.loadsVis
	case "results":
		e.resultsVis = !e.resultsVis
	}
	supVis, loadVis, resVis = e.supportsVis, e.loadsVis, e.resultsVis
	e.mu.Unlock()
	if e.host != nil {
		e.goRun(func() { e.applyOverlayVisibility(nodeID, supVis, loadVis, resVis) })
	}
}

func (e *Engine) applyOverlayVisibility(nodeID string, supVis, loadVis, resVis bool) {
	switch nodeID {
	case "bcs":
		_ = e.api.Graphics().SetVisible(supportsClientID, supVis)
		_ = e.api.Graphics().SetVisible(loadsClientID, loadVis)
	case "bc:supports":
		_ = e.api.Graphics().SetVisible(supportsClientID, supVis)
	case "bc:loads":
		_ = e.api.Graphics().SetVisible(loadsClientID, loadVis)
	case "results":
		_ = e.api.Graphics().SetVisible(resultClientID, resVis)
		if !resVis {
			_, _ = e.api.Graphics().DeleteLegend(ResultLegendID)
		}
	}
	_, _ = e.ShowTree()
}
