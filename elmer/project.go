// SPDX-License-Identifier: GPL-2.0-only

package elmer

import "oblikovati.org/elmer/elmer/femmodel"

// StudySettings is the flat, comparable solve-time snapshot of a femmodel.Analysis:
// structural, thermal, and electrostatic equation states, mesh settings, material
// constants, and engineering boundary-load defaults.
type StudySettings struct {
	Simulation            femmodel.SolverObject
	Mesh                  femmodel.MeshObject
	Material              femmodel.MaterialObject
	Equation              femmodel.EquationObject
	ElasticityDisabled    bool
	HeatEnabled           bool
	HeatEquation          femmodel.EquationObject
	ElectrostaticsEnabled bool
	ElectroEquation       femmodel.EquationObject
	Load                  femmodel.LoadDefaults
}

// ElasticityEnabled reports whether the structural StressSolver equation is active.
//
// Example:
//
//	on := settings.ElasticityEnabled() // true
func (s StudySettings) ElasticityEnabled() bool {
	return !s.ElasticityDisabled
}

// projectAnalysis flattens a femmodel.Analysis into the StudySettings snapshot the
// pipeline consumes. Zero-value Analysis instances degrade deterministically to the
// seeded default elasticity equation.
//
// Example:
//
//	settings := projectAnalysis(femmodel.NewDefaultAnalysis())
//	settings.Equation.Kind // "elasticity"
func projectAnalysis(a *femmodel.Analysis) StudySettings {
	eq, elastDisabled := elasticityProjection(a)
	heatEq, heatOn := optionalEquation(a, femmodel.EquationHeat)
	elecEq, elecOn := optionalEquation(a, femmodel.EquationElectrostatics)
	return StudySettings{
		Simulation:            a.Solver(),
		Mesh:                  a.Mesh(),
		Material:              a.DefaultMaterial(),
		Equation:              eq,
		ElasticityDisabled:    elastDisabled,
		HeatEnabled:           heatOn,
		HeatEquation:          heatEq,
		ElectrostaticsEnabled: elecOn,
		ElectroEquation:       elecEq,
		Load:                  a.LoadDefaults(),
	}
}

func elasticityProjection(a *femmodel.Analysis) (femmodel.EquationObject, bool) {
	eqs := a.Equations()
	if len(eqs) == 0 {
		if a.EquationsConfigured() {
			return femmodel.DefaultElasticityEquation(), true
		}
		return femmodel.DefaultElasticityEquation(), false
	}
	for _, eq := range eqs {
		if eq.Kind == femmodel.EquationElasticity {
			return eq, false
		}
	}
	// Preserve single-equation custom tests that mutated index 0 directly.
	if len(eqs) == 1 && eqs[0].Kind != femmodel.EquationHeat && eqs[0].Kind != femmodel.EquationElectrostatics {
		return eqs[0], false
	}
	return femmodel.DefaultElasticityEquation(), true
}

func optionalEquation(a *femmodel.Analysis, kind string) (femmodel.EquationObject, bool) {
	for _, eq := range a.Equations() {
		if eq.Kind == kind {
			return eq, true
		}
	}
	return femmodel.EquationObject{}, false
}
