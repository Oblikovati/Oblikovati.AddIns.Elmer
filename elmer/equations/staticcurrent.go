// SPDX-License-Identifier: GPL-2.0-only

package equations

import (
	"fmt"

	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/sif"
)

const staticCurrentProcedure = sif.FileAttr("StatCurrentSolve/StatCurrentSolver")

// CurrentDensityBC applies a normal electric current density (A/m^2) on BIDs.
type CurrentDensityBC struct {
	BIDs       []int
	DensityAM2 float64
}

// StaticCurrentInput configures one DC electric conduction solver (StatCurrentSolver)
// with optional volume current, Joule heating, and power/current control.
type StaticCurrentInput struct {
	Bodies                 []int
	Material               femmodel.MaterialObject
	BodyMaterials          map[int]femmodel.MaterialObject
	Eq                     femmodel.EquationObject
	GroundBIDs             []int
	PotentialBCs           []PotentialBC
	CurrentDensityBCs      []CurrentDensityBC
	CurrentSourceAM3       float64
	CalculateVolumeCurrent bool
	CalculateJouleHeating  bool
	CalculateNodalHeating  bool
	PowerControlW          float64
	CurrentControlA        float64
	ConstantWeights        bool
	OutputSolver           *sif.Section
}

// WriteStaticCurrent writes the Static Current Conduction solver, electrical conductivity
// material keys, current sources, and voltage/current-density boundary conditions onto b.
//
// Example:
//
//	err := equations.WriteStaticCurrent(b, scIn)
func WriteStaticCurrent(b *sif.Builder, in StaticCurrentInput) error {
	if len(in.Bodies) == 0 {
		return fmt.Errorf("equations: StaticCurrentInput.Bodies is empty, want at least one mesh body id")
	}
	solver, err := staticCurrentSolverSection(in)
	if err != nil {
		return err
	}
	for _, body := range in.Bodies {
		mat := materialForBody(body, in.Material, in.BodyMaterials)
		writeConductorMaterial(b, body, mat)
		if in.CurrentSourceAM3 != 0 {
			b.BodyForce(body, "Current Source", in.CurrentSourceAM3)
		}
		b.AddSolver(body, solver)
		if in.OutputSolver != nil {
			b.AddSolver(body, in.OutputSolver)
		}
	}
	writeStaticCurrentBCs(b, in)
	return nil
}

func staticCurrentSolverSection(in StaticCurrentInput) (*sif.Section, error) {
	s, err := sif.NewSection(sif.Solver)
	if err != nil {
		return nil, fmt.Errorf("equations: building static current solver section: %w", err)
	}
	s.Priority = in.Eq.Priority
	s.Set("Equation", "Static Current Conduction")
	s.Set("Procedure", staticCurrentProcedure)
	s.Set("Variable", "Potential")
	setStaticCurrentFlags(s, in)
	s.Set("Optimize Bandwidth", true)
	setLinearSystemKeys(s, in.Eq)
	setNonlinearSystemKeys(s, in.Eq)
	return s, nil
}

func setStaticCurrentFlags(s *sif.Section, in StaticCurrentInput) {
	if in.CalculateVolumeCurrent {
		s.Set("Calculate Volume Current", true)
	}
	if in.CalculateJouleHeating {
		s.Set("Calculate Joule Heating", true)
	}
	if in.CalculateNodalHeating {
		s.Set("Calculate Nodal Heating", true)
	}
	if in.PowerControlW > 0 {
		s.Set("Power Control", in.PowerControlW)
	}
	if in.CurrentControlA > 0 {
		s.Set("Current Control", in.CurrentControlA)
	}
	if in.ConstantWeights {
		s.Set("Constant Weights", true)
	}
}

func writeConductorMaterial(b *sif.Builder, body int, m femmodel.MaterialObject) {
	b.Material(body, "Electric Conductivity", m.ElectricConductivity)
	b.Material(body, "Name", m.Name)
}

func writeStaticCurrentBCs(b *sif.Builder, in StaticCurrentInput) {
	for _, id := range in.GroundBIDs {
		b.Boundary(id, "Potential", 0.0)
	}
	for _, pc := range in.PotentialBCs {
		for _, id := range pc.BIDs {
			b.Boundary(id, "Potential", pc.PotentialV)
		}
	}
	for _, cd := range in.CurrentDensityBCs {
		for _, id := range cd.BIDs {
			b.Boundary(id, "Current Density BC", true)
			b.Boundary(id, "Current Density", cd.DensityAM2)
		}
	}
}
