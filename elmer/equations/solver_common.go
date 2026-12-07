// SPDX-License-Identifier: GPL-2.0-only

package equations

import (
	"strings"

	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/sif"
)

// setLinearSystemKeys writes either Direct (Umfpack/Banded) or Iterative linear-system
// solver keys onto s, plus Steady State Convergence Tolerance.
func setLinearSystemKeys(s *sif.Section, eq femmodel.EquationObject) {
	if strings.EqualFold(eq.LinearSolverType, "Direct") {
		method := eq.LinearDirectMethod
		if method == "" {
			method = "Umfpack"
		}
		s.Set("Linear System Solver", "Direct")
		s.Set("Linear System Direct Method", method)
		s.Set("Linear System Abort Not Converged", true)
		s.Set("Steady State Convergence Tolerance", eq.SteadyStateTolerance)
		return
	}
	s.Set("Linear System Solver", eq.LinearSolverType)
	s.Set("Linear System Iterative Method", eq.LinearIterativeMethod)
	s.Set("Linear System Max Iterations", eq.LinearIterations)
	s.Set("Linear System Convergence Tolerance", eq.LinearTolerance)
	s.Set("Linear System Preconditioning", eq.LinearPreconditioning)
	s.Set("Linear System Abort Not Converged", true)
	s.Set("Linear System Residual Output", 1)
	s.Set("Linear System Precondition Recompute", 1)
	s.Set("Steady State Convergence Tolerance", eq.SteadyStateTolerance)
}

// setNonlinearSystemKeys writes Elmer nonlinear iteration controls when eq configures them.
func setNonlinearSystemKeys(s *sif.Section, eq femmodel.EquationObject) {
	if eq.NonlinearMaxIter <= 0 {
		return
	}
	s.Set("Nonlinear System Max Iterations", eq.NonlinearMaxIter)
	tol := eq.NonlinearTolerance
	if tol <= 0 {
		tol = 1e-6
	}
	s.Set("Nonlinear System Convergence Tolerance", tol)
	if eq.NonlinearRelaxation > 0 {
		s.Set("Nonlinear System Relaxation Factor", eq.NonlinearRelaxation)
	}
	if eq.NonlinearNewtonAfterIter > 0 {
		s.Set("Nonlinear System Newton After Iterations", eq.NonlinearNewtonAfterIter)
	}
	if eq.NonlinearNewtonAfterTol > 0 {
		s.Set("Nonlinear System Newton After Tolerance", eq.NonlinearNewtonAfterTol)
	}
}

func materialForBody(body int, fallback femmodel.MaterialObject, perBody map[int]femmodel.MaterialObject) femmodel.MaterialObject {
	if m, ok := perBody[body]; ok {
		return m
	}
	return fallback
}
