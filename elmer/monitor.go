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

// ShowMonitor opens the ElmerSolver Monitor dockable window on the bottom dock.
//
// Example:
//
//	_, err := eng.ShowMonitor()
func (e *Engine) ShowMonitor() (wire.OKResult, error) {
	return e.api.DockableWindows().Set(MonitorWindowSpec(true))
}

// MonitorWindowSpec builds the bottom-dock ElmerSolver Monitor specification with a
// PanelProgressBar and virtualized PanelLogView console.
//
// Example:
//
//	spec := elmer.MonitorWindowSpec(false)
//	spec.ID // "com.oblikovati.elmer.monitor"
func MonitorWindowSpec(visible bool) wire.DockableWindowSpec {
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
			{
				Kind:     types.PanelProgressBar,
				ID:       MonitorProgressControlID,
				Text:     "Ready",
				Progress: 0,
			},
			{
				Kind:        types.PanelLogView,
				ID:          MonitorLogControlID,
				LogLines:    []wire.LogLineSpec{{Text: "ElmerSolver monitor ready.", Severity: types.SeverityInfo}},
				MaxLogLines: monitorMaxLogLines,
			},
		},
	}
}

func (e *Engine) appendMonitorLines(clearPrior bool, lines ...wire.LogLineSpec) {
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

func (e *Engine) updateMonitorProgress(progress float64, label string) {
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
		trimmed := strings.TrimRight(raw, " \t")
		if trimmed == "" {
			continue
		}
		lines = append(lines, wire.LogLineSpec{
			Text:     trimmed,
			Severity: classifySolverLine(trimmed),
		})
	}
	return lines
}

func classifySolverLine(line string) types.MessageSeverity {
	upper := strings.ToUpper(line)
	if strings.Contains(upper, "ERROR::") || strings.Contains(upper, "FATAL") {
		return types.SeverityError
	}
	if strings.Contains(upper, "WARNING::") {
		return types.SeverityWarning
	}
	return types.SeverityInfo
}
