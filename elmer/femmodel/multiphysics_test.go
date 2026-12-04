// SPDX-License-Identifier: GPL-2.0-only

package femmodel

import (
	"strings"
	"testing"
)

func TestCoupledEquationsOrderingAndValidation(t *testing.T) {
	a := NewDefaultAnalysis()
	if !a.HasEquation(EquationElasticity) || a.HasEquation(EquationHeat) {
		t.Fatal("unexpected initial equation flags")
	}
	if err := a.SetEquationEnabled(EquationElectrostatics, true); err != nil {
		t.Fatal(err)
	}
	if err := a.SetEquationEnabled(EquationHeat, true); err != nil {
		t.Fatal(err)
	}
	eqs := a.Equations()
	if len(eqs) != 3 || eqs[0].Kind != EquationElasticity || eqs[1].Kind != EquationHeat || eqs[2].Kind != EquationElectrostatics {
		t.Fatalf("canonical order mismatch: %+v", eqs)
	}
	if err := a.SetEquationEnabled(EquationElasticity, false); err != nil {
		t.Fatal(err)
	}
	if a.HasEquation(EquationElasticity) || len(a.Equations()) != 2 {
		t.Fatalf("expected elasticity removed: %+v", a.Equations())
	}
	if err := a.SetEquationEnabled("magnetohydrodynamics", true); err == nil || !strings.Contains(err.Error(), "magnetohydrodynamics") {
		t.Fatalf("expected unknown-equation error, got %v", err)
	}
}

func TestMaterialPresetsAndUnknownPresetError(t *testing.T) {
	for _, name := range []string{"steel", "aluminium", "copper", "silicon"} {
		mat, err := MaterialPreset(name)
		if err != nil {
			t.Fatalf("MaterialPreset(%q): %v", name, err)
		}
		if mat.Name != name || mat.YoungGPa <= 0 || mat.ConductivityWMK <= 0 || mat.RelPermittivity <= 0 {
			t.Errorf("MaterialPreset(%q) incomplete: %+v", name, mat)
		}
	}
	if _, err := MaterialPreset("unobtainium"); err == nil || !strings.Contains(err.Error(), "unobtainium") {
		t.Fatalf("expected error mentioning unobtainium, got %v", err)
	}
}

func TestExplicitBoundariesDefensiveCopySuppressRemoveClear(t *testing.T) {
	a := NewDefaultAnalysis()
	refs := []string{"face/a", "face/b"}
	a.AddBoundary(BoundaryObject{ID: "bc-1", Name: "Fixed", Kind: "fixed", FaceRefs: refs})
	refs[0] = "mutated"

	got := a.Boundaries()
	if len(got) != 1 || got[0].FaceRefs[0] != "face/a" {
		t.Fatalf("AddBoundary did not defensively copy FaceRefs: %+v", got)
	}
	got[0].FaceRefs[0] = "mutated_out"
	if a.Boundaries()[0].FaceRefs[0] != "face/a" {
		t.Fatal("Boundaries() did not defensively copy FaceRefs")
	}

	if err := a.SetBoundarySuppressed("bc-1", true); err != nil || !a.Boundaries()[0].Suppressed {
		t.Fatalf("SetBoundarySuppressed failed: err=%v, bcs=%+v", err, a.Boundaries())
	}
	if err := a.SetBoundarySuppressed("missing", true); err == nil {
		t.Fatal("expected error suppressing missing boundary")
	}
	if err := a.RemoveBoundary("missing"); err == nil {
		t.Fatal("expected error removing missing boundary")
	}
	if err := a.RemoveBoundary("bc-1"); err != nil || len(a.Boundaries()) != 0 {
		t.Fatalf("RemoveBoundary failed: err=%v, bcs=%+v", err, a.Boundaries())
	}
	a.AddBoundary(BoundaryObject{ID: "bc-2", Kind: "force"})
	a.ClearBoundaries()
	if len(a.Boundaries()) != 0 {
		t.Fatal("ClearBoundaries left items behind")
	}
}
