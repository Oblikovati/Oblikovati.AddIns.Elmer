// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
	"oblikovati.org/elmer/elmer/meshfmt"
)

func TestResolveElmerHomeAutoDerivesFromInstallPrefix(t *testing.T) {
	t.Setenv("OBK_ELMER_HOME", "")
	prefix := t.TempDir()
	libDir := filepath.Join(prefix, "share", "elmersolver", "lib")
	binDir := filepath.Join(prefix, "bin")
	if err := os.MkdirAll(libDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(libDir, "elements.def"), []byte("1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(binDir, "ElmerSolver")
	got := resolveElmerHome(bin)
	if got != prefix {
		t.Fatalf("resolveElmerHome(%q) = %q, want %q", bin, got, prefix)
	}
}

func TestSetEnvVarDeduplicatesExistingKey(t *testing.T) {
	env := []string{"PATH=/bin", "ELMER_HOME=/old", "FOO=bar", "ELMER_HOME=/older"}
	got := setEnvVar(env, "ELMER_HOME", "/new")
	count := 0
	for _, e := range got {
		if strings.HasPrefix(e, "ELMER_HOME=") {
			count++
			if e != "ELMER_HOME=/new" {
				t.Fatalf("unexpected entry %q", e)
			}
		}
	}
	if count != 1 {
		t.Fatalf("expected 1 ELMER_HOME entry, got %d", count)
	}
}

func TestCheckSolverOutputRejectsNonConvergenceAndQuotesTail(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "case_t0001.vtu"), []byte("<VTKFile/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := "ELMER SOLVER\nIterSolve: Linear iteration did not converge to tolerance\nALL DONE\n"
	if err := checkSolverOutput(out, dir); err == nil || !strings.Contains(err.Error(), "converge") {
		t.Fatalf("expected convergence error, got %v", err)
	}
	crash := "BANNER1\nBANNER2\nBANNER3\nLoad: FATAL: missing module\n"
	if err := checkSolverOutput(crash, dir); err == nil || !strings.Contains(err.Error(), "FATAL") {
		t.Fatalf("expected FATAL error, got %v", err)
	}
	abrupt := "BANNER1\nBANNER2\nBANNER3\nline4\nactual failure tail\n"
	if err := checkSolverOutput(abrupt, dir); err == nil || !strings.Contains(err.Error(), "actual failure tail") {
		t.Fatalf("expected trailing crash line in error, got %v", err)
	}
}

func TestWeldSurface27CellStraddleAndPrecisionSTL(t *testing.T) {
	// Two triangles sharing an edge whose vertices straddle a cell boundary by 1e-9.
	coords := []float64{
		1.23456789, 0, 0,
		1.23456789 + 1e-9, 1, 0,
		2.23456789, 0, 0,
		1.23456789 + 5e-10, 0, 0,
		1.23456789 + 1e-9, 1, 0,
		2.23456789, 1, 0,
	}
	indices := []int{0, 1, 2, 3, 4, 5}
	surf, err := weldSurface(coords, indices)
	if err != nil {
		t.Fatalf("weldSurface: %v", err)
	}
	if len(surf.Verts) != 4 {
		t.Fatalf("expected 4 welded vertices across cell boundary, got %d", len(surf.Verts))
	}
	var buf bytes.Buffer
	if err := surf.writeSTL(&buf); err != nil {
		t.Fatalf("writeSTL: %v", err)
	}
	if !strings.Contains(buf.String(), "1.23456789") {
		t.Fatalf("expected %.15g precision in STL, got:\n%s", 1.23456789, buf.String())
	}
	if _, err := weldSurface(coords, []int{0, 1, 99}); err == nil {
		t.Fatal("expected out-of-range triangle index error")
	}
}

func TestParseMSHRejectsMalformedTagCountAndTruncatedNodes(t *testing.T) {
	badTags := "$Nodes\n1\n1 0 0 0\n$EndNodes\n$Elements\n1\n1 4 99 1 2 3 4\n$EndElements\n"
	if _, err := parseMSH(strings.NewReader(badTags)); err == nil {
		t.Fatal("expected error for invalid ntags")
	}
	trunc := "$Nodes\n2\n1 0 0 0\n$EndNodes\n"
	if _, err := parseMSH(strings.NewReader(trunc)); err == nil {
		t.Fatal("expected error for truncated $Nodes")
	}
	badCoord := "$Nodes\n1\n1 notanumber 0 0\n$EndNodes\n"
	if _, err := parseMSH(strings.NewReader(badCoord)); err == nil {
		t.Fatal("expected error for invalid node coordinate")
	}
}

func TestWriteStepGeoIncludesOpenCASCADEAndBooleanFragments(t *testing.T) {
	path := filepath.Join(t.TempDir(), "part.geo")
	err := writeFile(path, func(f *os.File) error {
		return writeStepGeo(f, "part.step", 5.0, 2, true)
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	txt := string(raw)
	for _, want := range []string{`SetFactory("OpenCASCADE")`, "BooleanFragments", "Mesh.SecondOrderLinear = 0", "Mesh.HighOrderOptimize = 2"} {
		if !strings.Contains(txt, want) {
			t.Errorf("step geo missing %q:\n%s", want, txt)
		}
	}
}

func TestMatchHostFaceClosedCylinderMultiPatch(t *testing.T) {
	// Closed square tube (4 side normals sum to zero) split into two Gmsh patches.
	host := &SurfaceMesh{
		Verts: [][3]float64{
			{0, 0, 0}, {1, 0, 0}, {1, 1, 0}, {0, 1, 0},
			{0, 0, 1}, {1, 0, 1}, {1, 1, 1}, {0, 1, 1},
		},
		Tris: [][3]int{
			{0, 1, 5}, {0, 5, 4},
			{1, 2, 6}, {1, 6, 5},
			{2, 3, 7}, {2, 7, 6},
			{3, 0, 4}, {3, 4, 7},
		},
	}
	g1 := &faceAgg{id: 1, nodes: map[int]bool{}}
	g1.accumulateTri(host.Verts[0], host.Verts[1], host.Verts[5], []int{1, 2, 6}, [3]int{1, 2, 6})
	g1.accumulateTri(host.Verts[0], host.Verts[5], host.Verts[4], []int{1, 6, 5}, [3]int{1, 6, 5})
	g2 := &faceAgg{id: 2, nodes: map[int]bool{}}
	g2.accumulateTri(host.Verts[2], host.Verts[3], host.Verts[7], []int{3, 4, 8}, [3]int{3, 4, 8})
	g2.accumulateTri(host.Verts[2], host.Verts[7], host.Verts[6], []int{3, 8, 7}, [3]int{3, 8, 7})

	match := matchHostFace(map[int]*faceAgg{1: g1, 2: g2}, host)
	if match == nil || len(match.nodeList()) != 8 {
		t.Fatalf("expected merged 8-node closed-tube match, got %v", match)
	}
}

func TestConformalMultiBodyWeldingAndParent2Export(t *testing.T) {
	bodyA := &TetMesh{
		Nodes:    []Node{{ID: 1, X: 0, Y: 0, Z: 0}, {ID: 2, X: 1, Y: 0, Z: 0}, {ID: 3, X: 0, Y: 1, Z: 0}, {ID: 4, X: 0, Y: 0, Z: 1}},
		Elements: []TetElement{{ID: 1, Nodes: []int{1, 2, 3, 4}}},
		Surface:  []BoundaryFacet{{Nodes: []int{1, 2, 3}, Corners: [3]int{1, 2, 3}, Face: 1}},
	}
	// Body B shares the z=0 face (nodes 1,2,3) and extends to z=-1.
	bodyB := &TetMesh{
		Nodes:    []Node{{ID: 1, X: 0, Y: 0, Z: 0}, {ID: 2, X: 1, Y: 0, Z: 0}, {ID: 3, X: 0, Y: 1, Z: 0}, {ID: 4, X: 0, Y: 0, Z: -1}},
		Elements: []TetElement{{ID: 1, Nodes: []int{1, 2, 3, 4}}},
		Surface:  []BoundaryFacet{{Nodes: []int{1, 2, 3}, Corners: [3]int{1, 2, 3}, Face: 1}},
	}
	merged := mergeTetMeshes([]*TetMesh{bodyA, bodyB})
	welded := weldConformalInterfaces(merged)
	if welded != 3 || len(merged.Nodes) != 5 {
		t.Fatalf("expected 3 welded interface nodes and 5 total nodes, got welded=%d total=%d", welded, len(merged.Nodes))
	}
	fIdx := faceElemIndex(merged)
	ef := fIdx[sortedTriple(1, 2, 3)]
	if ef.Elem == 0 || ef.Parent2Elem == 0 {
		t.Fatalf("expected dual parent on shared internal interface, got %+v", ef)
	}
	groups := &FaceGroups{ElemFaces: map[string][]ElemFace{"iface": {ef}}}
	out, _, err := exportMeshWithOptions(merged, groups, []BoundFace{{Key: "iface"}}, true)
	if err != nil {
		t.Fatalf("exportMeshWithOptions: %v", err)
	}
	if len(out.Boundary) == 0 || out.Boundary[0].Parent2 == 0 {
		t.Fatalf("expected Parent2 > 0 on internal interface, got %+v", out.Boundary)
	}
	dir := t.TempDir()
	if err := meshfmt.Write(dir, out); err != nil {
		t.Fatalf("meshfmt.Write: %v", err)
	}
}

func TestEngineShutdownAndMonitorBuffering(t *testing.T) {
	fh := newFakeHost()
	eng := NewEngine(fh)
	eng.appendMonitorLines(true, wire.LogLineSpec{Text: "Step 1", Severity: types.SeverityInfo})
	eng.updateMonitorProgress(0.5, "Halfway")
	if _, err := eng.ShowMonitor(); err != nil {
		t.Fatalf("ShowMonitor: %v", err)
	}
	spec := eng.monitorWindowSpec(true)
	if spec.Controls[0].Progress != 0.5 || len(spec.Controls[1].LogLines) != 1 {
		t.Fatalf("monitor state not preserved: %+v", spec.Controls)
	}
	eng.Shutdown()
	eng.Shutdown() // idempotent
	if eng.engineContext().Err() != context.Canceled {
		t.Fatalf("expected context.Canceled after Shutdown, got %v", eng.engineContext().Err())
	}
	// Verify withOptionalTimeout honors short deadline.
	ctx, cancel := withOptionalTimeout(context.Background(), 5*time.Millisecond)
	defer cancel()
	<-ctx.Done()
	if ctx.Err() != context.DeadlineExceeded {
		t.Fatalf("expected DeadlineExceeded, got %v", ctx.Err())
	}
}
