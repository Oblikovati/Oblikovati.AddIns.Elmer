// SPDX-License-Identifier: GPL-2.0-only

package equations

import (
	"bytes"
	"strings"
	"testing"

	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/sif"
)

func TestWriteStaticCurrentDeck(t *testing.T) {
	b := sif.NewBuilder()
	mat := femmodel.NewDefaultAnalysis().DefaultMaterial()
	mat.ElectricConductivity = 5.96e7
	eq := femmodel.DefaultHeatEquation()
	eq.Kind = femmodel.EquationStaticCurrent
	err := WriteStaticCurrent(b, StaticCurrentInput{
		Bodies:                 []int{1},
		Material:               mat,
		Eq:                     eq,
		GroundBIDs:             []int{1},
		PotentialBCs:           []PotentialBC{{BIDs: []int{2}, PotentialV: 10}},
		CurrentDensityBCs:      []CurrentDensityBC{{BIDs: []int{3}, DensityAM2: 1000}},
		CurrentSourceAM3:       50,
		CalculateVolumeCurrent: true,
		CalculateJouleHeating:  true,
		CalculateNodalHeating:  true,
		PowerControlW:          100,
		ConstantWeights:        true,
	})
	if err != nil {
		t.Fatalf("WriteStaticCurrent: %v", err)
	}
	var buf bytes.Buffer
	if err := sif.Write(&buf, b); err != nil {
		t.Fatalf("sif.Write: %v", err)
	}
	txt := buf.String()
	for _, want := range []string{
		`Procedure = "StatCurrentSolve" "StatCurrentSolver"`,
		"Electric Conductivity = Real 5.96e+07",
		"Calculate Volume Current = Logical True",
		"Calculate Joule Heating = Logical True",
		"Calculate Nodal Heating = Logical True",
		"Power Control = Real 100",
		"Current Density BC = Logical True",
		"Current Density = Real 1000",
		"Current Source = Real 50",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("deck missing %q:\n%s", want, txt)
		}
	}
}

func TestWriteFluxAndElectricForceDeck(t *testing.T) {
	b := sif.NewBuilder()
	eq := femmodel.DefaultHeatEquation()
	if err := WriteFlux(b, FluxInput{
		Bodies:                 []int{1},
		Eq:                     eq,
		TargetVariable:         "Temperature",
		FluxCoefficient:        "Heat Conductivity",
		CalculateFlux:          true,
		CalculateFluxMagnitude: true,
		CalculateGrad:          true,
		DiscontinuousGalerkin:  true,
	}); err != nil {
		t.Fatalf("WriteFlux: %v", err)
	}
	if err := WriteElectricForce(b, ElectricForceInput{
		Bodies:              []int{1},
		Eq:                  femmodel.EquationObject{Kind: femmodel.EquationElectricForce, Priority: 5},
		TargetBIDs:          []int{2},
		CalculateNodalForce: true,
	}); err != nil {
		t.Fatalf("WriteElectricForce: %v", err)
	}
	var buf bytes.Buffer
	if err := sif.Write(&buf, b); err != nil {
		t.Fatalf("sif.Write: %v", err)
	}
	txt := buf.String()
	for _, want := range []string{
		`Procedure = "FluxSolver" "FluxSolver"`,
		`Target Variable = String "Temperature"`,
		`Flux Coefficient = String "Heat Conductivity"`,
		"Calculate Flux Magnitude = Logical True",
		"Discontinuous Galerkin = Logical True",
		`Procedure = "ElectricForce" "StatElecForce"`,
		"Calculate Nodal Force = Logical True",
		"Calculate Electric Force = Logical True",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("deck missing %q:\n%s", want, txt)
		}
	}
}

func TestWriteDeformationDeck(t *testing.T) {
	b := sif.NewBuilder()
	mat := femmodel.NewDefaultAnalysis().DefaultMaterial()
	eq := femmodel.DefaultElasticityEquation()
	eq.Kind = femmodel.EquationDeformation
	eq.CalculatePrincipal = true
	eq.CalculateStrains = true
	err := WriteDeformation(b, DeformationInput{
		Bodies:           []int{1},
		Material:         mat,
		Eq:               eq,
		FixedBIDs:        []int{1},
		PressureLoads:    []PressureBC{{BIDs: []int{2}, PressurePa: 1e6}},
		NeoHookean:       true,
		MixedFormulation: true,
		CoupledThermal:   true,
	})
	if err != nil {
		t.Fatalf("WriteDeformation: %v", err)
	}
	var buf bytes.Buffer
	if err := sif.Write(&buf, b); err != nil {
		t.Fatalf("sif.Write: %v", err)
	}
	txt := buf.String()
	for _, want := range []string{
		`Procedure = "ElasticSolve" "ElasticSolver"`,
		"Neo-Hookean Material = Logical True",
		"Mixed Formulation = Logical True",
		"Nonlinear System Max Iterations = Integer 20",
		"Calculate Principal = Logical True",
		"Calculate Strains = Logical True",
		"Heat Expansion Coefficient = Real",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("deck missing %q:\n%s", want, txt)
		}
	}
}
