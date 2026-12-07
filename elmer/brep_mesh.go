// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
)

// gmshSupportsOCC probes `gmsh -info` to detect whether the resolved Gmsh binary was
// compiled with OpenCASCADE (OCC) support for direct STEP/B-rep meshing.
func gmshSupportsOCC(gmshBin string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, gmshBin, "-info").CombinedOutput()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), "OpenCASCADE")
}

// MeshSTEP volume-meshes a STEP B-rep file directly using Gmsh's OpenCASCADE factory,
// preserving exact analytic/NURBS faces (Mesh.SecondOrderLinear = 0) and conformal
// multi-body interfaces via BooleanFragments when multiBody is true.
//
// Example:
//
//	mesh, err := gmsh.MeshSTEP("/tmp/part.step", elmer.MeshOptions{SizeM: 0.005, Order: 2}, true, dir)
func (g GmshMesher) MeshSTEP(stepPath string, opts MeshOptions, multiBody bool, workdir string) (*TetMesh, error) {
	if _, err := os.Stat(stepPath); err != nil {
		return nil, fmt.Errorf("elmer: STEP file %q unreadable: %w", stepPath, err)
	}
	geoPath := filepath.Join(workdir, "part_occ.geo")
	sizeMM := opts.SizeM / mmToMScale
	if err := writeFile(geoPath, func(f *os.File) error {
		return writeStepGeo(f, filepath.Base(stepPath), sizeMM, opts.Order, multiBody)
	}); err != nil {
		return nil, err
	}
	mshPath := filepath.Join(workdir, "part_occ.msh")
	if err := runGmshContext(g.ctx, g.timeout, g.bin, geoPath, mshPath); err != nil {
		return nil, err
	}
	mesh, err := readMSHFile(mshPath)
	if err != nil {
		return nil, err
	}
	scaleMeshMMToM(mesh)
	return mesh, nil
}

// writeStepGeo emits an OpenCASCADE Gmsh script that imports stepName (STEP coordinates
// are in mm), optionally fuses touching solids conformally with BooleanFragments, and
// curves quadratic mid-edge nodes directly onto the B-rep surfaces.
func writeStepGeo(f *os.File, stepName string, sizeMM float64, order int, multiBody bool) error {
	threads := max(1, runtime.NumCPU())
	frag := ""
	if multiBody {
		frag = "v() = Volume{:};\nIf (#v() > 1)\n  BooleanFragments{ Volume{:}; Delete; }{}\nEndIf\n"
	}
	hoOpt := ""
	if order >= 2 {
		hoOpt = "Mesh.SecondOrderLinear = 0;\nMesh.HighOrderOptimize = 2;\n"
	}
	sizeLine := ""
	if sizeMM > 0 {
		sizeLine = fmt.Sprintf("Mesh.MeshSizeMax = %.15g;\n", sizeMM)
	}
	_, err := fmt.Fprintf(f, `SetFactory("OpenCASCADE");
Geometry.OCCScaling = 1.0;
ShapeFromFile("%s");
%s%sMesh.MeshSizeMin = 0;
Mesh.ElementOrder = %d;
Mesh.Algorithm3D = 1;
Mesh.Optimize = 1;
Mesh.OptimizeNetgen = 1;
%sGeneral.NumThreads = %d;
`, stepName, frag, sizeLine, order, hoOpt, threads)
	return err
}

func scaleMeshMMToM(m *TetMesh) {
	for i := range m.Nodes {
		m.Nodes[i].X *= mmToMScale
		m.Nodes[i].Y *= mmToMScale
		m.Nodes[i].Z *= mmToMScale
	}
}

// tryMeshViaSTEP attempts to export the active host document as STEP and mesh it directly
// with OpenCASCADE Gmsh. Returns (nil, false) whenever the host cannot export STEP or the
// resolved Gmsh binary lacks OpenCASCADE, allowing transparent fallback to STL meshing.
func (e *Engine) tryMeshViaSTEP(vm VolumeMesher, opts MeshOptions, multiBody bool, dir string) (*TetMesh, bool) {
	gm, ok := vm.(GmshMesher)
	if !ok || e.host == nil || !gmshSupportsOCC(gm.bin) {
		return nil, false
	}
	stepPath := filepath.Join(dir, "part.step")
	if _, err := e.api.Documents().Export(wire.ExportRequest{
		Path:   stepPath,
		Format: string(types.FormatSTEP),
	}); err != nil {
		return nil, false
	}
	mesh, err := gm.WithContext(e.engineContext(), e.meshTimeout).MeshSTEP(stepPath, opts, multiBody, dir)
	if err != nil {
		return nil, false
	}
	return mesh, true
}
