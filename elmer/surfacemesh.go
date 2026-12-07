// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"bufio"
	"fmt"
	"io"
	"math"
)

// SurfaceMesh is an indexed triangle surface: welded vertices and triangles referencing
// them by 0-based index. This is the watertight input handed to the volume mesher.
type SurfaceMesh struct {
	Verts [][3]float64
	Tris  [][3]int
}

const weldEpsilonFraction = 1e-6

// weldSurface merges coincident vertices of a raw triangle soup (flat coordinate triples
// + flat triangle-index triples) into an indexed SurfaceMesh using 27-cell neighborhood
// Euclidean distance matching.
func weldSurface(coords []float64, indices []int) (*SurfaceMesh, error) {
	if len(coords)%3 != 0 {
		return nil, fmt.Errorf("surface coords length %d is not a multiple of 3", len(coords))
	}
	if len(indices)%3 != 0 {
		return nil, fmt.Errorf("surface index length %d is not a multiple of 3", len(indices))
	}
	eps := weldEpsilon(coords)
	mesh := &SurfaceMesh{}
	buckets := make(map[[3]int64][]int, len(coords)/3)
	src := make([]int, len(coords)/3)
	for i := range src {
		v := [3]float64{coords[3*i], coords[3*i+1], coords[3*i+2]}
		src[i] = mesh.intern(v, eps, buckets)
	}
	for t := 0; t < len(indices)/3; t++ {
		tri, err := addWeldedTri(src, indices[3*t], indices[3*t+1], indices[3*t+2])
		if err != nil {
			return nil, err
		}
		if tri != nil {
			mesh.Tris = append(mesh.Tris, *tri)
		}
	}
	return mesh, nil
}

func addWeldedTri(src []int, a, b, c int) (*[3]int, error) {
	n := len(src)
	if a < 0 || a >= n || b < 0 || b >= n || c < 0 || c >= n {
		return nil, fmt.Errorf("surface triangle index (%d,%d,%d) out of range [0,%d)", a, b, c, n)
	}
	tri := [3]int{src[a], src[b], src[c]}
	if tri[0] == tri[1] || tri[1] == tri[2] || tri[0] == tri[2] {
		return nil, nil
	}
	return &tri, nil
}

func (m *SurfaceMesh) intern(v [3]float64, eps float64, buckets map[[3]int64][]int) int {
	cell := floorCell(v, eps)
	eps2 := eps * eps
	if idx, ok := m.findNearby(v, cell, eps2, buckets); ok {
		return idx
	}
	idx := len(m.Verts)
	m.Verts = append(m.Verts, v)
	buckets[cell] = append(buckets[cell], idx)
	return idx
}

func (m *SurfaceMesh) findNearby(v [3]float64, cell [3]int64, eps2 float64, buckets map[[3]int64][]int) (int, bool) {
	for dx := int64(-1); dx <= 1; dx++ {
		for dy := int64(-1); dy <= 1; dy++ {
			for dz := int64(-1); dz <= 1; dz++ {
				k := [3]int64{cell[0] + dx, cell[1] + dy, cell[2] + dz}
				for _, idx := range buckets[k] {
					if distSq(m.Verts[idx], v) <= eps2 {
						return idx, true
					}
				}
			}
		}
	}
	return 0, false
}

func floorCell(v [3]float64, eps float64) [3]int64 {
	return [3]int64{
		int64(math.Floor(v[0] / eps)),
		int64(math.Floor(v[1] / eps)),
		int64(math.Floor(v[2] / eps)),
	}
}

func distSq(a, b [3]float64) float64 {
	dx, dy, dz := a[0]-b[0], a[1]-b[1], a[2]-b[2]
	return dx*dx + dy*dy + dz*dz
}

func weldEpsilon(coords []float64) float64 {
	if len(coords) == 0 {
		return 1e-9
	}
	lo := [3]float64{coords[0], coords[1], coords[2]}
	hi := lo
	for i := 0; i < len(coords)/3; i++ {
		for k := 0; k < 3; k++ {
			c := coords[3*i+k]
			lo[k] = math.Min(lo[k], c)
			hi[k] = math.Max(hi[k], c)
		}
	}
	diag := math.Sqrt(distSq(lo, hi))
	if diag == 0 {
		return 1e-9
	}
	return diag * weldEpsilonFraction
}

func (m *SurfaceMesh) openEdges() int {
	count := make(map[[2]int]int, len(m.Tris)*3)
	for _, t := range m.Tris {
		count[edgeKey(t[0], t[1])]++
		count[edgeKey(t[1], t[2])]++
		count[edgeKey(t[2], t[0])]++
	}
	bad := 0
	for _, c := range count {
		if c != 2 {
			bad++
		}
	}
	return bad
}

func edgeKey(a, b int) [2]int {
	if a < b {
		return [2]int{a, b}
	}
	return [2]int{b, a}
}

func (m *SurfaceMesh) writeSTL(w io.Writer) error {
	bw := bufio.NewWriter(w)
	if _, err := fmt.Fprintln(bw, "solid part"); err != nil {
		return err
	}
	for _, tri := range m.Tris {
		a, b, c := m.Verts[tri[0]], m.Verts[tri[1]], m.Verts[tri[2]]
		n := triNormal(a, b, c)
		fmt.Fprintf(bw, " facet normal %.15g %.15g %.15g\n  outer loop\n", n[0], n[1], n[2])
		for _, v := range [3][3]float64{a, b, c} {
			fmt.Fprintf(bw, "   vertex %.15g %.15g %.15g\n", v[0], v[1], v[2])
		}
		fmt.Fprint(bw, "  endloop\n endfacet\n")
	}
	if _, err := fmt.Fprintln(bw, "endsolid part"); err != nil {
		return err
	}
	return bw.Flush()
}

func triNormal(a, b, c [3]float64) [3]float64 {
	u := [3]float64{b[0] - a[0], b[1] - a[1], b[2] - a[2]}
	v := [3]float64{c[0] - a[0], c[1] - a[1], c[2] - a[2]}
	n := [3]float64{u[1]*v[2] - u[2]*v[1], u[2]*v[0] - u[0]*v[2], u[0]*v[1] - u[1]*v[0]}
	mag := math.Sqrt(n[0]*n[0] + n[1]*n[1] + n[2]*n[2])
	if mag == 0 {
		return [3]float64{}
	}
	return [3]float64{n[0] / mag, n[1] / mag, n[2] / mag}
}

func triArea(a, b, c [3]float64) float64 {
	u := [3]float64{b[0] - a[0], b[1] - a[1], b[2] - a[2]}
	v := [3]float64{c[0] - a[0], c[1] - a[1], c[2] - a[2]}
	nx := u[1]*v[2] - u[2]*v[1]
	ny := u[2]*v[0] - u[0]*v[2]
	nz := u[0]*v[1] - u[1]*v[0]
	return 0.5 * math.Sqrt(nx*nx+ny*ny+nz*nz)
}
