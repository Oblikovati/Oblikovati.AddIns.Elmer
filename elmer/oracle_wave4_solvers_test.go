// SPDX-License-Identifier: GPL-2.0-only

//go:build solvers

package elmer

import (
	"math"
	"testing"

	"oblikovati.org/elmer/elmer/equations"
	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/meshfmt"
	"oblikovati.org/elmer/elmer/sif"
	"oblikovati.org/elmer/elmer/vtu"
)

// unitSquareMesh2D returns a 2x2 grid (8 triangles, 9 nodes) on [0,1]x[0,1] with
// boundary 1 = bottom (y=0), boundary 2 = top (y=1), boundary 3 = left (x=0), boundary 4 = right (x=1).
func unitSquareMesh2D() meshfmt.Mesh2D {
	nodes := [][3]float64{
		{0, 0, 0}, {0.5, 0, 0}, {1, 0, 0},
		{0, 0.5, 0}, {0.5, 0.5, 0}, {1, 0.5, 0},
		{0, 1, 0}, {0.5, 1, 0}, {1, 1, 0},
	}
	tris := []meshfmt.Tri2D{
		{Body: 1, Nodes: []int{1, 2, 5}}, {Body: 1, Nodes: []int{1, 5, 4}},
		{Body: 1, Nodes: []int{2, 3, 6}}, {Body: 1, Nodes: []int{2, 6, 5}},
		{Body: 1, Nodes: []int{4, 5, 8}}, {Body: 1, Nodes: []int{4, 8, 7}},
		{Body: 1, Nodes: []int{5, 6, 9}}, {Body: 1, Nodes: []int{5, 9, 8}},
	}
	edges := []meshfmt.BoundaryEdge2D{
		{Boundary: 1, Parent: 1, Nodes: []int{1, 2}},
		{Boundary: 1, Parent: 3, Nodes: []int{2, 3}},
		{Boundary: 2, Parent: 6, Nodes: []int{7, 8}},
		{Boundary: 2, Parent: 8, Nodes: []int{8, 9}},
		{Boundary: 3, Parent: 2, Nodes: []int{1, 4}},
		{Boundary: 3, Parent: 6, Nodes: []int{4, 7}},
		{Boundary: 4, Parent: 3, Nodes: []int{3, 6}},
		{Boundary: 4, Parent: 7, Nodes: []int{6, 9}},
	}
	return meshfmt.Mesh2D{Nodes: nodes, Tris: tris, Edges: edges}
}

func runSIFOracle2D(t *testing.T, mesh meshfmt.Mesh2D, b *sif.Builder) *vtu.Result {
	t.Helper()
	dir := t.TempDir()
	if err := meshfmt.Write2D(dir, mesh); err != nil {
		t.Fatalf("meshfmt.Write2D: %v", err)
	}
	if err := writeDeckFiles(dir, b); err != nil {
		t.Fatalf("writeDeckFiles: %v", err)
	}
	stdout, err := runElmerSolver(dir)
	if err != nil {
		t.Fatalf("runElmerSolver: %v\n%s", err, stdout)
	}
	if err := checkSolverOutput(stdout, dir); err != nil {
		t.Fatalf("checkSolverOutput: %v\n%s", err, stdout)
	}
	vtuPath, err := latestVTUFile(dir)
	if err != nil {
		t.Fatalf("latestVTUFile: %v", err)
	}
	res, err := vtu.ReadFile(vtuPath)
	if err != nil {
		t.Fatalf("vtu.ReadFile: %v", err)
	}
	if err := res.NaNCheck(); err != nil {
		t.Fatalf("NaNCheck: %v", err)
	}
	return res
}

// TestOracleFlow2DCouette verifies incompressible Navier-Stokes FlowSolver on a 2D
// Couette shear channel: bottom wall y=0 fixed (u=0, v=0), top wall y=1 moving (u=1, v=0)
// => exact linear shear velocity u(y=0.5) = 0.5 m/s.
func TestOracleFlow2DCouette(t *testing.T) {
	requireElmerOnly(t)
	b := sif.NewBuilder()
	sim := femmodel.SolverObject{SimulationType: "steady state", CoordinateSystem: "cartesian 2D", SteadyStateMaxIter: 1}
	if err := writeSimulation(b, sim); err != nil {
		t.Fatal(err)
	}
	writeConstants(b)
	water, _ := femmodel.MaterialPreset("water")
	water.ViscosityPaS = 1.0
	eq := femmodel.DefaultHeatEquation()
	eq.Kind = femmodel.EquationFlow
	eq.LinearSolverType = "Direct"
	eq.LinearDirectMethod = "Umfpack"
	uTop, zero := 1.0, 0.0
	err := equations.WriteFlow(b, equations.FlowInput{
		Bodies:     []int{1},
		Material:   water,
		Eq:         eq,
		Dim:        2,
		FlowModel:  "Stokes",
		NoSlipBIDs: []int{1},
		VelocityBCs: []equations.VelocityBC{
			{BIDs: []int{2}, VX: &uTop, VY: &zero},
			{BIDs: []int{3, 4}, VY: &zero},
		},
		PressureBCs:  []equations.FlowPressureBC{{BIDs: []int{4}, PressurePa: 0}},
		OutputSolver: outputSolverSection(),
	})
	if err != nil {
		t.Fatalf("WriteFlow: %v", err)
	}
	res := runSIFOracle2D(t, unitSquareMesh2D(), b)
	vel, comps, ok := res.Field("velocity")
	if !ok || comps != 3 {
		t.Fatalf("VTU missing 3-comp velocity (ok=%v comps=%d)", ok, comps)
	}
	for i, p := range res.Points {
		if math.Abs(p[1]-0.5) < 1e-6 {
			u := vel[3*i]
			if math.Abs(u-0.5) > 2e-2 {
				t.Fatalf("Couette mid-channel node %d u = %.4f m/s, want 0.5 m/s", i, u)
			}
		}
	}
}

// TestOracleMagnetodynamic2DUniformFlux verifies MagnetoDynamics2D + MagnetoDynamicsCalcFields
// on a 2D square with A_z(y=0)=0 and A_z(y=1)=1 Wb/m => exact uniform |B| = dA_z/dy = 1.0 T.
func TestOracleMagnetodynamic2DUniformFlux(t *testing.T) {
	requireElmerOnly(t)
	b := sif.NewBuilder()
	sim := femmodel.SolverObject{SimulationType: "steady state", CoordinateSystem: "cartesian 2D", SteadyStateMaxIter: 1}
	if err := writeSimulation(b, sim); err != nil {
		t.Fatal(err)
	}
	writeConstants(b)
	mat := femmodel.NewDefaultAnalysis().DefaultMaterial()
	mat.RelPermeability = 1.0
	mat.ElectricConductivity = 0
	eq := femmodel.DefaultHeatEquation()
	eq.Kind = femmodel.EquationMagnetodynamic2D
	eq.Priority = 20
	eq.LinearSolverType = "Direct"
	eq.LinearDirectMethod = "Umfpack"
	zero, one := 0.0, 1.0
	err := equations.WriteMagnetodynamic(b, equations.MagnetodynamicInput{
		Bodies:   []int{1},
		Material: mat,
		Eq:       eq,
		Is2D:     true,
		Boundaries: []equations.MagBoundaryBC{
			{BIDs: []int{1}, ScalarAV: &zero},
			{BIDs: []int{2}, ScalarAV: &one},
		},
		OutputSolver: outputSolverSection(),
	})
	if err != nil {
		t.Fatalf("WriteMagnetodynamic 2D: %v", err)
	}
	res := runSIFOracle2D(t, unitSquareMesh2D(), b)
	bf, comps, ok := res.Field("magnetic flux density")
	if !ok || comps != 3 {
		t.Fatalf("VTU missing 3-comp magnetic flux density (ok=%v comps=%d)", ok, comps)
	}
	lo, hi := minMaxSlice(magnitudes(bf))
	if math.Abs(lo-1.0) > 1e-2 || math.Abs(hi-1.0) > 1e-2 {
		t.Fatalf("|B| range = [%.4f, %.4f] T, want 1.0 T", lo, hi)
	}
}

// TestOracleMagnetodynamic3DWhitneyAV verifies 3D WhitneyAVSolver + MagnetoDynamicsCalcFields
// solves a current-carrying 3D cube and produces non-zero magnetic flux density B.
func TestOracleMagnetodynamic3DWhitneyAV(t *testing.T) {
	requireElmerOnly(t)
	b := sif.NewBuilder()
	_ = writeSimulation(b, femmodel.NewDefaultAnalysis().Solver())
	writeConstants(b)
	mat := femmodel.NewDefaultAnalysis().DefaultMaterial()
	mat.RelPermeability = 1.0
	mat.ElectricConductivity = 0
	eq := femmodel.DefaultHeatEquation()
	eq.Kind = femmodel.EquationMagnetodynamic
	eq.Priority = 20
	eq.LinearSolverType = "Direct"
	eq.LinearDirectMethod = "Umfpack"
	err := equations.WriteMagnetodynamic(b, equations.MagnetodynamicInput{
		Bodies:   []int{1},
		Material: mat,
		Eq:       eq,
		BodySources: []equations.MagBodySource{
			{Body: 1, CurrentDens: [3]float64{0, 0, 1e6}},
		},
		Boundaries: []equations.MagBoundaryBC{
			{BIDs: []int{1, 2}, ZeroEdgeAV: true},
		},
		OutputSolver: outputSolverSection(),
	})
	if err != nil {
		t.Fatalf("WriteMagnetodynamic 3D: %v", err)
	}
	res, _ := runSIFOracle(t, unitCubeMesh(), b)
	bf, comps, ok := res.Field("magnetic flux density")
	if !ok || comps != 3 {
		t.Fatalf("VTU missing 3-comp magnetic flux density (ok=%v comps=%d)", ok, comps)
	}
	_, maxB := minMaxSlice(magnitudes(bf))
	if maxB <= 0 {
		t.Fatalf("expected positive 3D magnetic flux density |B|, got %g T", maxB)
	}
}
