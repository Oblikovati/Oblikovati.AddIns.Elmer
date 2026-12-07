// SPDX-License-Identifier: GPL-2.0-only

//go:build solvers

package elmer

import (
	"math"
	"strconv"
	"strings"
	"testing"

	"oblikovati.org/elmer/elmer/equations"
	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/meshfmt"
	"oblikovati.org/elmer/elmer/sif"
	"oblikovati.org/elmer/elmer/vtu"
)

func requireElmerOnly(t *testing.T) {
	t.Helper()
	if _, err := resolveElmerBin(); err != nil {
		t.Skipf("ElmerSolver not available: %v", err)
	}
}

// unitCubeMesh returns a 5-tet 1x1x1 m cube with boundary 1 = z=0 face and boundary 2 = z=1 face.
func unitCubeMesh() meshfmt.Mesh {
	return meshfmt.Mesh{
		Nodes: [][3]float64{
			{0, 0, 0}, {1, 0, 0}, {1, 1, 0}, {0, 1, 0},
			{0, 0, 1}, {1, 0, 1}, {1, 1, 1}, {0, 1, 1},
		},
		Tets: []meshfmt.Tet{
			{Body: 1, Nodes: []int{1, 2, 4, 5}},
			{Body: 1, Nodes: []int{2, 3, 4, 7}},
			{Body: 1, Nodes: []int{2, 5, 6, 7}},
			{Body: 1, Nodes: []int{4, 5, 7, 8}},
			{Body: 1, Nodes: []int{2, 4, 5, 7}},
		},
		Boundary: []meshfmt.BoundaryFace{
			{Boundary: 1, Parent: 1, Nodes: []int{1, 2, 4}},
			{Boundary: 1, Parent: 2, Nodes: []int{2, 3, 4}},
			{Boundary: 2, Parent: 3, Nodes: []int{5, 6, 7}},
			{Boundary: 2, Parent: 4, Nodes: []int{5, 7, 8}},
		},
	}
}

func runSIFOracle(t *testing.T, mesh meshfmt.Mesh, b *sif.Builder) (*vtu.Result, string) {
	t.Helper()
	dir := t.TempDir()
	if err := meshfmt.Write(dir, mesh); err != nil {
		t.Fatalf("meshfmt.Write: %v", err)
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
	return res, stdout
}

// TestOracleHeatConductionAndPowerFlux verifies both two-temperature Dirichlet conduction
// and area-normalized Watt heat-flux conduction against Fourier's law: dT = Q*L/(k*A).
func TestOracleHeatConductionAndPowerFlux(t *testing.T) {
	requireElmerOnly(t)
	a := femmodel.NewDefaultAnalysis()
	_ = a.SetEquationEnabled(femmodel.EquationElasticity, false)
	_ = a.SetEquationEnabled(femmodel.EquationHeat, true)
	mat := a.DefaultMaterial()
	mat.ConductivityWMK = 50.0 // k = 50 W/(m*K)
	a.SetDefaultMaterial(mat)
	s := projectAnalysis(a)
	bcs := map[string]int{"bot": 1, "top": 2}
	// Q = 500 W over A = 1 m^2, L = 1 m, k = 50 W/(m*K) => dT = 10 K => T_top = 310 K.
	resolved := resolvedConstraints{
		TempBCs:     []equations.TemperatureBC{{BIDs: []int{1}, TemperatureK: 300}},
		HeatFluxBCs: []equations.HeatFluxBC{{BIDs: []int{2}, PowerW: 500}},
	}
	b, err := buildDeck(s, []int{1}, bcs, resolved)
	if err != nil {
		t.Fatalf("buildDeck: %v", err)
	}
	res, _ := runSIFOracle(t, unitCubeMesh(), b)
	temps, _, ok := res.Field("temperature")
	if !ok {
		t.Fatal("VTU missing temperature field")
	}
	_, maxT := minMaxSlice(temps)
	if math.Abs(maxT-310.0) > 1e-3 {
		t.Fatalf("max temperature = %.6f K, want 310.0 K (Fourier dT=10 K)", maxT)
	}
}

// TestOracleElectrostaticsParallelPlate verifies 0 V ground + 100 V potential across 1 m
// produces |E| = 100 V/m everywhere.
func TestOracleElectrostaticsParallelPlate(t *testing.T) {
	requireElmerOnly(t)
	a := femmodel.NewDefaultAnalysis()
	_ = a.SetEquationEnabled(femmodel.EquationElasticity, false)
	_ = a.SetEquationEnabled(femmodel.EquationElectrostatics, true)
	s := projectAnalysis(a)
	bcs := map[string]int{"bot": 1, "top": 2}
	resolved := resolvedConstraints{
		Ground:       []int{1},
		PotentialBCs: []equations.PotentialBC{{BIDs: []int{2}, PotentialV: 100}},
	}
	b, err := buildDeck(s, []int{1}, bcs, resolved)
	if err != nil {
		t.Fatalf("buildDeck: %v", err)
	}
	res, _ := runSIFOracle(t, unitCubeMesh(), b)
	ef, comps, ok := res.Field("electric field")
	if !ok || comps != 3 {
		t.Fatalf("VTU missing 3-comp electric field (ok=%v comps=%d)", ok, comps)
	}
	mags := magnitudes(ef)
	lo, hi := minMaxSlice(mags)
	if math.Abs(lo-100.0) > 1e-2 || math.Abs(hi-100.0) > 1e-2 {
		t.Fatalf("|E| range = [%.4f, %.4f] V/m, want 100.0 V/m", lo, hi)
	}
}

// TestOracleCoupledThermoelasticExpansion verifies causal Heat -> StressSolver coupling:
// uniform T = 393.15 K (dT = 100 K above Tref = 293.15 K) with alpha = 1e-5 1/K, nu = 0
// produces exact free axial thermal expansion w(z=1) = alpha * dT * L = 1.0e-3 m.
func TestOracleCoupledThermoelasticExpansion(t *testing.T) {
	requireElmerOnly(t)
	a := femmodel.NewDefaultAnalysis()
	_ = a.SetEquationEnabled(femmodel.EquationHeat, true)
	mat := a.DefaultMaterial()
	mat.Poisson = 0.0
	mat.ThermalExpansion = 1e-5
	mat.ReferenceTempK = 293.15
	a.SetDefaultMaterial(mat)
	s := projectAnalysis(a)
	bcs := map[string]int{"bot": 1, "top": 2}
	zero := 0.0
	resolved := resolvedConstraints{
		DisplacementBCs: []equations.DisplacementBC{{BIDs: []int{1}, Z: &zero}},
		TempBCs: []equations.TemperatureBC{
			{BIDs: []int{1}, TemperatureK: 393.15},
			{BIDs: []int{2}, TemperatureK: 393.15},
		},
	}
	b, err := buildDeck(s, []int{1}, bcs, resolved)
	if err != nil {
		t.Fatalf("buildDeck: %v", err)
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
	if math.Abs(maxW-1.0e-3) > 1e-5 {
		t.Fatalf("thermal expansion max w = %.6e m, want 1.0e-3 m", maxW)
	}
}

// TestOracleEigenAnalysisCantileverCube verifies ARPACK eigenvalue analysis runs cleanly
// and returns positive real eigenmodes.
func TestOracleEigenAnalysisCantileverCube(t *testing.T) {
	requireElmerOnly(t)
	a := femmodel.NewDefaultAnalysis()
	eq := femmodel.DefaultElasticityEquation()
	eq.LinearSolverType = "Direct"
	eq.LinearDirectMethod = "Umfpack"
	eq.EigenAnalysis = true
	eq.EigenModes = 3
	_ = a.SetEquation(0, eq)
	s := projectAnalysis(a)
	bcs := map[string]int{"bot": 1}
	b, err := buildDeck(s, []int{1}, bcs, resolvedConstraints{Fixed: []int{1}})
	if err != nil {
		t.Fatalf("buildDeck: %v", err)
	}
	_, stdout := runSIFOracle(t, unitCubeMesh(), b)
	if !strings.Contains(stdout, "Eigen") {
		t.Fatalf("expected eigenvalue output in stdout:\n%s", stdout)
	}
	// Verify at least one positive eigenvalue was printed by EigenSolve.
	foundEig := false
	for _, line := range strings.Split(stdout, "\n") {
		if !strings.Contains(line, ":") {
			continue
		}
		fields := strings.Fields(line)
		for i := 0; i+1 < len(fields); i++ {
			if fields[i] == "1:" {
				if lam, err := strconv.ParseFloat(fields[i+1], 64); err == nil && lam > 0 {
					foundEig = true
				}
			}
		}
	}
	if !foundEig {
		t.Fatalf("did not find positive first eigenvalue in stdout:\n%s", stdout)
	}
}

// TestOracleTwoBodyConformalThermalSeries verifies conformal two-body heat conduction
// across an internal interface at z=0.5 m with k1=100 and k2=300 W/(m*K):
// exact interface temperature T(0.5) = (100*300 + 300*400) / (100+300) = 375 K.
func TestOracleTwoBodyConformalThermalSeries(t *testing.T) {
	requireElmerOnly(t)
	// Two stacked 5-tet blocks [0,0.5] (Body 1) and [0.5,1.0] (Body 2) sharing 4 interface nodes (5..8).
	mesh := meshfmt.Mesh{
		Nodes: [][3]float64{
			{0, 0, 0}, {1, 0, 0}, {1, 1, 0}, {0, 1, 0},
			{0, 0, 0.5}, {1, 0, 0.5}, {1, 1, 0.5}, {0, 1, 0.5},
			{0, 0, 1}, {1, 0, 1}, {1, 1, 1}, {0, 1, 1},
		},
		Tets: []meshfmt.Tet{
			{Body: 1, Nodes: []int{1, 2, 4, 5}},
			{Body: 1, Nodes: []int{2, 3, 4, 7}},
			{Body: 1, Nodes: []int{2, 5, 6, 7}},
			{Body: 1, Nodes: []int{4, 5, 7, 8}},
			{Body: 1, Nodes: []int{2, 4, 5, 7}},
			// Body 2 mirrors Body 1 across z=0.5 so interface triangles match on diagonal (5,7).
			{Body: 2, Nodes: []int{5, 6, 7, 10}},
			{Body: 2, Nodes: []int{5, 7, 8, 12}},
			{Body: 2, Nodes: []int{5, 9, 10, 12}},
			{Body: 2, Nodes: []int{7, 10, 11, 12}},
			{Body: 2, Nodes: []int{5, 7, 10, 12}},
		},
		Boundary: []meshfmt.BoundaryFace{
			{Boundary: 1, Parent: 1, Nodes: []int{1, 2, 4}},
			{Boundary: 1, Parent: 2, Nodes: []int{2, 3, 4}},
			{Boundary: 2, Parent: 8, Nodes: []int{9, 10, 12}},
			{Boundary: 2, Parent: 9, Nodes: []int{10, 11, 12}},
		},
	}
	a := femmodel.NewDefaultAnalysis()
	_ = a.SetEquationEnabled(femmodel.EquationElasticity, false)
	_ = a.SetEquationEnabled(femmodel.EquationHeat, true)
	s := projectAnalysis(a)
	m1 := a.DefaultMaterial()
	m1.Name, m1.ConductivityWMK = "mat1", 100
	m2 := a.DefaultMaterial()
	m2.Name, m2.ConductivityWMK = "mat2", 300
	bcs := map[string]int{"bot": 1, "top": 2}
	resolved := resolvedConstraints{
		TempBCs: []equations.TemperatureBC{
			{BIDs: []int{1}, TemperatureK: 300},
			{BIDs: []int{2}, TemperatureK: 400},
		},
		BodyMaterials: map[int]femmodel.MaterialObject{1: m1, 2: m2},
	}
	b, err := buildDeck(s, []int{1, 2}, bcs, resolved)
	if err != nil {
		t.Fatalf("buildDeck: %v", err)
	}
	res, _ := runSIFOracle(t, mesh, b)
	temps, _, ok := res.Field("temperature")
	if !ok {
		t.Fatal("VTU missing temperature field")
	}
	for i, p := range res.Points {
		if math.Abs(p[2]-0.5) < 1e-6 {
			if math.Abs(temps[i]-375.0) > 1e-2 {
				t.Fatalf("interface node %d T = %.4f K, want 375.0 K", i, temps[i])
			}
		}
	}
}
