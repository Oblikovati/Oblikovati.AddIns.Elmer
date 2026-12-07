// SPDX-License-Identifier: GPL-2.0-only

// Package equations writes the per-physics deck fragments (solvers, materials, body forces,
// initial conditions, and boundary conditions) onto a shared sif.Builder.
package equations

import (
	"fmt"

	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/sif"
)

const (
	gPaToPa               = 1e9
	gCm3ToKgM3            = 1000.0
	stressSolverProcedure = sif.FileAttr("StressSolve/StressSolver")
)

// ForceBC applies a total 3D force vector (in SI newtons) distributed across BIDs.
type ForceBC struct {
	BIDs   []int
	ForceN [3]float64
}

// PressureBC applies a normal pressure (Pa; positive = compression into the face unless Reversed).
type PressureBC struct {
	BIDs       []int
	PressurePa float64
	Reversed   bool
}

// DisplacementBC prescribes per-DOF displacement components (m) or roller normal-tangential locks.
type DisplacementBC struct {
	BIDs             []int
	X, Y, Z          *float64
	NormalTangential bool
}

// SpringBC applies an elastic foundation stiffness (N/m^3) along BIDs.
type SpringBC struct {
	BIDs      []int
	Stiffness float64
}

// ElasticityInput configures one linear-elasticity equation across one or more solid bodies.
type ElasticityInput struct {
	Bodies          []int
	Material        femmodel.MaterialObject
	BodyMaterials   map[int]femmodel.MaterialObject
	Eq              femmodel.EquationObject
	FixedBIDs       []int
	ForceBIDs       []int
	ForceN          [3]float64
	PressBIDs       []int
	PressurePa      float64
	ForceLoads      []ForceBC
	PressureLoads   []PressureBC
	DisplacementBCs []DisplacementBC
	SpringBCs       []SpringBC
	CoupledThermal  bool
	OutputSolver    *sif.Section
}

// WriteElasticity writes one linear-elasticity equation onto b with a required OutputSolver.
//
// Example:
//
//	err := equations.WriteElasticity(b, in)
func WriteElasticity(b *sif.Builder, in ElasticityInput) error {
	if err := validateElasticityInput(in, true); err != nil {
		return err
	}
	return writeElasticityCore(b, in, true)
}

// WriteElasticityCoupled writes the linear-elasticity solver without appending OutputSolver
// so coupled decks can attach one shared ResultOutput solver after all active physics solvers.
//
// Example:
//
//	err := equations.WriteElasticityCoupled(b, elastIn)
func WriteElasticityCoupled(b *sif.Builder, in ElasticityInput) error {
	if err := validateElasticityInput(in, false); err != nil {
		return err
	}
	return writeElasticityCore(b, in, false)
}

func writeElasticityCore(b *sif.Builder, in ElasticityInput, attachOutput bool) error {
	stress, err := stressSolverSection(in.Eq, in.CoupledThermal)
	if err != nil {
		return err
	}
	for _, body := range in.Bodies {
		mat := materialForBody(body, in.Material, in.BodyMaterials)
		writeMaterial(b, body, mat, in.CoupledThermal)
		writeSelfWeight(b, body, mat, in.Eq.SelfWeight)
		b.AddSolver(body, stress)
		if attachOutput && in.OutputSolver != nil {
			b.AddSolver(body, in.OutputSolver)
		}
	}
	writeBoundaryConditions(b, in)
	return nil
}

func validateElasticityInput(in ElasticityInput, requireOutput bool) error {
	if len(in.Bodies) == 0 {
		return fmt.Errorf("equations: ElasticityInput.Bodies is empty, want at least one mesh body id")
	}
	if requireOutput && in.OutputSolver == nil {
		return fmt.Errorf("equations: ElasticityInput.OutputSolver is nil, want deck.go's shared ResultOutput solver section")
	}
	return nil
}

func stressSolverSection(eq femmodel.EquationObject, coupledThermal bool) (*sif.Section, error) {
	s, err := sif.NewSection(sif.Solver)
	if err != nil {
		return nil, fmt.Errorf("equations: building stress solver section: %w", err)
	}
	s.Priority = eq.Priority
	s.Set("Equation", "Stress Solver")
	s.Set("Procedure", stressSolverProcedure)
	s.Set("Variable", "Displacement")
	s.Set("Variable DOFs", 3)
	setStressOutputFlags(s, eq, coupledThermal)
	setEigenFlags(s, eq)
	s.Set("Optimize Bandwidth", true)
	s.Set("Stabilize", true)
	setLinearSystemKeys(s, eq)
	return s, nil
}

func setStressOutputFlags(s *sif.Section, eq femmodel.EquationObject, coupledThermal bool) {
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
	if eq.DisplaceMesh != nil {
		s.Set("Displace Mesh", *eq.DisplaceMesh)
	} else if coupledThermal {
		s.Set("Displace Mesh", false)
	}
}

func setEigenFlags(s *sif.Section, eq femmodel.EquationObject) {
	if !eq.EigenAnalysis {
		return
	}
	modes := eq.EigenModes
	if modes <= 0 {
		modes = 5
	}
	s.Set("Eigen Analysis", true)
	s.Set("Eigen System Values", modes)
	s.Set("Eigen System Select", "Smallest Magnitude")
}

func writeMaterial(b *sif.Builder, body int, m femmodel.MaterialObject, coupledThermal bool) {
	b.Material(body, "Youngs Modulus", m.YoungGPa*gPaToPa)
	b.Material(body, "Poisson ratio", m.Poisson)
	b.Material(body, "Density", m.DensityGCm3*gCm3ToKgM3)
	b.Material(body, "Name", m.Name)
	if coupledThermal && m.ThermalExpansion != 0 {
		b.Material(body, "Heat Expansion Coefficient", m.ThermalExpansion)
		refT := m.ReferenceTempK
		if refT <= 0 {
			refT = 293.15
		}
		b.Material(body, "Reference Temperature", refT)
	}
}

func writeSelfWeight(b *sif.Builder, body int, m femmodel.MaterialObject, accel [3]float64) {
	if accel == [3]float64{} {
		return
	}
	rho := m.DensityGCm3 * gCm3ToKgM3
	for i, a := range accel {
		if a != 0 {
			b.BodyForce(body, fmt.Sprintf("Stress Bodyforce %d", i+1), rho*a)
		}
	}
}

func writeBoundaryConditions(b *sif.Builder, in ElasticityInput) {
	writeFixedBCs(b, in.FixedBIDs)
	writeForceBCs(b, in.ForceBIDs, in.ForceN)
	writePressureBCs(b, in.PressBIDs, in.PressurePa, false)
	for _, fc := range in.ForceLoads {
		writeForceBCs(b, fc.BIDs, fc.ForceN)
	}
	for _, pc := range in.PressureLoads {
		writePressureBCs(b, pc.BIDs, pc.PressurePa, pc.Reversed)
	}
	writeDisplacementBCs(b, in.DisplacementBCs)
	writeSpringBCs(b, in.SpringBCs)
}

func writeFixedBCs(b *sif.Builder, ids []int) {
	for _, id := range ids {
		b.Boundary(id, "Displacement 1", 0.0)
		b.Boundary(id, "Displacement 2", 0.0)
		b.Boundary(id, "Displacement 3", 0.0)
	}
}

// writeForceBCs emits one Boundary Condition section spanning all ids so Elmer's
// "Normalize by Area" divides the total force by the combined area of all faces.
func writeForceBCs(b *sif.Builder, ids []int, force [3]float64) {
	if len(ids) == 0 {
		return
	}
	bc := b.AddBoundaryCondition(ids)
	for i, v := range force {
		key := fmt.Sprintf("Force %d", i+1)
		bc.Set(key, v)
		if v != 0 {
			bc.Set(key+" Normalize by Area", true)
		}
	}
}

func writePressureBCs(b *sif.Builder, ids []int, pressurePa float64, reversed bool) {
	normalForce := -pressurePa
	if reversed {
		normalForce = pressurePa
	}
	for _, id := range ids {
		b.Boundary(id, "Normal Force", normalForce)
	}
}

func writeDisplacementBCs(b *sif.Builder, dbs []DisplacementBC) {
	for _, d := range dbs {
		for _, id := range d.BIDs {
			if d.NormalTangential {
				b.Boundary(id, "Normal-Tangential Displacement", true)
			}
			if d.X != nil {
				b.Boundary(id, "Displacement 1", *d.X)
			}
			if d.Y != nil {
				b.Boundary(id, "Displacement 2", *d.Y)
			}
			if d.Z != nil {
				b.Boundary(id, "Displacement 3", *d.Z)
			}
		}
	}
}

func writeSpringBCs(b *sif.Builder, sbs []SpringBC) {
	for _, s := range sbs {
		for _, id := range s.BIDs {
			b.Boundary(id, "Spring", s.Stiffness)
		}
	}
}
