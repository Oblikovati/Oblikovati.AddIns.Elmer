// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"fmt"
	"math"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
	"oblikovati.org/elmer/elmer/vtu"
)

// Result field identifiers selectable in the Study Panel and Multiphysics BrowserPane.
const (
	resultFieldVonMises     = "vonmises"
	resultFieldDisplacement = "displacement"
	resultFieldTemperature  = "temperature"
	resultFieldPotential    = "potential"
)

// ResultLegendID is the 2D screen-space ViewportLegend HUD card id owned by Elmer.
const ResultLegendID = "com.oblikovati.elmer.legend"

// resultClientID is the client-graphics group the result flood plot is pushed under.
const resultClientID = "elmer.result"

func resultFieldFor(res *vtu.Result, kind string) ([]float64, string, string, error) {
	switch kind {
	case resultFieldDisplacement:
		vals, comps, ok := res.Field("displacement")
		if !ok || comps != 3 {
			return nil, "", "", fmt.Errorf("elmer: VTU has no 3-component %q field", "displacement")
		}
		return magnitudes(vals), "displacement", "m", nil
	case resultFieldTemperature:
		return scalarVTUField(res, "temperature", "temperature", "K")
	case resultFieldPotential:
		return scalarVTUField(res, "potential", "electric potential", "V")
	default:
		return scalarVTUField(res, "vonmises", "von Mises stress", "Pa")
	}
}

func scalarVTUField(res *vtu.Result, vtuName, label, unit string) ([]float64, string, string, error) {
	vals, comps, ok := res.Field(vtuName)
	if !ok || comps != 1 {
		return nil, "", "", fmt.Errorf("elmer: VTU has no scalar %q field", vtuName)
	}
	return vals, label, unit, nil
}

func magnitudes(vals []float64) []float64 {
	out := make([]float64, len(vals)/3)
	for i := range out {
		x, y, z := vals[3*i], vals[3*i+1], vals[3*i+2]
		out[i] = math.Sqrt(x*x + y*y + z*z)
	}
	return out
}

// scaleFieldForDisplay converts SI VTU scalars into engineering units and picks the
// built-in perceptual colormap (ColormapPlasma for thermal, ColormapCoolWarm for signed
// potential, ColormapViridis for stress/displacement).
func scaleFieldForDisplay(kind string, siVals []float64) ([]float64, string, string, string) {
	switch kind {
	case resultFieldTemperature:
		return append([]float64(nil), siVals...), "Temperature", "K", types.ColormapPlasma
	case resultFieldPotential:
		return append([]float64(nil), siVals...), "Electric Potential", "V", types.ColormapCoolWarm
	case resultFieldDisplacement:
		return scaleScalars(siVals, MToMM), "Displacement Magnitude", "mm", types.ColormapViridis
	default:
		return scaleScalars(siVals, PaToMPa), "Von Mises Stress", "MPa", types.ColormapViridis
	}
}

func scaleScalars(in []float64, fn func(float64) float64) []float64 {
	out := make([]float64, len(in))
	for i, v := range in {
		out[i] = fn(v)
	}
	return out
}

func (e *Engine) renderResult(mesh *TetMesh, res *vtu.Result, kind string) (StudyResult, error) {
	siValues, _, _, err := resultFieldFor(res, kind)
	if err != nil {
		return StudyResult{}, err
	}
	coords, indices, siScalars, err := surfaceRenderData(mesh, res, siValues)
	if err != nil {
		return StudyResult{}, err
	}
	scalars, title, unit, colormap := scaleFieldForDisplay(kind, siScalars)
	lo, hi := minMaxSlice(scalars)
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
	ptIdx, err := pointIndexForNodes(mesh, res.Points)
	if err != nil {
		return nil, nil, nil, err
	}
	byID := mesh.nodeByID()
	slot := make(map[int]int)
	var coords, scalars []float64
	var indices []int
	for _, bf := range mesh.Surface {
		for _, nid := range bf.Corners {
			if _, ok := slot[nid]; !ok {
				v, err := pointValue(values, ptIdx, nid)
				if err != nil {
					return nil, nil, nil, err
				}
				slot[nid] = len(coords) / 3
				n := byID[nid]
				coords = append(coords, n.X/modelUnitM, n.Y/modelUnitM, n.Z/modelUnitM)
				scalars = append(scalars, v)
			}
			indices = append(indices, slot[nid])
		}
	}
	return coords, indices, scalars, nil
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
	idx := make(map[int]int, len(sorted))
	for i, n := range sorted {
		pi, ok := findMatchingPoint(n, points, buckets, eps)
		if !ok {
			return nil, fmt.Errorf(
				"elmer: VTU point order does not match the mesh's node order and no matching "+
					"VTU point was found for node index %d (id %d) at (%.9g, %.9g, %.9g) within tolerance %.3g",
				i, n.ID, n.X, n.Y, n.Z, eps)
		}
		idx[n.ID] = pi
	}
	return idx, nil
}

func findMatchingPoint(n Node, points [][3]float64, buckets map[coordBucket][]int, eps float64) (int, bool) {
	base := quantizeCoord([3]float64{n.X, n.Y, n.Z}, eps)
	for dx := int64(-1); dx <= 1; dx++ {
		for dy := int64(-1); dy <= 1; dy++ {
			for dz := int64(-1); dz <= 1; dz++ {
				k := coordBucket{base[0] + dx, base[1] + dy, base[2] + dz}
				for _, pi := range buckets[k] {
					if coordsClose(points[pi], n, eps) {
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
