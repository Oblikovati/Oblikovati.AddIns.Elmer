// SPDX-License-Identifier: GPL-2.0-only

package equations

import (
	"fmt"
	"math"

	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/sif"
)

const (
	mgDyn3DProcedure         = sif.FileAttr("MagnetoDynamics/WhitneyAVSolver")
	mgDyn3DHarmonicProcedure = sif.FileAttr("MagnetoDynamics/WhitneyAVHarmonicSolver")
	mgDyn2DProcedure         = sif.FileAttr("MagnetoDynamics2D/MagnetoDynamics2D")
	mgDyn2DHarmonicProcedure = sif.FileAttr("MagnetoDynamics2D/MagnetoDynamics2DHarmonic")
	mgDynCalcFieldsProcedure = sif.FileAttr("MagnetoDynamics/MagnetoDynamicsCalcFields")
)

// MagBodySource defines body-scoped current density (A/m^2) and magnetization (A/m).
type MagBodySource struct {
	Body          int
	CurrentDens   [3]float64
	Magnetization [3]float64
}

// MagBoundaryBC defines boundary conditions for 3D AV or 2D Potential magnetodynamics.
type MagBoundaryBC struct {
	BIDs        []int
	ZeroEdgeAV  bool       // sets AV {e} = 0 (3D tangential A = 0)
	ScalarAV    *float64   // sets AV = V (3D) or Potential = Az (2D)
	FluxDensity [3]float64 // Magnetic Flux Density 1..3
	InfinityBC  bool
}

// MagnetodynamicInput configures either 3D WhitneyAVSolver or 2D MagnetoDynamics2D
// (DC/transient or AC harmonic) paired with MagnetoDynamicsCalcFields post-processing.
type MagnetodynamicInput struct {
	Bodies                 []int
	Material               femmodel.MaterialObject
	BodyMaterials          map[int]femmodel.MaterialObject
	Eq                     femmodel.EquationObject
	FrequencyHz            float64 // >0 selects harmonic solver with Angular Frequency = 2*pi*f
	Is2D                   bool    // true => MagnetoDynamics2D on a 2D/axisymmetric mesh
	UsePiolaTransform      bool
	FixInputCurrentDensity bool
	CalcMagneticField      bool
	CalcCurrentDensity     bool
	CalcJxB                bool
	CalcMaxwellStress      bool
	CalcJouleHeating       bool
	BodySources            []MagBodySource
	Boundaries             []MagBoundaryBC
	OutputSolver           *sif.Section
}

// WriteMagnetodynamic writes the 3D WhitneyAV (or 2D MagnetoDynamics2D) solver,
// MagnetoDynamicsCalcFields post-solver, magnetic materials, current/magnetization sources,
// and vector-potential/flux BCs onto b.
//
// Example:
//
//	err := equations.WriteMagnetodynamic(b, magIn)
func WriteMagnetodynamic(b *sif.Builder, in MagnetodynamicInput) error {
	if len(in.Bodies) == 0 {
		return fmt.Errorf("equations: MagnetodynamicInput.Bodies is empty, want at least one mesh body id")
	}
	solver, err := mgDynSolverSection(in)
	if err != nil {
		return err
	}
	post, err := mgDynPostSection(in)
	if err != nil {
		return err
	}
	for _, body := range in.Bodies {
		mat := materialForBody(body, in.Material, in.BodyMaterials)
		writeMagneticMaterial(b, body, mat)
		b.AddSolver(body, solver)
		b.AddSolver(body, post)
		if in.OutputSolver != nil {
			b.AddSolver(body, in.OutputSolver)
		}
	}
	writeMagBodySources(b, in.BodySources, in.Is2D)
	writeMagBoundaries(b, in.Boundaries, in.Is2D)
	return nil
}

func mgDynSolverSection(in MagnetodynamicInput) (*sif.Section, error) {
	s, err := sif.NewSection(sif.Solver)
	if err != nil {
		return nil, fmt.Errorf("equations: building magnetodynamic solver section: %w", err)
	}
	s.Priority = in.Eq.Priority
	if in.Is2D {
		configureMgDyn2D(s, in)
	} else {
		configureMgDyn3D(s, in)
	}
	if in.FrequencyHz > 0 {
		s.Set("Angular Frequency", 2*math.Pi*in.FrequencyHz)
	}
	s.Set("Optimize Bandwidth", true)
	setLinearSystemKeys(s, in.Eq)
	setNonlinearSystemKeys(s, in.Eq)
	return s, nil
}

func configureMgDyn3D(s *sif.Section, in MagnetodynamicInput) {
	s.Set("Equation", "MGDynamics")
	if in.FrequencyHz > 0 {
		s.Set("Procedure", mgDyn3DHarmonicProcedure)
		s.Set("Variable", "AV[AV re:1 AV im:1]")
	} else {
		s.Set("Procedure", mgDyn3DProcedure)
		s.Set("Variable", "AV")
	}
	if in.UsePiolaTransform {
		s.Set("Use Piola Transform", true)
	}
	if in.FixInputCurrentDensity {
		s.Set("Fix Input Current Density", true)
	}
}

func configureMgDyn2D(s *sif.Section, in MagnetodynamicInput) {
	s.Set("Equation", "MGDynamics2D")
	if in.FrequencyHz > 0 {
		s.Set("Procedure", mgDyn2DHarmonicProcedure)
		s.Set("Variable", "Potential[Potential re:1 Potential im:1]")
	} else {
		s.Set("Procedure", mgDyn2DProcedure)
		s.Set("Variable", "Potential")
	}
}

func mgDynPostSection(in MagnetodynamicInput) (*sif.Section, error) {
	s, err := sif.NewSection(sif.Solver)
	if err != nil {
		return nil, fmt.Errorf("equations: building magnetodynamic calc-fields section: %w", err)
	}
	s.Priority = in.Eq.Priority - 1
	s.Set("Equation", "MGDynamicsCalc")
	s.Set("Procedure", mgDynCalcFieldsProcedure)
	potVar := "AV"
	if in.Is2D {
		potVar = "Potential"
	}
	s.Set("Potential Variable", potVar)
	s.Set("Calculate Magnetic Flux Density", true)
	setMgDynPostFlags(s, in)
	setLinearSystemKeys(s, in.Eq)
	return s, nil
}

func setMgDynPostFlags(s *sif.Section, in MagnetodynamicInput) {
	if in.CalcMagneticField {
		s.Set("Calculate Magnetic Field Strength", true)
	}
	if in.CalcCurrentDensity {
		s.Set("Calculate Current Density", true)
	}
	if in.CalcJxB {
		s.Set("Calculate JxB", true)
	}
	if in.CalcMaxwellStress {
		s.Set("Calculate Maxwell Stress", true)
	}
	if in.CalcJouleHeating {
		s.Set("Calculate Joule Heating", true)
	}
}

func writeMagneticMaterial(b *sif.Builder, body int, m femmodel.MaterialObject) {
	muR := m.RelPermeability
	if muR <= 0 {
		muR = 1.0
	}
	b.Material(body, "Relative Permeability", muR)
	if m.ElectricConductivity > 0 {
		b.Material(body, "Electric Conductivity", m.ElectricConductivity)
	}
	if m.RelPermittivity > 0 {
		b.Material(body, "Relative Permittivity", m.RelPermittivity)
	}
	b.Material(body, "Name", m.Name)
}

func writeMagBodySources(b *sif.Builder, sources []MagBodySource, is2D bool) {
	for _, src := range sources {
		if is2D {
			if src.CurrentDens[2] != 0 {
				b.BodyForce(src.Body, "Current Density", src.CurrentDens[2])
			}
			for i := 0; i < 2; i++ {
				if src.Magnetization[i] != 0 {
					b.Material(src.Body, fmt.Sprintf("Magnetization %d", i+1), src.Magnetization[i])
				}
			}
			continue
		}
		for i := 0; i < 3; i++ {
			if src.CurrentDens[i] != 0 {
				b.BodyForce(src.Body, fmt.Sprintf("Current Density %d", i+1), src.CurrentDens[i])
			}
			if src.Magnetization[i] != 0 {
				b.Material(src.Body, fmt.Sprintf("Magnetization %d", i+1), src.Magnetization[i])
			}
		}
	}
}

func writeMagBoundaries(b *sif.Builder, bcs []MagBoundaryBC, is2D bool) {
	for _, bc := range bcs {
		for _, id := range bc.BIDs {
			writeOneMagBoundary(b, id, bc, is2D)
		}
	}
}

func writeOneMagBoundary(b *sif.Builder, id int, bc MagBoundaryBC, is2D bool) {
	if bc.ZeroEdgeAV && !is2D {
		b.Boundary(id, "AV {e}", 0.0)
	}
	if bc.ScalarAV != nil {
		key := "AV"
		if is2D {
			key = "Potential"
		}
		b.Boundary(id, key, *bc.ScalarAV)
	}
	if bc.InfinityBC {
		b.Boundary(id, "Infinity BC", true)
	}
	limit := 3
	if is2D {
		limit = 2
	}
	for i := 0; i < limit; i++ {
		if bc.FluxDensity[i] != 0 {
			b.Boundary(id, fmt.Sprintf("Magnetic Flux Density %d", i+1), bc.FluxDensity[i])
		}
	}
}
