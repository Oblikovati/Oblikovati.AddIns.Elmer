// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"math"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
	"oblikovati.org/elmer/elmer/femmodel"
)

const (
	supportsClientID = "elmer.supports"
	loadsClientID    = "elmer.loads"
)

var (
	supportColor = []float32{0.20, 0.70, 1.0, 1.0}
	loadColor    = []float32{1.0, 0.25, 0.12, 1.0}
)

const maxConstraintGlyphs = 24

// renderConstraints draws 3D support/load symbols using explicit BoundaryObjects when
// present (falling back to faces[0]=support, faces[1:]=load in template mode), clearing
// stale overlay groups before redrawing.
func (e *Engine) renderConstraints(mesh *TetMesh, groups *FaceGroups, faces []string, load femmodel.LoadDefaults) error {
	return e.renderConstraintsExplicit(mesh, groups, faces, load, e.explicitBoundaries())
}

func (e *Engine) renderConstraintsExplicit(
	mesh *TetMesh, groups *FaceGroups, faces []string, load femmodel.LoadDefaults, explicit []femmodel.BoundaryObject,
) error {
	if len(faces) == 0 {
		return nil
	}
	index := mesh.nodeByID()
	length := glyphScale(mesh)
	active := activeExplicitBoundaries(explicit)
	if len(active) > 0 {
		return e.drawExplicitConstraintGlyphs(groups, active, index, length)
	}
	if err := e.drawSupports(groups.Nodes[faces[0]], index, length); err != nil {
		return err
	}
	return e.drawLoads(groups, faces[1:], load, index, length)
}

func (e *Engine) drawExplicitConstraintGlyphs(
	groups *FaceGroups, bcs []femmodel.BoundaryObject, index map[int]Node, length float64,
) error {
	supMesh := &glyphMesh{}
	loadMesh := &glyphMesh{}
	half := length * 0.16
	for _, bc := range bcs {
		appendBCGlyphs(supMesh, loadMesh, groups, bc, index, half, length)
	}
	if err := e.pushOrClearGlyphs(supportsClientID, supMesh, supportColor, types.OverlayRoleSupport); err != nil {
		return err
	}
	return e.pushOrClearGlyphs(loadsClientID, loadMesh, loadColor, types.OverlayRoleLoad)
}

func appendBCGlyphs(
	supMesh, loadMesh *glyphMesh, groups *FaceGroups, bc femmodel.BoundaryObject,
	index map[int]Node, half, length float64,
) {
	isSupport := bc.Kind == "fixed" || bc.Kind == "displacement" || bc.Kind == "roller" ||
		bc.Kind == "spring" || bc.Kind == "ground" || bc.Kind == "temperature" || bc.Kind == "potential"
	for _, ref := range bc.FaceRefs {
		key := decodeOrRawFaceKey(ref)
		nodes := sampleNodes(groups.Nodes[key], maxConstraintGlyphs)
		if isSupport {
			for _, nid := range nodes {
				supMesh.cube(modelPoint(index[nid]), half)
			}
			continue
		}
		dir := explicitBCDirection(bc, groups.Normals[key])
		for _, nid := range nodes {
			loadMesh.arrow(modelPoint(index[nid]), dir, length)
		}
	}
}

func explicitBCDirection(bc femmodel.BoundaryObject, outwardNormal [3]float64) [3]float64 {
	if bc.Kind == "pressure" {
		if bc.Reversed {
			return outwardNormal
		}
		return scale(outwardNormal, -1)
	}
	if bc.ForceDir != [3]float64{} {
		return normalize(bc.ForceDir)
	}
	return [3]float64{0, 0, -1}
}

func (e *Engine) drawSupports(nodes []int, index map[int]Node, length float64) error {
	return e.drawCubes(supportsClientID, supportColor, types.OverlayRoleSupport, nodes, index, length)
}

func (e *Engine) drawCubes(clientID string, color []float32, role types.OverlayColorRole, nodes []int, index map[int]Node, length float64) error {
	g := &glyphMesh{}
	half := length * 0.16
	for _, nid := range sampleNodes(nodes, maxConstraintGlyphs) {
		g.cube(modelPoint(index[nid]), half)
	}
	return e.pushOrClearGlyphs(clientID, g, color, role)
}

func (e *Engine) drawLoads(groups *FaceGroups, faces []string, load femmodel.LoadDefaults, index map[int]Node, length float64) error {
	g := &glyphMesh{}
	for _, key := range faces {
		dir := loadDirection(load, groups.Normals[key])
		for _, nid := range sampleNodes(groups.Nodes[key], maxConstraintGlyphs) {
			g.arrow(modelPoint(index[nid]), dir, length)
		}
	}
	return e.pushOrClearGlyphs(loadsClientID, g, loadColor, types.OverlayRoleLoad)
}

func loadDirection(load femmodel.LoadDefaults, outwardNormal [3]float64) [3]float64 {
	if load.LoadType == "pressure" {
		return scale(outwardNormal, -1)
	}
	return [3]float64{0, 0, -1}
}

func (e *Engine) pushOrClearGlyphs(clientID string, g *glyphMesh, color []float32, role types.OverlayColorRole) error {
	if len(g.idx) == 0 {
		_ = e.api.Graphics().Delete(clientID)
		return nil
	}
	_, err := e.api.Graphics().Set(onTopGroup(clientID, wire.GraphicsPrimitive{
		Kind:        string(types.GraphicsTriangles),
		Coordinates: g.coords,
		Indices:     g.idx,
		Normals:     g.normals,
		Color:       color,
		ColorRole:   role,
	}))
	return err
}

func onTopGroup(clientID string, p wire.GraphicsPrimitive) wire.SetClientGraphicsArgs {
	p.OnTop = true
	p.DepthPriority = 10
	return wire.SetClientGraphicsArgs{
		ClientId: clientID,
		Lane:     string(types.GraphicsLanePersistent),
		Nodes:    []wire.GraphicsNode{{Primitives: []wire.GraphicsPrimitive{p}}},
	}
}

func anyPerpendicular(d [3]float64) [3]float64 {
	axis := [3]float64{1, 0, 0}
	if math.Abs(d[0]) > 0.9 {
		axis = [3]float64{0, 1, 0}
	}
	return normalize(cross(d, axis))
}

func modelPoint(n Node) [3]float64 {
	return [3]float64{n.X / modelUnitM, n.Y / modelUnitM, n.Z / modelUnitM}
}

func glyphScale(mesh *TetMesh) float64 {
	lo, hi := meshBounds(mesh)
	diag := math.Sqrt((hi[0]-lo[0])*(hi[0]-lo[0]) + (hi[1]-lo[1])*(hi[1]-lo[1]) + (hi[2]-lo[2])*(hi[2]-lo[2]))
	return (diag / modelUnitM) * 0.14
}

func meshBounds(mesh *TetMesh) ([3]float64, [3]float64) {
	lo := [3]float64{math.Inf(1), math.Inf(1), math.Inf(1)}
	hi := [3]float64{math.Inf(-1), math.Inf(-1), math.Inf(-1)}
	for _, n := range mesh.Nodes {
		for k, c := range [3]float64{n.X, n.Y, n.Z} {
			lo[k] = math.Min(lo[k], c)
			hi[k] = math.Max(hi[k], c)
		}
	}
	return lo, hi
}

func sampleNodes(nodes []int, limit int) []int {
	if len(nodes) <= limit {
		return nodes
	}
	step := float64(len(nodes)) / float64(limit)
	out := make([]int, 0, limit)
	for i := 0; i < limit; i++ {
		out = append(out, nodes[int(float64(i)*step)])
	}
	return out
}
