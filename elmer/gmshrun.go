// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

const (
	gmshDefaultPath    = "../vendor-src/gmsh/build/gmsh"
	defaultMeshTimeout = 5 * time.Minute
	autoSizeDivisor    = 15.0
)

// MeshOptions controls the volume mesh gmsh generates.
type MeshOptions struct {
	SizeM float64 // characteristic element length (metres); 0 = auto from bbox
	Order int     // tet element order: 1 = linear (4-node), 2 = quadratic (10-node)
}

// VolumeMesher turns a watertight surface into a solid tetrahedral mesh.
type VolumeMesher interface {
	Mesh(surface *SurfaceMesh, opts MeshOptions, workdir string) (*TetMesh, error)
}

// GmshMesher drives the vendored gmsh CLI: it writes the surface as an STL, generates a
// .geo that wraps it in a volume, runs gmsh, and parses the resulting MSH into a TetMesh
// (already re-numbered to the Elmer 504/510 node ordering).
type GmshMesher struct {
	bin     string
	ctx     context.Context
	timeout time.Duration
}

// NewGmshMesher binds a mesher to the gmsh binary path.
//
// Example:
//
//	m := elmer.NewGmshMesher("/usr/bin/gmsh")
func NewGmshMesher(gmshBin string) GmshMesher {
	return GmshMesher{bin: gmshBin, timeout: defaultMeshTimeout}
}

// WithContext returns a copy of g whose gmsh subprocess honors ctx and timeout.
//
// Example:
//
//	m := elmer.NewGmshMesher(bin).WithContext(ctx, 2*time.Minute)
func (g GmshMesher) WithContext(ctx context.Context, timeout time.Duration) GmshMesher {
	g.ctx = ctx
	g.timeout = timeout
	return g
}

func resolveGmshBin() (string, error) {
	return resolveBinary("OBK_GMSH_BIN", gmshDefaultPath, "gmsh")
}

// Mesh writes part.stl + part.geo into workdir, runs gmsh, and returns the parsed tet
// mesh. The surface must be watertight; gmsh reports an error otherwise.
func (g GmshMesher) Mesh(surface *SurfaceMesh, opts MeshOptions, workdir string) (*TetMesh, error) {
	if len(surface.Tris) == 0 {
		return nil, fmt.Errorf("volume mesh: empty surface")
	}
	stlPath := filepath.Join(workdir, "part.stl")
	if err := writeFile(stlPath, func(f *os.File) error { return surface.writeSTL(f) }); err != nil {
		return nil, err
	}
	geoPath := filepath.Join(workdir, "part.geo")
	size := meshSize(opts.SizeM, surface)
	if err := writeFile(geoPath, func(f *os.File) error { return writeGeo(f, "part.stl", size, opts.Order) }); err != nil {
		return nil, err
	}
	mshPath := filepath.Join(workdir, "part.msh")
	if err := runGmshContext(g.ctx, g.timeout, g.bin, geoPath, mshPath); err != nil {
		return nil, err
	}
	return readMSHFile(mshPath)
}

func writeGeo(f *os.File, stlName string, size float64, order int) error {
	threads := max(1, runtime.NumCPU())
	hoOpt := ""
	if order >= 2 {
		hoOpt = "Mesh.HighOrderOptimize = 2;\n"
	}
	_, err := fmt.Fprintf(f, `Merge "%s";
ClassifySurfaces{40*Pi/180, 1, 1, Pi};
CreateGeometry;
Surface Loop(1) = Surface{:};
Volume(1) = {1};
Mesh.MeshSizeMax = %.15g;
Mesh.MeshSizeMin = 0;
Mesh.ElementOrder = %d;
Mesh.Algorithm3D = 1;
Mesh.Optimize = 1;
Mesh.OptimizeNetgen = 1;
%sGeneral.NumThreads = %d;
`, stlName, size, order, hoOpt, threads)
	return err
}

func meshSize(requested float64, surface *SurfaceMesh) float64 {
	if requested > 0 {
		return requested
	}
	return surfaceDiagonal(surface) / autoSizeDivisor
}

func surfaceDiagonal(surface *SurfaceMesh) float64 {
	if len(surface.Verts) == 0 {
		return 1
	}
	lo, hi := surface.Verts[0], surface.Verts[0]
	for _, v := range surface.Verts {
		for k := 0; k < 3; k++ {
			lo[k] = math.Min(lo[k], v[k])
			hi[k] = math.Max(hi[k], v[k])
		}
	}
	dx, dy, dz := hi[0]-lo[0], hi[1]-lo[1], hi[2]-lo[2]
	return math.Sqrt(dx*dx + dy*dy + dz*dz)
}

func readMSHFile(path string) (*TetMesh, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open msh %s: %w", path, err)
	}
	defer f.Close()
	return parseMSH(f)
}

func runGmshContext(ctx context.Context, timeout time.Duration, gmsh, geoPath, outPath string) error {
	runCtx, cancel := withOptionalTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, gmsh, geoPath, "-3", "-format", "msh2", "-o", outPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		if runCtx.Err() != nil {
			return fmt.Errorf("gmsh mesh %s cancelled or timed out: %w", geoPath, runCtx.Err())
		}
		return fmt.Errorf("gmsh mesh %s: %w: %s", geoPath, err, out)
	}
	return nil
}

func writeFile(path string, write func(*os.File) error) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	defer f.Close()
	if err := write(f); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}
