// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"encoding/json"
	"sync"
	"testing"
	"time"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
)

type recordedHostCall struct {
	method string
	req    []byte
}

// fakeHost is a named fake HostCaller (no live host): it records every wire method and JSON
// request payload so tests can verify Parallel Environment, command, dock, browser, and
// legend contracts deterministically without a running Oblikovati host.
type fakeHost struct {
	mu      sync.Mutex
	calls   []string
	records []recordedHostCall
	release chan struct{}
	started chan struct{}
}

func newFakeHost() *fakeHost { return &fakeHost{} }

func (h *fakeHost) armGate() (release, started chan struct{}) {
	release = make(chan struct{})
	started = make(chan struct{}, 1)
	h.mu.Lock()
	h.release, h.started = release, started
	h.mu.Unlock()
	return release, started
}

func (h *fakeHost) Call(method string, req []byte) ([]byte, error) {
	cp := append([]byte(nil), req...)
	h.mu.Lock()
	h.calls = append(h.calls, method)
	h.records = append(h.records, recordedHostCall{method: method, req: cp})
	release, started := h.release, h.started
	h.mu.Unlock()

	if method == wire.MethodStatusSetText && release != nil {
		select {
		case started <- struct{}{}:
		default:
		}
		<-release
	}
	return []byte(`{"ok":true}`), nil
}

func (h *fakeHost) count(method string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, m := range h.calls {
		if m == method {
			n++
		}
	}
	return n
}

func (h *fakeHost) methods() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]string, len(h.calls))
	copy(out, h.calls)
	return out
}

func (h *fakeHost) requestsFor(method string) [][]byte {
	h.mu.Lock()
	defer h.mu.Unlock()
	var out [][]byte
	for _, rec := range h.records {
		if rec.method == method {
			out = append(out, rec.req)
		}
	}
	return out
}

func commandStartedEvent(id string) []byte {
	ev, _ := json.Marshal(wire.CommandStartedEvent{Type: wire.EventCommandStarted, Command: id})
	return ev
}

func waitIdle(t *testing.T, e *Engine) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		e.mu.Lock()
		running := e.running
		e.mu.Unlock()
		if !running {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("waitIdle: engine still running after 2s")
}

func waitForMethodCount(t *testing.T, h *fakeHost, method string, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if h.count(method) >= want {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d call(s) to %q; got %d (calls=%v)", want, method, h.count(method), h.methods())
}

func TestNotifyRunStudyLaunchesGoroutineOnce(t *testing.T) {
	h := newFakeHost()
	release, started := h.armGate()
	e := NewEngine(h)
	ev := commandStartedEvent(RunStudyCommandID)

	e.Notify(ev)

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("first study never reached reportStatus")
	}

	e.Notify(ev)

	close(release)
	waitIdle(t, e)

	if got := h.count(wire.MethodStatusSetText); got != 1 {
		t.Fatalf("expected exactly one status call (second trigger coalesced), got %d; calls=%v", got, h.methods())
	}
}

func TestRegisterCommandsCreatesUnifiedMultiRibbonAndHeadlessCompat(t *testing.T) {
	h := newFakeHost()
	if err := NewEngine(h).RegisterCommands(); err != nil {
		t.Fatalf("RegisterCommands: %v", err)
	}
	reqs := h.requestsFor(wire.MethodCommandsCreate)
	if len(reqs) != len(workbenchCommandDefs) {
		t.Fatalf("commands.create called %d times, want %d", len(reqs), len(workbenchCommandDefs))
	}

	ribbonIDs := map[string]wire.CreateCommandArgs{}
	headlessIDs := map[string]bool{}
	panelActionIDs := map[string]bool{}
	for _, raw := range reqs {
		var args wire.CreateCommandArgs
		if err := json.Unmarshal(raw, &args); err != nil {
			t.Fatalf("unmarshal CreateCommandArgs: %v", err)
		}
		switch args.Placement {
		case types.PlacementRibbon:
			ribbonIDs[args.ID] = args
		case types.PlacementHeadless:
			headlessIDs[args.ID] = true
		case types.PlacementPanelAction:
			panelActionIDs[args.ID] = true
		}
	}

	wantRibbon := []string{
		RunStudyCommandID, AddBCCommandID,
		ShowPanelCommandID, ShowTreeCommandID, ShowMonitorCommandID,
		FinishElmerCommandID,
	}
	if len(ribbonIDs) != len(wantRibbon) {
		t.Fatalf("visible ribbon commands = %d, want %d (%v)", len(ribbonIDs), len(wantRibbon), ribbonIDs)
	}
	for _, id := range wantRibbon {
		args, ok := ribbonIDs[id]
		if !ok {
			t.Fatalf("missing unified ribbon command %q", id)
		}
		if args.Tab != elmerRibbonTab || args.EnvironmentID != EnvironmentID {
			t.Errorf("command %q tab/env = %q/%q, want %q/%q", id, args.Tab, args.EnvironmentID, elmerRibbonTab, EnvironmentID)
		}
		if len(args.Ribbons) != 2 || args.Ribbons[0] != types.PartRibbon || args.Ribbons[1] != types.AssemblyRibbon {
			t.Errorf("command %q Ribbons = %v, want [Part Assembly]", id, args.Ribbons)
		}
		if args.IconSVG == "" {
			t.Errorf("command %q missing IconSVG", id)
		}
	}
	if !headlessIDs[RunStudyAssemblyCommandID] || !headlessIDs[ShowPanelAssemblyCommandID] {
		t.Errorf("missing headless .Assembly backward-compat commands: %v", headlessIDs)
	}
	if !panelActionIDs[ResetStudyCommandID] {
		t.Errorf("missing PlacementPanelAction ResetStudyCommandID: %v", panelActionIDs)
	}
}

func TestStartRegistersParallelEnvironmentCommandsAndSurfaces(t *testing.T) {
	h := newFakeHost()
	if err := NewEngine(h).Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	if got := h.count(wire.MethodUIRegisterParallelEnvironment); got != 1 {
		t.Fatalf("registerParallelEnvironment called %d times, want 1", got)
	}
	var envArgs wire.RegisterParallelEnvironmentArgs
	if err := json.Unmarshal(h.requestsFor(wire.MethodUIRegisterParallelEnvironment)[0], &envArgs); err != nil {
		t.Fatal(err)
	}
	spec := envArgs.Environment
	if spec.ID != EnvironmentID || spec.DisplayName != "Multiphysics (Elmer)" {
		t.Errorf("EnvironmentSpec = %+v", spec)
	}
	if spec.Layout == nil || spec.Layout.LeftBrowserPaneID != TreePaneID ||
		len(spec.Layout.RightWindowIDs) != 1 || spec.Layout.RightWindowIDs[0] != PanelID ||
		len(spec.Layout.BottomWindowIDs) != 1 || spec.Layout.BottomWindowIDs[0] != MonitorID {
		t.Errorf("WorkspaceLayoutSpec = %+v", spec.Layout)
	}
	if got := h.count(wire.MethodBrowserSetPane); got != 1 {
		t.Errorf("browser.setPane called %d times, want 1", got)
	}
	if got := h.count(wire.MethodDockableWindowsSet); got != 2 {
		t.Errorf("dockableWindows.set called %d times on Start, want 2 (Study Panel + Monitor)", got)
	}
}

func TestCrashStatusNamesScratchDirWhenKnown(t *testing.T) {
	got := crashStatus("boom", "/tmp/elmer-study-abc123")
	want := "Elmer study crashed: boom (scratch dir kept for inspection: /tmp/elmer-study-abc123)"
	if got != want {
		t.Errorf("crashStatus = %q, want %q", got, want)
	}
}

func TestCrashStatusOmitsScratchDirWhenUnknown(t *testing.T) {
	got := crashStatus("boom", "")
	want := "Elmer study crashed: boom"
	if got != want {
		t.Errorf("crashStatus = %q, want %q", got, want)
	}
}

func TestScratchDirSnapshotRoundTrips(t *testing.T) {
	e := NewEngine(newFakeHost())
	if got := e.scratchDirSnapshot(); got != "" {
		t.Fatalf("scratchDirSnapshot on a fresh Engine = %q, want \"\"", got)
	}
	e.setScratchDir("/tmp/elmer-study-xyz")
	if got := e.scratchDirSnapshot(); got != "/tmp/elmer-study-xyz" {
		t.Errorf("scratchDirSnapshot = %q, want /tmp/elmer-study-xyz", got)
	}
}
