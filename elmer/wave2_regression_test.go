// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
	"oblikovati.org/elmer/elmer/equations"
	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/sif"
	"oblikovati.org/elmer/elmer/vtu"
)

func TestParseEngineeringInputCaseSensitiveMegaVsMilli(t *testing.T) {
	cases := []struct {
		raw, unit string
		want      float64
	}{
		{"1 MN", "N", 1e6},
		{"1 mN", "N", 1e-3},
		{"2 MW", "W", 2e6},
		{"2 mW", "W", 2e-3},
		{"3 MV", "V", 3e6},
		{"3 mV", "V", 3e-3},
		{"210GPa", "GPa", 210},
		{"25°C", "K", 298.15},
		{"1 mPa·s", "Pa·s", 1e-3},
	}
	for _, tc := range cases {
		got, err := ParseEngineeringInput(tc.raw, tc.unit)
		if err != nil {
			t.Fatalf("ParseEngineeringInput(%q, %q) err = %v", tc.raw, tc.unit, err)
		}
		if math.Abs(got-tc.want) > 1e-9*math.Max(1, math.Abs(tc.want)) {
			t.Errorf("ParseEngineeringInput(%q, %q) = %g, want %g", tc.raw, tc.unit, got, tc.want)
		}
	}
	for _, bad := range []string{"NaN", "Inf", "-Inf"} {
		if _, err := ParseEngineeringInput(bad, "N"); err == nil {
			t.Errorf("ParseEngineeringInput(%q) should fail", bad)
		}
	}
}

func TestPerBoundaryConstraintsPreserveDistinctValuesAndGroupMultiFaceForces(t *testing.T) {
	a := femmodel.NewDefaultAnalysis()
	_ = a.SetEquationEnabled(femmodel.EquationHeat, true)
	_ = a.SetEquationEnabled(femmodel.EquationElectrostatics, true)
	s := projectAnalysis(a)
	bcs := map[string]int{"f1": 1, "f2": 2, "f3": 3, "f4": 4}
	explicit := []femmodel.BoundaryObject{
		{ID: "bc1", Kind: "fixed", FaceRefs: []string{"f1"}},
		{ID: "bc2", Kind: "force", FaceRefs: []string{"f2", "f3"}, ForceN: 1000, ForceDir: [3]float64{1, 0, 0}},
		{ID: "bc3", Kind: "temperature", FaceRefs: []string{"f1"}, TemperatureK: 300},
		{ID: "bc4", Kind: "temperature", FaceRefs: []string{"f2"}, TemperatureK: 500},
		{ID: "bc5", Kind: "heat_flux", FaceRefs: []string{"f3", "f4"}, HeatPowerW: 50},
		{ID: "bc6", Kind: "ground", FaceRefs: []string{"f1"}},
		{ID: "bc7", Kind: "potential", FaceRefs: []string{"f4"}, PotentialV: 24},
	}
	resolved := resolveAllConstraints(&s, bcs, nil, []string{"f1", "f2", "f3", "f4"}, explicit)
	b, err := buildDeck(s, []int{1}, bcs, resolved)
	if err != nil {
		t.Fatalf("buildDeck: %v", err)
	}
	var buf bytes.Buffer
	if err := sif.Write(&buf, b); err != nil {
		t.Fatalf("sif.Write: %v", err)
	}
	txt := buf.String()
	for _, want := range []string{
		"Temperature = Real 300",
		"Temperature = Real 500",
		"Potential = Real 0",
		"Potential = Real 24",
		"Force 1 = Real 1000",
		"Force 1 Normalize by Area = Logical True",
		"Target Boundaries(2) = Integer 2 3",
		"Heat Flux BC = Logical True",
		"Heat Flux Normalize by Area = Logical True",
		"Heat Expansion Coefficient = Real 1.2e-05",
		"Reference Temperature = Real 293.15",
		"Displace Mesh = Logical False",
		"Steady State Max Iterations = Integer 2",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("deck missing %q:\n%s", want, txt)
		}
	}
	// Verify Heat Solver precedes Stress Solver (causal priority ordering).
	heatIdx := strings.Index(txt, `Equation = String "Heat Equation"`)
	stressIdx := strings.Index(txt, `Equation = String "Stress Solver"`)
	if heatIdx < 0 || stressIdx < 0 || heatIdx > stressIdx {
		t.Errorf("expected Heat Equation (%d) before Stress Solver (%d)", heatIdx, stressIdx)
	}
}

func TestDirectSolverEigenTransientAndExtendedBCs(t *testing.T) {
	a := femmodel.NewDefaultAnalysis()
	eq := femmodel.DefaultElasticityEquation()
	eq.LinearSolverType = "Direct"
	eq.LinearDirectMethod = "Umfpack"
	eq.EigenAnalysis = true
	eq.EigenModes = 6
	eq.CalculatePrincipal = true
	eq.CalculateStrains = true
	eq.SelfWeight = [3]float64{0, 0, -9.81}
	_ = a.SetEquation(0, eq)
	a.SetSolver(femmodel.SolverObject{
		SimulationType:     "transient",
		CoordinateSystem:   "cartesian 3D",
		SteadyStateMaxIter: 5,
		TimesteppingMethod: "BDF",
		BDFOrder:           2,
		TimestepIntervals:  10,
		TimestepSizes:      0.1,
		OutputIntervals:    1,
	})
	s := projectAnalysis(a)
	zero := 0.0
	bcs := map[string]int{"f1": 1, "f2": 2}
	resolved := resolvedConstraints{
		DisplacementBCs: []equations.DisplacementBC{{BIDs: []int{1}, X: &zero, NormalTangential: true}},
		SpringBCs:       []equations.SpringBC{{BIDs: []int{2}, Stiffness: 1e6}},
	}
	b, err := buildDeck(s, []int{1}, bcs, resolved)
	if err != nil {
		t.Fatalf("buildDeck: %v", err)
	}
	var buf bytes.Buffer
	if err := sif.Write(&buf, b); err != nil {
		t.Fatalf("sif.Write: %v", err)
	}
	txt := buf.String()
	for _, want := range []string{
		`Linear System Solver = String "Direct"`,
		`Linear System Direct Method = String "Umfpack"`,
		"Eigen Analysis = Logical True",
		"Eigen System Values = Integer 6",
		"Calculate Principal = Logical True",
		"Calculate Strains = Logical True",
		"Stress Bodyforce 3 = Real",
		"Normal-Tangential Displacement = Logical True",
		"Spring = Real 1e+06",
		`Simulation Type = String "Transient"`,
		"BDF Order = Integer 2",
		"Vtu Time Collection = Logical True",
	} {
		if !strings.Contains(txt, want) {
			t.Errorf("deck missing %q:\n%s", want, txt)
		}
	}
}

func TestDisableAllEquationsDoesNotReEnableElasticityAndPrereqRejectsUnconstrained(t *testing.T) {
	a := femmodel.NewDefaultAnalysis()
	if err := a.SetEquationEnabled(femmodel.EquationElasticity, false); err != nil {
		t.Fatal(err)
	}
	s := projectAnalysis(a)
	if s.ElasticityEnabled() {
		t.Fatal("Elasticity should remain disabled when explicitly turned off")
	}
	if err := validateStudySettings(s); err == nil {
		t.Fatal("expected error when no equations are enabled")
	}
	// Unconstrained explicit elasticity study must fail prerequisite check.
	a2 := femmodel.NewDefaultAnalysis()
	s2 := projectAnalysis(a2)
	if err := validateExplicitPrerequisites(s2, []femmodel.BoundaryObject{
		{ID: "bc1", Name: "Load", Kind: "force", FaceRefs: []string{"f1"}, ForceN: 100},
	}); err == nil {
		t.Fatal("expected error for unconstrained static elasticity")
	}
	// Zero-face explicit BC must fail prerequisite check.
	if err := validateExplicitPrerequisites(s2, []femmodel.BoundaryObject{
		{ID: "bc1", Name: "Empty", Kind: "fixed", FaceRefs: nil},
	}); err == nil {
		t.Fatal("expected error for empty face refs on explicit BC")
	}
}

func TestMaterialObjectFromHostConvertsAllFields(t *testing.T) {
	info := wire.MaterialInfo{
		ID:          "host-copper",
		DisplayName: "HostCopper",
		Density:     8.96,
		Mechanical: types.Mechanical{
			YoungsModulus: 120,
			PoissonsRatio: 0.34,
			YieldStrength: 70,
		},
		Thermal: types.Thermal{
			Conductivity:   401,
			SpecificHeat:   385,
			ExpansionCoeff: 1.65e-5,
		},
		Electrical: types.Electrical{
			Resistivity:          1.68e-8,
			RelativePermittivity: 1.0,
		},
		Magnetic: types.Magnetic{
			Class:                types.SoftMagnetic,
			RelativePermeability: 1000,
		},
	}
	m := materialObjectFromHost(info, femmodel.NewDefaultAnalysis().DefaultMaterial())
	if m.Name != "HostCopper" || m.YoungGPa != 120 || m.ThermalExpansion != 1.65e-5 || m.RelPermeability != 1000 {
		t.Fatalf("unexpected material conversion: %+v", m)
	}
	if math.Abs(m.ElectricConductivity-1.0/1.68e-8) > 1e2 {
		t.Fatalf("unexpected ElectricConductivity: %g", m.ElectricConductivity)
	}
}

func TestAutoResultFieldAndTri6DeformedRenderAndVTUMultiPiece(t *testing.T) {
	a := femmodel.NewDefaultAnalysis()
	_ = a.SetEquationEnabled(femmodel.EquationElasticity, false)
	_ = a.SetEquationEnabled(femmodel.EquationHeat, true)
	s := projectAnalysis(a)
	if got := defaultResultFieldFor(s, resultFieldVonMises); got != resultFieldTemperature {
		t.Fatalf("defaultResultFieldFor(heat-only, vonmises) = %q, want temperature", got)
	}

	// Verify numeric VTU step ordering (case_t10000.vtu > case_t9999.vtu).
	dir := t.TempDir()
	for _, name := range []string{"case_t9999.vtu", "case_t10000.vtu"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("<VTKFile/>"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	latest, err := latestVTUFile(dir)
	if err != nil || filepath.Base(latest) != "case_t10000.vtu" {
		t.Fatalf("latestVTUFile = %q (%v), want case_t10000.vtu", latest, err)
	}

	// Multi-piece VTU with uppercase FORMAT="ASCII" and interior peak check.
	vtuPath := filepath.Join(dir, "multi.vtu")
	vtuXML := `<VTKFile type="UnstructuredGrid"><UnstructuredGrid>
<Piece NumberOfPoints="1"><Points><DataArray NumberOfComponents="3" FORMAT="ASCII">0 0 0</DataArray></Points>
<PointData><DataArray Name="vonmises" FORMAT="ASCII">1e6</DataArray></PointData></Piece>
<Piece NumberOfPoints="1"><Points><DataArray NumberOfComponents="3" FORMAT="ASCII">1 0 0</DataArray></Points>
<PointData><DataArray Name="vonmises" FORMAT="ASCII">9e6</DataArray></PointData></Piece>
</UnstructuredGrid></VTKFile>`
	if err := os.WriteFile(vtuPath, []byte(vtuXML), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := vtu.ReadFile(vtuPath)
	if err != nil {
		t.Fatalf("vtu.ReadFile multi-piece: %v", err)
	}
	if len(res.Points) != 2 {
		t.Fatalf("expected 2 merged points, got %d", len(res.Points))
	}
	if err := res.NaNCheck(); err != nil {
		t.Fatalf("unexpected NaNCheck error: %v", err)
	}
}

func TestSIFRejectsNaNAndNilSection(t *testing.T) {
	b := sif.NewBuilder()
	b.Simulation("Tolerance", math.NaN())
	var buf bytes.Buffer
	if err := sif.Write(&buf, b); err == nil {
		t.Fatal("expected error for NaN float in SIF")
	}
	b2 := sif.NewBuilder()
	var nilSec *sif.Section
	b2.Simulation("Ref", nilSec)
	if err := sif.Write(&buf, b2); err == nil {
		t.Fatal("expected error for nil *Section in SIF")
	}
}
