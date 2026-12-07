// SPDX-License-Identifier: GPL-2.0-only

// Package femmodel is the Elmer-shaped domain aggregate: the sole source of truth for what an
// Elmer study will solve, independent of the sif/mesh/pipeline machinery that consumes it (see
// elmer.projectAnalysis). It is pure — no imports from the engine or oblikovati.org/api — so it
// unit-tests in isolation and mirrors the CalculiX add-in's ccx/femmodel idiom: unexported
// aggregate fields behind invariant-guarding accessors/mutators, and neutral strings for enums
// (the pipeline layer maps them onto Elmer's own SIF keyword vocabulary).
package femmodel

import "fmt"

// SolverObject is the Elmer <Simulation> section object: the coordinate system, the analysis
// mode ("steady state" in M1; "transient" is a later milestone), and how many outer
// steady-state iterations the equation loop runs before it is considered converged.
type SolverObject struct {
	SimulationType     string
	CoordinateSystem   string
	SteadyStateMaxIter int
	SteadyStateMinIter int
	TimesteppingMethod string
	BDFOrder           int
	TimestepIntervals  int
	TimestepSizes      float64
	OutputIntervals    int
}

// newDefaultSolver returns the M1 default: a steady-state Cartesian 3D simulation converged in
// a single outer iteration (linear elasticity needs no more).
func newDefaultSolver() SolverObject {
	return SolverObject{SimulationType: "steady state", CoordinateSystem: "cartesian 3D", SteadyStateMaxIter: 1}
}

// MeshObject is the volume-mesh object: element order (2 = quadratic, Elmer's usual default for
// stress accuracy) and the target characteristic element size in millimetres.
type MeshObject struct {
	Order     int
	MaxSizeMM float64
}

// newDefaultMesh returns the M1 default: quadratic (order 2) elements at a 5 mm target size.
func newDefaultMesh() MeshObject {
	return MeshObject{Order: 2, MaxSizeMM: 5}
}

// MaterialObject is the single material assignment applied to the study bodies, carrying
// structural, thermal, and electrostatic engineering constants that the deck layer converts
// to SI for ElmerSolver.
type MaterialObject struct {
	Name                 string
	YoungGPa             float64
	Poisson              float64
	YieldMPa             float64
	DensityGCm3          float64
	ConductivityWMK      float64
	HeatCapacityJkgK     float64
	ThermalExpansion     float64 // 1/K linear thermal expansion coefficient
	ReferenceTempK       float64 // K strain-free reference temperature
	RelPermittivity      float64
	ElectricConductivity float64 // S/m
	RelPermeability      float64
	ViscosityPaS         float64 // Pa*s dynamic viscosity (>0 identifies a fluid body)
}

func newDefaultMaterial() MaterialObject {
	return MaterialObject{
		Name:                 "steel",
		YoungGPa:             210,
		Poisson:              0.3,
		YieldMPa:             250,
		DensityGCm3:          7.9,
		ConductivityWMK:      45,
		HeatCapacityJkgK:     460,
		ThermalExpansion:     1.2e-5,
		ReferenceTempK:       293.15,
		RelPermittivity:      1.0,
		ElectricConductivity: 6.99e6,
		RelPermeability:      1.0,
	}
}

// IsFluid reports whether m carries a positive dynamic viscosity, gating fluid equations
// (such as Flow) to fluid bodies and solid mechanics to non-fluid bodies.
func (m MaterialObject) IsFluid() bool {
	return m.ViscosityPaS > 0
}

type EquationObject struct {
	Kind                     string
	Priority                 int
	LinearSolverType         string
	LinearDirectMethod       string
	LinearIterativeMethod    string
	LinearPreconditioning    string
	LinearIterations         int
	LinearTolerance          float64
	SteadyStateTolerance     float64
	CalculateStresses        bool
	CalculatePrincipal       bool
	CalculateStrains         bool
	DisplaceMesh             *bool
	PlaneStress              bool
	EigenAnalysis            bool
	EigenModes               int
	SelfWeight               [3]float64
	BodyHeatSourceWM3        float64
	InitialTempK             float64
	ChargeDensityCM3         float64
	CalculateCapacitance     bool
	NonlinearMaxIter         int
	NonlinearTolerance       float64
	NonlinearRelaxation      float64
	NonlinearNewtonAfterIter int
	NonlinearNewtonAfterTol  float64
}

// DefaultElasticityEquation returns the M1 reference elasticity solve: an iterative BiCGStab
// linear solve with ILU0 preconditioning (500 iterations, 1e-8 tolerance) inside a looser 1e-5
// steady-state gate, with stress recovery enabled. Exported so elmer.projectAnalysis can fall
// back to it when a zero-value Analysis carries no equations, without duplicating the literal
// seed values (NewDefaultAnalysis uses this same function, so the two can never drift apart).
//
// Example:
//
//	eq := femmodel.DefaultElasticityEquation()
//	eq.Kind // "elasticity"
func DefaultElasticityEquation() EquationObject {
	return EquationObject{
		Kind:                  "elasticity",
		LinearSolverType:      "Iterative",
		LinearIterativeMethod: "BiCGStab",
		LinearPreconditioning: "ILU0",
		LinearIterations:      500,
		LinearTolerance:       1e-8,
		SteadyStateTolerance:  1e-5,
		CalculateStresses:     true,
	}
}

// LoadDefaults holds the study's default boundary magnitudes in engineering units: force (N),
// pressure (MPa), fixed temperature (K), thermal power (W), and electric potential (V).
// LoadType selects the active structural or multiphysics boundary condition kind.
type LoadDefaults struct {
	LoadType     string
	LoadN        float64
	PressureMPa  float64
	TemperatureK float64
	HeatPowerW   float64
	PotentialV   float64
}

// newDefaultLoadDefaults returns the default template: a 1000 N force load plus ready-to-use
// thermal (350 K, 50 W) and electrostatic (12 V) engineering defaults.
func newDefaultLoadDefaults() LoadDefaults {
	return LoadDefaults{
		LoadType:     "force",
		LoadN:        1000,
		TemperatureK: 350,
		HeatPowerW:   50,
		PotentialV:   12,
	}
}

// Analysis is the root aggregate: one Solver, Mesh, and default Material, one or more coupled
// Equations, one LoadDefaults template, and optional explicit face-scoped Boundaries.
type Analysis struct {
	solver            SolverObject
	mesh              MeshObject
	material          MaterialObject
	equations         []EquationObject
	equationsExplicit bool
	loadDefaults      LoadDefaults
	boundaries        []BoundaryObject
}

// EquationsConfigured reports whether the analysis's equation list was explicitly initialized
// or modified (distinguishing an intentionally empty equation list from a zero-value Analysis).
func (a *Analysis) EquationsConfigured() bool { return a.equationsExplicit }

func NewDefaultAnalysis() *Analysis {
	return &Analysis{
		solver:            newDefaultSolver(),
		mesh:              newDefaultMesh(),
		material:          newDefaultMaterial(),
		equations:         []EquationObject{DefaultElasticityEquation()},
		equationsExplicit: true,
		loadDefaults:      newDefaultLoadDefaults(),
	}
}

// Solver returns the study's single solver (simulation) object.
//
// Example:
//
//	sim := a.Solver()
//	sim.SimulationType // "steady state"
func (a *Analysis) Solver() SolverObject { return a.solver }

// SetSolver replaces the solver object wholesale.
//
// Example:
//
//	a.SetSolver(femmodel.SolverObject{SimulationType: "steady state", CoordinateSystem: "cartesian 3D", SteadyStateMaxIter: 3})
func (a *Analysis) SetSolver(s SolverObject) { a.solver = s }

// Mesh returns the study's single volume-mesh object.
//
// Example:
//
//	m := a.Mesh()
//	m.Order // 2
func (a *Analysis) Mesh() MeshObject { return a.mesh }

// SetMesh replaces the mesh object wholesale.
//
// Example:
//
//	a.SetMesh(femmodel.MeshObject{Order: 1, MaxSizeMM: 2.5})
func (a *Analysis) SetMesh(m MeshObject) { a.mesh = m }

// DefaultMaterial returns the study's single material assignment.
//
// Example:
//
//	mat := a.DefaultMaterial()
//	mat.Name // "steel"
func (a *Analysis) DefaultMaterial() MaterialObject { return a.material }

// SetDefaultMaterial replaces the material object wholesale.
//
// Example:
//
//	a.SetDefaultMaterial(femmodel.MaterialObject{Name: "aluminium", YoungGPa: 69, Poisson: 0.33, DensityGCm3: 2.70})
func (a *Analysis) SetDefaultMaterial(m MaterialObject) { a.material = m }

// Equations returns a defensive copy of the equation list: mutating the result never affects the
// aggregate. Go through SetEquation to change one in place.
//
// Example:
//
//	eqs := a.Equations()
//	eqs[0].Kind = "thermal" // does not change a
func (a *Analysis) Equations() []EquationObject {
	cp := make([]EquationObject, len(a.equations))
	copy(cp, a.equations)
	return cp
}

// SetEquation replaces the equation at index i wholesale. It errors — naming the offending index
// and the current equation count — rather than panicking or silently no-op-ing when i is out of
// range.
//
// Example:
//
//	err := a.SetEquation(0, femmodel.EquationObject{Kind: "elasticity"})
func (a *Analysis) SetEquation(i int, eq EquationObject) error {
	if i < 0 || i >= len(a.equations) {
		return fmt.Errorf("femmodel: equation index %d out of range, have %d equation(s)", i, len(a.equations))
	}
	a.equations[i] = eq
	return nil
}

// LoadDefaults returns the study's default-load template.
//
// Example:
//
//	l := a.LoadDefaults()
//	l.LoadType // "force"
func (a *Analysis) LoadDefaults() LoadDefaults { return a.loadDefaults }

// SetLoadDefaults replaces the default-load template wholesale.
//
// Example:
//
//	a.SetLoadDefaults(femmodel.LoadDefaults{LoadType: "pressure", PressureMPa: 2.5})
func (a *Analysis) SetLoadDefaults(l LoadDefaults) { a.loadDefaults = l }
