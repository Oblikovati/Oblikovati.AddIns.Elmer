// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
)

// EnvironmentID is the reverse-DNS Parallel Environment id registered by the Elmer workbench.
const EnvironmentID = "com.oblikovati.elmer.env"

// Primary ribbon and panel-action command identifiers owned by the Elmer workbench.
const (
	RunStudyCommandID    = "Elmer.RunStudy"
	AddBCCommandID       = "Elmer.AddBC"
	ShowPanelCommandID   = "Elmer.ShowPanel"
	ShowTreeCommandID    = "Elmer.ShowTree"
	ShowMonitorCommandID = "Elmer.ShowMonitor"
	FinishElmerCommandID = "Elmer.Finish"
	ResetStudyCommandID  = "Elmer.ResetStudy"
)

// Backward-compatible headless aliases preserved for automation/MCP callers that invoke the
// legacy .Assembly command ids without duplicating visible buttons on the Assembly ribbon.
const (
	RunStudyAssemblyCommandID  = "Elmer.RunStudy.Assembly"
	ShowPanelAssemblyCommandID = "Elmer.ShowPanel.Assembly"
)

const (
	elmerRibbonTab        = "Elmer"
	elmerStudyCategory    = "Study"
	elmerWindowsCategory  = "Windows"
	elmerExitCategory     = "Exit"
	defaultLeftWidthPx    = 240
	defaultRightWidthPx   = 300
	defaultBottomHeightPx = 180
)

type commandDef struct {
	id          string
	name        string
	title       string
	tip         string
	category    string
	style       types.ButtonStyle
	placement   types.CommandPlacement
	iconSVG     string
	iconSmall   string
	environment string
}

var elmerDocumentRibbons = []types.RibbonKey{types.PartRibbon, types.AssemblyRibbon}

var workbenchCommandDefs = []commandDef{
	{
		id: RunStudyCommandID, name: "Run Study", title: "Run Elmer Multiphysics Study",
		tip:      "Volume-mesh active bodies, solve coupled equations in ElmerSolver, and display field results.",
		category: elmerStudyCategory, style: types.LargeIconButton, placement: types.PlacementRibbon,
		iconSVG: runStudyIconSVG, environment: EnvironmentID,
	},
	{
		id: AddBCCommandID, name: "Add BC", title: "Add Boundary Condition",
		tip:      "Assign a structural, thermal, or electrostatic boundary condition to scoped faces.",
		category: elmerStudyCategory, style: types.LargeIconButton, placement: types.PlacementRibbon,
		iconSVG: addBCIconSVG, environment: EnvironmentID,
	},
	{
		id: ShowPanelCommandID, name: "Study Panel", title: "Show Elmer Study Panel",
		tip:      "Show the dockable Elmer multiphysics study inspector on the right dock.",
		category: elmerWindowsCategory, style: types.SmallIconButton, placement: types.PlacementRibbon,
		iconSVG: panelIconSVG, iconSmall: panelIconSVG, environment: EnvironmentID,
	},
	{
		id: ShowTreeCommandID, name: "Multiphysics Tree", title: "Show Multiphysics Browser",
		tip:      "Focus the hierarchical Multiphysics browser pane on the left dock.",
		category: elmerWindowsCategory, style: types.SmallIconButton, placement: types.PlacementRibbon,
		iconSVG: treeIconSVG, iconSmall: treeIconSVG, environment: EnvironmentID,
	},
	{
		id: ShowMonitorCommandID, name: "Solver Monitor", title: "Show ElmerSolver Monitor",
		tip:      "Show the ElmerSolver streaming log and progress monitor on the bottom dock.",
		category: elmerWindowsCategory, style: types.SmallIconButton, placement: types.PlacementRibbon,
		iconSVG: logIconSVG, iconSmall: logIconSVG, environment: EnvironmentID,
	},
	{
		id: FinishElmerCommandID, name: "Finish Elmer", title: "Finish Multiphysics Environment",
		tip:      "Exit the Multiphysics (Elmer) Parallel Environment and restore the modeling layout.",
		category: elmerExitCategory, style: types.LargeIconButton, placement: types.PlacementRibbon,
		iconSVG: finishIconSVG, environment: EnvironmentID,
	},
	{
		id: ResetStudyCommandID, name: "Reset Study", title: "Reset Study Parameters",
		tip:       "Restore default equations, material, mesh, and boundary settings.",
		placement: types.PlacementPanelAction,
	},
	{
		id: RunStudyAssemblyCommandID, name: "Run Study (Assembly)", title: "Run Study",
		tip:       "Headless compatibility alias for Elmer.RunStudy.",
		placement: types.PlacementHeadless,
	},
	{
		id: ShowPanelAssemblyCommandID, name: "Study Panel (Assembly)", title: "Study Panel",
		tip:       "Headless compatibility alias for Elmer.ShowPanel.",
		placement: types.PlacementHeadless,
	},
}

// EnvironmentSpec returns the Tier 4 Parallel Environment specification and 1+1+1 dock layout
// for Multiphysics (Elmer).
//
// Example:
//
//	spec := elmer.EnvironmentSpec()
//	spec.ID // "com.oblikovati.elmer.env"
func EnvironmentSpec() wire.EnvironmentSpec {
	return wire.EnvironmentSpec{
		ID:           EnvironmentID,
		DisplayName:  "Multiphysics (Elmer)",
		Description:  "Coupled structural, thermal, and electrostatic finite-element simulation powered by ElmerSolver.",
		ExitLabel:    "Finish Elmer",
		IconSVG:      runStudyIconSVG,
		IconSmallSVG: treeIconSVG,
		Ribbons:      append([]types.RibbonKey(nil), elmerDocumentRibbons...),
		InheritTabs:  []string{"View", "Tools"},
		Layout:       workspaceLayoutSpec(),
	}
}

func workspaceLayoutSpec() *wire.WorkspaceLayoutSpec {
	return &wire.WorkspaceLayoutSpec{
		EnvironmentID:     EnvironmentID,
		LeftBrowserPaneID: TreePaneID,
		LeftWidthPx:       defaultLeftWidthPx,
		RightWindowIDs:    []string{PanelID},
		RightActiveID:     PanelID,
		RightWidthPx:      defaultRightWidthPx,
		BottomWindowIDs:   []string{MonitorID},
		BottomActiveID:    MonitorID,
		BottomHeightPx:    defaultBottomHeightPx,
	}
}

// Start performs one-time host initialization: registers the Parallel Environment, unified
// multi-ribbon commands, and StartupWithEnvironment 1+1+1 surfaces.
//
// Example:
//
//	err := eng.Start()
func (e *Engine) Start() error {
	if err := e.RegisterParallelEnvironment(); err != nil {
		return err
	}
	if err := e.RegisterCommands(); err != nil {
		return err
	}
	return e.initWorkspaceSurfaces()
}

// RegisterParallelEnvironment registers the Multiphysics (Elmer) Tier 4 Parallel Environment.
//
// Example:
//
//	err := eng.RegisterParallelEnvironment()
func (e *Engine) RegisterParallelEnvironment() error {
	_, err := e.api.UI().RegisterParallelEnvironment(EnvironmentSpec())
	return err
}

// RegisterCommands registers the unified Part+Assembly ribbon commands plus panel-action and
// headless compatibility commands.
//
// Example:
//
//	err := eng.RegisterCommands()
func (e *Engine) RegisterCommands() error {
	for _, def := range workbenchCommandDefs {
		if _, err := e.api.Commands().Create(buildCommandArgs(def)); err != nil {
			return err
		}
	}
	return nil
}

// FinishEnvironment exits the Multiphysics (Elmer) Parallel Environment back to CAD modeling.
//
// Example:
//
//	_, err := eng.FinishEnvironment()
func (e *Engine) FinishEnvironment() (wire.OKResult, error) {
	e.clearAllOverlays()
	return e.api.UI().ExitParallelEnvironment()
}

func buildCommandArgs(def commandDef) wire.CreateCommandArgs {
	args := wire.CreateCommandArgs{
		ID:              def.id,
		DisplayName:     def.name,
		Tooltip:         def.tip,
		TooltipTitle:    def.title,
		TooltipExpanded: def.tip,
		Placement:       def.placement,
	}
	if def.placement == types.PlacementRibbon {
		args.Tab = elmerRibbonTab
		args.Category = def.category
		args.ButtonStyle = def.style
		args.IconSVG = def.iconSVG
		args.IconSmallSVG = def.iconSmall
		args.EnvironmentID = def.environment
		args.Ribbons = append([]types.RibbonKey(nil), elmerDocumentRibbons...)
	}
	return args
}
