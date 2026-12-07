// SPDX-License-Identifier: GPL-2.0-only

package equations

import (
	"fmt"

	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/sif"
)

const electricForceProcedure = sif.FileAttr("ElectricForce/StatElecForce")

// ElectricForceInput configures one StatElecForce post-solver that integrates the Maxwell
// stress tensor on boundaries tagged with Calculate Electric Force = Logical True.
type ElectricForceInput struct {
	Bodies              []int
	Eq                  femmodel.EquationObject
	TargetBIDs          []int
	CalculateNodalForce bool
	OutputSolver        *sif.Section
}

// WriteElectricForce writes the StatElecForce post-solver section and tags TargetBIDs
// with Calculate Electric Force = Logical True.
//
// Example:
//
//	err := equations.WriteElectricForce(b, efIn)
func WriteElectricForce(b *sif.Builder, in ElectricForceInput) error {
	if len(in.Bodies) == 0 {
		return fmt.Errorf("equations: ElectricForceInput.Bodies is empty, want at least one mesh body id")
	}
	solver, err := electricForceSolverSection(in)
	if err != nil {
		return err
	}
	for _, body := range in.Bodies {
		b.AddSolver(body, solver)
		if in.OutputSolver != nil {
			b.AddSolver(body, in.OutputSolver)
		}
	}
	for _, id := range in.TargetBIDs {
		b.Boundary(id, "Calculate Electric Force", true)
	}
	return nil
}

func electricForceSolverSection(in ElectricForceInput) (*sif.Section, error) {
	s, err := sif.NewSection(sif.Solver)
	if err != nil {
		return nil, fmt.Errorf("equations: building electric force solver section: %w", err)
	}
	s.Priority = in.Eq.Priority
	s.Set("Equation", "Electric Force")
	s.Set("Procedure", electricForceProcedure)
	s.Set("Exec Solver", "After timestep")
	if in.CalculateNodalForce {
		s.Set("Calculate Nodal Force", true)
	}
	return s, nil
}
