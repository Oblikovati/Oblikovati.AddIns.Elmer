// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"fmt"
	"math"

	"oblikovati.org/elmer/elmer/femmodel"
)

func validateStudySettings(s StudySettings) error {
	if !s.ElasticityEnabled() && !s.HeatEnabled && !s.ElectrostaticsEnabled {
		return fmt.Errorf("elmer: no coupled equations enabled, want at least one active equation")
	}
	if err := validateMeshSettings(s.Mesh); err != nil {
		return err
	}
	if err := validateMaterialForPhysics(s); err != nil {
		return err
	}
	return nil
}

func validateMeshSettings(m femmodel.MeshObject) error {
	if m.Order != 1 && m.Order != 2 {
		return fmt.Errorf("elmer: mesh element order %d is invalid, want 1 (linear) or 2 (quadratic)", m.Order)
	}
	if !isPositiveFinite(m.MaxSizeMM) {
		return fmt.Errorf("elmer: mesh element size %v mm is invalid, want a positive finite value", m.MaxSizeMM)
	}
	return nil
}

func validateMaterialForPhysics(s StudySettings) error {
	if s.ElasticityEnabled() {
		if err := validateElasticMaterial(s); err != nil {
			return err
		}
	}
	if s.HeatEnabled && !isPositiveFinite(s.Material.ConductivityWMK) {
		return fmt.Errorf("elmer: thermal conductivity %v W/(m·K) is invalid for Heat study, want > 0", s.Material.ConductivityWMK)
	}
	if s.ElectrostaticsEnabled && !isPositiveFinite(s.Material.RelPermittivity) {
		return fmt.Errorf("elmer: relative permittivity %v is invalid for Electrostatics study, want > 0", s.Material.RelPermittivity)
	}
	return nil
}

func validateElasticMaterial(s StudySettings) error {
	mat := s.Material
	if !isPositiveFinite(mat.YoungGPa) {
		return fmt.Errorf("elmer: material Young's modulus %v GPa is invalid, want a positive finite value", mat.YoungGPa)
	}
	if math.IsNaN(mat.Poisson) || math.IsInf(mat.Poisson, 0) || mat.Poisson < 0 || mat.Poisson >= 0.5 {
		return fmt.Errorf("elmer: material Poisson's ratio %v is invalid, want 0 <= v < 0.5", mat.Poisson)
	}
	needsDensity := s.Equation.EigenAnalysis || s.Equation.SelfWeight != [3]float64{} || s.Simulation.SimulationType == "transient"
	if needsDensity && !isPositiveFinite(mat.DensityGCm3) {
		return fmt.Errorf("elmer: material density %v g/cm³ is invalid for dynamic/eigen/self-weight study, want > 0", mat.DensityGCm3)
	}
	return nil
}

func validateExplicitPrerequisites(s StudySettings, explicit []femmodel.BoundaryObject) error {
	if len(explicit) == 0 {
		return nil
	}
	for _, bc := range explicit {
		if !bc.Suppressed && len(bc.FaceRefs) == 0 {
			return fmt.Errorf("elmer: boundary condition %q (%s) has 0 face references", bc.Name, bc.Kind)
		}
	}
	if s.ElasticityEnabled() && !s.Equation.EigenAnalysis && !hasStructuralSupport(explicit) {
		return fmt.Errorf("elmer: static elasticity study requires at least one fixed, displacement, roller, or spring support")
	}
	return nil
}

func hasStructuralSupport(explicit []femmodel.BoundaryObject) bool {
	for _, bc := range explicit {
		if bc.Suppressed {
			continue
		}
		switch bc.Kind {
		case "fixed", "displacement", "roller", "spring":
			return true
		}
	}
	return false
}

func isPositiveFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v > 0
}
