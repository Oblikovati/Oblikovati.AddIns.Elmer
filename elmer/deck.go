// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"fmt"
	"os"
	"path/filepath"

	"oblikovati.org/elmer/elmer/equations"
	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/sif"
)

var coordinateSystemWords = map[string]string{
	"cartesian 3D":  "Cartesian 3D",
	"cartesian 2D":  "Cartesian 2D",
	"axi symmetric": "Axi Symmetric",
}

var simulationTypeWords = map[string]string{
	"steady state": "Steady State",
	"transient":    "Transient",
	"scanning":     "Scanning",
}

// resolvedConstraints groups mesh boundary ids and per-BC payloads resolved from host
// face keys, plus optional per-body materials resolved from the host library.
type resolvedConstraints struct {
	Fixed            []int
	Force            []int
	Pressure         []int
	Temperature      []int
	HeatFlux         []int
	Ground           []int
	Potential        []int
	HeatAreaM2       float64
	ForceLoads       []equations.ForceBC
	PressureLoads    []equations.PressureBC
	DisplacementBCs  []equations.DisplacementBC
	SpringBCs        []equations.SpringBC
	TempBCs          []equations.TemperatureBC
	HeatFluxBCs      []equations.HeatFluxBC
	ConvectionBCs    []equations.ConvectionBC
	RadiationBCs     []equations.RadiationBC
	PotentialBCs     []equations.PotentialBC
	ElectricFluxBCs  []equations.ElectricFluxBC
	SurfaceChargeBCs []equations.SurfaceChargeBC
	InfinityBIDs     []int
	CapacitanceBCs   []equations.CapacitanceBC
	BodyMaterials    map[int]femmodel.MaterialObject
}

// buildDeck assembles a complete SIF deck for all enabled equations and their resolved
// boundary conditions, converting engineering inputs into SI units for ElmerSolver.
func buildDeck(s StudySettings, bodies []int, bcs map[string]int, resolved resolvedConstraints) (*sif.Builder, error) {
	if err := validateResolvedIDs(bcs, resolved); err != nil {
		return nil, err
	}
	b := sif.NewBuilder()
	sim := effectiveSimulation(s)
	if err := writeSimulation(b, sim); err != nil {
		return nil, err
	}
	writeConstants(b)
	if err := writeActiveEquations(b, s, bodies, resolved); err != nil {
		return nil, err
	}
	return b, nil
}

func effectiveSimulation(s StudySettings) femmodel.SolverObject {
	sim := s.Simulation
	if s.ElasticityEnabled() && s.HeatEnabled && sim.SteadyStateMaxIter < 2 {
		sim.SteadyStateMaxIter = 2
	}
	return sim
}

func writeActiveEquations(b *sif.Builder, s StudySettings, bodies []int, resolved resolvedConstraints) error {
	if !s.ElasticityEnabled() && !s.HeatEnabled && !s.ElectrostaticsEnabled {
		return fmt.Errorf("elmer: no active equations enabled in study, want at least one of elasticity, heat, or electrostatics")
	}
	outSolver := outputSolverSectionFor(s)
	if s.ElasticityEnabled() && !s.HeatEnabled && !s.ElectrostaticsEnabled {
		in := elasticityInputFrom(s, bodies, resolved, outSolver, false)
		return equations.WriteElasticity(b, in)
	}
	return writeCoupledEquations(b, s, bodies, resolved, outSolver)
}

// writeCoupledEquations writes active equations in causal priority order:
// Heat (Priority 20) -> Electrostatics (Priority 15) -> Elasticity (Priority 10) -> ResultOutput.
func writeCoupledEquations(b *sif.Builder, s StudySettings, bodies []int, resolved resolvedConstraints, outSolver *sif.Section) error {
	if err := writeCoupledThermalAndEM(b, s, bodies, resolved); err != nil {
		return err
	}
	if s.ElasticityEnabled() {
		in := elasticityInputFrom(s, bodies, resolved, nil, s.HeatEnabled)
		if in.Eq.Priority == 0 {
			in.Eq.Priority = 10
		}
		if err := equations.WriteElasticityCoupled(b, in); err != nil {
			return err
		}
	}
	for _, body := range bodies {
		b.AddSolver(body, outSolver)
	}
	return nil
}

func writeCoupledThermalAndEM(b *sif.Builder, s StudySettings, bodies []int, resolved resolvedConstraints) error {
	if s.HeatEnabled {
		in := heatInputFrom(s, bodies, resolved)
		if in.Eq.Priority == 0 {
			in.Eq.Priority = 20
		}
		if err := equations.WriteHeat(b, in); err != nil {
			return err
		}
	}
	if s.ElectrostaticsEnabled {
		in := electroInputFrom(s, bodies, resolved)
		if in.Eq.Priority == 0 {
			in.Eq.Priority = 15
		}
		if err := equations.WriteElectrostatics(b, in); err != nil {
			return err
		}
	}
	return nil
}

func elasticityInputFrom(s StudySettings, bodies []int, resolved resolvedConstraints, outSolver *sif.Section, coupledThermal bool) equations.ElasticityInput {
	return equations.ElasticityInput{
		Bodies:          bodies,
		Material:        s.Material,
		BodyMaterials:   resolved.BodyMaterials,
		Eq:              s.Equation,
		FixedBIDs:       resolved.Fixed,
		ForceBIDs:       resolved.Force,
		ForceN:          forceVector(s.Load),
		PressBIDs:       resolved.Pressure,
		PressurePa:      MPaToPa(s.Load.PressureMPa),
		ForceLoads:      resolved.ForceLoads,
		PressureLoads:   resolved.PressureLoads,
		DisplacementBCs: resolved.DisplacementBCs,
		SpringBCs:       resolved.SpringBCs,
		CoupledThermal:  coupledThermal,
		OutputSolver:    outSolver,
	}
}

func heatInputFrom(s StudySettings, bodies []int, resolved resolvedConstraints) equations.HeatInput {
	return equations.HeatInput{
		Bodies:            bodies,
		Material:          s.Material,
		BodyMaterials:     resolved.BodyMaterials,
		Eq:                s.HeatEquation,
		TempBIDs:          resolved.Temperature,
		TemperatureK:      s.Load.TemperatureK,
		HeatBIDs:          resolved.HeatFlux,
		HeatFluxWM2:       HeatPowerToFluxWM2(s.Load.HeatPowerW, resolved.HeatAreaM2),
		TempBCs:           resolved.TempBCs,
		HeatFluxBCs:       resolved.HeatFluxBCs,
		ConvectionBCs:     resolved.ConvectionBCs,
		RadiationBCs:      resolved.RadiationBCs,
		BodyHeatSourceWM3: s.HeatEquation.BodyHeatSourceWM3,
		InitialTempK:      s.HeatEquation.InitialTempK,
	}
}

func electroInputFrom(s StudySettings, bodies []int, resolved resolvedConstraints) equations.ElectrostaticsInput {
	return equations.ElectrostaticsInput{
		Bodies:           bodies,
		Material:         s.Material,
		BodyMaterials:    resolved.BodyMaterials,
		Eq:               s.ElectroEquation,
		GroundBIDs:       resolved.Ground,
		PotentialBIDs:    resolved.Potential,
		PotentialV:       s.Load.PotentialV,
		PotentialBCs:     resolved.PotentialBCs,
		ElectricFluxBCs:  resolved.ElectricFluxBCs,
		SurfaceChargeBCs: resolved.SurfaceChargeBCs,
		InfinityBIDs:     resolved.InfinityBIDs,
		CapacitanceBCs:   resolved.CapacitanceBCs,
		ChargeDensityCM3: s.ElectroEquation.ChargeDensityCM3,
	}
}

func forceVector(l femmodel.LoadDefaults) [3]float64 {
	return [3]float64{0, 0, -l.LoadN}
}

func validateResolvedIDs(bcs map[string]int, resolved resolvedConstraints) error {
	known := knownBoundaryIDs(bcs)
	for _, id := range concatIDs(resolved) {
		if !known[id] {
			return fmt.Errorf("elmer: resolved boundary id %d is not among the %d ids exportMesh assigned "+
				"(bcs), want one of the mesh's own boundary ids", id, len(bcs))
		}
	}
	return nil
}

func knownBoundaryIDs(bcs map[string]int) map[int]bool {
	known := make(map[int]bool, len(bcs))
	for _, id := range bcs {
		known[id] = true
	}
	return known
}

func concatIDs(r resolvedConstraints) []int {
	var out []int
	out = append(out, r.Fixed...)
	out = append(out, r.Force...)
	out = append(out, r.Pressure...)
	out = append(out, r.Temperature...)
	out = append(out, r.HeatFlux...)
	out = append(out, r.Ground...)
	out = append(out, r.Potential...)
	out = append(out, r.InfinityBIDs...)
	out = appendStructuredBCIDs(out, r)
	return out
}

func appendStructuredBCIDs(out []int, r resolvedConstraints) []int {
	out = appendMechanicalBCIDs(out, r)
	out = appendThermalBCIDs(out, r)
	return appendElectroBCIDs(out, r)
}

func appendMechanicalBCIDs(out []int, r resolvedConstraints) []int {
	for _, bc := range r.ForceLoads {
		out = append(out, bc.BIDs...)
	}
	for _, bc := range r.PressureLoads {
		out = append(out, bc.BIDs...)
	}
	for _, bc := range r.DisplacementBCs {
		out = append(out, bc.BIDs...)
	}
	for _, bc := range r.SpringBCs {
		out = append(out, bc.BIDs...)
	}
	return out
}

func appendThermalBCIDs(out []int, r resolvedConstraints) []int {
	for _, bc := range r.TempBCs {
		out = append(out, bc.BIDs...)
	}
	for _, bc := range r.HeatFluxBCs {
		out = append(out, bc.BIDs...)
	}
	for _, bc := range r.ConvectionBCs {
		out = append(out, bc.BIDs...)
	}
	for _, bc := range r.RadiationBCs {
		out = append(out, bc.BIDs...)
	}
	return out
}

func appendElectroBCIDs(out []int, r resolvedConstraints) []int {
	for _, bc := range r.PotentialBCs {
		out = append(out, bc.BIDs...)
	}
	for _, bc := range r.ElectricFluxBCs {
		out = append(out, bc.BIDs...)
	}
	for _, bc := range r.SurfaceChargeBCs {
		out = append(out, bc.BIDs...)
	}
	for _, bc := range r.CapacitanceBCs {
		out = append(out, bc.BIDs...)
	}
	return out
}

func writeSimulation(b *sif.Builder, sim femmodel.SolverObject) error {
	coordSys, ok := coordinateSystemWords[sim.CoordinateSystem]
	if !ok {
		return fmt.Errorf("elmer: unsupported CoordinateSystem %q, want one of %v", sim.CoordinateSystem, coordinateSystemWords)
	}
	simType, ok := simulationTypeWords[sim.SimulationType]
	if !ok {
		return fmt.Errorf("elmer: unsupported SimulationType %q, want one of %v", sim.SimulationType, simulationTypeWords)
	}
	b.Simulation("Coordinate Mapping", []int{1, 2, 3})
	b.Simulation("Coordinate System", coordSys)
	b.Simulation("Max Output Level", 10)
	b.Simulation("Simulation Type", simType)
	b.Simulation("Steady State Max Iterations", sim.SteadyStateMaxIter)
	writeTransientSimulationKeys(b, sim)
	return nil
}

func writeTransientSimulationKeys(b *sif.Builder, sim femmodel.SolverObject) {
	if sim.SteadyStateMinIter > 0 {
		b.Simulation("Steady State Min Iterations", sim.SteadyStateMinIter)
	}
	if sim.SimulationType != "transient" && sim.SimulationType != "scanning" {
		return
	}
	method := sim.TimesteppingMethod
	if method == "" {
		method = "BDF"
	}
	b.Simulation("Timestepping Method", method)
	if sim.BDFOrder > 0 {
		b.Simulation("BDF Order", sim.BDFOrder)
	}
	if sim.TimestepIntervals > 0 {
		b.Simulation("Timestep Intervals", sim.TimestepIntervals)
	}
	if sim.TimestepSizes > 0 {
		b.Simulation("Timestep Sizes", sim.TimestepSizes)
	}
	if sim.OutputIntervals > 0 {
		b.Simulation("Output Intervals", sim.OutputIntervals)
	}
}

func writeConstants(b *sif.Builder) {
	b.Constant("Gravity", []float64{0, -1, 0, 9.81})
	b.Constant("Stefan Boltzmann", 5.670374419e-08)
	b.Constant("Permittivity of Vacuum", 8.8542e-12)
	b.Constant("Permeability of Vacuum", 1.25663706e-6)
	b.Constant("Boltzmann Constant", 1.380649e-23)
}

func outputSolverSection() *sif.Section {
	s := mustSolverSection()
	s.Set("Procedure", sif.FileAttr("ResultOutputSolve/ResultOutputSolver"))
	s.Set("Output File Name", sif.FileAttr("case"))
	s.Set("Vtu Format", true)
	s.Set("Binary Output", false)
	s.Set("Save Geometry Ids", true)
	s.Set("Exec Solver", "After simulation")
	s.Set("Fixed Mesh", true)
	return s
}

func outputSolverSectionFor(s StudySettings) *sif.Section {
	out := outputSolverSection()
	if s.Equation.EigenAnalysis {
		out.Set("Eigen Analysis", true)
	}
	if s.Simulation.SimulationType == "transient" || s.Simulation.SimulationType == "scanning" {
		out.Set("Exec Solver", "After timestep")
		out.Set("Vtu Time Collection", true)
	}
	return out
}

func mustSolverSection() *sif.Section {
	s, err := sif.NewSection(sif.Solver)
	if err != nil {
		panic(fmt.Sprintf("elmer: sif.NewSection(Solver) rejected: %v", err))
	}
	return s
}

func writeDeckFiles(dir string, b *sif.Builder) error {
	path := filepath.Join(dir, deckName)
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("elmer: create %s: %w", path, err)
	}
	defer f.Close()
	if err := sif.Write(f, b); err != nil {
		return fmt.Errorf("elmer: write %s: %w", path, err)
	}
	return nil
}
