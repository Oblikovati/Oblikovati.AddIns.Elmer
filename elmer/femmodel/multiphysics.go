// SPDX-License-Identifier: GPL-2.0-only

package femmodel

import "fmt"

// Canonical equation kind identifiers stored in EquationObject.Kind.
const (
	EquationElasticity       = "elasticity"
	EquationDeformation      = "deformation"
	EquationHeat             = "heat"
	EquationElectrostatics   = "electrostatics"
	EquationStaticCurrent    = "staticcurrent"
	EquationFlux             = "flux"
	EquationElectricForce    = "electricforce"
	EquationFlow             = "flow"
	EquationMagnetodynamic   = "magnetodynamic"
	EquationMagnetodynamic2D = "magnetodynamic2D"
)

// BoundaryObject is one explicit face-scoped boundary condition in the multiphysics study.
type BoundaryObject struct {
	ID                  string
	Name                string
	Kind                string
	FaceRefs            []string
	ForceN              float64
	ForceDir            [3]float64
	PressureMPa         float64
	Reversed            bool
	DispX               *float64
	DispY               *float64
	DispZ               *float64
	NormalTangential    bool
	SpringStiffness     float64 // N/m^3
	TemperatureK        float64
	HeatPowerW          float64
	HeatFluxWM2         float64
	ConvectionHTC       float64 // W/(m^2*K)
	ExternalTempK       float64 // K
	Emissivity          float64
	RadiationMode       string // "idealized" or "diffuse gray"
	PotentialV          float64
	ElectricFlux        float64 // C/m^2
	SurfaceCharge       float64 // C/m^2
	InfinityBC          bool
	CapacitanceBody     int
	CurrentDensityAM2   float64
	Velocity            [3]float64
	NoSlipWall          bool
	ExternalPressurePa  float64
	MagneticFluxDensity [3]float64
	Suppressed          bool
}

// DefaultHeatEquation returns the reference steady-state Heat Equation solver configuration.
//
// Example:
//
//	eq := femmodel.DefaultHeatEquation()
//	eq.Kind // "heat"
func DefaultHeatEquation() EquationObject {
	return EquationObject{
		Kind:                  EquationHeat,
		LinearSolverType:      "Iterative",
		LinearIterativeMethod: "BiCGStab",
		LinearPreconditioning: "ILU0",
		LinearIterations:      500,
		LinearTolerance:       1e-8,
		SteadyStateTolerance:  1e-5,
	}
}

// DefaultElectrostaticsEquation returns the reference Electrostatics solver configuration.
//
// Example:
//
//	eq := femmodel.DefaultElectrostaticsEquation()
//	eq.Kind // "electrostatics"
func DefaultElectrostaticsEquation() EquationObject {
	return EquationObject{
		Kind:                  EquationElectrostatics,
		LinearSolverType:      "Iterative",
		LinearIterativeMethod: "BiCGStab",
		LinearPreconditioning: "ILU0",
		LinearIterations:      500,
		LinearTolerance:       1e-8,
		SteadyStateTolerance:  1e-5,
	}
}

// MaterialPreset returns engineering constants for a named material ("steel", "aluminium",
// "copper", "silicon"). Unknown names return an error naming the offending preset.
//
// Example:
//
//	mat, err := femmodel.MaterialPreset("copper")
func MaterialPreset(name string) (MaterialObject, error) {
	switch name {
	case "steel":
		return newDefaultMaterial(), nil
	case "aluminium":
		return MaterialObject{Name: "aluminium", YoungGPa: 69, Poisson: 0.33, YieldMPa: 95, DensityGCm3: 2.70, ConductivityWMK: 205, HeatCapacityJkgK: 900, ThermalExpansion: 2.3e-5, ReferenceTempK: 293.15, RelPermittivity: 1.0, ElectricConductivity: 3.77e7, RelPermeability: 1.0}, nil
	case "copper":
		return MaterialObject{Name: "copper", YoungGPa: 117, Poisson: 0.34, YieldMPa: 70, DensityGCm3: 8.96, ConductivityWMK: 401, HeatCapacityJkgK: 385, ThermalExpansion: 1.65e-5, ReferenceTempK: 293.15, RelPermittivity: 1.0, ElectricConductivity: 5.96e7, RelPermeability: 1.0}, nil
	case "silicon":
		return MaterialObject{Name: "silicon", YoungGPa: 165, Poisson: 0.22, YieldMPa: 120, DensityGCm3: 2.33, ConductivityWMK: 149, HeatCapacityJkgK: 700, ThermalExpansion: 2.6e-6, ReferenceTempK: 293.15, RelPermittivity: 11.7, ElectricConductivity: 1e-3, RelPermeability: 1.0}, nil
	case "water":
		return MaterialObject{Name: "water", DensityGCm3: 0.998, ConductivityWMK: 0.60, HeatCapacityJkgK: 4182, ThermalExpansion: 2.07e-4, ReferenceTempK: 293.15, RelPermittivity: 80.1, RelPermeability: 1.0, ViscosityPaS: 1.002e-3}, nil
	case "air":
		return MaterialObject{Name: "air", DensityGCm3: 0.001204, ConductivityWMK: 0.0257, HeatCapacityJkgK: 1005, ThermalExpansion: 3.43e-3, ReferenceTempK: 293.15, RelPermittivity: 1.0006, RelPermeability: 1.0, ViscosityPaS: 1.825e-5}, nil
	default:
		return MaterialObject{}, fmt.Errorf("femmodel: unknown material preset %q, want steel, aluminium, copper, silicon, water, or air", name)
	}
}

// HasEquation reports whether kind is active in the analysis equation list.
//
// Example:
//
//	active := a.HasEquation(femmodel.EquationHeat)
func (a *Analysis) HasEquation(kind string) bool {
	for _, eq := range a.equations {
		if eq.Kind == kind {
			return true
		}
	}
	return false
}

// SetEquationEnabled activates or removes a coupled equation kind while preserving canonical
// elasticity -> heat -> electrostatics solver order.
//
// Example:
//
//	err := a.SetEquationEnabled(femmodel.EquationHeat, true)
func (a *Analysis) SetEquationEnabled(kind string, enabled bool) error {
	def, err := defaultEquationByKind(kind)
	if err != nil {
		return err
	}
	a.equationsExplicit = true
	if enabled {
		a.insertEquationOrdered(def)
		return nil
	}
	a.removeEquation(kind)
	return nil
}

var defaultEquationsByKind = map[string]func() EquationObject{
	EquationElasticity:       DefaultElasticityEquation,
	EquationDeformation:      func() EquationObject { return defaultNonlinearEquation(EquationDeformation, 10) },
	EquationHeat:             DefaultHeatEquation,
	EquationElectrostatics:   DefaultElectrostaticsEquation,
	EquationStaticCurrent:    func() EquationObject { return defaultIterativeEquation(EquationStaticCurrent, 25) },
	EquationFlux:             func() EquationObject { return defaultIterativeEquation(EquationFlux, 5) },
	EquationElectricForce:    func() EquationObject { return EquationObject{Kind: EquationElectricForce, Priority: 5} },
	EquationFlow:             func() EquationObject { return defaultNonlinearEquation(EquationFlow, 25) },
	EquationMagnetodynamic:   func() EquationObject { return defaultIterativeEquation(EquationMagnetodynamic, 20) },
	EquationMagnetodynamic2D: func() EquationObject { return defaultIterativeEquation(EquationMagnetodynamic2D, 20) },
}

func defaultEquationByKind(kind string) (EquationObject, error) {
	fn, ok := defaultEquationsByKind[kind]
	if !ok {
		return EquationObject{}, fmt.Errorf("femmodel: unknown equation kind %q", kind)
	}
	return fn(), nil
}

func defaultIterativeEquation(kind string, priority int) EquationObject {
	return EquationObject{
		Kind:                  kind,
		Priority:              priority,
		LinearSolverType:      "Iterative",
		LinearIterativeMethod: "BiCGStab",
		LinearPreconditioning: "ILU0",
		LinearIterations:      500,
		LinearTolerance:       1e-8,
		SteadyStateTolerance:  1e-5,
	}
}

func defaultNonlinearEquation(kind string, priority int) EquationObject {
	eq := defaultIterativeEquation(kind, priority)
	eq.NonlinearMaxIter = 20
	eq.NonlinearTolerance = 1e-6
	eq.NonlinearRelaxation = 1.0
	return eq
}

func (a *Analysis) insertEquationOrdered(target EquationObject) {
	if a.HasEquation(target.Kind) {
		return
	}
	order := []string{
		EquationElasticity, EquationDeformation, EquationFlow, EquationStaticCurrent,
		EquationMagnetodynamic, EquationMagnetodynamic2D, EquationHeat,
		EquationElectrostatics, EquationFlux, EquationElectricForce,
	}
	next := make([]EquationObject, 0, len(a.equations)+1)
	for _, k := range order {
		if k == target.Kind {
			next = append(next, target)
			continue
		}
		if eq, ok := a.findEquation(k); ok {
			next = append(next, eq)
		}
	}
	a.equations = next
}

func (a *Analysis) findEquation(kind string) (EquationObject, bool) {
	for _, eq := range a.equations {
		if eq.Kind == kind {
			return eq, true
		}
	}
	return EquationObject{}, false
}

func (a *Analysis) removeEquation(kind string) {
	filtered := make([]EquationObject, 0, len(a.equations))
	for _, eq := range a.equations {
		if eq.Kind != kind {
			filtered = append(filtered, eq)
		}
	}
	a.equations = filtered
}

// Boundaries returns a defensive deep copy of the explicit boundary conditions.
//
// Example:
//
//	bcs := a.Boundaries()
func (a *Analysis) Boundaries() []BoundaryObject {
	out := make([]BoundaryObject, len(a.boundaries))
	for i, bc := range a.boundaries {
		refs := make([]string, len(bc.FaceRefs))
		copy(refs, bc.FaceRefs)
		bc.FaceRefs = refs
		out[i] = bc
	}
	return out
}

// AddBoundary appends an explicit boundary condition with a defensive copy of FaceRefs.
//
// Example:
//
//	a.AddBoundary(femmodel.BoundaryObject{ID: "bc1", Name: "Fixed 1", Kind: "fixed", FaceRefs: []string{"face/abc"}})
func (a *Analysis) AddBoundary(bc BoundaryObject) {
	refs := make([]string, len(bc.FaceRefs))
	copy(refs, bc.FaceRefs)
	bc.FaceRefs = refs
	a.boundaries = append(a.boundaries, bc)
}

// SetBoundarySuppressed toggles Suppressed on the boundary matching id, returning an error
// naming id when no such boundary exists.
//
// Example:
//
//	err := a.SetBoundarySuppressed("bc1", true)
func (a *Analysis) SetBoundarySuppressed(id string, suppressed bool) error {
	for i := range a.boundaries {
		if a.boundaries[i].ID == id {
			a.boundaries[i].Suppressed = suppressed
			return nil
		}
	}
	return fmt.Errorf("femmodel: boundary %q not found among %d boundaries", id, len(a.boundaries))
}

// RemoveBoundary deletes the boundary matching id, returning an error naming id if absent.
//
// Example:
//
//	err := a.RemoveBoundary("bc1")
func (a *Analysis) RemoveBoundary(id string) error {
	for i, bc := range a.boundaries {
		if bc.ID == id {
			a.boundaries = append(a.boundaries[:i], a.boundaries[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("femmodel: boundary %q not found among %d boundaries", id, len(a.boundaries))
}

// ClearBoundaries removes all explicit boundary conditions.
//
// Example:
//
//	a.ClearBoundaries()
func (a *Analysis) ClearBoundaries() {
	a.boundaries = nil
}
