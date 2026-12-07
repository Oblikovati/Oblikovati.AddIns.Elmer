// SPDX-License-Identifier: GPL-2.0-only

package elmer

import "sort"

// ElemFace identifies one face of a tetrahedral element by the Elmer/Abaqus face
// number (1..4, P1..P4). Parent2Elem is non-zero when the face is an internal interface
// shared with a second element (typically belonging to another body).
type ElemFace struct {
	Elem        int
	Face        int
	Parent2Elem int
}

var tetFaceCorners = [4][3]int{
	{0, 1, 2}, // P1
	{0, 3, 1}, // P2
	{1, 3, 2}, // P3
	{2, 3, 0}, // P4
}

// faceElemIndex maps each sorted corner-node triple of every tetrahedron face to its
// primary element-face, recording Parent2Elem when two elements share an internal face.
func faceElemIndex(mesh *TetMesh) map[[3]int]ElemFace {
	index := make(map[[3]int]ElemFace, len(mesh.Elements)*4)
	for _, el := range mesh.Elements {
		if len(el.Nodes) < 4 {
			continue
		}
		for f, corners := range tetFaceCorners {
			key := sortedTriple(el.Nodes[corners[0]], el.Nodes[corners[1]], el.Nodes[corners[2]])
			if existing, ok := index[key]; ok {
				existing.Parent2Elem = el.ID
				index[key] = existing
				continue
			}
			index[key] = ElemFace{Elem: el.ID, Face: f + 1}
		}
	}
	return index
}

func resolveElemFaces(facets [][3]int, index map[[3]int]ElemFace) []ElemFace {
	out := make([]ElemFace, 0, len(facets))
	for _, corners := range facets {
		if ef, ok := index[sortedTriple(corners[0], corners[1], corners[2])]; ok {
			out = append(out, ef)
		}
	}
	return out
}

func sortedTriple(a, b, c int) [3]int {
	t := [3]int{a, b, c}
	sort.Ints(t[:])
	return t
}
