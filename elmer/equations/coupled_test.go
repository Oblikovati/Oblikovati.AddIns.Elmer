// SPDX-License-Identifier: GPL-2.0-only

package equations

import (
	"bytes"
	"strings"
	"testing"

	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/sif"
)

func TestWriteHeatAndElectrostaticsAndCoupledElasticity(t *testing.T) {
	b := sif.NewBuilder()
	mat, err := femmodel.MaterialPreset("silicon")
	if err != nil {
		t.Fatal(err)
	}
	outSolver := newOutputSolver(t)

	if err := WriteElasticityCoupled(b, ElasticityInput{
		Bodies:    []int{1},
		Material:  mat,
		Eq:        femmodel.DefaultElasticityEquation(),
		FixedBIDs: []int{1},
	}); err != nil {
		t.Fatalf("WriteElasticityCoupled: %v", err)
	}
	if err := WriteHeat(b, HeatInput{
		Bodies:       []int{1},
		Material:     mat,
		Eq:           femmodel.DefaultHeatEquation(),
		TempBIDs:     []int{1},
		TemperatureK: 310,
		HeatBIDs:     []int{2},
		HeatFluxWM2:  2500,
	}); err != nil {
		t.Fatalf("WriteHeat: %v", err)
	}
	if err := WriteElectrostatics(b, ElectrostaticsInput{
		Bodies:        []int{1},
		Material:      mat,
		Eq:            femmodel.DefaultElectrostaticsEquation(),
		GroundBIDs:    []int{1},
		PotentialBIDs: []int{2},
		PotentialV:    5.0,
		OutputSolver:  outSolver,
	}); err != nil {
		t.Fatalf("WriteElectrostatics: %v", err)
	}

	var buf bytes.Buffer
	if err := sif.Write(&buf, b); err != nil {
		t.Fatalf("sif.Write: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		`Heat Conductivity = Real 149`,
		`Heat Capacity = Real 700`,
		`Relative Permittivity = Real 11.7`,
		`Temperature = Real 310`,
		`Heat Flux = Real 2500`,
		`Potential = Real 5`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
}

func TestCoupledWritersRejectEmptyBodiesAndDefaultPermittivity(t *testing.T) {
	b := sif.NewBuilder()
	if err := WriteHeat(b, HeatInput{}); err == nil || !strings.Contains(err.Error(), "Bodies") {
		t.Errorf("WriteHeat empty bodies error = %v", err)
	}
	if err := WriteElectrostatics(b, ElectrostaticsInput{}); err == nil || !strings.Contains(err.Error(), "Bodies") {
		t.Errorf("WriteElectrostatics empty bodies error = %v", err)
	}
	if err := WriteElasticityCoupled(b, ElasticityInput{}); err == nil || !strings.Contains(err.Error(), "Bodies") {
		t.Errorf("WriteElasticityCoupled empty bodies error = %v", err)
	}

	// Zero RelPermittivity defaults cleanly to 1.0 (vacuum).
	if err := WriteElectrostatics(b, ElectrostaticsInput{
		Bodies:       []int{1},
		Eq:           femmodel.DefaultElectrostaticsEquation(),
		OutputSolver: newOutputSolver(t),
	}); err != nil {
		t.Fatalf("WriteElectrostatics default perm: %v", err)
	}
	var buf bytes.Buffer
	if err := sif.Write(&buf, b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "Relative Permittivity = Real 1\n") {
		t.Errorf("expected default Relative Permittivity = Real 1, got:\n%s", buf.String())
	}
}
