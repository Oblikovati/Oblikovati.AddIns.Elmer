// SPDX-License-Identifier: GPL-2.0-only

package meshfmt

import (
	"fmt"
	"strings"
)

// Tri2D is one 2D domain triangle (3 nodes -> Elmer type 303, 6 nodes -> type 306).
type Tri2D struct {
	Body  int
	Nodes []int
}

// BoundaryEdge2D is one 2D boundary edge (2 nodes -> Elmer type 202, 3 nodes -> type 203).
type BoundaryEdge2D struct {
	Boundary int
	Parent   int
	Parent2  int
	Nodes    []int
}

// Mesh2D is an in-memory 2D planar or axisymmetric ElmerSolver mesh database.
type Mesh2D struct {
	Nodes [][3]float64
	Tris  []Tri2D
	Edges []BoundaryEdge2D
}

// Write2D emits mesh.header, mesh.nodes, mesh.elements (303/306), and mesh.boundary
// (202/203) into dir for 2D planar (Cartesian 2D) and axisymmetric (Axi Symmetric) solves.
//
// Example:
//
//	err := meshfmt.Write2D(dir, meshfmt.Mesh2D{Nodes: nodes, Tris: tris, Edges: edges})
func Write2D(dir string, m Mesh2D) error {
	elemLines, elemTypes, err := formatTris2D(m.Tris)
	if err != nil {
		return err
	}
	boundLines, boundTypes, err := formatEdges2D(m.Edges)
	if err != nil {
		return err
	}
	files := map[string]string{
		"mesh.header":   formatHeader(len(m.Nodes), len(m.Tris), len(m.Edges), elemTypes, boundTypes),
		"mesh.nodes":    formatNodes(m.Nodes),
		"mesh.elements": strings.Join(elemLines, ""),
		"mesh.boundary": strings.Join(boundLines, ""),
	}
	return writeFiles(dir, files)
}

func formatTris2D(tris []Tri2D) ([]string, []typeCount, error) {
	lines := make([]string, len(tris))
	counts := map[int]int{}
	for i, t := range tris {
		code, err := tri2DTypeCode(len(t.Nodes), i)
		if err != nil {
			return nil, nil, err
		}
		counts[code]++
		lines[i] = formatIndexedLine(i+1, t.Body, code, t.Nodes)
	}
	return lines, sortedTypeCounts(counts), nil
}

func formatEdges2D(edges []BoundaryEdge2D) ([]string, []typeCount, error) {
	lines := make([]string, len(edges))
	counts := map[int]int{}
	for i, e := range edges {
		code, err := edge2DTypeCode(len(e.Nodes), i)
		if err != nil {
			return nil, nil, err
		}
		counts[code]++
		lines[i] = formatBoundaryLine(i+1, e.Boundary, e.Parent, e.Parent2, code, e.Nodes)
	}
	return lines, sortedTypeCounts(counts), nil
}

func tri2DTypeCode(nodeCount, index int) (int, error) {
	switch nodeCount {
	case 3:
		return 303, nil
	case 6:
		return 306, nil
	default:
		return 0, fmt.Errorf("meshfmt: 2D triangle %d has %d node(s), want 3 (linear) or 6 (quadratic)", index+1, nodeCount)
	}
}

func edge2DTypeCode(nodeCount, index int) (int, error) {
	switch nodeCount {
	case 2:
		return 202, nil
	case 3:
		return 203, nil
	default:
		return 0, fmt.Errorf("meshfmt: 2D boundary edge %d has %d node(s), want 2 (linear) or 3 (quadratic)", index+1, nodeCount)
	}
}
