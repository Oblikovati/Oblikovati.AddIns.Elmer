// SPDX-License-Identifier: GPL-2.0-only

// Package elmer is the host-facing core of the Elmer multiphysics FEA add-in: it
// registers the Multiphysics (Elmer) Parallel Environment and 1+1+1 workbench, and
// turns host bodies into finite-element studies using only oblikovati.org/api.
package elmer

import (
	"encoding/json"
	"fmt"
	"sync"

	"oblikovati.org/api/client"
	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/vtu"
)

// HostCaller is the transport the engine talks to the host through — matching the
// api/client Caller contract, supplied by the cgo shell at Activate or a fake in tests.
type HostCaller interface {
	Call(method string, req []byte) ([]byte, error)
}

// Engine coordinates the Elmer multiphysics workbench and solve pipeline against a host.
type Engine struct {
	host HostCaller
	api  *client.Client

	mu            sync.Mutex
	analysis      *femmodel.Analysis
	resultField   string
	activeBCKind  string
	draftFaceRefs []string
	nextBCSeq     int
	lastResult    *StudyResult
	lastMesh      *TetMesh
	lastVTU       *vtu.Result
	resultState   types.BrowserNodeStatus
	supportsVis   bool
	loadsVis      bool
	resultsVis    bool
	validationMsg map[string]string
	running       bool
	scratchDir    string

	solve  func(dir string) (string, error)
	mesher func() (VolumeMesher, error)
}

type engineUISnapshot struct {
	settings      StudySettings
	boundaries    []femmodel.BoundaryObject
	resultField   string
	activeBCKind  string
	draftFaceRefs []string
	lastResult    *StudyResult
	resultState   types.BrowserNodeStatus
	supportsVis   bool
	loadsVis      bool
	resultsVis    bool
	validation    map[string]string
	running       bool
}

// NewEngine constructs an Elmer Engine bound to host with default multiphysics settings.
//
// Example:
//
//	eng := elmer.NewEngine(caller)
func NewEngine(host HostCaller) *Engine {
	return &Engine{
		host:          host,
		api:           client.New(host),
		analysis:      femmodel.NewDefaultAnalysis(),
		resultField:   resultFieldVonMises,
		activeBCKind:  "force",
		resultState:   types.BrowserStatusNone,
		supportsVis:   true,
		loadsVis:      true,
		resultsVis:    true,
		validationMsg: make(map[string]string),
		solve:         runElmerSolver,
		mesher:        defaultVolumeMesher,
	}
}

func defaultVolumeMesher() (VolumeMesher, error) {
	bin, err := resolveGmshBin()
	if err != nil {
		return nil, err
	}
	return NewGmshMesher(bin), nil
}

func (e *Engine) study() StudySettings {
	e.mu.Lock()
	defer e.mu.Unlock()
	return projectAnalysis(e.analysis)
}

func (e *Engine) explicitBoundaries() []femmodel.BoundaryObject {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.analysis.Boundaries()
}

func (e *Engine) resultFieldKind() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.resultField
}

func (e *Engine) resultsVisible() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.resultsVis
}

func (e *Engine) uiSnapshot() engineUISnapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	refs, valCopy := e.copyDraftAndValidationLocked()
	return engineUISnapshot{
		settings:      projectAnalysis(e.analysis),
		boundaries:    e.analysis.Boundaries(),
		resultField:   e.resultField,
		activeBCKind:  e.activeBCKind,
		draftFaceRefs: refs,
		lastResult:    cloneStudyResult(e.lastResult),
		resultState:   e.resultState,
		supportsVis:   e.supportsVis,
		loadsVis:      e.loadsVis,
		resultsVis:    e.resultsVis,
		validation:    valCopy,
		running:       e.running,
	}
}

func (e *Engine) copyDraftAndValidationLocked() ([]string, map[string]string) {
	refs := append([]string(nil), e.draftFaceRefs...)
	valCopy := make(map[string]string, len(e.validationMsg))
	for k, v := range e.validationMsg {
		valCopy[k] = v
	}
	return refs, valCopy
}

func cloneStudyResult(r *StudyResult) *StudyResult {
	if r == nil {
		return nil
	}
	cp := *r
	return &cp
}

func (e *Engine) markResultsStaleLocked() {
	if e.resultState == types.BrowserStatusValid {
		e.resultState = types.BrowserStatusStale
	}
}

func (e *Engine) setScratchDir(dir string) {
	e.mu.Lock()
	e.scratchDir = dir
	e.mu.Unlock()
}

func (e *Engine) scratchDirSnapshot() string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.scratchDir
}

func (e *Engine) initWorkspaceSurfaces() error {
	if _, err := e.api.Browser().SetPane(e.BrowserPaneSpec()); err != nil {
		return err
	}
	if _, err := e.api.DockableWindows().Set(e.StudyPanelSpec(false)); err != nil {
		return err
	}
	_, err := e.api.DockableWindows().Set(MonitorWindowSpec(false))
	return err
}

// Notify dispatches host push events (commands, panel value/reference/breadcrumb edits, and
// browser-node gestures). Host RPC responses always execute off the session goroutine.
//
// Example:
//
//	eng.Notify(eventJSON)
func (e *Engine) Notify(ev []byte) {
	var hdr struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(ev, &hdr) != nil {
		return
	}
	switch hdr.Type {
	case wire.EventCommandStarted:
		e.onCommandStarted(ev)
	case wire.EventPanelValueChanged:
		e.onPanelValueChanged(ev)
	case wire.EventPanelReferencesChanged:
		e.onPanelReferencesChanged(ev)
	case wire.EventPanelBreadcrumbClicked:
		e.onPanelBreadcrumbClicked(ev)
	case wire.EventBrowserNode:
		e.onBrowserNode(ev)
	}
}

func (e *Engine) onCommandStarted(ev []byte) {
	var c wire.CommandStartedEvent
	if json.Unmarshal(ev, &c) != nil {
		return
	}
	if c.Command == RunStudyCommandID || c.Command == RunStudyAssemblyCommandID {
		e.launchStudy()
		return
	}
	e.dispatchAsyncCommand(c.Command)
}

func (e *Engine) dispatchAsyncCommand(commandID string) {
	switch commandID {
	case AddBCCommandID:
		go func() { _ = e.AddBoundaryFromPanel() }()
	case ShowPanelCommandID, ShowPanelAssemblyCommandID:
		go func() { _, _ = e.ShowPanel() }()
	case ShowTreeCommandID:
		go func() { _, _ = e.ShowTree() }()
	case ShowMonitorCommandID:
		go func() { _, _ = e.ShowMonitor() }()
	case FinishElmerCommandID:
		go func() { _, _ = e.FinishEnvironment() }()
	case ResetStudyCommandID:
		go func() { _ = e.ResetStudy() }()
	}
}

func (e *Engine) onPanelValueChanged(ev []byte) {
	var p wire.PanelValueChangedEvent
	if json.Unmarshal(ev, &p) == nil && p.WindowId == PanelID {
		e.applyPanelEdit(p.ControlId, p.Value)
		e.asyncSyncUI(p.ControlId)
	}
}

func (e *Engine) onPanelReferencesChanged(ev []byte) {
	var r wire.PanelReferencesChangedEvent
	if json.Unmarshal(ev, &r) == nil && r.WindowId == PanelID && r.ControlId == "bc_faces" {
		e.setDraftFaceRefs(r.Refs)
	}
}

func (e *Engine) onPanelBreadcrumbClicked(ev []byte) {
	var b wire.PanelBreadcrumbClickedEvent
	if json.Unmarshal(ev, &b) == nil && b.WindowId == PanelID && e.host != nil {
		go func() { _, _ = e.ShowPanel() }()
	}
}

func (e *Engine) onBrowserNode(ev []byte) {
	var bn wire.BrowserNodeEvent
	if json.Unmarshal(ev, &bn) == nil {
		e.handleBrowserNodeEvent(bn)
	}
}

func (e *Engine) launchStudy() {
	e.mu.Lock()
	if e.running {
		e.mu.Unlock()
		return
	}
	e.running = true
	e.mu.Unlock()
	go e.runAndReport()
}

func (e *Engine) runAndReport() {
	defer func() {
		e.mu.Lock()
		e.running = false
		e.mu.Unlock()
		if r := recover(); r != nil {
			e.reportStatus(crashStatus(fmt.Sprint(r), e.scratchDirSnapshot()))
		}
	}()
	res, err := e.runStudy()
	if err != nil {
		e.recordSolveFailure(err)
		e.reportStatus("Elmer study failed: " + err.Error())
		return
	}
	e.recordSolveSuccess(res)
	e.reportStatus(res.Summary())
}

func crashStatus(panicText, dir string) string {
	msg := fmt.Sprintf("Elmer study crashed: %s", panicText)
	if dir != "" {
		msg += fmt.Sprintf(" (scratch dir kept for inspection: %s)", dir)
	}
	return msg
}

func (e *Engine) reportStatus(msg string) { _, _ = e.api.Status().SetText(msg) }
