// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/sif"
	"oblikovati.org/elmer/elmer/vtu"
)

func TestBrowserPaneSpecAndLifecycleTransitions(t *testing.T) {
	h := newFakeHost()
	e := NewEngine(h)

	pane := e.BrowserPaneSpec()
	if pane.ID != TreePaneID || pane.Title != "Multiphysics" || len(pane.Nodes) != 5 {
		t.Fatalf("BrowserPaneSpec = %+v", pane)
	}
	if pane.Nodes[4].Status != types.BrowserStatusNone {
		t.Errorf("initial Results status = %q, want empty/none", pane.Nodes[4].Status)
	}

	e.recordSolveSuccess(StudyResult{FieldLabel: "Von Mises Stress", Unit: "MPa", Min: 1.2, Max: 238.4})
	pane = e.BrowserPaneSpec()
	if pane.Nodes[4].Status != types.BrowserStatusValid {
		t.Fatalf("solved Results status = %q, want valid", pane.Nodes[4].Status)
	}

	// Editing a study parameter transitions solved results to Stale.
	e.applyPanelEdit("young", "200 GPa")
	pane = e.BrowserPaneSpec()
	if pane.Nodes[4].Status != types.BrowserStatusStale {
		t.Fatalf("post-edit Results status = %q, want stale", pane.Nodes[4].Status)
	}

	e.recordSolveFailure(errors.New("diverged"))
	pane = e.BrowserPaneSpec()
	if pane.Nodes[4].Status != types.BrowserStatusError {
		t.Fatalf("failed Results status = %q, want error", pane.Nodes[4].Status)
	}
}

func TestConditionalPatchControlsAndExplicitBoundaryWorkflow(t *testing.T) {
	h := newFakeHost()
	e := NewEngine(h)

	// Select faces in PanelReferenceList ("bc_faces") via EventPanelReferencesChanged.
	refEv, _ := json.Marshal(wire.PanelReferencesChangedEvent{
		Type: wire.EventPanelReferencesChanged, WindowId: PanelID, ControlId: "bc_faces",
		Refs: []string{encodeStudyFaceRef("faceTop")},
	})
	e.Notify(refEv)

	// Switch BC kind to "temperature" and verify PatchControls toggles visibility.
	e.applyPanelEdit("bc_kind", "temperature")
	e.applyPanelEdit("temperature", "373.15 K")
	if err := e.SyncConditionalControls(); err != nil {
		t.Fatalf("SyncConditionalControls: %v", err)
	}
	reqs := h.requestsFor(wire.MethodDockableWindowsPatchControls)
	if len(reqs) != 1 {
		t.Fatalf("patchControls count = %d, want 1", len(reqs))
	}
	var patch wire.PatchDockableWindowControlsArgs
	if err := json.Unmarshal(reqs[0], &patch); err != nil {
		t.Fatal(err)
	}
	visByID := map[string]bool{}
	unitByID := map[string]string{}
	for _, c := range patch.Controls {
		if c.Visible != nil {
			visByID[c.ID] = *c.Visible
		}
		unitByID[c.ID] = c.Unit
	}
	if !visByID["temperature"] || visByID["load"] || visByID["pressure"] || visByID["heat_power"] || visByID["voltage"] {
		t.Fatalf("conditional BC visibility mismatch for temperature: %v", visByID)
	}
	if unitByID["temperature"] != "K" || unitByID["pressure"] != "MPa" || unitByID["heat_power"] != "W" || unitByID["voltage"] != "V" {
		t.Fatalf("engineering units mismatch: %v", unitByID)
	}

	// Commit explicit BC via AddBoundaryFromPanel and verify BrowserPane reflects it.
	if err := e.AddBoundaryFromPanel(); err != nil {
		t.Fatalf("AddBoundaryFromPanel: %v", err)
	}
	bcs := e.explicitBoundaries()
	if len(bcs) != 1 || bcs[0].Kind != "temperature" || bcs[0].TemperatureK != 373.15 {
		t.Fatalf("explicitBoundaries = %+v", bcs)
	}
	pane := e.BrowserPaneSpec()
	if len(pane.Nodes[3].Children) != 1 || pane.Nodes[3].Children[0].Status != types.BrowserStatusValid {
		t.Fatalf("BrowserPane BC children = %+v", pane.Nodes[3].Children)
	}

	// Suppress then delete BC via BrowserNodeEvent context menu.
	supEv, _ := json.Marshal(wire.BrowserNodeEvent{
		Type: wire.EventBrowserNode, Pane: TreePaneID, Node: "bc:bc-1", Gesture: "menu", MenuItem: menuToggleSuppress,
	})
	e.Notify(supEv)
	if !e.explicitBoundaries()[0].Suppressed {
		t.Fatal("expected bc-1 to be suppressed")
	}
	delEv, _ := json.Marshal(wire.BrowserNodeEvent{
		Type: wire.EventBrowserNode, Pane: TreePaneID, Node: "bc:bc-1", Gesture: "menu", MenuItem: menuDeleteBC,
	})
	e.Notify(delEv)
	if len(e.explicitBoundaries()) != 0 {
		t.Fatal("expected bc-1 to be deleted")
	}
}

func TestPanelPresetsEquationsValidationAndReset(t *testing.T) {
	h := newFakeHost()
	e := NewEngine(h)

	e.applyPanelEdit("eq_heat", "true")
	e.applyPanelEdit("eq_electrostatics", "true")
	e.applyPanelEdit("material_preset", "silicon")
	e.applyPanelEdit("conductivity", "150 W/(m·K)")
	e.applyPanelEdit("permittivity", "11.9")
	e.applyPanelEdit("heat_power", "75 W")
	e.applyPanelEdit("voltage", "24 V")
	e.applyPanelEdit("young", "bad_input")

	snap := e.uiSnapshot()
	if !snap.settings.HeatEnabled || !snap.settings.ElectrostaticsEnabled {
		t.Fatalf("coupled equations not enabled: %+v", snap.settings)
	}
	if snap.settings.Material.Name != "silicon" || snap.settings.Material.ConductivityWMK != 150 || snap.settings.Material.RelPermittivity != 11.9 {
		t.Fatalf("material edits mismatch: %+v", snap.settings.Material)
	}
	if snap.validation["young"] == "" {
		t.Fatal("expected inline validation message for invalid young input")
	}

	if err := e.ResetStudy(); err != nil {
		t.Fatalf("ResetStudy: %v", err)
	}
	resetSnap := e.uiSnapshot()
	if resetSnap.settings.Material.Name != "steel" || resetSnap.settings.HeatEnabled || len(resetSnap.validation) != 0 {
		t.Fatalf("ResetStudy did not restore clean defaults: %+v", resetSnap)
	}
	if got := h.count(wire.MethodClientGraphicsDeleteLegend); got != 1 {
		t.Errorf("deleteLegend count = %d, want 1", got)
	}
}

func TestMonitorLogSeverityAndShowCommands(t *testing.T) {
	h := newFakeHost()
	e := NewEngine(h)

	lines := parseSolverLogLines("MAIN: starting\nWARNING:: coarse mesh\nERROR:: singular matrix\n")
	if len(lines) != 3 {
		t.Fatalf("parseSolverLogLines len = %d, want 3", len(lines))
	}
	if lines[0].Severity != types.SeverityInfo || lines[1].Severity != types.SeverityWarning || lines[2].Severity != types.SeverityError {
		t.Errorf("severities = %+v", lines)
	}

	e.appendMonitorLines(true, lines...)
	if got := h.count(wire.MethodDockableWindowsAppendLog); got != 1 {
		t.Fatalf("appendLog count = %d, want 1", got)
	}

	// Dispatch ShowMonitor, ShowTree, ShowPanel, FinishElmer via Notify.
	e.Notify(commandStartedEvent(ShowMonitorCommandID))
	waitForMethodCount(t, h, wire.MethodDockableWindowsSet, 1)
	e.Notify(commandStartedEvent(ShowTreeCommandID))
	waitForMethodCount(t, h, wire.MethodBrowserSetPane, 1)
	e.Notify(commandStartedEvent(FinishElmerCommandID))
	waitForMethodCount(t, h, wire.MethodUIExitParallelEnvironment, 1)
}

func TestBrowserVisibilityAndEquationGestures(t *testing.T) {
	h := newFakeHost()
	e := NewEngine(h)

	// Toggle Heat equation via browser context menu.
	eqEv, _ := json.Marshal(wire.BrowserNodeEvent{
		Type: wire.EventBrowserNode, Pane: TreePaneID, Node: "eq:heat", Gesture: "menu", MenuItem: menuToggleEquation,
	})
	e.Notify(eqEv)
	if !e.study().HeatEnabled {
		t.Fatal("expected Heat equation to toggle on from browser menu")
	}

	// Toggle Results overlay visibility via browser context menu.
	visEv, _ := json.Marshal(wire.BrowserNodeEvent{
		Type: wire.EventBrowserNode, Pane: TreePaneID, Node: "results", Gesture: "menu", MenuItem: menuToggleVisible,
	})
	e.Notify(visEv)
	waitForMethodCount(t, h, wire.MethodClientGraphicsSetVisible, 1)
	if e.resultsVisible() {
		t.Fatal("expected resultsVis to toggle false")
	}

	// Toggle BC overlay visibility via browser context menu.
	bcVisEv, _ := json.Marshal(wire.BrowserNodeEvent{
		Type: wire.EventBrowserNode, Pane: TreePaneID, Node: "bcs", Gesture: "menu", MenuItem: menuToggleVisible,
	})
	e.Notify(bcVisEv)
	waitForMethodCount(t, h, wire.MethodClientGraphicsSetVisible, 3)

	// Breadcrumb click refreshes Study Panel.
	crumbEv, _ := json.Marshal(wire.PanelBreadcrumbClickedEvent{
		Type: wire.EventPanelBreadcrumbClicked, WindowId: PanelID, BreadcrumbId: "study",
	})
	e.Notify(crumbEv)
	waitForMethodCount(t, h, wire.MethodDockableWindowsSet, 1)
}

func TestRenderResultUsesNamedFloodPlotAnd2DViewportLegend(t *testing.T) {
	h := newFakeHost()
	e := NewEngine(h)
	mesh := &TetMesh{
		Nodes:   []Node{{ID: 1, X: 0, Y: 0, Z: 0}, {ID: 2, X: 1, Y: 0, Z: 0}, {ID: 3, X: 0, Y: 1, Z: 0}},
		Surface: []BoundaryFacet{{Nodes: []int{1, 2, 3}, Corners: [3]int{1, 2, 3}, Face: 1}},
	}
	vtuPath := filepath.Join(t.TempDir(), "multiphysics.vtu")
	vtuXML := `<?xml version="1.0"?>
<VTKFile type="UnstructuredGrid" version="0.1" byte_order="LittleEndian">
  <UnstructuredGrid>
    <Piece NumberOfPoints="3" NumberOfCells="0">
      <PointData>
        <DataArray type="Float64" Name="vonmises" NumberOfComponents="1" format="ascii">
 1.0e8 2.5e8 5.0e7
        </DataArray>
        <DataArray type="Float64" Name="displacement" NumberOfComponents="3" format="ascii">
 0.003 0.004 0.0  0.0 0.0 0.0  0.001 0.0 0.0
        </DataArray>
        <DataArray type="Float64" Name="temperature" NumberOfComponents="1" format="ascii">
 300.0 350.0 420.0
        </DataArray>
        <DataArray type="Float64" Name="potential" NumberOfComponents="1" format="ascii">
 -12.0 0.0 12.0
        </DataArray>
      </PointData>
      <Points>
        <DataArray type="Float64" NumberOfComponents="3" format="ascii">
 0.0 0.0 0.0  1.0 0.0 0.0  0.0 1.0 0.0
        </DataArray>
      </Points>
    </Piece>
  </UnstructuredGrid>
</VTKFile>`
	if err := os.WriteFile(vtuPath, []byte(vtuXML), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := vtu.ReadFile(vtuPath)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		field        string
		wantColormap string
		wantUnit     string
		wantMax      float64
	}{
		{resultFieldVonMises, types.ColormapViridis, "MPa", 250},
		{resultFieldDisplacement, types.ColormapViridis, "mm", 5},
		{resultFieldTemperature, types.ColormapPlasma, "K", 420},
		{resultFieldPotential, types.ColormapCoolWarm, "V", 12},
	}
	for _, tc := range cases {
		out, err := e.renderResult(mesh, res, tc.field)
		if err != nil {
			t.Fatalf("renderResult(%s): %v", tc.field, err)
		}
		if out.Unit != tc.wantUnit || out.Max != tc.wantMax {
			t.Errorf("renderResult(%s) = %+v, want unit=%s max=%v", tc.field, out, tc.wantUnit, tc.wantMax)
		}
	}

	gfxReqs := h.requestsFor(wire.MethodClientGraphicsSet)
	legReqs := h.requestsFor(wire.MethodClientGraphicsSetLegend)
	if len(gfxReqs) != 4 || len(legReqs) != 4 {
		t.Fatalf("gfx=%d leg=%d, want 4 each", len(gfxReqs), len(legReqs))
	}
	// Verify thermal flood plot uses ColormapPlasma and no inline ColorMapper stops.
	var thermalGfx wire.SetClientGraphicsArgs
	if err := json.Unmarshal(gfxReqs[2], &thermalGfx); err != nil {
		t.Fatal(err)
	}
	prim := thermalGfx.Nodes[0].Primitives[0]
	if prim.MapperName != types.ColormapPlasma || prim.ColorMapper != nil {
		t.Errorf("thermal flood plot MapperName=%q ColorMapper=%v, want %q / nil", prim.MapperName, prim.ColorMapper, types.ColormapPlasma)
	}
	var thermalLeg wire.SetViewportLegendArgs
	if err := json.Unmarshal(legReqs[2], &thermalLeg); err != nil {
		t.Fatal(err)
	}
	if thermalLeg.Legend.Placement != types.LegendLowerRight || !thermalLeg.Legend.ShowPeak || thermalLeg.Legend.MapperName != types.ColormapPlasma {
		t.Errorf("thermal legend = %+v", thermalLeg.Legend)
	}

	// Cache solved artifacts and verify selecting a result node in BrowserPane re-renders live.
	e.cacheSolvedArtifacts(mesh, res)
	selEv, _ := json.Marshal(wire.BrowserNodeEvent{
		Type: wire.EventBrowserNode, Pane: TreePaneID, Node: "res:temperature", Gesture: "select",
	})
	e.Notify(selEv)
	waitForMethodCount(t, h, wire.MethodClientGraphicsSetLegend, 5)
}

func TestBuildCoupledMultiphysicsDeck(t *testing.T) {
	a := femmodel.NewDefaultAnalysis()
	if err := a.SetEquationEnabled(femmodel.EquationHeat, true); err != nil {
		t.Fatal(err)
	}
	if err := a.SetEquationEnabled(femmodel.EquationElectrostatics, true); err != nil {
		t.Fatal(err)
	}
	s := projectAnalysis(a)
	bcs := map[string]int{"f1": 1, "f2": 2, "f3": 3}
	resolved := resolvedConstraints{
		Fixed:       []int{1},
		Force:       []int{2},
		Temperature: []int{1},
		HeatFlux:    []int{2},
		Ground:      []int{1},
		Potential:   []int{3},
		HeatAreaM2:  0.01,
	}
	b, err := buildDeck(s, []int{1}, bcs, resolved)
	if err != nil {
		t.Fatalf("buildDeck coupled: %v", err)
	}
	var buf bytes.Buffer
	if err := sif.Write(&buf, b); err != nil {
		t.Fatalf("sif.Write: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		`Procedure = "StressSolve" "StressSolver"`,
		`Procedure = "HeatSolve" "HeatSolver"`,
		`Procedure = "StatElecSolve" "StatElecSolver"`,
		`Heat Conductivity = Real 45`,
		`Relative Permittivity = Real 1`,
		`Temperature = Real 350`,
		`Heat Flux = Real 5000`,
		`Potential = Real 12`,
		`Active Solvers(4) = Integer 1 2 3 4`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("coupled deck missing %q in:\n%s", want, out)
		}
	}
}

// fakeBoxVolumeMesher is a named F.I.R.S.T. fake VolumeMesher returning an exact 5-tet
// decomposition of studyBoxHost's 0.20 x 0.01 x 0.01 m beam so end-to-end study tests run
// in milliseconds under CGO_ENABLED=0 without an external gmsh binary.
type fakeBoxVolumeMesher struct{}

func (fakeBoxVolumeMesher) Mesh(_ *SurfaceMesh, _ MeshOptions, _ string) (*TetMesh, error) {
	const l, h = 0.20, 0.01
	return &TetMesh{
		Nodes: []Node{
			{ID: 1, X: 0, Y: 0, Z: 0}, {ID: 2, X: l, Y: 0, Z: 0},
			{ID: 3, X: l, Y: h, Z: 0}, {ID: 4, X: 0, Y: h, Z: 0},
			{ID: 5, X: 0, Y: 0, Z: h}, {ID: 6, X: l, Y: 0, Z: h},
			{ID: 7, X: l, Y: h, Z: h}, {ID: 8, X: 0, Y: h, Z: h},
		},
		Elements: []TetElement{
			{ID: 1, Nodes: []int{1, 2, 3, 6}},
			{ID: 2, Nodes: []int{1, 3, 4, 8}},
			{ID: 3, Nodes: []int{1, 5, 6, 8}},
			{ID: 4, Nodes: []int{3, 6, 7, 8}},
			{ID: 5, Nodes: []int{1, 3, 6, 8}},
		},
		Surface: []BoundaryFacet{
			{Nodes: []int{1, 4, 8}, Corners: [3]int{1, 4, 8}, Face: 1},
			{Nodes: []int{1, 8, 5}, Corners: [3]int{1, 8, 5}, Face: 1},
			{Nodes: []int{2, 3, 6}, Corners: [3]int{2, 3, 6}, Face: 2},
			{Nodes: []int{3, 7, 6}, Corners: [3]int{3, 7, 6}, Face: 2},
			{Nodes: []int{1, 3, 2}, Corners: [3]int{1, 3, 2}, Face: 3},
			{Nodes: []int{1, 4, 3}, Corners: [3]int{1, 4, 3}, Face: 3},
			{Nodes: []int{5, 6, 8}, Corners: [3]int{5, 6, 8}, Face: 4},
			{Nodes: []int{6, 7, 8}, Corners: [3]int{6, 7, 8}, Face: 4},
			{Nodes: []int{1, 2, 6}, Corners: [3]int{1, 2, 6}, Face: 5},
			{Nodes: []int{1, 6, 5}, Corners: [3]int{1, 6, 5}, Face: 5},
			{Nodes: []int{3, 4, 8}, Corners: [3]int{3, 4, 8}, Face: 6},
			{Nodes: []int{3, 8, 7}, Corners: [3]int{3, 8, 7}, Face: 6},
		},
	}, nil
}

func TestEndToEndStudyWithFakeMesherAndExplicitMultiphysicsBCs(t *testing.T) {
	h := newStudyBoxHost()
	e := NewEngine(h)
	e.mesher = func() (VolumeMesher, error) { return fakeBoxVolumeMesher{}, nil }
	e.solve = func(dir string) (string, error) {
		coords, err := meshNodeCoordsFrom(dir)
		if err != nil {
			return "", err
		}
		if err := writeFakeVTU(filepath.Join(dir, "case0001.vtu"), coords); err != nil {
			return "", err
		}
		return "MAIN: solving coupled equations...\nALL DONE\n", nil
	}

	// 1. Implicit 2-face selection workflow via headless .Assembly command alias.
	e.Notify(commandStartedEvent(RunStudyAssemblyCommandID))
	waitIdle(t, e)
	if !strings.Contains(h.status(), "Elmer: Von Mises Stress") || !strings.Contains(h.status(), "MPa") {
		t.Fatalf("implicit study status = %q, want Von Mises Stress in MPa", h.status())
	}

	// 2. Explicit face-scoped BCs (Fixed + Pressure + Heat + Potential) with coupled equations.
	e.applyPanelEdit("eq_heat", "true")
	e.applyPanelEdit("eq_electrostatics", "true")
	e.setDraftFaceRefs([]string{encodeStudyFaceRef(studyFixedFaceKey)})
	e.applyPanelEdit("bc_kind", "fixed")
	if err := e.AddBoundaryFromPanel(); err != nil {
		t.Fatal(err)
	}
	e.setDraftFaceRefs([]string{encodeStudyFaceRef(studyLoadedFaceKey)})
	e.applyPanelEdit("bc_kind", "pressure")
	e.applyPanelEdit("pressure", "15 MPa")
	if err := e.AddBoundaryFromPanel(); err != nil {
		t.Fatal(err)
	}
	res, err := e.runStudy()
	if err != nil {
		t.Fatalf("explicit BC coupled runStudy: %v", err)
	}
	if res.Unit != "MPa" || res.Max <= 0 {
		t.Errorf("explicit BC StudyResult = %+v", res)
	}
	if got := h.count(wire.MethodClientGraphicsSetLegend); got < 2 {
		t.Errorf("expected SetLegend called on each solve, got %d", got)
	}
	if got := h.count(wire.MethodDockableWindowsAppendLog); got < 4 {
		t.Errorf("expected AppendLog streaming lines across solves, got %d", got)
	}
}
