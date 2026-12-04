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

// coordinateSystemWords maps femmodel's neutral coordinate-system enum onto SIF casing.
var coordinateSystemWords = map[string]string{"cartesian 3D": "Cartesian 3D"}

// simulationTypeWords maps femmodel's neutral simulation-type enum onto SIF casing.
var simulationTypeWords = map[string]string{"steady state": "Steady State"}

// resolvedConstraints groups mesh boundary ids resolved from host face keys by structural,
// thermal, and electrostatic boundary condition kinds.
type resolvedConstraints struct {
	Fixed       []int
	Force       []int
	Pressure    []int
	Temperature []int
	HeatFlux    []int
	Ground      []int
	Potential   []int
	HeatAreaM2  float64
}

// buildDeck assembles a complete SIF deck for all enabled equations (Elasticity, Heat,
// Electrostatics) and their resolved boundary conditions, converting engineering inputs
// (GPa, MPa, W, K, V) into SI units for ElmerSolver.
//
// Example:
//
//	b, err := buildDeck(settings, []int{1}, bcs, resolvedConstraints{Fixed: []int{1}, Force: []int{2}})
func buildDeck(s StudySettings, bodies []int, bcs map[string]int, resolved resolvedConstraints) (*sif.Builder, error) {
	if err := validateResolvedIDs(bcs, resolved); err != nil {
		return nil, err
	}
	b := sif.NewBuilder()
	if err := writeSimulation(b, s.Simulation); err != nil {
		return nil, err
	}
	writeConstants(b)
	if err := writeActiveEquations(b, s, bodies, resolved); err != nil {
		return nil, err
	}
	return b, nil
}

func writeActiveEquations(b *sif.Builder, s StudySettings, bodies []int, resolved resolvedConstraints) error {
	if !s.ElasticityEnabled() && !s.HeatEnabled && !s.ElectrostaticsEnabled {
		return fmt.Errorf("elmer: no active equations enabled in study, want at least one of elasticity, heat, or electrostatics")
	}
	outSolver := outputSolverSection()
	if s.ElasticityEnabled() && !s.HeatEnabled && !s.ElectrostaticsEnabled {
		in := elasticityInputFrom(s, bodies, resolved, outSolver)
		return equations.WriteElasticity(b, in)
	}
	return writeCoupledEquations(b, s, bodies, resolved, outSolver)
}

func writeCoupledEquations(b *sif.Builder, s StudySettings, bodies []int, resolved resolvedConstraints, outSolver *sif.Section) error {
	if s.ElasticityEnabled() {
		if err := equations.WriteElasticityCoupled(b, elasticityInputFrom(s, bodies, resolved, nil)); err != nil {
			return err
		}
	}
	if s.HeatEnabled {
		if err := equations.WriteHeat(b, heatInputFrom(s, bodies, resolved)); err != nil {
			return err
		}
	}
	if s.ElectrostaticsEnabled {
		if err := equations.WriteElectrostatics(b, electroInputFrom(s, bodies, resolved)); err != nil {
			return err
		}
	}
	for _, body := range bodies {
		b.AddSolver(body, outSolver)
	}
	return nil
}

func elasticityInputFrom(s StudySettings, bodies []int, resolved resolvedConstraints, outSolver *sif.Section) equations.ElasticityInput {
	return equations.ElasticityInput{
		Bodies:       bodies,
		Material:     s.Material,
		Eq:           s.Equation,
		FixedBIDs:    resolved.Fixed,
		ForceBIDs:    resolved.Force,
		ForceN:       forceVector(s.Load),
		PressBIDs:    resolved.Pressure,
		PressurePa:   MPaToPa(s.Load.PressureMPa),
		OutputSolver: outSolver,
	}
}

func heatInputFrom(s StudySettings, bodies []int, resolved resolvedConstraints) equations.HeatInput {
	tempIDs := resolved.Temperature
	if len(tempIDs) == 0 {
		tempIDs = resolved.Fixed
	}
	return equations.HeatInput{
		Bodies:       bodies,
		Material:     s.Material,
		Eq:           s.HeatEquation,
		TempBIDs:     tempIDs,
		TemperatureK: s.Load.TemperatureK,
		HeatBIDs:     resolved.HeatFlux,
		HeatFluxWM2:  HeatPowerToFluxWM2(s.Load.HeatPowerW, resolved.HeatAreaM2),
	}
}

func electroInputFrom(s StudySettings, bodies []int, resolved resolvedConstraints) equations.ElectrostaticsInput {
	groundIDs := resolved.Ground
	if len(groundIDs) == 0 {
		groundIDs = resolved.Fixed
	}
	return equations.ElectrostaticsInput{
		Bodies:        bodies,
		Material:      s.Material,
		Eq:            s.ElectroEquation,
		GroundBIDs:    groundIDs,
		PotentialBIDs: resolved.Potential,
		PotentialV:    s.Load.PotentialV,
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

func concatIDs(resolved resolvedConstraints) []int {
	var out []int
	out = append(out, resolved.Fixed...)
	out = append(out, resolved.Force...)
	out = append(out, resolved.Pressure...)
	out = append(out, resolved.Temperature...)
	out = append(out, resolved.HeatFlux...)
	out = append(out, resolved.Ground...)
	out = append(out, resolved.Potential...)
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
	return nil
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
