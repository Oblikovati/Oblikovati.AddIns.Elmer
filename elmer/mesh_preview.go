// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"fmt"
	"os"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
)

const meshPreviewClientID = "elmer.mesh.preview"

var meshPreviewColor = []float32{0.35, 0.72, 0.96, 0.88}

// PreviewMeshOnHost meshes all solid bodies with Gmsh (honoring mesh size and order) and
// draws the real FEA surface wireframe in the viewport, returning the element count. Falls
// back to host surface facets when Gmsh is unavailable.
//
// Example:
//
//	count, err := eng.PreviewMeshOnHost()
func (e *Engine) PreviewMeshOnHost() (int, error) {
	solids, err := e.solidBodies()
	if err != nil {
		return 0, err
	}
	coords, edges, count, err := e.previewWireframe(solids)
	if err != nil {
		return 0, err
	}
	if _, err := e.api.Graphics().AddLines(meshPreviewClientID, coords, edges, meshPreviewColor); err != nil {
		return 0, fmt.Errorf("elmer: render mesh preview: %w", err)
	}
	msg := fmt.Sprintf("Elmer mesh preview: %d elements rendered.", count)
	e.appendMonitorLines(false, wire.LogLineSpec{Text: msg, Severity: types.SeverityInfo})
	e.reportStatus(msg)
	return count, nil
}

func (e *Engine) previewWireframe(solids []wire.BodyInfo) ([]float64, []int, int, error) {
	if coords, edges, count, err := e.gmshPreviewWireframe(solids); err == nil {
		return coords, edges, count, nil
	}
	return e.facetPreviewWireframe(solids)
}

func (e *Engine) gmshPreviewWireframe(solids []wire.BodyInfo) ([]float64, []int, int, error) {
	dir, err := os.MkdirTemp("", "elmer-preview-")
	if err != nil {
		return nil, nil, 0, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	mesh, err := e.meshSolidBodies(e.study(), solids, dir)
	if err != nil {
		return nil, nil, 0, err
	}
	coords, edges := tetMeshWireframe(mesh)
	return coords, edges, len(mesh.Elements), nil
}

func (e *Engine) facetPreviewWireframe(solids []wire.BodyInfo) ([]float64, []int, int, error) {
	var coords []float64
	var edges []int
	totalTris := 0
	for _, b := range solids {
		surf, err := e.pullSurface(b.Index)
		if err != nil {
			return nil, nil, 0, err
		}
		base := len(coords) / 3
		for _, v := range surf.Verts {
			coords = append(coords, v[0]/modelUnitM, v[1]/modelUnitM, v[2]/modelUnitM)
		}
		triIdx := make([]int, 0, len(surf.Tris)*3)
		for _, t := range surf.Tris {
			triIdx = append(triIdx, t[0], t[1], t[2])
		}
		edges = append(edges, extractWireframeEdges(triIdx, base)...)
		totalTris += len(surf.Tris)
	}
	return coords, edges, totalTris, nil
}

func tetMeshWireframe(mesh *TetMesh) ([]float64, []int) {
	idToPos := make(map[int]int, len(mesh.Nodes))
	coords := make([]float64, 0, len(mesh.Nodes)*3)
	for _, n := range mesh.Nodes {
		idToPos[n.ID] = len(coords) / 3
		coords = append(coords, n.X/modelUnitM, n.Y/modelUnitM, n.Z/modelUnitM)
	}
	triIdx := make([]int, 0, len(mesh.Surface)*3)
	for _, bf := range mesh.Surface {
		triIdx = append(triIdx, idToPos[bf.Corners[0]], idToPos[bf.Corners[1]], idToPos[bf.Corners[2]])
	}
	return coords, extractWireframeEdges(triIdx, 0)
}

func extractWireframeEdges(triIdx []int, base int) []int {
	seen := make(map[[2]int]bool, len(triIdx))
	edges := make([]int, 0, len(triIdx)*2)
	for i := 0; i+2 < len(triIdx); i += 3 {
		a, b, c := triIdx[i]+base, triIdx[i+1]+base, triIdx[i+2]+base
		for _, e := range [3][2]int{edgeKey(a, b), edgeKey(b, c), edgeKey(c, a)} {
			if !seen[e] {
				seen[e] = true
				edges = append(edges, e[0], e[1])
			}
		}
	}
	return edges
}
