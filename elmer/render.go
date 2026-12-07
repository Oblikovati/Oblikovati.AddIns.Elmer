// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"fmt"
	"math"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
	"oblikovati.org/elmer/elmer/vtu"
)

const (
	resultFieldVonMises      = "vonmises"
	resultFieldDisplacement  = "displacement"
	resultFieldDispX         = "disp_x"
	resultFieldDispY         = "disp_y"
	resultFieldDispZ         = "disp_z"
	resultFieldTemperature   = "temperature"
	resultFieldPotential     = "potential"
	resultFieldElectricField = "electric_field"
	resultFieldTresca        = "tresca"
	resultFieldPrincipal     = "principal_stress"
	resultFieldVelocity      = "velocity"
	resultFieldPressure      = "pressure"
	resultFieldMagFlux       = "magnetic_flux_density"
	resultFieldJouleHeat     = "joule_heating"
	resultFieldHeatFlux      = "temperature_flux"
)

// ResultLegendID is the 2D screen-space ViewportLegend HUD card id owned by Elmer.
const ResultLegendID = "com.oblikovati.elmer.legend"

const resultClientID = "elmer.result"

func defaultResultFieldFor(s StudySettings, preferred string) string {
	switch preferred {
	case resultFieldTemperature, resultFieldHeatFlux:
		if s.HeatEnabled {
			return preferred
		}
	case resultFieldPotential, resultFieldElectricField:
		if s.ElectrostaticsEnabled {
			return preferred
		}
	case resultFieldVonMises, resultFieldDisplacement, resultFieldDispX, resultFieldDispY, resultFieldDispZ, resultFieldTresca, resultFieldPrincipal:
		if s.ElasticityEnabled() {
			return preferred
		}
	}
	if s.ElasticityEnabled() {
		if s.Equation.CalculateStresses {
			return resultFieldVonMises
		}
		return resultFieldDisplacement
	}
	if s.HeatEnabled {
		return resultFieldTemperature
	}
	if s.ElectrostaticsEnabled {
		return resultFieldPotential
	}
	return preferred
}

type vtuFieldSpec struct {
	vtuName string
	label   string
	unit    string
	mode    string // "scalar", "mag", "comp0", "comp1", "comp2"
}

var vtuFieldSpecs = map[string]vtuFieldSpec{
	resultFieldDisplacement:  {"displacement", "displacement", "m", "mag"},
	resultFieldDispX:         {"displacement", "displacement X", "m", "comp0"},
	resultFieldDispY:         {"displacement", "displacement Y", "m", "comp1"},
	resultFieldDispZ:         {"displacement", "displacement Z", "m", "comp2"},
	resultFieldTemperature:   {"temperature", "temperature", "K", "scalar"},
	resultFieldPotential:     {"potential", "electric potential", "V", "scalar"},
	resultFieldElectricField: {"electric field", "electric field", "V/m", "mag"},
	resultFieldTresca:        {"tresca", "Tresca stress", "Pa", "scalar"},
	resultFieldPrincipal:     {"principal stress", "max principal stress", "Pa", "comp0"},
	resultFieldVelocity:      {"velocity", "velocity", "m/s", "mag"},
	resultFieldPressure:      {"pressure", "pressure", "Pa", "scalar"},
	resultFieldMagFlux:       {"magnetic flux density", "magnetic flux density", "T", "mag"},
	resultFieldJouleHeat:     {"joule heating", "Joule heating", "W/m³", "scalar"},
	resultFieldHeatFlux:      {"temperature flux", "heat flux", "W/m²", "mag"},
	"stress_xx":              {"stress_xx", "stress_xx", "Pa", "scalar"},
	"stress_yy":              {"stress_yy", "stress_yy", "Pa", "scalar"},
	"stress_zz":              {"stress_zz", "stress_zz", "Pa", "scalar"},
	"stress_xy":              {"stress_xy", "stress_xy", "Pa", "scalar"},
	"stress_yz":              {"stress_yz", "stress_yz", "Pa", "scalar"},
	"stress_xz":              {"stress_xz", "stress_xz", "Pa", "scalar"},
	"strain_xx":              {"strain_xx", "strain_xx", "-", "scalar"},
	"strain_yy":              {"strain_yy", "strain_yy", "-", "scalar"},
	"strain_zz":              {"strain_zz", "strain_zz", "-", "scalar"},
	"strain_xy":              {"strain_xy", "strain_xy", "-", "scalar"},
	"strain_yz":              {"strain_yz", "strain_yz", "-", "scalar"},
	"strain_xz":              {"strain_xz", "strain_xz", "-", "scalar"},
}

func resultFieldFor(res *vtu.Result, kind string) ([]float64, string, string, error) {
	spec, ok := vtuFieldSpecs[kind]
	if !ok {
		return scalarVTUField(res, "vonmises", "von Mises stress", "Pa")
	}
	switch spec.mode {
	case "mag":
		return vectorMagVTUField(res, spec.vtuName, spec.label, spec.unit)
	case "comp0":
		return vectorCompVTUField(res, spec.vtuName, 0, spec.label, spec.unit)
	case "comp1":
		return vectorCompVTUField(res, spec.vtuName, 1, spec.label, spec.unit)
	case "comp2":
		return vectorCompVTUField(res, spec.vtuName, 2, spec.label, spec.unit)
	default:
		return scalarVTUField(res, spec.vtuName, spec.label, spec.unit)
	}
}

func scalarVTUField(res *vtu.Result, vtuName, label, unit string) ([]float64, string, string, error) {
	vals, comps, ok := res.Field(vtuName)
	if !ok || comps != 1 {
		return nil, "", "", fmt.Errorf("elmer: VTU has no scalar %q field", vtuName)
	}
	return vals, label, unit, nil
}

func vectorMagVTUField(res *vtu.Result, vtuName, label, unit string) ([]float64, string, string, error) {
	vals, comps, ok := res.Field(vtuName)
	if !ok || comps != 3 {
		return nil, "", "", fmt.Errorf("elmer: VTU has no 3-component %q field", vtuName)
	}
	return magnitudes(vals), label, unit, nil
}

func vectorCompVTUField(res *vtu.Result, vtuName string, comp int, label, unit string) ([]float64, string, string, error) {
	vals, comps, ok := res.Field(vtuName)
	if !ok || comps != 3 {
		return nil, "", "", fmt.Errorf("elmer: VTU has no 3-component %q field", vtuName)
	}
	out := make([]float64, len(vals)/3)
	for i := range out {
		out[i] = vals[3*i+comp]
	}
	return out, label, unit, nil
}

func magnitudes(vals []float64) []float64 {
	out := make([]float64, len(vals)/3)
	for i := range out {
		x, y, z := vals[3*i], vals[3*i+1], vals[3*i+2]
		out[i] = math.Sqrt(x*x + y*y + z*z)
	}
	return out
}

type displayFieldSpec struct {
	title    string
	unit     string
	colormap string
	scaleFn  func(float64) float64
}

var displayFieldSpecs = map[string]displayFieldSpec{
	resultFieldTemperature:   {"Temperature", "K", types.ColormapPlasma, nil},
	resultFieldPotential:     {"Electric Potential", "V", types.ColormapCoolWarm, nil},
	resultFieldElectricField: {"Electric Field", "V/m", types.ColormapPlasma, nil},
	resultFieldDisplacement:  {"Displacement Magnitude", "mm", types.ColormapViridis, MToMM},
	resultFieldDispX:         {"Displacement (disp_x)", "mm", types.ColormapCoolWarm, MToMM},
	resultFieldDispY:         {"Displacement (disp_y)", "mm", types.ColormapCoolWarm, MToMM},
	resultFieldDispZ:         {"Displacement (disp_z)", "mm", types.ColormapCoolWarm, MToMM},
	resultFieldTresca:        {"Tresca Stress", "MPa", types.ColormapViridis, PaToMPa},
	resultFieldPrincipal:     {"Max Principal Stress", "MPa", types.ColormapCoolWarm, PaToMPa},
	resultFieldVelocity:      {"Velocity Magnitude", "m/s", types.ColormapViridis, nil},
	resultFieldPressure:      {"Pressure", "Pa", types.ColormapCoolWarm, nil},
	resultFieldMagFlux:       {"Magnetic Flux Density", "T", types.ColormapPlasma, nil},
	resultFieldJouleHeat:     {"Joule Heating", "W/m³", types.ColormapPlasma, nil},
	resultFieldHeatFlux:      {"Heat Flux", "W/m²", types.ColormapPlasma, nil},
}

func scaleFieldForDisplay(kind string, siVals []float64) ([]float64, string, string, string) {
	spec, ok := displayFieldSpecs[kind]
	if !ok {
		return scaleScalars(siVals, PaToMPa), "Von Mises Stress", "MPa", types.ColormapViridis
	}
	if spec.scaleFn != nil {
		return scaleScalars(siVals, spec.scaleFn), spec.title, spec.unit, spec.colormap
	}
	return append([]float64(nil), siVals...), spec.title, spec.unit, spec.colormap
}

func scaleScalars(in []float64, fn func(float64) float64) []float64 {
	out := make([]float64, len(in))
	for i, v := range in {
		out[i] = fn(v)
	}
	return out
}

func (e *Engine) renderResult(mesh *TetMesh, res *vtu.Result, kind string) (StudyResult, error) {
	return e.renderResultDeformed(mesh, res, kind, 0)
}

func (e *Engine) renderResultDeformed(mesh *TetMesh, res *vtu.Result, kind string, deformScale float64) (StudyResult, error) {
	siValues, _, _, err := resultFieldFor(res, kind)
	if err != nil {
		return StudyResult{}, err
	}
	coords, indices, siScalars, err := surfaceRenderDataDeformed(mesh, res, siValues, deformScale)
	if err != nil {
		return StudyResult{}, err
	}
	scalars, title, unit, colormap := scaleFieldForDisplay(kind, siScalars)
	fullDisplay, _, _, _ := scaleFieldForDisplay(kind, siValues)
	lo, hi := minMaxSlice(fullDisplay)
	if _, err := e.api.Graphics().AddNamedFloodPlot(resultClientID, coords, indices, scalars, colormap, 1.0); err != nil {
		return StudyResult{}, err
	}
	legend := buildViewportLegend(title, unit, colormap, lo, hi, e.resultsVisible())
	if _, err := e.api.Graphics().SetLegend(legend); err != nil {
		return StudyResult{}, err
	}
	return StudyResult{FieldLabel: title, Unit: unit, Min: lo, Max: hi}, nil
}

func buildViewportLegend(title, unit, colormap string, lo, hi float64, visible bool) wire.ViewportLegendSpec {
	maxSpan := hi
	if maxSpan <= lo {
		maxSpan = lo + 1
	}
	peak := hi
	minVal := lo
	return wire.ViewportLegendSpec{
		ID:         ResultLegendID,
		ClientID:   resultClientID,
		Title:      title,
		Unit:       unit,
		MapperName: colormap,
		Min:        lo,
		Max:        maxSpan,
		TickCount:  5,
		ShowPeak:   true,
		PeakValue:  &peak,
		MinValue:   &minVal,
		Placement:  types.LegendLowerRight,
		Visible:    boolPtr(visible),
	}
}

func surfaceRenderData(mesh *TetMesh, res *vtu.Result, values []float64) ([]float64, []int, []float64, error) {
	return surfaceRenderDataDeformed(mesh, res, values, 0)
}

func surfaceRenderDataDeformed(mesh *TetMesh, res *vtu.Result, values []float64, deformScale float64) ([]float64, []int, []float64, error) {
	ptIdx, err := pointIndexForNodes(mesh, res.Points)
	if err != nil {
		return nil, nil, nil, err
	}
	disp := optionalDisplacement(res, deformScale)
	byID := mesh.nodeByID()
	slot := make(map[int]int)
	var coords, scalars []float64
	var indices []int
	for _, bf := range mesh.Surface {
		for _, tri := range surfaceSubTriangles(bf) {
			for _, nid := range tri {
				idx, err := ensureSurfaceSlot(nid, byID, ptIdx, values, disp, deformScale, slot, &coords, &scalars)
				if err != nil {
					return nil, nil, nil, err
				}
				indices = append(indices, idx)
			}
		}
	}
	return coords, indices, scalars, nil
}

func optionalDisplacement(res *vtu.Result, deformScale float64) []float64 {
	if deformScale == 0 {
		return nil
	}
	vals, comps, ok := res.Field("displacement")
	if !ok || comps != 3 {
		return nil
	}
	return vals
}

func surfaceSubTriangles(bf BoundaryFacet) [][3]int {
	if len(bf.Nodes) == 6 {
		n := bf.Nodes
		return [][3]int{
			{n[0], n[3], n[5]},
			{n[3], n[1], n[4]},
			{n[5], n[4], n[2]},
			{n[3], n[4], n[5]},
		}
	}
	return [][3]int{bf.Corners}
}

func ensureSurfaceSlot(
	nid int, byID map[int]Node, ptIdx map[int]int, values, disp []float64, deformScale float64,
	slot map[int]int, coords, scalars *[]float64,
) (int, error) {
	if idx, ok := slot[nid]; ok {
		return idx, nil
	}
	v, err := pointValue(values, ptIdx, nid)
	if err != nil {
		return 0, err
	}
	idx := len(*coords) / 3
	slot[nid] = idx
	n := byID[nid]
	x, y, z := n.X, n.Y, n.Z
	if disp != nil {
		pi := ptIdx[nid]
		x += deformScale * disp[3*pi]
		y += deformScale * disp[3*pi+1]
		z += deformScale * disp[3*pi+2]
	}
	*coords = append(*coords, x/modelUnitM, y/modelUnitM, z/modelUnitM)
	*scalars = append(*scalars, v)
	return idx, nil
}

func pointValue(values []float64, ptIdx map[int]int, nid int) (float64, error) {
	pi, ok := ptIdx[nid]
	if !ok || pi < 0 || pi >= len(values) {
		return 0, fmt.Errorf("elmer: node %d has no matching VTU point (index %d of %d values)", nid, pi, len(values))
	}
	return values[pi], nil
}

const (
	pointVerifyEpsAbs = 1e-12
	pointVerifyEpsRel = 5e-7
)

func pointIndexForNodes(mesh *TetMesh, points [][3]float64) (map[int]int, error) {
	sorted := sortNodesByID(mesh.Nodes)
	eps := pointVerifyEpsilon(sorted)
	if positionsMatch(sorted, points, eps) {
		return identityPointIndex(sorted), nil
	}
	return remapPointsByCoordinate(sorted, points, eps)
}

func pointVerifyEpsilon(nodes []Node) float64 {
	return pointVerifyEpsAbs + pointVerifyEpsRel*coordinateScale(nodes)
}

func coordinateScale(nodes []Node) float64 {
	scale := bboxDiagonal(nodes)
	for _, n := range nodes {
		scale = math.Max(scale, math.Max(math.Abs(n.X), math.Max(math.Abs(n.Y), math.Abs(n.Z))))
	}
	return scale
}

func bboxDiagonal(nodes []Node) float64 {
	if len(nodes) == 0 {
		return 0
	}
	minX, minY, minZ := nodes[0].X, nodes[0].Y, nodes[0].Z
	maxX, maxY, maxZ := minX, minY, minZ
	for _, n := range nodes[1:] {
		minX, maxX = math.Min(minX, n.X), math.Max(maxX, n.X)
		minY, maxY = math.Min(minY, n.Y), math.Max(maxY, n.Y)
		minZ, maxZ = math.Min(minZ, n.Z), math.Max(maxZ, n.Z)
	}
	dx, dy, dz := maxX-minX, maxY-minY, maxZ-minZ
	return math.Sqrt(dx*dx + dy*dy + dz*dz)
}

func positionsMatch(sorted []Node, points [][3]float64, eps float64) bool {
	if len(sorted) != len(points) {
		return false
	}
	for i, n := range sorted {
		if !coordsClose(points[i], n, eps) {
			return false
		}
	}
	return true
}

func coordsClose(p [3]float64, n Node, eps float64) bool {
	return math.Abs(p[0]-n.X) <= eps && math.Abs(p[1]-n.Y) <= eps && math.Abs(p[2]-n.Z) <= eps
}

func identityPointIndex(sorted []Node) map[int]int {
	idx := make(map[int]int, len(sorted))
	for i, n := range sorted {
		idx[n.ID] = i
	}
	return idx
}

type coordBucket [3]int64

func quantizeCoord(p [3]float64, eps float64) coordBucket {
	return coordBucket{int64(math.Round(p[0] / eps)), int64(math.Round(p[1] / eps)), int64(math.Round(p[2] / eps))}
}

func remapPointsByCoordinate(sorted []Node, points [][3]float64, eps float64) (map[int]int, error) {
	buckets := make(map[coordBucket][]int, len(points))
	for i, p := range points {
		k := quantizeCoord(p, eps)
		buckets[k] = append(buckets[k], i)
	}
	used := make([]bool, len(points))
	idx := make(map[int]int, len(sorted))
	for i, n := range sorted {
		pi, ok := findMatchingPoint(n, points, buckets, used, eps)
		if !ok {
			return nil, fmt.Errorf(
				"elmer: VTU point order does not match the mesh's node order and no matching "+
					"VTU point was found for node index %d (id %d) at (%.9g, %.9g, %.9g) within tolerance %.3g",
				i, n.ID, n.X, n.Y, n.Z, eps)
		}
		used[pi] = true
		idx[n.ID] = pi
	}
	return idx, nil
}

func findMatchingPoint(n Node, points [][3]float64, buckets map[coordBucket][]int, used []bool, eps float64) (int, bool) {
	base := quantizeCoord([3]float64{n.X, n.Y, n.Z}, eps)
	for dx := int64(-1); dx <= 1; dx++ {
		for dy := int64(-1); dy <= 1; dy++ {
			for dz := int64(-1); dz <= 1; dz++ {
				k := coordBucket{base[0] + dx, base[1] + dy, base[2] + dz}
				for _, pi := range buckets[k] {
					if !used[pi] && coordsClose(points[pi], n, eps) {
						return pi, true
					}
				}
			}
		}
	}
	return 0, false
}

func minMaxSlice(vals []float64) (float64, float64) {
	if len(vals) == 0 {
		return 0, 0
	}
	lo, hi := vals[0], vals[0]
	for _, v := range vals[1:] {
		lo, hi = math.Min(lo, v), math.Max(hi, v)
	}
	return lo, hi
}
