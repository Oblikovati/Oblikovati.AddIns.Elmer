// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"fmt"
	"strings"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
	"oblikovati.org/elmer/elmer/femmodel"
)

// TreePaneID is the left-dock BrowserPane id registered by the Elmer multiphysics workbench.
const TreePaneID = "com.oblikovati.elmer.tree"

const (
	menuToggleEquation = "toggle_equation"
	menuToggleVisible  = "toggle_visible"
	menuToggleSuppress = "toggle_suppress"
	menuDeleteBC       = "delete_bc"
)

// ShowTree creates or refreshes the Multiphysics browser pane on the left dock.
//
// Example:
//
//	_, err := eng.ShowTree()
func (e *Engine) ShowTree() (wire.OKResult, error) {
	return e.api.Browser().SetPane(e.BrowserPaneSpec())
}

// BrowserPaneSpec builds the declarative Multiphysics browser tree from current engine state.
//
// Example:
//
//	pane := eng.BrowserPaneSpec()
//	pane.Title // "Multiphysics"
func (e *Engine) BrowserPaneSpec() wire.BrowserPaneSpec {
	snap := e.uiSnapshot()
	return wire.BrowserPaneSpec{
		ID:    TreePaneID,
		Title: "Multiphysics",
		Nodes: []wire.BrowserNodeSpec{
			buildEquationsTreeNode(snap.settings),
			buildMaterialTreeNode(snap.settings),
			buildMeshTreeNode(snap.settings),
			buildBoundariesTreeNode(snap),
			buildResultsTreeNode(snap),
		},
	}
}

func buildEquationsTreeNode(s StudySettings) wire.BrowserNodeSpec {
	children := []wire.BrowserNodeSpec{
		equationLeafNode("eq:"+femmodel.EquationElasticity, "Linear Elasticity", s.ElasticityEnabled()),
		equationLeafNode("eq:"+femmodel.EquationHeat, "Heat Transfer", s.HeatEnabled),
		equationLeafNode("eq:"+femmodel.EquationElectrostatics, "Electrostatics", s.ElectrostaticsEnabled),
	}
	activeCount := countActiveEquations(s)
	status := types.BrowserStatusValid
	if activeCount == 0 {
		status = types.BrowserStatusError
	}
	return wire.BrowserNodeSpec{
		ID:        "equations",
		Label:     "Coupled Equations",
		IconSVG:   treeIconSVG,
		Status:    status,
		BadgeText: fmt.Sprintf("%d active", activeCount),
		Expanded:  true,
		Children:  children,
	}
}

func equationLeafNode(id, label string, active bool) wire.BrowserNodeSpec {
	status := types.BrowserStatusSuppressed
	if active {
		status = types.BrowserStatusActive
	}
	return wire.BrowserNodeSpec{
		ID:      id,
		Label:   label,
		Status:  status,
		Visible: boolPtr(active),
		Menu:    []wire.BrowserMenuItem{{ID: menuToggleEquation, Label: "Toggle Equation"}},
	}
}

func countActiveEquations(s StudySettings) int {
	n := 0
	if s.ElasticityEnabled() {
		n++
	}
	if s.HeatEnabled {
		n++
	}
	if s.ElectrostaticsEnabled {
		n++
	}
	return n
}

func buildMaterialTreeNode(s StudySettings) wire.BrowserNodeSpec {
	mat := s.Material
	status := types.BrowserStatusValid
	if mat.YoungGPa <= 0 || mat.Poisson < 0 || mat.Poisson >= 0.5 {
		status = types.BrowserStatusError
	}
	return wire.BrowserNodeSpec{
		ID:        "material",
		Label:     fmt.Sprintf("Material (%s)", mat.Name),
		Status:    status,
		BadgeText: fmt.Sprintf("%g GPa", mat.YoungGPa),
		Expanded:  true,
		Children:  materialTreeChildren(s, status),
	}
}

func materialTreeChildren(s StudySettings, structStatus types.BrowserNodeStatus) []wire.BrowserNodeSpec {
	mat := s.Material
	children := []wire.BrowserNodeSpec{{
		ID:     "mat:structural",
		Label:  fmt.Sprintf("E = %g GPa, ν = %g, ρ = %g g/cm³", mat.YoungGPa, mat.Poisson, mat.DensityGCm3),
		Status: structStatus,
	}}
	if s.HeatEnabled {
		children = append(children, wire.BrowserNodeSpec{
			ID:     "mat:thermal",
			Label:  fmt.Sprintf("k = %g W/(m·K), Cp = %g J/(kg·K)", mat.ConductivityWMK, mat.HeatCapacityJkgK),
			Status: types.BrowserStatusValid,
		})
	}
	if s.ElectrostaticsEnabled {
		children = append(children, wire.BrowserNodeSpec{
			ID:     "mat:electro",
			Label:  fmt.Sprintf("εr = %g", mat.RelPermittivity),
			Status: types.BrowserStatusValid,
		})
	}
	return children
}

func buildMeshTreeNode(s StudySettings) wire.BrowserNodeSpec {
	status := types.BrowserStatusValid
	if s.Mesh.MaxSizeMM <= 0 || (s.Mesh.Order != 1 && s.Mesh.Order != 2) {
		status = types.BrowserStatusError
	}
	return wire.BrowserNodeSpec{
		ID:        "mesh",
		Label:     "Mesh",
		Status:    status,
		BadgeText: fmt.Sprintf("%g mm · O%d", s.Mesh.MaxSizeMM, s.Mesh.Order),
		Expanded:  true,
		Children: []wire.BrowserNodeSpec{{
			ID:     "mesh:config",
			Label:  fmt.Sprintf("Tet Order %d, Max %g mm", s.Mesh.Order, s.Mesh.MaxSizeMM),
			Status: status,
		}},
	}
}

func buildBoundariesTreeNode(snap engineUISnapshot) wire.BrowserNodeSpec {
	allVis := snap.supportsVis && snap.loadsVis
	children := explicitBoundaryNodes(snap.boundaries)
	if len(children) == 0 {
		children = templateBoundaryNodes(snap)
	}
	return wire.BrowserNodeSpec{
		ID:        "bcs",
		Label:     "Boundary Conditions",
		Status:    boundaryGroupStatus(snap.boundaries),
		BadgeText: fmt.Sprintf("%d items", len(children)),
		Visible:   boolPtr(allVis),
		Expanded:  true,
		Menu:      []wire.BrowserMenuItem{{ID: menuToggleVisible, Label: "Toggle Symbols"}},
		Children:  children,
	}
}

func explicitBoundaryNodes(bcs []femmodel.BoundaryObject) []wire.BrowserNodeSpec {
	if len(bcs) == 0 {
		return nil
	}
	nodes := make([]wire.BrowserNodeSpec, len(bcs))
	for i, bc := range bcs {
		nodes[i] = wire.BrowserNodeSpec{
			ID:            "bc:" + bc.ID,
			Label:         bc.Name,
			Status:        boundaryItemStatus(bc),
			BadgeText:     fmt.Sprintf("%d faces", len(bc.FaceRefs)),
			Visible:       boolPtr(!bc.Suppressed),
			HighlightRefs: bc.FaceRefs,
			Menu: []wire.BrowserMenuItem{
				{ID: menuToggleSuppress, Label: "Suppress / Unsuppress"},
				{ID: menuDeleteBC, Label: "Delete"},
			},
		}
	}
	return nodes
}

func boundaryItemStatus(bc femmodel.BoundaryObject) types.BrowserNodeStatus {
	if bc.Suppressed {
		return types.BrowserStatusSuppressed
	}
	if len(bc.FaceRefs) == 0 {
		return types.BrowserStatusWarning
	}
	return types.BrowserStatusValid
}

func boundaryGroupStatus(bcs []femmodel.BoundaryObject) types.BrowserNodeStatus {
	for _, bc := range bcs {
		if !bc.Suppressed && len(bc.FaceRefs) == 0 {
			return types.BrowserStatusWarning
		}
	}
	return types.BrowserStatusValid
}

func templateBoundaryNodes(snap engineUISnapshot) []wire.BrowserNodeSpec {
	return []wire.BrowserNodeSpec{
		{
			ID:      "bc:supports",
			Label:   "Fixed Support (Selection 1)",
			Status:  types.BrowserStatusValid,
			Visible: boolPtr(snap.supportsVis),
			Menu:    []wire.BrowserMenuItem{{ID: menuToggleVisible, Label: "Toggle Visibility"}},
		},
		{
			ID:      "bc:loads",
			Label:   fmt.Sprintf("Active Load (%s)", formatBCKindSummary(snap.activeBCKind, snap.settings.Load)),
			Status:  types.BrowserStatusValid,
			Visible: boolPtr(snap.loadsVis),
			Menu:    []wire.BrowserMenuItem{{ID: menuToggleVisible, Label: "Toggle Visibility"}},
		},
	}
}

func formatBCKindSummary(kind string, l femmodel.LoadDefaults) string {
	switch kind {
	case "fixed":
		return "0 mm"
	case "pressure":
		return fmt.Sprintf("%g MPa", l.PressureMPa)
	case "temperature":
		return fmt.Sprintf("%g K", l.TemperatureK)
	case "heat_flux":
		return fmt.Sprintf("%g W", l.HeatPowerW)
	case "potential":
		return fmt.Sprintf("%g V", l.PotentialV)
	default:
		return fmt.Sprintf("%g N", l.LoadN)
	}
}

func buildResultsTreeNode(snap engineUISnapshot) wire.BrowserNodeSpec {
	badge := resultStatusBadge(snap)
	return wire.BrowserNodeSpec{
		ID:        "results",
		Label:     "Results",
		Status:    snap.resultState,
		BadgeText: badge,
		Visible:   boolPtr(snap.resultsVis),
		Expanded:  true,
		Menu:      []wire.BrowserMenuItem{{ID: menuToggleVisible, Label: "Toggle Field Overlay"}},
		Children:  resultFieldNodes(snap),
	}
}

func resultStatusBadge(snap engineUISnapshot) string {
	switch snap.resultState {
	case types.BrowserStatusValid:
		if snap.lastResult != nil {
			return fmt.Sprintf("%.4g %s", snap.lastResult.Max, snap.lastResult.Unit)
		}
		return "Solved"
	case types.BrowserStatusStale:
		return "Stale"
	case types.BrowserStatusError:
		return "Failed"
	default:
		return "Not solved"
	}
}

func resultFieldNodes(snap engineUISnapshot) []wire.BrowserNodeSpec {
	entries := []struct{ kind, label string }{
		{resultFieldVonMises, "Von Mises Stress (MPa)"},
		{resultFieldDisplacement, "Displacement Magnitude (mm)"},
	}
	if snap.settings.HeatEnabled {
		entries = append(entries, struct{ kind, label string }{resultFieldTemperature, "Temperature (K)"})
	}
	if snap.settings.ElectrostaticsEnabled {
		entries = append(entries, struct{ kind, label string }{resultFieldPotential, "Electric Potential (V)"})
	}
	nodes := make([]wire.BrowserNodeSpec, len(entries))
	for i, item := range entries {
		st := types.BrowserStatusNone
		if snap.resultField == item.kind {
			st = types.BrowserStatusActive
		}
		nodes[i] = wire.BrowserNodeSpec{
			ID:       "res:" + item.kind,
			Label:    item.label,
			Status:   st,
			Selected: snap.resultField == item.kind,
		}
	}
	return nodes
}

func (e *Engine) handleBrowserNodeEvent(ev wire.BrowserNodeEvent) {
	if ev.Pane != TreePaneID {
		return
	}
	if strings.HasPrefix(ev.Node, "res:") && (ev.Gesture == "select" || ev.Gesture == "double") {
		field := strings.TrimPrefix(ev.Node, "res:")
		e.applyPanelEdit("result_field", field)
		e.asyncSyncUI("result_field")
		return
	}
	if ev.Gesture == "visibility" {
		e.handleBrowserVisibilityGesture(ev.Node)
		return
	}
	if ev.Gesture == "menu" {
		e.handleBrowserMenuGesture(ev.Node, ev.MenuItem)
	}
}

func (e *Engine) handleBrowserVisibilityGesture(nodeID string) {
	switch {
	case strings.HasPrefix(nodeID, "eq:"):
		e.toggleEquationFromBrowser(strings.TrimPrefix(nodeID, "eq:"))
	case strings.HasPrefix(nodeID, "bc:") && nodeID != "bc:supports" && nodeID != "bc:loads":
		e.toggleBoundarySuppressed(strings.TrimPrefix(nodeID, "bc:"))
	default:
		e.toggleNodeVisibility(nodeID)
	}
}

func (e *Engine) handleBrowserMenuGesture(nodeID, menuID string) {
	switch {
	case strings.HasPrefix(nodeID, "eq:") && menuID == menuToggleEquation:
		e.toggleEquationFromBrowser(strings.TrimPrefix(nodeID, "eq:"))
	case strings.HasPrefix(nodeID, "bc:") && menuID == menuToggleSuppress:
		e.toggleBoundarySuppressed(strings.TrimPrefix(nodeID, "bc:"))
	case strings.HasPrefix(nodeID, "bc:") && menuID == menuDeleteBC:
		e.deleteBoundaryByID(strings.TrimPrefix(nodeID, "bc:"))
	case menuID == menuToggleVisible:
		e.toggleNodeVisibility(nodeID)
	}
}
