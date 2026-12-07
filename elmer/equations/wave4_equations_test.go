// SPDX-License-Identifier: GPL-2.0-only

package equations

import (
	"bytes"
	"strings"
	"testing"

	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/sif"
)

func TestWriteFlowDeckAndStabilizeBubblesMutualExclusion(t *testing.T) {
	b := sif.NewBuilder()
	water, _ := femmodel.MaterialPreset("water")
	eq := femmodel.DefaultHeatEquation()
	eq.Kind = femmodel.EquationFlow
	vx, vy := 1.5, 0.0
	p0 := 0.0
	err := WriteFlow(b, FlowInput{
		Bodies:            []int{1},
		Material:          water,
		Eq:                eq,
		Dim:               2,
		FlowModel:         "Full",
		Compressibility:   "Incompressible",
		Bubbles:           true,
		Boussinesq:        true,
		InitialVelocity:   &[3]float64{0, 0, 0},
		InitialPressurePa: &p0,
		VelocityBCs:       []VelocityBC{{BIDs: []int{1}, VX: &vx, VY: &vy}},
		NoSlipBIDs:        []int{2},
		PressureBCs:       []FlowPressureBC{{BIDs: []int{3}, PressurePa: 0, External: true}},
	})
	if err != nil {
		t.Fatalf("WriteFlow: %v", err)
	}
	var buf bytes.Buffer
	if err := sif.Write(&buf, b); err != nil {
		t.Fatalf("sif.Write: %v", err)
	}
	txt := buf.String()
	for _, want := range []string{
		`Procedure = "FlowSolve" "FlowSolver"`,
		`Variable = String "Flow Solution[Velocity:2 Pressure:1]"`,
		"Bubbles = Logical True",
		"Stabilize = Logical False",
		"Viscosity = Real 0.001002",
		"Boussinesq = Logical True",
		"Noslip wall BC = Logical True",
		"External Pressure = Real 0",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("flow deck missing %q:\n%s", want, txt)
		}
	}
}

func TestWriteMagnetodynamic3DAnd2DHarmonicDecks(t *testing.T) {
	b := sif.NewBuilder()
	mat := femmodel.NewDefaultAnalysis().DefaultMaterial()
	mat.RelPermeability = 500
	eq := femmodel.DefaultHeatEquation()
	eq.Kind = femmodel.EquationMagnetodynamic
	eq.Priority = 20
	zero := 0.0
	err := WriteMagnetodynamic(b, MagnetodynamicInput{
		Bodies:                 []int{1},
		Material:               mat,
		Eq:                     eq,
		FrequencyHz:            50,
		UsePiolaTransform:      true,
		FixInputCurrentDensity: true,
		CalcMagneticField:      true,
		CalcCurrentDensity:     true,
		CalcJxB:                true,
		CalcMaxwellStress:      true,
		CalcJouleHeating:       true,
		BodySources:            []MagBodySource{{Body: 1, CurrentDens: [3]float64{0, 0, 1e6}, Magnetization: [3]float64{0, 0, 1e5}}},
		Boundaries:             []MagBoundaryBC{{BIDs: []int{1}, ZeroEdgeAV: true, ScalarAV: &zero, InfinityBC: true}},
	})
	if err != nil {
		t.Fatalf("WriteMagnetodynamic 3D: %v", err)
	}
	var buf bytes.Buffer
	if err := sif.Write(&buf, b); err != nil {
		t.Fatalf("sif.Write: %v", err)
	}
	txt := buf.String()
	for _, want := range []string{
		`Procedure = "MagnetoDynamics" "WhitneyAVHarmonicSolver"`,
		`Procedure = "MagnetoDynamics" "MagnetoDynamicsCalcFields"`,
		"Angular Frequency = Real",
		"Relative Permeability = Real 500",
		"Current Density 3 = Real 1e+06",
		"Magnetization 3 = Real 100000",
		"AV {e} = Real 0",
		"Calculate JxB = Logical True",
		"Calculate Joule Heating = Logical True",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("3D mag deck missing %q:\n%s", want, txt)
		}
	}

	b2 := sif.NewBuilder()
	err = WriteMagnetodynamic(b2, MagnetodynamicInput{
		Bodies:      []int{1},
		Material:    mat,
		Eq:          eq,
		Is2D:        true,
		FrequencyHz: 1000,
		BodySources: []MagBodySource{{Body: 1, CurrentDens: [3]float64{0, 0, 1e5}, Magnetization: [3]float64{1e4, 0, 0}}},
		Boundaries:  []MagBoundaryBC{{BIDs: []int{1}, ScalarAV: &zero, InfinityBC: true}},
	})
	if err != nil {
		t.Fatalf("WriteMagnetodynamic 2D: %v", err)
	}
	buf.Reset()
	if err := sif.Write(&buf, b2); err != nil {
		t.Fatalf("sif.Write 2D: %v", err)
	}
	if !strings.Contains(buf.String(), `Procedure = "MagnetoDynamics2D" "MagnetoDynamics2DHarmonic"`) {
		t.Errorf("2D harmonic deck missing procedure:\n%s", buf.String())
	}
}
