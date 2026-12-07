// SPDX-License-Identifier: GPL-2.0-only

package equations

import (
	"fmt"

	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/sif"
)

const fluxSolverProcedure = sif.FileAttr("FluxSolver/FluxSolver")

// FluxInput configures one FluxSolver post-processing section computing q = -C*grad(u)
// and/or grad(u) for an already-solved scalar field such as Temperature or Potential.
type FluxInput struct {
	Bodies                 []int
	Eq                     femmodel.EquationObject
	TargetVariable         string // e.g. "Temperature", "Potential"
	FluxCoefficient        string // e.g. "Heat Conductivity", "Electric Conductivity", "None"
	CalculateFlux          bool
	CalculateFluxAbs       bool
	CalculateFluxMagnitude bool
	CalculateGrad          bool
	CalculateGradMagnitude bool
	DiscontinuousGalerkin  bool
	AverageWithinMaterials bool
	EnforcePositiveMag     bool
	OutputSolver           *sif.Section
}

// WriteFlux writes one FluxSolver post-processing solver block onto b.
//
// Example:
//
//	err := equations.WriteFlux(b, fluxIn)
func WriteFlux(b *sif.Builder, in FluxInput) error {
	if len(in.Bodies) == 0 {
		return fmt.Errorf("equations: FluxInput.Bodies is empty, want at least one mesh body id")
	}
	solver, err := fluxSolverSection(in)
	if err != nil {
		return err
	}
	for _, body := range in.Bodies {
		b.AddSolver(body, solver)
		if in.OutputSolver != nil {
			b.AddSolver(body, in.OutputSolver)
		}
	}
	return nil
}

func fluxSolverSection(in FluxInput) (*sif.Section, error) {
	s, err := sif.NewSection(sif.Solver)
	if err != nil {
		return nil, fmt.Errorf("equations: building flux solver section: %w", err)
	}
	s.Priority = in.Eq.Priority
	target := in.TargetVariable
	if target == "" {
		target = "Temperature"
	}
	s.Set("Equation", "Flux Solver")
	s.Set("Procedure", fluxSolverProcedure)
	s.Set("Target Variable", target)
	if in.FluxCoefficient != "" {
		s.Set("Flux Coefficient", in.FluxCoefficient)
	}
	setFluxFlags(s, in)
	s.Set("Optimize Bandwidth", true)
	setLinearSystemKeys(s, in.Eq)
	return s, nil
}

func setFluxFlags(s *sif.Section, in FluxInput) {
	calcFlux := in.CalculateFlux || (!in.CalculateGrad && !in.CalculateGradMagnitude)
	s.Set("Calculate Flux", calcFlux)
	if in.CalculateFluxAbs {
		s.Set("Calculate Flux Abs", true)
	}
	if in.CalculateFluxMagnitude {
		s.Set("Calculate Flux Magnitude", true)
	}
	if in.CalculateGrad {
		s.Set("Calculate Grad", true)
	}
	if in.CalculateGradMagnitude {
		s.Set("Calculate Grad Magnitude", true)
	}
	if in.DiscontinuousGalerkin {
		s.Set("Discontinuous Galerkin", true)
	}
	if in.AverageWithinMaterials {
		s.Set("Average Within Materials", true)
	}
	if in.EnforcePositiveMag {
		s.Set("Enforce Positive Magnitude", true)
	}
}
