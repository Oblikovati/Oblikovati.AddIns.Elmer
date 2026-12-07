// SPDX-License-Identifier: GPL-2.0-only

package equations

import (
	"fmt"

	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/sif"
)

const deformationSolverProcedure = sif.FileAttr("ElasticSolve/ElasticSolver")

// DeformationInput configures one nonlinear finite-strain elasticity (ElasticSolver) block.
type DeformationInput struct {
	Bodies           []int
	Material         femmodel.MaterialObject
	BodyMaterials    map[int]femmodel.MaterialObject
	Eq               femmodel.EquationObject
	FixedBIDs        []int
	ForceLoads       []ForceBC
	PressureLoads    []PressureBC
	DisplacementBCs  []DisplacementBC
	SpringBCs        []SpringBC
	NeoHookean       bool
	MixedFormulation bool
	CoupledThermal   bool
	OutputSolver     *sif.Section
}

// WriteDeformation writes the finite-strain ElasticSolver section, material properties
// (including optional Neo-Hookean flag and thermal expansion), and structural BCs onto b.
//
// Example:
//
//	err := equations.WriteDeformation(b, defIn)
func WriteDeformation(b *sif.Builder, in DeformationInput) error {
	if len(in.Bodies) == 0 {
		return fmt.Errorf("equations: DeformationInput.Bodies is empty, want at least one mesh body id")
	}
	eq := withDeformationNonlinearDefaults(in.Eq)
	solver, err := deformationSolverSection(eq)
	if err != nil {
		return err
	}
	for _, body := range in.Bodies {
		mat := materialForBody(body, in.Material, in.BodyMaterials)
		writeDeformationMaterial(b, body, mat, in.NeoHookean, in.MixedFormulation, in.CoupledThermal)
		writeSelfWeight(b, body, mat, eq.SelfWeight)
		b.AddSolver(body, solver)
		if in.OutputSolver != nil {
			b.AddSolver(body, in.OutputSolver)
		}
	}
	writeDeformationBCs(b, in)
	return nil
}

func withDeformationNonlinearDefaults(eq femmodel.EquationObject) femmodel.EquationObject {
	if eq.NonlinearMaxIter <= 0 {
		eq.NonlinearMaxIter = 20
	}
	if eq.NonlinearTolerance <= 0 {
		eq.NonlinearTolerance = 1e-7
	}
	if eq.NonlinearNewtonAfterIter <= 0 {
		eq.NonlinearNewtonAfterIter = 3
	}
	if eq.NonlinearRelaxation <= 0 {
		eq.NonlinearRelaxation = 1.0
	}
	return eq
}

func deformationSolverSection(eq femmodel.EquationObject) (*sif.Section, error) {
	s, err := sif.NewSection(sif.Solver)
	if err != nil {
		return nil, fmt.Errorf("equations: building deformation solver section: %w", err)
	}
	s.Priority = eq.Priority
	s.Set("Equation", "Nonlinear Elasticity")
	s.Set("Procedure", deformationSolverProcedure)
	s.Set("Variable", "Displacement")
	s.Set("Variable DOFs", 3)
	if eq.CalculateStresses {
		s.Set("Calculate Stresses", true)
	}
	if eq.CalculatePrincipal {
		s.Set("Calculate Principal", true)
	}
	if eq.CalculateStrains {
		s.Set("Calculate Strains", true)
	}
	if eq.PlaneStress {
		s.Set("Plane Stress", true)
	}
	s.Set("Optimize Bandwidth", true)
	setLinearSystemKeys(s, eq)
	setNonlinearSystemKeys(s, eq)
	return s, nil
}

func writeDeformationMaterial(b *sif.Builder, body int, m femmodel.MaterialObject, neoHookean, mixed, coupledThermal bool) {
	writeMaterial(b, body, m, coupledThermal)
	if neoHookean {
		b.Material(body, "Neo-Hookean Material", true)
	}
	if mixed {
		b.Material(body, "Mixed Formulation", true)
	}
}

func writeDeformationBCs(b *sif.Builder, in DeformationInput) {
	writeFixedBCs(b, in.FixedBIDs)
	for _, fc := range in.ForceLoads {
		writeForceBCs(b, fc.BIDs, fc.ForceN)
	}
	for _, pc := range in.PressureLoads {
		writePressureBCs(b, pc.BIDs, pc.PressurePa, pc.Reversed)
	}
	writeDisplacementBCs(b, in.DisplacementBCs)
	writeSpringBCs(b, in.SpringBCs)
}
