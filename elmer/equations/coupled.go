// SPDX-License-Identifier: GPL-2.0-only

package equations

import (
	"fmt"

	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/sif"
)

const (
	heatSolverProcedure = sif.FileAttr("HeatSolve/HeatSolver")
	elecSolverProcedure = sif.FileAttr("StatElecSolve/StatElecSolver")
)

// HeatInput configures one steady-state Heat Equation solver block, thermal material
// properties, and temperature / heat-flux boundary conditions.
type HeatInput struct {
	Bodies       []int
	Material     femmodel.MaterialObject
	Eq           femmodel.EquationObject
	TempBIDs     []int
	TemperatureK float64
	HeatBIDs     []int
	HeatFluxWM2  float64
	OutputSolver *sif.Section
}

// WriteHeat writes the Heat Equation solver, thermal material keys (SI W/(m*K), J/(kg*K),
// kg/m3), and thermal boundary conditions onto b. When OutputSolver is non-nil it is also
// appended to each body's Active Solvers.
//
// Example:
//
//	err := equations.WriteHeat(b, heatIn)
func WriteHeat(b *sif.Builder, in HeatInput) error {
	if len(in.Bodies) == 0 {
		return fmt.Errorf("equations: HeatInput.Bodies is empty, want at least one mesh body id")
	}
	solver, err := heatSolverSection(in.Eq)
	if err != nil {
		return err
	}
	for _, body := range in.Bodies {
		writeThermalMaterial(b, body, in.Material)
		b.AddSolver(body, solver)
		if in.OutputSolver != nil {
			b.AddSolver(body, in.OutputSolver)
		}
	}
	writeThermalBCs(b, in)
	return nil
}

func heatSolverSection(eq femmodel.EquationObject) (*sif.Section, error) {
	s, err := sif.NewSection(sif.Solver)
	if err != nil {
		return nil, fmt.Errorf("equations: building heat solver section: %w", err)
	}
	s.Set("Equation", "Heat Equation")
	s.Set("Procedure", heatSolverProcedure)
	s.Set("Variable", "Temperature")
	s.Set("Optimize Bandwidth", true)
	s.Set("Stabilize", true)
	setLinearSystemKeys(s, eq)
	return s, nil
}

func writeThermalMaterial(b *sif.Builder, body int, m femmodel.MaterialObject) {
	b.Material(body, "Heat Conductivity", m.ConductivityWMK)
	b.Material(body, "Heat Capacity", m.HeatCapacityJkgK)
	b.Material(body, "Density", m.DensityGCm3*gCm3ToKgM3)
	b.Material(body, "Name", m.Name)
}

func writeThermalBCs(b *sif.Builder, in HeatInput) {
	for _, id := range in.TempBIDs {
		b.Boundary(id, "Temperature", in.TemperatureK)
	}
	for _, id := range in.HeatBIDs {
		b.Boundary(id, "Heat Flux", in.HeatFluxWM2)
	}
}

// ElectrostaticsInput configures one Electrostatics solver block, dielectric permittivity,
// and grounded / fixed-potential boundary conditions.
type ElectrostaticsInput struct {
	Bodies        []int
	Material      femmodel.MaterialObject
	Eq            femmodel.EquationObject
	GroundBIDs    []int
	PotentialBIDs []int
	PotentialV    float64
	OutputSolver  *sif.Section
}

// WriteElectrostatics writes the Electrostatics solver, dielectric material keys, and
// voltage boundary conditions onto b. When OutputSolver is non-nil it is also appended to
// each body's Active Solvers.
//
// Example:
//
//	err := equations.WriteElectrostatics(b, elecIn)
func WriteElectrostatics(b *sif.Builder, in ElectrostaticsInput) error {
	if len(in.Bodies) == 0 {
		return fmt.Errorf("equations: ElectrostaticsInput.Bodies is empty, want at least one mesh body id")
	}
	solver, err := electroSolverSection(in.Eq)
	if err != nil {
		return err
	}
	for _, body := range in.Bodies {
		writeDielectricMaterial(b, body, in.Material)
		b.AddSolver(body, solver)
		if in.OutputSolver != nil {
			b.AddSolver(body, in.OutputSolver)
		}
	}
	writePotentialBCs(b, in)
	return nil
}

func electroSolverSection(eq femmodel.EquationObject) (*sif.Section, error) {
	s, err := sif.NewSection(sif.Solver)
	if err != nil {
		return nil, fmt.Errorf("equations: building electrostatics solver section: %w", err)
	}
	s.Set("Equation", "Electrostatics")
	s.Set("Procedure", elecSolverProcedure)
	s.Set("Variable", "Potential")
	s.Set("Calculate Electric Field", true)
	s.Set("Optimize Bandwidth", true)
	setLinearSystemKeys(s, eq)
	return s, nil
}

func writeDielectricMaterial(b *sif.Builder, body int, m femmodel.MaterialObject) {
	perm := m.RelPermittivity
	if perm <= 0 {
		perm = 1.0
	}
	b.Material(body, "Relative Permittivity", perm)
	b.Material(body, "Name", m.Name)
}

// WriteElasticityCoupled writes the linear-elasticity solver, structural material keys, and
// structural boundary conditions without appending OutputSolver so coupled decks can attach
// one shared ResultOutput solver after all active physics solvers.
//
// Example:
//
//	err := equations.WriteElasticityCoupled(b, elastIn)
func WriteElasticityCoupled(b *sif.Builder, in ElasticityInput) error {
	if len(in.Bodies) == 0 {
		return fmt.Errorf("equations: ElasticityInput.Bodies is empty, want at least one mesh body id")
	}
	stress, err := stressSolverSection(in.Eq)
	if err != nil {
		return err
	}
	for _, body := range in.Bodies {
		writeMaterial(b, body, in.Material)
		b.AddSolver(body, stress)
	}
	writeBoundaryConditions(b, in)
	return nil
}

func writePotentialBCs(b *sif.Builder, in ElectrostaticsInput) {
	for _, id := range in.GroundBIDs {
		b.Boundary(id, "Potential", 0.0)
	}
	for _, id := range in.PotentialBIDs {
		b.Boundary(id, "Potential", in.PotentialV)
	}
}
