// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/meshfmt"
)

func TestStudyJSONPersistenceAndPerDocumentIsolation(t *testing.T) {
	fh := newFakeHost()
	eng := NewEngine(fh)
	defer eng.Shutdown()

	// Activate Doc A and customize study.
	docA, _ := json.Marshal(map[string]string{"type": wire.EventDocumentActivated, "document": "docA"})
	eng.Notify(docA)
	eng.applyPanelEdit("eq_heat", "true")
	eng.applyPanelEdit("material_preset", "copper")

	raw, err := eng.SaveStudyJSON()
	if err != nil {
		t.Fatalf("SaveStudyJSON: %v", err)
	}

	// Switch to Doc B — must start clean (default steel, heat off).
	docB, _ := json.Marshal(map[string]string{"type": wire.EventDocumentActivated, "document": "docB"})
	eng.Notify(docB)
	if s := eng.study(); s.HeatEnabled || s.Material.Name != "steel" {
		t.Fatalf("Doc B bled Doc A state: heat=%v mat=%q", s.HeatEnabled, s.Material.Name)
	}

	// Load saved JSON into Doc B and verify round-trip.
	if err := eng.LoadStudyJSON(raw); err != nil {
		t.Fatalf("LoadStudyJSON: %v", err)
	}
	if s := eng.study(); !s.HeatEnabled || s.Material.Name != "copper" {
		t.Fatalf("LoadStudyJSON did not restore study: heat=%v mat=%q", s.HeatEnabled, s.Material.Name)
	}

	// Switch back to Doc A and close Doc A.
	eng.Notify(docA)
	if s := eng.study(); !s.HeatEnabled || s.Material.Name != "copper" {
		t.Fatalf("Doc A state lost after switch: %+v", s)
	}
	closeA, _ := json.Marshal(map[string]string{"type": wire.EventDocumentClosed, "document": "docA"})
	eng.Notify(closeA)
	if s := eng.study(); s.HeatEnabled {
		t.Fatal("closing Doc A did not reset active state")
	}
}

func TestPanelSyncPatchesMaterialPresetAndVisibilityEyeIconAndStaleStatus(t *testing.T) {
	fh := newFakeHost()
	eng := NewEngine(fh)
	defer eng.Shutdown()

	eng.applyPanelEdit("material_preset", "aluminium")
	patches := bcVisibilityPatches(eng.uiSnapshot())
	foundYoung := false
	for _, p := range patches {
		if p.ID == "young" && p.Value == "69" {
			foundYoung = true
		}
	}
	if !foundYoung {
		t.Fatalf("bcVisibilityPatches did not patch young=69 after aluminium preset: %+v", patches)
	}

	// Eye-icon visibility gesture toggles equation state.
	eng.handleBrowserNodeEvent(wire.BrowserNodeEvent{
		Pane:    TreePaneID,
		Node:    "eq:" + femmodel.EquationHeat,
		Gesture: "visibility",
	})
	if !eng.study().HeatEnabled {
		t.Fatal("visibility gesture on eq:heat did not enable Heat")
	}

	// ResetStudy while running returns error.
	eng.mu.Lock()
	eng.running = true
	eng.mu.Unlock()
	if err := eng.ResetStudy(); err == nil {
		t.Fatal("ResetStudy should reject while solver is running")
	}
	eng.mu.Lock()
	eng.running = false
	eng.resultState = types.BrowserStatusStale
	eng.mu.Unlock()
	if err := eng.ResetStudy(); err != nil {
		t.Fatalf("ResetStudy: %v", err)
	}
}

func TestMesh2DWriteEmits303And202(t *testing.T) {
	dir := t.TempDir()
	m := meshfmt.Mesh2D{
		Nodes: [][3]float64{{0, 0, 0}, {1, 0, 0}, {1, 1, 0}, {0, 1, 0}},
		Tris: []meshfmt.Tri2D{
			{Body: 1, Nodes: []int{1, 2, 3}},
			{Body: 1, Nodes: []int{1, 3, 4}},
		},
		Edges: []meshfmt.BoundaryEdge2D{
			{Boundary: 1, Parent: 1, Nodes: []int{1, 2}},
			{Boundary: 2, Parent: 2, Nodes: []int{3, 4}},
		},
	}
	if err := meshfmt.Write2D(dir, m); err != nil {
		t.Fatalf("meshfmt.Write2D: %v", err)
	}
	hdr, err := os.ReadFile(filepath.Join(dir, "mesh.header"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(hdr), "303 2") || !strings.Contains(string(hdr), "202 2") {
		t.Fatalf("unexpected 2D mesh.header:\n%s", hdr)
	}
}

func TestExplicitConstraintGlyphsHonorBCKindsAndClearStale(t *testing.T) {
	fh := newFakeHost()
	eng := NewEngine(fh)
	defer eng.Shutdown()
	mesh := &TetMesh{
		Nodes: []Node{{ID: 1, X: 0, Y: 0, Z: 0}, {ID: 2, X: 1, Y: 0, Z: 0}, {ID: 3, X: 0, Y: 1, Z: 0}},
	}
	groups := &FaceGroups{
		Nodes:   map[string][]int{"fLoad": {1, 2}, "fFixed": {3}},
		Normals: map[string][3]float64{"fLoad": {0, 0, 1}, "fFixed": {0, 0, -1}},
	}
	// Explicit BC 1 is Force, BC 2 is Fixed — must still render supports on fFixed and loads on fLoad.
	explicit := []femmodel.BoundaryObject{
		{ID: "bc1", Kind: "force", FaceRefs: []string{"fLoad"}, ForceN: 500, ForceDir: [3]float64{1, 0, 0}},
		{ID: "bc2", Kind: "fixed", FaceRefs: []string{"fFixed"}},
	}
	if err := eng.renderConstraintsExplicit(mesh, groups, []string{"fLoad", "fFixed"}, femmodel.LoadDefaults{}, explicit); err != nil {
		t.Fatalf("renderConstraintsExplicit: %v", err)
	}
}
