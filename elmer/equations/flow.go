// SPDX-License-Identifier: GPL-2.0-only

package equations

import (
	"fmt"

	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/sif"
)

const flowSolverProcedure = sif.FileAttr("FlowSolve/FlowSolver")

// VelocityBC prescribes fluid velocity components (m/s) on BIDs.
type VelocityBC struct {
	BIDs             []int
	VX, VY, VZ       *float64
	NormalTangential bool
}

// FlowPressureBC prescribes outlet pressure (Pa) or External Pressure on BIDs.
type FlowPressureBC struct {
	BIDs       []int
	PressurePa float64
	External   bool
}

// FlowInput configures one Navier-Stokes FlowSolver block with fluid material properties,
// velocity/no-slip/pressure BCs, optional Boussinesq buoyancy, and 2D/3D dimensionality.
type FlowInput struct {
	Bodies            []int
	Material          femmodel.MaterialObject
	BodyMaterials     map[int]femmodel.MaterialObject
	Eq                femmodel.EquationObject
	Dim               int    // 2 or 3 (defaults to 3)
	FlowModel         string // "Full" (default), "No convection", "Stokes"
	Compressibility   string // "Incompressible" (default), "Perfect Gas", "Thermal"
	Bubbles           bool   // mutually exclusive with Stabilize (FlowSolve.F90:463)
	Boussinesq        bool
	InitialVelocity   *[3]float64
	InitialPressurePa *float64
	VelocityBCs       []VelocityBC
	NoSlipBIDs        []int
	PressureBCs       []FlowPressureBC
	OutputSolver      *sif.Section
}

// WriteFlow writes the Navier-Stokes FlowSolver section, fluid material properties
// (Density, dynamic Viscosity), body forces, initial conditions, and flow BCs onto b.
//
// Example:
//
//	err := equations.WriteFlow(b, flowIn)
func WriteFlow(b *sif.Builder, in FlowInput) error {
	if len(in.Bodies) == 0 {
		return fmt.Errorf("equations: FlowInput.Bodies is empty, want at least one mesh body id")
	}
	eq := withFlowNonlinearDefaults(in.Eq)
	solver, err := flowSolverSection(eq, in)
	if err != nil {
		return err
	}
	for _, body := range in.Bodies {
		mat := materialForBody(body, in.Material, in.BodyMaterials)
		writeFluidMaterial(b, body, mat, in.Compressibility, in.Boussinesq)
		writeFlowBodyFields(b, body, in)
		b.AddSolver(body, solver)
		if in.OutputSolver != nil {
			b.AddSolver(body, in.OutputSolver)
		}
	}
	writeFlowBCs(b, in)
	return nil
}

func withFlowNonlinearDefaults(eq femmodel.EquationObject) femmodel.EquationObject {
	if eq.NonlinearMaxIter <= 0 {
		eq.NonlinearMaxIter = 30
	}
	if eq.NonlinearTolerance <= 0 {
		eq.NonlinearTolerance = 1e-6
	}
	if eq.NonlinearRelaxation <= 0 {
		eq.NonlinearRelaxation = 0.7
	}
	return eq
}

func flowSolverSection(eq femmodel.EquationObject, in FlowInput) (*sif.Section, error) {
	s, err := sif.NewSection(sif.Solver)
	if err != nil {
		return nil, fmt.Errorf("equations: building flow solver section: %w", err)
	}
	s.Priority = eq.Priority
	s.Set("Equation", "Navier-Stokes")
	s.Set("Procedure", flowSolverProcedure)
	s.Set("Variable", flowVariableString(in.Dim))
	// FlowSolve.F90:463 forbids Bubbles and Stabilize both being True.
	if in.Bubbles {
		s.Set("Bubbles", true)
		s.Set("Stabilize", false)
	} else {
		s.Set("Stabilize", true)
		s.Set("Bubbles", false)
	}
	if in.FlowModel != "" {
		s.Set("Flow Model", in.FlowModel)
	}
	s.Set("Optimize Bandwidth", true)
	setLinearSystemKeys(s, eq)
	setNonlinearSystemKeys(s, eq)
	return s, nil
}

func flowVariableString(dim int) string {
	if dim == 2 {
		return "Flow Solution[Velocity:2 Pressure:1]"
	}
	return "Flow Solution[Velocity:3 Pressure:1]"
}

func writeFluidMaterial(b *sif.Builder, body int, m femmodel.MaterialObject, compressibility string, boussinesq bool) {
	b.Material(body, "Density", m.DensityGCm3*gCm3ToKgM3)
	b.Material(body, "Viscosity", m.ViscosityPaS)
	b.Material(body, "Name", m.Name)
	if compressibility != "" {
		b.Material(body, "Compressibility Model", compressibility)
	}
	if boussinesq && m.ThermalExpansion != 0 {
		b.Material(body, "Heat Expansion Coefficient", m.ThermalExpansion)
		refT := m.ReferenceTempK
		if refT <= 0 {
			refT = 293.15
		}
		b.Material(body, "Reference Temperature", refT)
	}
}

func writeFlowBodyFields(b *sif.Builder, body int, in FlowInput) {
	if in.Boussinesq {
		b.BodyForce(body, "Boussinesq", true)
	}
	if in.InitialVelocity != nil {
		b.Initial(body, "Velocity 1", in.InitialVelocity[0])
		b.Initial(body, "Velocity 2", in.InitialVelocity[1])
		if in.Dim != 2 {
			b.Initial(body, "Velocity 3", in.InitialVelocity[2])
		}
	}
	if in.InitialPressurePa != nil {
		b.Initial(body, "Pressure", *in.InitialPressurePa)
	}
}

func writeFlowBCs(b *sif.Builder, in FlowInput) {
	for _, id := range in.NoSlipBIDs {
		b.Boundary(id, "Noslip wall BC", true)
	}
	for _, vc := range in.VelocityBCs {
		for _, id := range vc.BIDs {
			if vc.NormalTangential {
				b.Boundary(id, "Normal-Tangential Velocity", true)
			}
			if vc.VX != nil {
				b.Boundary(id, "Velocity 1", *vc.VX)
			}
			if vc.VY != nil {
				b.Boundary(id, "Velocity 2", *vc.VY)
			}
			if vc.VZ != nil {
				b.Boundary(id, "Velocity 3", *vc.VZ)
			}
		}
	}
	for _, pc := range in.PressureBCs {
		key := "Pressure"
		if pc.External {
			key = "External Pressure"
		}
		for _, id := range pc.BIDs {
			b.Boundary(id, key, pc.PressurePa)
		}
	}
}
