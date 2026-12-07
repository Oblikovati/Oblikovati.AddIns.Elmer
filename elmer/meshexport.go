// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"fmt"
	"sort"

	"oblikovati.org/elmer/elmer/meshfmt"
)

// BoundFace is one resolved constraint face: the host FaceKey it was picked from.
type BoundFace struct {
	Key string
}

var tetFaceMidsides = [4][3]int{
	{4, 5, 6}, // P1 (corners 1,2,3): mid(1,2) mid(2,3) mid(3,1)
	{7, 8, 4}, // P2 (corners 1,4,2): mid(1,4) mid(4,2) mid(2,1)
	{8, 9, 5}, // P3 (corners 2,4,3): mid(2,4) mid(4,3) mid(3,2)
	{9, 7, 6}, // P4 (corners 3,4,1): mid(3,4) mid(4,1) mid(1,3)
}

// exportMesh converts a TetMesh + FaceGroups into a meshfmt.Mesh plus the deterministic
// faceKey -> 1-based boundary-id mapping.
func exportMesh(m *TetMesh, groups *FaceGroups, bound []BoundFace) (meshfmt.Mesh, map[string]int, error) {
	return exportMeshWithOptions(m, groups, bound, false)
}

// exportMeshWithOptions extends exportMesh with optional unassigned exterior boundary
// emission (assigned boundary ID len(bound)+1) for Default BC / Save Geometry Ids / radiation.
func exportMeshWithOptions(m *TetMesh, groups *FaceGroups, bound []BoundFace, includeUnassignedExterior bool) (meshfmt.Mesh, map[string]int, error) {
	nodes, nodeIndex := exportNodes(m)
	tets, elemIndex, err := exportTets(m, nodeIndex)
	if err != nil {
		return meshfmt.Mesh{}, nil, err
	}
	deduped := dedupeBoundFaces(bound)
	boundaryIDs := assignBoundaryIDs(deduped)
	elems := elementsByID(m)
	boundary, boundTriKeys, err := exportBoundary(deduped, boundaryIDs, groups, elems, elemIndex, nodeIndex)
	if err != nil {
		return meshfmt.Mesh{}, nil, err
	}
	if includeUnassignedExterior {
		extra, err := exportUnassignedExterior(m, boundTriKeys, len(deduped)+1, elems, elemIndex, nodeIndex)
		if err != nil {
			return meshfmt.Mesh{}, nil, err
		}
		boundary = append(boundary, extra...)
	}
	return meshfmt.Mesh{Nodes: nodes, Tets: tets, Boundary: boundary}, boundaryIDs, nil
}

func dedupeBoundFaces(bound []BoundFace) []BoundFace {
	seen := make(map[string]bool, len(bound))
	out := make([]BoundFace, 0, len(bound))
	for _, bf := range bound {
		if !seen[bf.Key] {
			seen[bf.Key] = true
			out = append(out, bf)
		}
	}
	return out
}

func exportNodes(m *TetMesh) ([][3]float64, map[int]int) {
	sorted := sortNodesByID(m.Nodes)
	nodes := make([][3]float64, len(sorted))
	index := make(map[int]int, len(sorted))
	for i, n := range sorted {
		nodes[i] = [3]float64{n.X, n.Y, n.Z}
		index[n.ID] = i + 1
	}
	return nodes, index
}

func sortNodesByID(nodes []Node) []Node {
	sorted := append([]Node(nil), nodes...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	return sorted
}

func exportTets(m *TetMesh, nodeIndex map[int]int) ([]meshfmt.Tet, map[int]int, error) {
	sorted := append([]TetElement(nil), m.Elements...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	tets := make([]meshfmt.Tet, len(sorted))
	index := make(map[int]int, len(sorted))
	for i, e := range sorted {
		remapped, err := remapNodes(e.Nodes, nodeIndex)
		if err != nil {
			return nil, nil, fmt.Errorf("exportMesh: element %d: %w", e.ID, err)
		}
		tets[i] = meshfmt.Tet{Body: e.Body + 1, Nodes: remapped}
		index[e.ID] = i + 1
	}
	return tets, index, nil
}

func elementsByID(m *TetMesh) map[int]TetElement {
	index := make(map[int]TetElement, len(m.Elements))
	for _, e := range m.Elements {
		index[e.ID] = e
	}
	return index
}

func assignBoundaryIDs(bound []BoundFace) map[string]int {
	ids := make(map[string]int, len(bound))
	for i, b := range bound {
		ids[b.Key] = i + 1
	}
	return ids
}

func exportBoundary(
	bound []BoundFace, ids map[string]int, groups *FaceGroups,
	elems map[int]TetElement, elemIndex, nodeIndex map[int]int,
) ([]meshfmt.BoundaryFace, map[[3]int]bool, error) {
	var out []meshfmt.BoundaryFace
	seenTris := make(map[[3]int]bool)
	for _, bf := range bound {
		faces, ok := groups.ElemFaces[bf.Key]
		if !ok {
			return nil, nil, fmt.Errorf("exportMesh: bound face %q has no matching group in FaceGroups (buildFaceGroups did not bind it)", bf.Key)
		}
		rows, err := exportBoundaryFaces(faces, ids[bf.Key], elems, elemIndex, nodeIndex, seenTris)
		if err != nil {
			return nil, nil, fmt.Errorf("exportMesh: face %q: %w", bf.Key, err)
		}
		out = append(out, rows...)
	}
	return out, seenTris, nil
}

func exportBoundaryFaces(
	faces []ElemFace, boundaryID int, elems map[int]TetElement, elemIndex, nodeIndex map[int]int, seenTris map[[3]int]bool,
) ([]meshfmt.BoundaryFace, error) {
	out := make([]meshfmt.BoundaryFace, 0, len(faces))
	for _, ef := range faces {
		el, ok := elems[ef.Elem]
		if !ok {
			return nil, fmt.Errorf("element %d not found in the mesh", ef.Elem)
		}
		parent1, ok := elemIndex[ef.Elem]
		if !ok {
			return nil, fmt.Errorf("element %d missing from element index", ef.Elem)
		}
		rawNodes := faceNodes(el, ef.Face)
		remapped, err := remapNodes(rawNodes, nodeIndex)
		if err != nil {
			return nil, err
		}
		if seenTris != nil {
			seenTris[sortedTriple(rawNodes[0], rawNodes[1], rawNodes[2])] = true
		}
		out = append(out, meshfmt.BoundaryFace{
			Boundary: boundaryID,
			Parent:   parent1,
			Parent2:  elemIndex[ef.Parent2Elem],
			Nodes:    remapped,
		})
	}
	return out, nil
}

func exportUnassignedExterior(
	m *TetMesh, boundTris map[[3]int]bool, defaultBID int,
	elems map[int]TetElement, elemIndex, nodeIndex map[int]int,
) ([]meshfmt.BoundaryFace, error) {
	fIndex := faceElemIndex(m)
	var extra []ElemFace
	for _, bf := range m.Surface {
		key := sortedTriple(bf.Corners[0], bf.Corners[1], bf.Corners[2])
		if boundTris[key] {
			continue
		}
		if ef, ok := fIndex[key]; ok && ef.Parent2Elem == 0 {
			boundTris[key] = true
			extra = append(extra, ef)
		}
	}
	return exportBoundaryFaces(extra, defaultBID, elems, elemIndex, nodeIndex, nil)
}

func faceNodes(el TetElement, face int) []int {
	corners := tetFaceCorners[face-1]
	out := []int{el.Nodes[corners[0]], el.Nodes[corners[1]], el.Nodes[corners[2]]}
	if !el.IsQuadratic() {
		return out
	}
	mids := tetFaceMidsides[face-1]
	return append(out, el.Nodes[mids[0]], el.Nodes[mids[1]], el.Nodes[mids[2]])
}

func remapNodes(ids []int, index map[int]int) ([]int, error) {
	out := make([]int, len(ids))
	for i, id := range ids {
		mapped, ok := index[id]
		if !ok {
			return nil, fmt.Errorf("node %d not found in mesh node index", id)
		}
		out[i] = mapped
	}
	return out, nil
}
