// SPDX-License-Identifier: GPL-2.0-only

package elmer

import _ "embed"

var (
	//go:embed icons/cmd-elmer-run-32.svg
	runStudyIconSVG string

	//go:embed icons/cmd-elmer-bc-32.svg
	addBCIconSVG string

	//go:embed icons/cmd-elmer-panel-16.svg
	panelIconSVG string

	//go:embed icons/cmd-elmer-tree-16.svg
	treeIconSVG string

	//go:embed icons/cmd-elmer-log-16.svg
	logIconSVG string

	//go:embed icons/cmd-finish-elmer-32.svg
	finishIconSVG string
)

// EmbeddedCommandIcons returns every embedded Pure SVG 1.1 Dual-Theme command icon keyed by
// its source filename under elmer/icons/.
//
// Example:
//
//	icons := elmer.EmbeddedCommandIcons()
//	svg := icons["cmd-elmer-run-32.svg"]
func EmbeddedCommandIcons() map[string]string {
	return map[string]string{
		"cmd-elmer-run-32.svg":    runStudyIconSVG,
		"cmd-elmer-bc-32.svg":     addBCIconSVG,
		"cmd-elmer-panel-16.svg":  panelIconSVG,
		"cmd-elmer-tree-16.svg":   treeIconSVG,
		"cmd-elmer-log-16.svg":    logIconSVG,
		"cmd-finish-elmer-32.svg": finishIconSVG,
	}
}
