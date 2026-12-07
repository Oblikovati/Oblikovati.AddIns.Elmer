// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const (
	gmshLine2 = 1  // 2-node line (boundary of a 2D linear mesh) -> Elmer type 202
	gmshLine3 = 8  // 3-node line (boundary of a 2D quadratic mesh) -> Elmer type 203
	gmshTri3  = 2  // 3-node triangle -> Elmer type 303
	gmshTri6  = 9  // 6-node triangle -> Elmer type 306
	gmshTet4  = 4  // 4-node linear tetrahedron -> Elmer type 504
	gmshTet10 = 11 // 10-node quadratic tetrahedron -> Elmer type 510
)

// parseMSH reads a gmsh MSH version-2.2 ASCII mesh into a TetMesh. Tetrahedra are
// re-ordered from gmsh's node numbering to the Elmer 504/510 numbering; boundary
// triangles are collected for face-group binding.
func parseMSH(r io.Reader) (*TetMesh, error) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)
	mesh := &TetMesh{}
	for sc.Scan() {
		switch strings.TrimSpace(sc.Text()) {
		case "$Nodes":
			if err := readNodes(sc, mesh); err != nil {
				return nil, err
			}
		case "$Elements":
			if err := readElements(sc, mesh); err != nil {
				return nil, err
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("read msh: %w", err)
	}
	if len(mesh.Nodes) == 0 || len(mesh.Elements) == 0 {
		return nil, fmt.Errorf("msh has no volume mesh (%d nodes, %d tets)", len(mesh.Nodes), len(mesh.Elements))
	}
	return mesh, nil
}

func readNodes(sc *bufio.Scanner, mesh *TetMesh) error {
	count, err := scanCount(sc, "$Nodes")
	if err != nil {
		return err
	}
	mesh.Nodes = make([]Node, 0, count)
	for i := 0; i < count; i++ {
		if !sc.Scan() {
			return fmt.Errorf("msh $Nodes truncated at line %d of %d", i, count)
		}
		node, err := parseNodeLine(i, sc.Text())
		if err != nil {
			return err
		}
		mesh.Nodes = append(mesh.Nodes, node)
	}
	return nil
}

func parseNodeLine(index int, line string) (Node, error) {
	f := strings.Fields(line)
	if len(f) < 4 {
		return Node{}, fmt.Errorf("msh node line %d malformed: %q", index, line)
	}
	id, err := strconv.Atoi(f[0])
	if err != nil {
		return Node{}, fmt.Errorf("msh node line %d invalid id %q: %w", index, f[0], err)
	}
	x, err := strconv.ParseFloat(f[1], 64)
	if err != nil {
		return Node{}, fmt.Errorf("msh node line %d invalid x %q: %w", index, f[1], err)
	}
	y, err := strconv.ParseFloat(f[2], 64)
	if err != nil {
		return Node{}, fmt.Errorf("msh node line %d invalid y %q: %w", index, f[2], err)
	}
	z, err := strconv.ParseFloat(f[3], 64)
	if err != nil {
		return Node{}, fmt.Errorf("msh node line %d invalid z %q: %w", index, f[3], err)
	}
	return Node{ID: id, X: x, Y: y, Z: z}, nil
}

func readElements(sc *bufio.Scanner, mesh *TetMesh) error {
	count, err := scanCount(sc, "$Elements")
	if err != nil {
		return err
	}
	for i := 0; i < count; i++ {
		if !sc.Scan() {
			return fmt.Errorf("msh $Elements truncated at line %d of %d", i, count)
		}
		nums, err := parseInts(sc.Text())
		if err != nil || len(nums) < 3 {
			return fmt.Errorf("msh element line %d malformed: %q", i, sc.Text())
		}
		if err := addElement(mesh, i, nums); err != nil {
			return err
		}
	}
	return nil
}

func addElement(mesh *TetMesh, index int, nums []int) error {
	id, etype, ntags := nums[0], nums[1], nums[2]
	if ntags < 0 || 3+ntags > len(nums) {
		return fmt.Errorf("msh element line %d invalid tag count %d for %d tokens", index, ntags, len(nums))
	}
	nodes := nums[3+ntags:]
	switch etype {
	case gmshTet10:
		if len(nodes) != 10 {
			return fmt.Errorf("msh tet10 element %d has %d nodes, want 10", id, len(nodes))
		}
		mesh.Elements = append(mesh.Elements, TetElement{ID: id, Nodes: gmshTet10ToElmerOrder(nodes), Body: bodyTag(nums, ntags)})
	case gmshTet4:
		if len(nodes) != 4 {
			return fmt.Errorf("msh tet4 element %d has %d nodes, want 4", id, len(nodes))
		}
		mesh.Elements = append(mesh.Elements, TetElement{ID: id, Nodes: append([]int(nil), nodes...), Body: bodyTag(nums, ntags)})
	case gmshTri6, gmshTri3:
		if len(nodes) >= 3 {
			mesh.Surface = append(mesh.Surface, BoundaryFacet{
				Nodes:   append([]int(nil), nodes...),
				Corners: [3]int{nodes[0], nodes[1], nodes[2]},
				Face:    elementaryTag(nums, ntags),
			})
		}
	}
	return nil
}

func bodyTag(nums []int, ntags int) int {
	if ntags >= 2 && nums[4] > 0 {
		return nums[4] - 1
	}
	return 0
}

func elementaryTag(nums []int, ntags int) int {
	switch {
	case ntags >= 2:
		return nums[4]
	case ntags == 1:
		return nums[3]
	default:
		return 0
	}
}

func gmshTet10ToElmerOrder(g []int) []int {
	if len(g) != 10 {
		return append([]int(nil), g...)
	}
	c := append([]int(nil), g...)
	c[8], c[9] = g[9], g[8]
	return c
}

func scanCount(sc *bufio.Scanner, block string) (int, error) {
	if !sc.Scan() {
		return 0, fmt.Errorf("msh: %s block truncated before count", block)
	}
	n, err := strconv.Atoi(strings.TrimSpace(sc.Text()))
	if err != nil || n < 0 {
		return 0, fmt.Errorf("msh: %s count %q invalid", block, sc.Text())
	}
	return n, nil
}

func parseInts(line string) ([]int, error) {
	f := strings.Fields(line)
	out := make([]int, len(f))
	for i, s := range f {
		v, err := strconv.Atoi(s)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}
