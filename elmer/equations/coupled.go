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

// TemperatureBC fixes temperature (K) on BIDs.
type TemperatureBC struct {
	BIDs         []int
	TemperatureK float64
}

// HeatFluxBC applies either total thermal power (PowerW, area-normalized across BIDs) or
// explicit surface heat flux (FluxWM2 in W/m^2) onto BIDs.
type HeatFluxBC struct {
	BIDs    []int
	PowerW  float64
	FluxWM2 float64
}

// ConvectionBC applies convective heat transfer (W/(m^2*K)) to ExternalTempK (K).
type ConvectionBC struct {
	BIDs          []int
	HTC           float64
	ExternalTempK float64
}

// RadiationBC applies surface thermal radiation (Idealized or Diffuse Gray).
type RadiationBC struct {
	BIDs          []int
	Emissivity    float64
	ExternalTempK float64
	Mode          string
}

// HeatInput configures one Heat Equation solver block, per-body thermal materials,
// body heat sources, initial temperature, and thermal boundary conditions.
type HeatInput struct {
	Bodies            []int
	Material          femmodel.MaterialObject
	BodyMaterials     map[int]femmodel.MaterialObject
	Eq                femmodel.EquationObject
	TempBIDs          []int
	TemperatureK      float64
	HeatBIDs          []int
	HeatFluxWM2       float64
	TempBCs           []TemperatureBC
	HeatFluxBCs       []HeatFluxBC
	ConvectionBCs     []ConvectionBC
	RadiationBCs      []RadiationBC
	BodyHeatSourceWM3 float64
	InitialTempK      float64
	ConvectionMode    string // "", "None", "Constant", "Computed"
	JouleHeat         bool
	OutputSolver      *sif.Section
}

// WriteHeat writes the Heat Equation solver, thermal materials, body forces, initial
// temperature, and thermal boundary conditions onto b.
//
// Example:
//
//	err := equations.WriteHeat(b, heatIn)
func WriteHeat(b *sif.Builder, in HeatInput) error {
	if len(in.Bodies) == 0 {
		return fmt.Errorf("equations: HeatInput.Bodies is empty, want at least one mesh body id")
	}
	eq := in.Eq
	if len(in.RadiationBCs) > 0 && eq.NonlinearMaxIter <= 0 {
		eq.NonlinearMaxIter = 25
		eq.NonlinearTolerance = 1e-6
	}
	solver, err := heatSolverSection(eq)
	if err != nil {
		return err
	}
	for _, body := range in.Bodies {
		mat := materialForBody(body, in.Material, in.BodyMaterials)
		writeThermalMaterial(b, body, mat)
		writeThermalBodyFields(b, body, in)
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
	s.Priority = eq.Priority
	s.Set("Equation", "Heat Equation")
	s.Set("Procedure", heatSolverProcedure)
	s.Set("Variable", "Temperature")
	s.Set("Optimize Bandwidth", true)
	s.Set("Stabilize", true)
	setLinearSystemKeys(s, eq)
	setNonlinearSystemKeys(s, eq)
	return s, nil
}

func writeThermalMaterial(b *sif.Builder, body int, m femmodel.MaterialObject) {
	b.Material(body, "Heat Conductivity", m.ConductivityWMK)
	b.Material(body, "Heat Capacity", m.HeatCapacityJkgK)
	b.Material(body, "Density", m.DensityGCm3*gCm3ToKgM3)
	b.Material(body, "Name", m.Name)
}

func writeThermalBodyFields(b *sif.Builder, body int, in HeatInput) {
	if in.ConvectionMode != "" {
		b.Equation(body, "Convection", in.ConvectionMode)
	}
	if in.BodyHeatSourceWM3 != 0 {
		b.BodyForce(body, "Volumetric Heat Source", in.BodyHeatSourceWM3)
	}
	if in.JouleHeat {
		b.BodyForce(body, "Joule Heat", true)
	}
	if in.InitialTempK > 0 {
		b.Initial(body, "Temperature", in.InitialTempK)
	}
}

func writeThermalBCs(b *sif.Builder, in HeatInput) {
	for _, id := range in.TempBIDs {
		b.Boundary(id, "Temperature", in.TemperatureK)
	}
	for _, id := range in.HeatBIDs {
		b.Boundary(id, "Heat Flux BC", true)
		b.Boundary(id, "Heat Flux", in.HeatFluxWM2)
	}
	for _, tc := range in.TempBCs {
		for _, id := range tc.BIDs {
			b.Boundary(id, "Temperature", tc.TemperatureK)
		}
	}
	writeHeatFluxBCs(b, in.HeatFluxBCs)
	writeConvectionAndRadiationBCs(b, in.ConvectionBCs, in.RadiationBCs)
}

func writeHeatFluxBCs(b *sif.Builder, fluxes []HeatFluxBC) {
	for _, hf := range fluxes {
		if len(hf.BIDs) == 0 {
			continue
		}
		if hf.PowerW != 0 && hf.FluxWM2 == 0 {
			bc := b.AddBoundaryCondition(hf.BIDs)
			bc.Set("Heat Flux BC", true)
			bc.Set("Heat Flux", hf.PowerW)
			bc.Set("Heat Flux Normalize by Area", true)
			continue
		}
		for _, id := range hf.BIDs {
			b.Boundary(id, "Heat Flux BC", true)
			b.Boundary(id, "Heat Flux", hf.FluxWM2)
		}
	}
}

func writeConvectionAndRadiationBCs(b *sif.Builder, conv []ConvectionBC, rad []RadiationBC) {
	for _, c := range conv {
		for _, id := range c.BIDs {
			b.Boundary(id, "Heat Transfer Coefficient", c.HTC)
			b.Boundary(id, "External Temperature", c.ExternalTempK)
		}
	}
	for _, r := range rad {
		mode := r.Mode
		switch mode {
		case "", "idealized":
			mode = "Idealized"
		case "diffuse gray":
			mode = "Diffuse Gray"
		}
		for _, id := range r.BIDs {
			b.Boundary(id, "Radiation", mode)
			b.Boundary(id, "Emissivity", r.Emissivity)
			b.Boundary(id, "External Temperature", r.ExternalTempK)
		}
	}
}

// PotentialBC fixes electric potential (V) on BIDs.
type PotentialBC struct {
	BIDs       []int
	PotentialV float64
}

// ElectricFluxBC applies a Neumann electric flux density (C/m^2) on BIDs.
type ElectricFluxBC struct {
	BIDs    []int
	FluxCM2 float64
}

// SurfaceChargeBC applies a surface charge density (C/m^2) on BIDs.
type SurfaceChargeBC struct {
	BIDs      []int
	ChargeCM2 float64
}

// CapacitanceBC tags BIDs as a capacitance matrix electrode body index.
type CapacitanceBC struct {
	BIDs      []int
	BodyIndex int
}

// ElectrostaticsInput configures one Electrostatics solver block, dielectric permittivity,
// volume charge density, and electric boundary conditions.
type ElectrostaticsInput struct {
	Bodies            []int
	Material          femmodel.MaterialObject
	BodyMaterials     map[int]femmodel.MaterialObject
	Eq                femmodel.EquationObject
	GroundBIDs        []int
	PotentialBIDs     []int
	PotentialV        float64
	PotentialBCs      []PotentialBC
	ElectricFluxBCs   []ElectricFluxBC
	SurfaceChargeBCs  []SurfaceChargeBC
	InfinityBIDs      []int
	CapacitanceBCs    []CapacitanceBC
	ElectricForceBIDs []int
	ChargeDensityCM3  float64
	OutputSolver      *sif.Section
}

// WriteElectrostatics writes the Electrostatics solver, dielectric material keys,
// volume charge density, and voltage/flux boundary conditions onto b.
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
		mat := materialForBody(body, in.Material, in.BodyMaterials)
		writeDielectricMaterial(b, body, mat)
		if in.ChargeDensityCM3 != 0 {
			b.BodyForce(body, "Charge Density", in.ChargeDensityCM3)
		}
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
	s.Priority = eq.Priority
	s.Set("Equation", "Electrostatics")
	s.Set("Procedure", elecSolverProcedure)
	s.Set("Variable", "Potential")
	s.Set("Calculate Electric Field", true)
	if eq.CalculateCapacitance {
		s.Set("Calculate Capacitance Matrix", true)
	}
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

func writePotentialBCs(b *sif.Builder, in ElectrostaticsInput) {
	for _, id := range in.GroundBIDs {
		b.Boundary(id, "Potential", 0.0)
	}
	for _, id := range in.PotentialBIDs {
		b.Boundary(id, "Potential", in.PotentialV)
	}
	for _, pc := range in.PotentialBCs {
		for _, id := range pc.BIDs {
			b.Boundary(id, "Potential", pc.PotentialV)
		}
	}
	writeExtendedElectroBCs(b, in)
}

func writeExtendedElectroBCs(b *sif.Builder, in ElectrostaticsInput) {
	for _, ef := range in.ElectricFluxBCs {
		for _, id := range ef.BIDs {
			b.Boundary(id, "Electric Flux", ef.FluxCM2)
		}
	}
	for _, sc := range in.SurfaceChargeBCs {
		for _, id := range sc.BIDs {
			b.Boundary(id, "Surface Charge Density", sc.ChargeCM2)
		}
	}
	for _, id := range in.InfinityBIDs {
		b.Boundary(id, "Electric Infinity BC", true)
	}
	for _, cb := range in.CapacitanceBCs {
		for _, id := range cb.BIDs {
			b.Boundary(id, "Capacitance Body", cb.BodyIndex)
		}
	}
	for _, id := range in.ElectricForceBIDs {
		b.Boundary(id, "Calculate Electric Force", true)
	}
}
