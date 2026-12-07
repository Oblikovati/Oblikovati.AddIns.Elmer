// SPDX-License-Identifier: GPL-2.0-only

//go:build solvers

package elmer

import (
	"math"
	"testing"

	"oblikovati.org/elmer/elmer/equations"
	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/sif"
)

// TestOracleStaticCurrentOhmAndJouleHeating verifies StatCurrentSolver on a 1x1x1 m
// conductor (sigma = 5 S/m, V = 10 V across L = 1 m): exact J = 50 A/m^2 and
// Joule heating q_J = sigma * E^2 = 500 W/m^3.
func TestOracleStaticCurrentOhmAndJouleHeating(t *testing.T) {
	requireElmerOnly(t)
	b := sif.NewBuilder()
	_ = writeSimulation(b, femmodel.NewDefaultAnalysis().Solver())
	writeConstants(b)
	mat := femmodel.NewDefaultAnalysis().DefaultMaterial()
	mat.ElectricConductivity = 5.0
	eq := femmodel.DefaultHeatEquation()
	eq.Kind = femmodel.EquationStaticCurrent
	err := equations.WriteStaticCurrent(b, equations.StaticCurrentInput{
		Bodies:                 []int{1},
		Material:               mat,
		Eq:                     eq,
		GroundBIDs:             []int{1},
		PotentialBCs:           []equations.PotentialBC{{BIDs: []int{2}, PotentialV: 10.0}},
		CalculateVolumeCurrent: true,
		CalculateJouleHeating:  true,
		OutputSolver:           outputSolverSection(),
	})
	if err != nil {
		t.Fatalf("WriteStaticCurrent: %v", err)
	}
	res, _ := runSIFOracle(t, unitCubeMesh(), b)
	jh, _, ok := res.Field("joule heating")
	if !ok {
		t.Fatal("VTU missing joule heating field")
	}
	lo, hi := minMaxSlice(jh)
	if math.Abs(lo-500.0) > 1e-1 || math.Abs(hi-500.0) > 1e-1 {
		t.Fatalf("Joule heating range = [%.3f, %.3f] W/m^3, want 500.0 W/m^3", lo, hi)
	}
}

// TestOracleFluxSolverHeatFlux verifies FluxSolver computes |q| = k * dT / L = 500 W/m^2
// from a solved HeatSolver temperature field (k = 50 W/(m*K), dT = 10 K, L = 1 m).
func TestOracleFluxSolverHeatFlux(t *testing.T) {
	requireElmerOnly(t)
	b := sif.NewBuilder()
	_ = writeSimulation(b, femmodel.NewDefaultAnalysis().Solver())
	writeConstants(b)
	mat := femmodel.NewDefaultAnalysis().DefaultMaterial()
	mat.ConductivityWMK = 50.0
	heatEq := femmodel.DefaultHeatEquation()
	heatEq.Priority = 20
	if err := equations.WriteHeat(b, equations.HeatInput{
		Bodies:   []int{1},
		Material: mat,
		Eq:       heatEq,
		TempBCs: []equations.TemperatureBC{
			{BIDs: []int{1}, TemperatureK: 300},
			{BIDs: []int{2}, TemperatureK: 310},
		},
	}); err != nil {
		t.Fatalf("WriteHeat: %v", err)
	}
	fluxEq := femmodel.DefaultHeatEquation()
	fluxEq.Priority = 10
	if err := equations.WriteFlux(b, equations.FluxInput{
		Bodies:          []int{1},
		Eq:              fluxEq,
		TargetVariable:  "Temperature",
		FluxCoefficient: "Heat Conductivity",
		CalculateFlux:   true,
		OutputSolver:    outputSolverSection(),
	}); err != nil {
		t.Fatalf("WriteFlux: %v", err)
	}
	res, _ := runSIFOracle(t, unitCubeMesh(), b)
	qf, comps, ok := res.Field("temperature flux")
	if !ok || comps != 3 {
		t.Fatalf("VTU missing 3-comp temperature flux (ok=%v comps=%d)", ok, comps)
	}
	lo, hi := minMaxSlice(magnitudes(qf))
	if math.Abs(lo-500.0) > 1e-1 || math.Abs(hi-500.0) > 1e-1 {
		t.Fatalf("|q| range = [%.3f, %.3f] W/m^2, want 500.0 W/m^2", lo, hi)
	}
}

// TestOracleElectricForceParallelPlate verifies StatElecSolver + StatElecForce computes
// nonzero Maxwell electrostatic force density on the charged plate (V = 100 V, d = 1 m).
func TestOracleElectricForceParallelPlate(t *testing.T) {
	requireElmerOnly(t)
	b := sif.NewBuilder()
	_ = writeSimulation(b, femmodel.NewDefaultAnalysis().Solver())
	writeConstants(b)
	mat := femmodel.NewDefaultAnalysis().DefaultMaterial()
	elecEq := femmodel.DefaultElectrostaticsEquation()
	elecEq.Priority = 20
	if err := equations.WriteElectrostatics(b, equations.ElectrostaticsInput{
		Bodies:       []int{1},
		Material:     mat,
		Eq:           elecEq,
		GroundBIDs:   []int{1},
		PotentialBCs: []equations.PotentialBC{{BIDs: []int{2}, PotentialV: 100}},
	}); err != nil {
		t.Fatalf("WriteElectrostatics: %v", err)
	}
	if err := equations.WriteElectricForce(b, equations.ElectricForceInput{
		Bodies:       []int{1},
		Eq:           femmodel.EquationObject{Kind: femmodel.EquationElectricForce, Priority: 10},
		TargetBIDs:   []int{2},
		OutputSolver: outputSolverSection(),
	}); err != nil {
		t.Fatalf("WriteElectricForce: %v", err)
	}
	res, _ := runSIFOracle(t, unitCubeMesh(), b)
	ef, comps, ok := res.Field("electric force density")
	if !ok || comps != 3 {
		t.Fatalf("VTU missing 3-comp electric force density (ok=%v comps=%d)", ok, comps)
	}
	_, maxF := minMaxSlice(magnitudes(ef))
	if maxF <= 0 {
		t.Fatalf("expected positive Maxwell electrostatic force density, got %g", maxF)
	}
}

// TestOracleDeformationNonlinearUniaxial verifies finite-strain ElasticSolver (Neo-Hookean)
// under uniaxial tension (E = 1e9 Pa, nu = 0, p = 1e6 Pa -> small-strain limit w = 1e-3 m).
func TestOracleDeformationNonlinearUniaxial(t *testing.T) {
	requireElmerOnly(t)
	b := sif.NewBuilder()
	_ = writeSimulation(b, femmodel.NewDefaultAnalysis().Solver())
	writeConstants(b)
	mat := femmodel.NewDefaultAnalysis().DefaultMaterial()
	mat.YoungGPa = 1.0
	mat.Poisson = 0.0
	eq := femmodel.DefaultElasticityEquation()
	eq.Kind = femmodel.EquationDeformation
	eq.LinearSolverType = "Direct"
	eq.LinearDirectMethod = "Umfpack"
	zero := 0.0
	err := equations.WriteDeformation(b, equations.DeformationInput{
		Bodies:          []int{1},
		Material:        mat,
		Eq:              eq,
		DisplacementBCs: []equations.DisplacementBC{{BIDs: []int{1}, X: &zero, Y: &zero, Z: &zero}},
		PressureLoads:   []equations.PressureBC{{BIDs: []int{2}, PressurePa: 1e6, Reversed: true}},
		NeoHookean:      true,
		OutputSolver:    outputSolverSection(),
	})
	if err != nil {
		t.Fatalf("WriteDeformation: %v", err)
	}
	res, _ := runSIFOracle(t, unitCubeMesh(), b)
	disp, comps, ok := res.Field("displacement")
	if !ok || comps != 3 {
		t.Fatal("VTU missing displacement field")
	}
	maxW := 0.0
	for i := 0; i < len(disp)/3; i++ {
		maxW = math.Max(maxW, disp[3*i+2])
	}
	if math.Abs(maxW-1.0e-3) > 5e-5 {
		t.Fatalf("Neo-Hookean axial stretch max w = %.6e m, want ~1.0e-3 m", maxW)
	}
}
