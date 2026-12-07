// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"encoding/json"
	"fmt"

	"oblikovati.org/api/types"
	"oblikovati.org/elmer/elmer/femmodel"
	"oblikovati.org/elmer/elmer/vtu"
)

type docStudyState struct {
	analysis      *femmodel.Analysis
	resultField   string
	activeBCKind  string
	draftFaceRefs []string
	nextBCSeq     int
	lastResult    *StudyResult
	lastMesh      *TetMesh
	lastVTU       *vtu.Result
	resultState   types.BrowserNodeStatus
}

// SaveStudyJSON serializes the active document's Elmer study to JSON bytes.
//
// Example:
//
//	data, err := eng.SaveStudyJSON()
func (e *Engine) SaveStudyJSON() ([]byte, error) {
	e.mu.Lock()
	a := e.analysis
	e.mu.Unlock()
	if a == nil {
		return nil, fmt.Errorf("elmer: active analysis is nil")
	}
	return a.MarshalJSON()
}

// LoadStudyJSON replaces the active document's Elmer study from JSON bytes and resets
// cached solve artifacts.
//
// Example:
//
//	err := eng.LoadStudyJSON(data)
func (e *Engine) LoadStudyJSON(data []byte) error {
	loaded, err := femmodel.UnmarshalAnalysis(data)
	if err != nil {
		return err
	}
	e.mu.Lock()
	e.analysis = loaded
	e.lastResult = nil
	e.lastMesh = nil
	e.lastVTU = nil
	e.resultState = types.BrowserStatusNone
	e.validationMsg = make(map[string]string)
	e.mu.Unlock()
	e.asyncSyncUI("load")
	return nil
}

func (e *Engine) onDocumentActivated(ev []byte) {
	docID := extractDocumentID(ev)
	if docID == "" {
		return
	}
	e.mu.Lock()
	if e.activeDocID == docID {
		e.mu.Unlock()
		return
	}
	e.saveActiveDocStateLocked()
	e.activeDocID = docID
	e.loadDocStateLocked(docID)
	e.mu.Unlock()
	e.goRun(func() {
		e.clearAllOverlays()
		_, _ = e.ShowTree()
		_, _ = e.ShowPanel()
	})
}

func (e *Engine) onDocumentClosed(ev []byte) {
	docID := extractDocumentID(ev)
	if docID == "" {
		return
	}
	e.mu.Lock()
	delete(e.docStates, docID)
	if e.activeDocID == docID {
		e.activeDocID = ""
		e.resetActiveStateLocked()
	}
	e.mu.Unlock()
	e.goRun(func() { e.clearAllOverlays() })
}

func (e *Engine) saveActiveDocStateLocked() {
	if e.activeDocID == "" {
		return
	}
	if e.docStates == nil {
		e.docStates = make(map[string]*docStudyState)
	}
	e.docStates[e.activeDocID] = &docStudyState{
		analysis:      e.analysis,
		resultField:   e.resultField,
		activeBCKind:  e.activeBCKind,
		draftFaceRefs: append([]string(nil), e.draftFaceRefs...),
		nextBCSeq:     e.nextBCSeq,
		lastResult:    cloneStudyResult(e.lastResult),
		lastMesh:      e.lastMesh,
		lastVTU:       e.lastVTU,
		resultState:   e.resultState,
	}
}

func (e *Engine) loadDocStateLocked(docID string) {
	st, ok := e.docStates[docID]
	if !ok {
		e.resetActiveStateLocked()
		return
	}
	e.analysis = st.analysis
	e.resultField = st.resultField
	e.activeBCKind = st.activeBCKind
	e.draftFaceRefs = append([]string(nil), st.draftFaceRefs...)
	e.nextBCSeq = st.nextBCSeq
	e.lastResult = cloneStudyResult(st.lastResult)
	e.lastMesh = st.lastMesh
	e.lastVTU = st.lastVTU
	e.resultState = st.resultState
	e.validationMsg = make(map[string]string)
}

func (e *Engine) resetActiveStateLocked() {
	e.analysis = femmodel.NewDefaultAnalysis()
	e.resultField = resultFieldVonMises
	e.activeBCKind = "force"
	e.draftFaceRefs = nil
	e.nextBCSeq = 0
	e.lastResult = nil
	e.lastMesh = nil
	e.lastVTU = nil
	e.resultState = types.BrowserStatusNone
	e.validationMsg = make(map[string]string)
}

func extractDocumentID(ev []byte) string {
	var d struct {
		Document string `json:"document"`
		ID       string `json:"id"`
		Path     string `json:"path"`
	}
	if json.Unmarshal(ev, &d) != nil {
		return ""
	}
	if d.Document != "" {
		return d.Document
	}
	if d.ID != "" {
		return d.ID
	}
	return d.Path
}
