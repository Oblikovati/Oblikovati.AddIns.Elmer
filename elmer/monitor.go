// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"strings"

	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
)

// MonitorID and control identifiers for the bottom-dock ElmerSolver Monitor window.
const (
	MonitorID                = "com.oblikovati.elmer.monitor"
	MonitorProgressControlID = "solver_progress"
	MonitorLogControlID      = "solver_log"
	monitorMaxLogLines       = 2000
)

// ShowMonitor opens the ElmerSolver Monitor dockable window on the bottom dock,
// restoring any buffered log lines and progress from the current or last solve.
//
// Example:
//
//	_, err := eng.ShowMonitor()
func (e *Engine) ShowMonitor() (wire.OKResult, error) {
	return e.api.DockableWindows().Set(e.monitorWindowSpec(true))
}

// MonitorWindowSpec builds the default bottom-dock ElmerSolver Monitor specification
// with a PanelProgressBar and virtualized PanelLogView console.
//
// Example:
//
//	spec := elmer.MonitorWindowSpec(false)
//	spec.ID // "com.oblikovati.elmer.monitor"
func MonitorWindowSpec(visible bool) wire.DockableWindowSpec {
	return buildMonitorSpec(visible, 0, "Ready", []wire.LogLineSpec{{Text: "ElmerSolver monitor ready.", Severity: types.SeverityInfo}})
}

func (e *Engine) monitorWindowSpec(visible bool) wire.DockableWindowSpec {
	e.mu.Lock()
	prog, label := e.monitorProg, e.monitorLabel
	lines := append([]wire.LogLineSpec(nil), e.monitorLines...)
	e.mu.Unlock()
	if label == "" {
		label = "Ready"
	}
	if len(lines) == 0 {
		lines = []wire.LogLineSpec{{Text: "ElmerSolver monitor ready.", Severity: types.SeverityInfo}}
	}
	return buildMonitorSpec(visible, prog, label, lines)
}

func buildMonitorSpec(visible bool, progress float64, label string, lines []wire.LogLineSpec) wire.DockableWindowSpec {
	return wire.DockableWindowSpec{
		ID:      MonitorID,
		Title:   "ElmerSolver Monitor",
		IconSVG: logIconSVG,
		Dock:    types.DockBottom,
		Visible: visible,
		Placement: &wire.DockPlacementSpec{
			Slot:            types.DockBottom,
			PreferredHeight: defaultBottomHeightPx,
			MinHeight:       120,
			MaxHeight:       320,
			Startup:         types.StartupWithEnvironment,
			EnvironmentID:   EnvironmentID,
		},
		Controls: []wire.PanelControlSpec{
			{Kind: types.PanelProgressBar, ID: MonitorProgressControlID, Text: label, Progress: progress},
			{Kind: types.PanelLogView, ID: MonitorLogControlID, LogLines: lines, MaxLogLines: monitorMaxLogLines},
		},
	}
}

func (e *Engine) appendMonitorLines(clearPrior bool, lines ...wire.LogLineSpec) {
	e.bufferMonitorLines(clearPrior, lines)
	if e.host == nil || len(lines) == 0 {
		return
	}
	_, _ = e.api.DockableWindows().AppendLog(wire.AppendDockableWindowLogArgs{
		WindowId:  MonitorID,
		ControlId: MonitorLogControlID,
		Lines:     lines,
		Clear:     clearPrior,
	})
}

func (e *Engine) bufferMonitorLines(clearPrior bool, lines []wire.LogLineSpec) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if clearPrior {
		e.monitorLines = nil
	}
	e.monitorLines = append(e.monitorLines, lines...)
	if len(e.monitorLines) > monitorMaxLogLines {
		e.monitorLines = e.monitorLines[len(e.monitorLines)-monitorMaxLogLines:]
	}
}

func (e *Engine) updateMonitorProgress(progress float64, label string) {
	e.mu.Lock()
	e.monitorProg = progress
	e.monitorLabel = label
	e.mu.Unlock()
	if e.host == nil {
		return
	}
	_, _ = e.api.DockableWindows().PatchControls(MonitorID, []wire.PanelControlSpec{{
		Kind:     types.PanelProgressBar,
		ID:       MonitorProgressControlID,
		Text:     label,
		Progress: progress,
	}})
}

// parseSolverLogLines converts raw ElmerSolver stdout into structured LogLineSpec entries,
// grading ERROR:: and WARNING:: diagnostics with matching MessageSeverity levels.
func parseSolverLogLines(stdout string) []wire.LogLineSpec {
	rawLines := strings.Split(strings.ReplaceAll(stdout, "\r\n", "\n"), "\n")
	lines := make([]wire.LogLineSpec, 0, len(rawLines))
	for _, raw := range rawLines {
		if spec, ok := solverLineSpec(raw); ok {
			lines = append(lines, spec)
		}
	}
	return lines
}

func solverLineSpec(raw string) (wire.LogLineSpec, bool) {
	trimmed := strings.TrimRight(raw, " \t\r")
	if trimmed == "" {
		return wire.LogLineSpec{}, false
	}
	return wire.LogLineSpec{Text: trimmed, Severity: classifySolverLine(trimmed)}, true
}

func classifySolverLine(line string) types.MessageSeverity {
	upper := strings.ToUpper(line)
	if strings.Contains(upper, "ERROR::") || strings.Contains(upper, "FATAL") || strings.Contains(upper, "DID NOT CONVERGE") {
		return types.SeverityError
	}
	if strings.Contains(upper, "WARNING::") {
		return types.SeverityWarning
	}
	return types.SeverityInfo
}
