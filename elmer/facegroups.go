// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"fmt"
	"math"
	"sort"

	"oblikovati.org/api/wire"
)

// FaceGroups binds each selected host face (by reference key) to the mesh entities on that
// face: sorted node ids, element-faces, outward unit normal, and surface area (m^2).
type FaceGroups struct {
	Nodes     map[string][]int
	ElemFaces map[string][]ElemFace
	Normals   map[string][3]float64
	Areas     map[string]float64
}

const (
	normalAlignMin     = 0.9
	closedNormalCutoff = 0.25
)

type faceAgg struct {
	id          int
	centroidSum [3]float64
	normalSum   [3]float64
	areaSum     float64
	count       int
	nodes       map[int]bool
	facets      [][3]int
	lo, hi      [3]float64
	hasBBox     bool
}

func (e *Engine) buildFaceGroups(faceKeys []string, mesh *TetMesh, solids []wire.BodyInfo) (*FaceGroups, error) {
	groups := groupBoundaryByFace(mesh)
	faceIndex := faceElemIndex(mesh)
	out := &FaceGroups{
		Nodes:     make(map[string][]int, len(faceKeys)),
		ElemFaces: make(map[string][]ElemFace, len(faceKeys)),
		Normals:   make(map[string][3]float64, len(faceKeys)),
		Areas:     make(map[string]float64, len(faceKeys)),
	}
	for _, key := range faceKeys {
		host, err := e.pullFaceOnAnyBody(key, solids)
		if err != nil {
			return nil, err
		}
		match := matchHostFace(groups, host)
		if match == nil {
			return nil, fmt.Errorf("face %s did not match any mesh surface group", key)
		}
		out.Nodes[key] = match.nodeList()
		out.ElemFaces[key] = resolveElemFaces(match.facets, faceIndex)
		out.Normals[key] = match.normal()
		out.Areas[key] = match.areaSum
	}
	return out, nil
}

func (e *Engine) pullFaceOnAnyBody(key string, solids []wire.BodyInfo) (*SurfaceMesh, error) {
	var lastErr error
	for _, b := range solids {
		host, err := e.pullFaceFacets(b.Index, key)
		if err == nil {
			return host, nil
		}
		lastErr = err
	}
	return nil, fmt.Errorf("face %s not found on any of the %d solid bodies: %w", key, len(solids), lastErr)
}

func groupBoundaryByFace(mesh *TetMesh) map[int]*faceAgg {
	index := mesh.nodeByID()
	groups := map[int]*faceAgg{}
	for _, bf := range mesh.Surface {
		a, b, c := nodeXYZ(index[bf.Corners[0]]), nodeXYZ(index[bf.Corners[1]]), nodeXYZ(index[bf.Corners[2]])
		agg := groups[bf.Face]
		if agg == nil {
			agg = &faceAgg{id: bf.Face, nodes: map[int]bool{}}
			groups[bf.Face] = agg
		}
		agg.accumulateTri(a, b, c, bf.Nodes, bf.Corners)
	}
	return groups
}

func (a *faceAgg) accumulateTri(p0, p1, p2 [3]float64, nodes []int, corners [3]int) {
	area := triArea(p0, p1, p2)
	centroid := [3]float64{(p0[0] + p1[0] + p2[0]) / 3, (p0[1] + p1[1] + p2[1]) / 3, (p0[2] + p1[2] + p2[2]) / 3}
	normal := triNormal(p0, p1, p2)
	w := area
	if w <= 0 {
		w = 1
	}
	for k := 0; k < 3; k++ {
		a.centroidSum[k] += centroid[k] * w
		a.normalSum[k] += normal[k] * w
	}
	a.areaSum += area
	a.count++
	a.expandBBox(p0, p1, p2)
	for _, n := range nodes {
		a.nodes[n] = true
	}
	a.facets = append(a.facets, corners)
}

func (a *faceAgg) expandBBox(pts ...[3]float64) {
	for _, p := range pts {
		if !a.hasBBox {
			a.lo, a.hi, a.hasBBox = p, p, true
			continue
		}
		for k := 0; k < 3; k++ {
			a.lo[k] = math.Min(a.lo[k], p[k])
			a.hi[k] = math.Max(a.hi[k], p[k])
		}
	}
}

func (a *faceAgg) centroid() [3]float64 {
	denom := a.areaSum
	if denom <= 0 {
		denom = float64(max(1, a.count))
	}
	return [3]float64{a.centroidSum[0] / denom, a.centroidSum[1] / denom, a.centroidSum[2] / denom}
}

func (a *faceAgg) normal() [3]float64 { return normalize(a.normalSum) }

func (a *faceAgg) nodeList() []int {
	ids := make([]int, 0, len(a.nodes))
	for n := range a.nodes {
		ids = append(ids, n)
	}
	sort.Ints(ids)
	return ids
}

func matchHostFace(groups map[int]*faceAgg, host *SurfaceMesh) *faceAgg {
	hc, hn, hArea := surfaceCentroidNormalArea(host)
	hMag := vecMag(hn)
	if hMag >= closedNormalCutoff {
		if m := matchFace(groups, hc, normalize(hn)); m != nil {
			return m
		}
		// A planar face (hMag ~= 1) with no aligned mesh normal has no match; only
		// curved faces (hMag < 0.99) fall back to bbox multi-patch matching.
		if hMag >= 0.99 {
			return nil
		}
	}
	return matchClosedOrCurvedFace(groups, host, hArea)
}

func matchFace(groups map[int]*faceAgg, hc, hn [3]float64) *faceAgg {
	ordered := sortedFaceAggs(groups)
	if best := matchWithAlign(ordered, hc, hn, false); best != nil {
		return best
	}
	return matchWithAlign(ordered, hc, hn, true)
}

func matchWithAlign(ordered []*faceAgg, hc, hn [3]float64, allowOpposite bool) *faceAgg {
	var best *faceAgg
	bestDist := math.Inf(1)
	for _, agg := range ordered {
		d := dot(agg.normal(), hn)
		if allowOpposite {
			d = math.Abs(d)
		}
		if d < normalAlignMin {
			continue
		}
		if dist := distance(agg.centroid(), hc); dist < bestDist {
			bestDist, best = dist, agg
		}
	}
	return best
}

// matchClosedOrCurvedFace handles closed 360-degree cylinders/holes (where opposite
// normals cancel to ~0) and curved faces split by Gmsh into multiple surface patches.
func matchClosedOrCurvedFace(groups map[int]*faceAgg, host *SurfaceMesh, hArea float64) *faceAgg {
	hLo, hHi := surfaceBBox(host)
	diag := math.Max(distance(hLo, hHi), 1e-6)
	tol := diag * 0.05
	var matched []*faceAgg
	for _, agg := range sortedFaceAggs(groups) {
		if bboxContains(hLo, hHi, agg.lo, agg.hi, tol) && agg.areaSum <= hArea*1.25+1e-12 {
			matched = append(matched, agg)
		}
	}
	if len(matched) == 0 {
		return nil
	}
	return mergeFaceAggs(matched)
}

func mergeFaceAggs(aggs []*faceAgg) *faceAgg {
	if len(aggs) == 1 {
		return aggs[0]
	}
	out := &faceAgg{id: aggs[0].id, nodes: make(map[int]bool)}
	for _, a := range aggs {
		for k := 0; k < 3; k++ {
			out.centroidSum[k] += a.centroidSum[k]
			out.normalSum[k] += a.normalSum[k]
		}
		out.areaSum += a.areaSum
		out.count += a.count
		out.facets = append(out.facets, a.facets...)
		for n := range a.nodes {
			out.nodes[n] = true
		}
		if a.hasBBox {
			out.expandBBox(a.lo, a.hi)
		}
	}
	return out
}

func sortedFaceAggs(groups map[int]*faceAgg) []*faceAgg {
	keys := make([]int, 0, len(groups))
	for id := range groups {
		keys = append(keys, id)
	}
	sort.Ints(keys)
	out := make([]*faceAgg, len(keys))
	for i, id := range keys {
		out[i] = groups[id]
	}
	return out
}

func surfaceCentroidNormalArea(s *SurfaceMesh) ([3]float64, [3]float64, float64) {
	var cs, ns [3]float64
	var areaSum float64
	for _, tri := range s.Tris {
		a, b, c := s.Verts[tri[0]], s.Verts[tri[1]], s.Verts[tri[2]]
		area := triArea(a, b, c)
		w := area
		if w <= 0 {
			w = 1
		}
		n := triNormal(a, b, c)
		for k := 0; k < 3; k++ {
			cs[k] += ((a[k] + b[k] + c[k]) / 3) * w
			ns[k] += n[k] * w
		}
		areaSum += area
	}
	denom := areaSum
	if denom <= 0 && len(s.Tris) > 0 {
		denom = float64(len(s.Tris))
	}
	if denom > 0 {
		cs = [3]float64{cs[0] / denom, cs[1] / denom, cs[2] / denom}
		ns = [3]float64{ns[0] / denom, ns[1] / denom, ns[2] / denom}
	}
	return cs, ns, areaSum
}

func surfaceBBox(s *SurfaceMesh) ([3]float64, [3]float64) {
	if len(s.Verts) == 0 {
		return [3]float64{}, [3]float64{}
	}
	lo, hi := s.Verts[0], s.Verts[0]
	for _, v := range s.Verts[1:] {
		for k := 0; k < 3; k++ {
			lo[k] = math.Min(lo[k], v[k])
			hi[k] = math.Max(hi[k], v[k])
		}
	}
	return lo, hi
}

func bboxContains(hLo, hHi, aLo, aHi [3]float64, tol float64) bool {
	for k := 0; k < 3; k++ {
		if aLo[k] < hLo[k]-tol || aHi[k] > hHi[k]+tol {
			return false
		}
	}
	return true
}

func nodeXYZ(n Node) [3]float64 { return [3]float64{n.X, n.Y, n.Z} }

func dot(a, b [3]float64) float64 { return a[0]*b[0] + a[1]*b[1] + a[2]*b[2] }

func vecMag(v [3]float64) float64 { return math.Sqrt(dot(v, v)) }

func distance(a, b [3]float64) float64 {
	return math.Sqrt((a[0]-b[0])*(a[0]-b[0]) + (a[1]-b[1])*(a[1]-b[1]) + (a[2]-b[2])*(a[2]-b[2]))
}

func normalize(v [3]float64) [3]float64 {
	mag := vecMag(v)
	if mag == 0 {
		return [3]float64{}
	}
	return [3]float64{v[0] / mag, v[1] / mag, v[2] / mag}
}
