// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"fmt"
	"math"
	"os"
	"path/filepath"

	"oblikovati.org/api/wire"
)

func (e *Engine) solidBodies() ([]wire.BodyInfo, error) {
	list, err := e.api.Body().List()
	if err != nil {
		return nil, fmt.Errorf("elmer: list bodies: %w", err)
	}
	var solids []wire.BodyInfo
	for _, b := range list.Bodies {
		if b.Solid {
			solids = append(solids, b)
		}
	}
	if len(solids) == 0 {
		return nil, fmt.Errorf("elmer: the active part has no solid bodies to analyse")
	}
	return solids, nil
}

func (e *Engine) meshSolidBodies(s StudySettings, solids []wire.BodyInfo, dir string) (*TetMesh, error) {
	vm, err := e.volumeMesher()
	if err != nil {
		return nil, err
	}
	opts := meshOptionsFrom(s)
	if stepMesh, ok := e.tryMeshViaSTEP(vm, opts, len(solids) > 1, dir); ok {
		return stepMesh, nil
	}
	meshes := make([]*TetMesh, 0, len(solids))
	for i, b := range solids {
		m, err := e.meshOneBody(vm, opts, b, filepath.Join(dir, fmt.Sprintf("body%d", i)))
		if err != nil {
			return nil, err
		}
		meshes = append(meshes, m)
	}
	merged := mergeTetMeshes(meshes)
	if len(solids) > 1 {
		weldConformalInterfaces(merged)
	}
	return merged, nil
}

func (e *Engine) volumeMesher() (VolumeMesher, error) {
	e.mu.Lock()
	mesherFn := e.mesher
	timeout := e.meshTimeout
	e.mu.Unlock()
	if mesherFn == nil {
		mesherFn = defaultVolumeMesher
	}
	vm, err := mesherFn()
	if err != nil {
		return nil, err
	}
	if gm, ok := vm.(GmshMesher); ok {
		return gm.WithContext(e.engineContext(), timeout), nil
	}
	return vm, nil
}

func (e *Engine) meshOneBody(vm VolumeMesher, opts MeshOptions, b wire.BodyInfo, bodyDir string) (*TetMesh, error) {
	surface, err := e.pullSurface(b.Index)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(bodyDir, 0o755); err != nil {
		return nil, fmt.Errorf("elmer: create body workdir: %w", err)
	}
	m, err := vm.Mesh(surface, opts, bodyDir)
	if err != nil {
		return nil, fmt.Errorf("elmer: mesh body %d (%s): %w", b.Index, b.Name, err)
	}
	return m, nil
}

// mergeTetMeshes offsets each body mesh's node ids, element ids, and gmsh surface tags so
// the merged mesh has one global numbering, tagging every element with its source body.
func mergeTetMeshes(meshes []*TetMesh) *TetMesh {
	merged := &TetMesh{}
	var nodeOff, elemOff, faceOff int
	for body, m := range meshes {
		maxNode, maxElem, maxFace := mergeOneBody(merged, m, body, nodeOff, elemOff, faceOff)
		nodeOff += maxNode
		elemOff += maxElem
		faceOff += maxFace + 1
	}
	return merged
}

func mergeOneBody(merged, m *TetMesh, body, nodeOff, elemOff, faceOff int) (maxNode, maxElem, maxFace int) {
	for _, n := range m.Nodes {
		merged.Nodes = append(merged.Nodes, Node{ID: n.ID + nodeOff, X: n.X, Y: n.Y, Z: n.Z})
		maxNode = maxInt(maxNode, n.ID)
	}
	for _, el := range m.Elements {
		merged.Elements = append(merged.Elements, TetElement{ID: el.ID + elemOff, Nodes: offsetIDs(el.Nodes, nodeOff), Body: body})
		maxElem = maxInt(maxElem, el.ID)
	}
	for _, bf := range m.Surface {
		merged.Surface = append(merged.Surface, BoundaryFacet{
			Nodes:   offsetIDs(bf.Nodes, nodeOff),
			Corners: [3]int{bf.Corners[0] + nodeOff, bf.Corners[1] + nodeOff, bf.Corners[2] + nodeOff},
			Face:    bf.Face + faceOff,
		})
		maxFace = maxInt(maxFace, bf.Face)
	}
	return maxNode, maxElem, maxFace
}

// weldConformalInterfaces merges coincident nodes across distinct bodies within a
// bbox-relative tolerance so touching multi-body meshes share interface DOFs conformally
// for structural, thermal, and electromagnetic field transfer.
func weldConformalInterfaces(m *TetMesh) int {
	if len(m.Nodes) == 0 {
		return 0
	}
	eps := math.Max(bboxDiagonal(m.Nodes)*weldEpsilonFraction, 1e-9)
	remap, kept, mergedCount := buildNodeWeldMap(m.Nodes, eps)
	if mergedCount == 0 {
		return 0
	}
	m.Nodes = kept
	applyNodeRemap(m, remap)
	return mergedCount
}

func buildNodeWeldMap(nodes []Node, eps float64) (map[int]int, []Node, int) {
	eps2 := eps * eps
	buckets := make(map[[3]int64][]int, len(nodes))
	remap := make(map[int]int, len(nodes))
	kept := make([]Node, 0, len(nodes))
	merged := 0
	for _, n := range nodes {
		p := [3]float64{n.X, n.Y, n.Z}
		cell := floorCell(p, eps)
		if canonical, ok := findCanonicalNode(p, cell, eps2, buckets, kept); ok {
			remap[n.ID] = canonical
			merged++
			continue
		}
		remap[n.ID] = n.ID
		buckets[cell] = append(buckets[cell], len(kept))
		kept = append(kept, n)
	}
	return remap, kept, merged
}

func findCanonicalNode(p [3]float64, cell [3]int64, eps2 float64, buckets map[[3]int64][]int, kept []Node) (int, bool) {
	for dx := int64(-1); dx <= 1; dx++ {
		for dy := int64(-1); dy <= 1; dy++ {
			for dz := int64(-1); dz <= 1; dz++ {
				k := [3]int64{cell[0] + dx, cell[1] + dy, cell[2] + dz}
				for _, idx := range buckets[k] {
					kn := kept[idx]
					if distSq([3]float64{kn.X, kn.Y, kn.Z}, p) <= eps2 {
						return kn.ID, true
					}
				}
			}
		}
	}
	return 0, false
}

func applyNodeRemap(m *TetMesh, remap map[int]int) {
	for i := range m.Elements {
		for j, id := range m.Elements[i].Nodes {
			m.Elements[i].Nodes[j] = remap[id]
		}
	}
	for i := range m.Surface {
		for j, id := range m.Surface[i].Nodes {
			m.Surface[i].Nodes[j] = remap[id]
		}
		for j, id := range m.Surface[i].Corners {
			m.Surface[i].Corners[j] = remap[id]
		}
	}
}

func offsetIDs(ids []int, off int) []int {
	out := make([]int, len(ids))
	for i, id := range ids {
		out[i] = id + off
	}
	return out
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
