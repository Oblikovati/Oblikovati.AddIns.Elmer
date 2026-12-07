// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"strconv"
	"strings"

	"oblikovati.org/api/client"
	"oblikovati.org/api/types"
	"oblikovati.org/api/wire"
	"oblikovati.org/elmer/elmer/femmodel"
)

// PanelID is the right-dock Study Panel window id owned by the Elmer workbench.
const PanelID = "com.oblikovati.elmer.panel"

// ShowPanel opens or refreshes the Elmer multiphysics Study Panel on the right dock.
//
// Example:
//
//	_, err := eng.ShowPanel()
func (e *Engine) ShowPanel() (wire.OKResult, error) {
	return e.api.DockableWindows().Set(e.StudyPanelSpec(true))
}

// StudyPanelSpec builds the declarative right-dock Study Panel (`PreferredWidth: 300`,
// `StartupWithEnvironment`) with three PanelAccordions, engineering units, face scoping,
// conditional BC visibility, and a pinned PanelFooterSpec.
//
// Example:
//
//	spec := eng.StudyPanelSpec(true)
//	spec.Placement.PreferredWidth // 300
func (e *Engine) StudyPanelSpec(visible bool) wire.DockableWindowSpec {
	snap := e.uiSnapshot()
	return wire.DockableWindowSpec{
		ID:               PanelID,
		Title:            "Study Panel",
		IconSVG:          panelIconSVG,
		Dock:             types.DockRight,
		Visible:          visible,
		Placement:        studyPanelPlacement(),
		Breadcrumbs:      studyPanelBreadcrumbs(snap),
		HeaderCommandIDs: []string{ShowTreeCommandID, ShowMonitorCommandID},
		Controls:         panelControlsFromSnapshot(snap),
		Footer:           studyPanelFooter(snap.running),
	}
}

func studyPanelPlacement() *wire.DockPlacementSpec {
	return &wire.DockPlacementSpec{
		Slot:           types.DockRight,
		PreferredWidth: defaultRightWidthPx,
		MinWidth:       260,
		MaxWidth:       420,
		Startup:        types.StartupWithEnvironment,
		EnvironmentID:  EnvironmentID,
	}
}

func studyPanelBreadcrumbs(snap engineUISnapshot) []wire.BreadcrumbItem {
	crumbs := []wire.BreadcrumbItem{{ID: "study", Label: "Multiphysics"}}
	if snap.activeBCKind != "" {
		crumbs = append(crumbs, wire.BreadcrumbItem{ID: "bc:" + snap.activeBCKind, Label: strings.ToUpper(snap.activeBCKind[:1]) + snap.activeBCKind[1:]})
	}
	return crumbs
}

func studyPanelFooter(running bool) *wire.PanelFooterSpec {
	return &wire.PanelFooterSpec{
		PrimaryLabel:       "Run Study",
		PrimaryCommandID:   RunStudyCommandID,
		PrimaryDisabled:    running,
		SecondaryLabel:     "Reset",
		SecondaryCommandID: ResetStudyCommandID,
		ApplyNewCommandID:  AddBCCommandID,
		HelpContextID:      "elmer.multiphysics.study",
	}
}

func panelControlsFromSnapshot(snap engineUISnapshot) []wire.PanelControlSpec {
	return []wire.PanelControlSpec{
		equationsAndMaterialAccordion(snap),
		boundaryConditionsAccordion(snap),
		meshAndResultsAccordion(snap),
	}
}

func equationsAndMaterialAccordion(snap engineUISnapshot) wire.PanelControlSpec {
	s := snap.settings
	mat := s.Material
	return wire.PanelControlSpec{
		Kind:  types.PanelAccordion,
		ID:    "acc_equations_material",
		Title: "Coupled Equations & Material",
		Children: []wire.PanelControlSpec{
			client.PanelCheckBox("eq_elasticity", "Linear Elasticity", s.ElasticityEnabled()),
			client.PanelCheckBox("eq_heat", "Heat Transfer", s.HeatEnabled),
			client.PanelCheckBox("eq_electrostatics", "Electrostatics", s.ElectrostaticsEnabled),
			client.PanelDropdown("material_preset", "Material", materialPresetOptions(), mat.Name),
			unitValueEditor("young", "Young's modulus", formatNum(mat.YoungGPa), "GPa", true, snap.validation["young"]),
			unitValueEditor("poisson", "Poisson's ratio", formatNum(mat.Poisson), "", true, snap.validation["poisson"]),
			unitValueEditor("density", "Density", formatNum(mat.DensityGCm3), "g/cm³", true, snap.validation["density"]),
			unitValueEditor("conductivity", "Thermal conductivity", formatNum(mat.ConductivityWMK), "W/(m·K)", s.HeatEnabled, snap.validation["conductivity"]),
			unitValueEditor("permittivity", "Relative permittivity", formatNum(mat.RelPermittivity), "", s.ElectrostaticsEnabled, snap.validation["permittivity"]),
		},
	}
}

func boundaryConditionsAccordion(snap engineUISnapshot) wire.PanelControlSpec {
	l := snap.settings.Load
	kind := snap.activeBCKind
	if kind == "" {
		kind = defaultBCKindFromLoad(l.LoadType)
	}
	refList := client.PanelReferenceList("bc_faces", "Target faces", []string{"face"}, referenceRowsFromRefs(snap.draftFaceRefs))
	refList.Placeholder = "Select faces in viewport"
	children := []wire.PanelControlSpec{
		client.PanelDropdown("bc_kind", "Condition type", bcKindOptions(), kind),
		refList,
	}
	children = append(children, bcMagnitudeControls(kind, l, snap.validation)...)
	children = append(children, client.PanelButton("add_bc", "Add Boundary Condition", AddBCCommandID))
	return wire.PanelControlSpec{
		Kind:     types.PanelAccordion,
		ID:       "acc_boundary_conditions",
		Title:    "Boundary Conditions",
		Children: children,
	}
}

func bcMagnitudeControls(kind string, l femmodel.LoadDefaults, validation map[string]string) []wire.PanelControlSpec {
	return []wire.PanelControlSpec{
		unitValueEditor("load", "Applied force", formatNum(l.LoadN), "N", kind == "force", validation["load"]),
		unitValueEditor("pressure", "Applied pressure", formatNum(l.PressureMPa), "MPa", kind == "pressure", validation["pressure"]),
		unitValueEditor("temperature", "Fixed temperature", formatNum(l.TemperatureK), "K", kind == "temperature", validation["temperature"]),
		unitValueEditor("heat_power", "Heat load", formatNum(l.HeatPowerW), "W", kind == "heat_flux", validation["heat_power"]),
		unitValueEditor("voltage", "Electric potential", formatNum(l.PotentialV), "V", kind == "potential", validation["voltage"]),
	}
}

func meshAndResultsAccordion(snap engineUISnapshot) wire.PanelControlSpec {
	s := snap.settings
	peakVal, peakUnit := peakReadoutFromSnapshot(snap)
	return wire.PanelControlSpec{
		Kind:  types.PanelAccordion,
		ID:    "acc_mesh_results",
		Title: "Mesh & Results",
		Children: []wire.PanelControlSpec{
			unitValueEditor("mesh_size", "Max element size", formatNum(s.Mesh.MaxSizeMM), "mm", true, snap.validation["mesh_size"]),
			{
				Kind:    types.PanelSegmented,
				ID:      "element_order",
				Text:    "Element order",
				Options: elementOrderOptions(),
				Value:   elementOrderLabel(s.Mesh.Order),
			},
			client.PanelDropdown("result_field", "Result field", resultFieldOptions(), snap.resultField),
			{
				Kind:  types.PanelReadout,
				ID:    "readout_peak",
				Text:  "Peak field",
				Value: peakVal,
				Unit:  peakUnit,
			},
		},
	}
}

func peakReadoutFromSnapshot(snap engineUISnapshot) (string, string) {
	if snap.lastResult == nil {
		return "—", ""
	}
	return formatNum(snap.lastResult.Max), snap.lastResult.Unit
}

func unitValueEditor(id, label, val, unit string, visible bool, validationText string) wire.PanelControlSpec {
	return wire.PanelControlSpec{
		Kind:           types.PanelValueEditor,
		ID:             id,
		Text:           label,
		Value:          val,
		Unit:           unit,
		Visible:        boolPtr(visible),
		ValidationText: validationText,
	}
}

func referenceRowsFromRefs(refs []string) []wire.PanelReferenceRow {
	rows := make([]wire.PanelReferenceRow, len(refs))
	for i, r := range refs {
		rows[i] = wire.PanelReferenceRow{Ref: r}
	}
	return rows
}

func materialPresetOptions() []string {
	return []string{"steel", "aluminium", "copper", "silicon", "water", "air"}
}

func bcKindOptions() []string {
	return []string{"fixed", "force", "pressure", "temperature", "heat_flux", "ground", "potential"}
}

func resultFieldOptions() []string {
	return []string{resultFieldVonMises, resultFieldDisplacement, resultFieldTemperature, resultFieldPotential, resultFieldElectricField}
}

func defaultBCKindFromLoad(loadType string) string {
	if loadType == "" {
		return "force"
	}
	return loadType
}

// bcVisibilityPatches builds the incremental PatchControls slice toggling BC magnitude rows
// and equation-dependent material inputs without replacing the Study Panel window.
func bcVisibilityPatches(snap engineUISnapshot) []wire.PanelControlSpec {
	s := snap.settings
	patches := bcMagnitudeControls(snap.activeBCKind, s.Load, snap.validation)
	patches = append(patches,
		unitValueEditor("young", "Young's modulus", formatNum(s.Material.YoungGPa), "GPa", true, snap.validation["young"]),
		unitValueEditor("poisson", "Poisson's ratio", formatNum(s.Material.Poisson), "", true, snap.validation["poisson"]),
		unitValueEditor("density", "Density", formatNum(s.Material.DensityGCm3), "g/cm³", true, snap.validation["density"]),
		unitValueEditor("conductivity", "Thermal conductivity", formatNum(s.Material.ConductivityWMK), "W/(m·K)", s.HeatEnabled, snap.validation["conductivity"]),
		unitValueEditor("permittivity", "Relative permittivity", formatNum(s.Material.RelPermittivity), "", s.ElectrostaticsEnabled, snap.validation["permittivity"]),
		unitValueEditor("mesh_size", "Max element size", formatNum(s.Mesh.MaxSizeMM), "mm", true, snap.validation["mesh_size"]),
		client.PanelDropdown("result_field", "Result field", resultFieldOptions(), snap.resultField),
	)
	return patches
}

func (e *Engine) applyPanelEdit(controlID, value string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.applyResultEdit(controlID, value) {
		return
	}
	if e.applyAggEquationEdit(controlID, value) || e.applyAggMeshEdit(controlID, value) ||
		e.applyAggMaterialEdit(controlID, value) || e.applyAggLoadEdit(controlID, value) {
		e.markResultsStaleLocked()
	}
}

func (e *Engine) applyAggEquationEdit(controlID, value string) bool {
	enabled := strings.EqualFold(strings.TrimSpace(value), "true")
	switch controlID {
	case "eq_elasticity":
		_ = e.analysis.SetEquationEnabled(femmodel.EquationElasticity, enabled)
	case "eq_heat":
		_ = e.analysis.SetEquationEnabled(femmodel.EquationHeat, enabled)
	case "eq_electrostatics":
		_ = e.analysis.SetEquationEnabled(femmodel.EquationElectrostatics, enabled)
	default:
		return false
	}
	return true
}

func (e *Engine) applyAggMeshEdit(controlID, value string) bool {
	m := e.analysis.Mesh()
	switch controlID {
	case "mesh_size":
		m.MaxSizeMM = e.parseControlUnitLocked(controlID, value, "mm", m.MaxSizeMM)
	case "element_order":
		m.Order = parseElementOrder(value, m.Order)
	default:
		return false
	}
	e.analysis.SetMesh(m)
	return true
}

func (e *Engine) applyAggMaterialEdit(controlID, value string) bool {
	if controlID == "material_preset" {
		if preset, err := femmodel.MaterialPreset(strings.TrimSpace(value)); err == nil {
			e.analysis.SetDefaultMaterial(preset)
			return true
		}
		return false
	}
	mat := e.analysis.DefaultMaterial()
	if !e.mutateMaterialFieldLocked(&mat, controlID, value) {
		return false
	}
	e.analysis.SetDefaultMaterial(mat)
	return true
}

func (e *Engine) mutateMaterialFieldLocked(mat *femmodel.MaterialObject, controlID, value string) bool {
	switch controlID {
	case "young":
		mat.YoungGPa = e.parseControlUnitLocked(controlID, value, "GPa", mat.YoungGPa)
	case "poisson":
		mat.Poisson = e.parseControlUnitLocked(controlID, value, "", mat.Poisson)
	case "density":
		mat.DensityGCm3 = e.parseControlUnitLocked(controlID, value, "g/cm³", mat.DensityGCm3)
	case "conductivity":
		mat.ConductivityWMK = e.parseControlUnitLocked(controlID, value, "W/(m·K)", mat.ConductivityWMK)
	case "permittivity":
		mat.RelPermittivity = e.parseControlUnitLocked(controlID, value, "", mat.RelPermittivity)
	default:
		return false
	}
	return true
}

func (e *Engine) applyAggLoadEdit(controlID, value string) bool {
	l := e.analysis.LoadDefaults()
	switch controlID {
	case "bc_kind", "load_type":
		trimmed := strings.TrimSpace(value)
		e.activeBCKind = trimmed
		l.LoadType = trimmed
	case "load":
		l.LoadN = e.parseControlUnitLocked(controlID, value, "N", l.LoadN)
	case "pressure":
		l.PressureMPa = e.parseControlUnitLocked(controlID, value, "MPa", l.PressureMPa)
	case "temperature":
		l.TemperatureK = e.parseControlUnitLocked(controlID, value, "K", l.TemperatureK)
	case "heat_power":
		l.HeatPowerW = e.parseControlUnitLocked(controlID, value, "W", l.HeatPowerW)
	case "voltage":
		l.PotentialV = e.parseControlUnitLocked(controlID, value, "V", l.PotentialV)
	default:
		return false
	}
	e.analysis.SetLoadDefaults(l)
	return true
}

func (e *Engine) applyResultEdit(controlID, value string) bool {
	if controlID != "result_field" {
		return false
	}
	e.resultField = strings.TrimSpace(value)
	return true
}

func (e *Engine) parseControlUnitLocked(controlID, raw, targetUnit string, fallback float64) float64 {
	if e.validationMsg == nil {
		e.validationMsg = make(map[string]string)
	}
	parsed, err := ParseEngineeringInput(raw, targetUnit)
	if err != nil {
		e.validationMsg[controlID] = err.Error()
		return fallback
	}
	delete(e.validationMsg, controlID)
	return parsed
}

func elementOrderOptions() []string { return []string{"linear (order 1)", "quadratic (order 2)"} }

func elementOrderLabel(order int) string {
	if order == 1 {
		return "linear (order 1)"
	}
	return "quadratic (order 2)"
}

func parseElementOrder(value string, fallback int) int {
	switch {
	case strings.HasPrefix(value, "linear"):
		return 1
	case strings.HasPrefix(value, "quadratic"):
		return 2
	default:
		return fallback
	}
}

func formatNum(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }

func panelNum(value string, fallback float64) float64 {
	parsed, err := ParseEngineeringInput(value, "")
	if err != nil {
		return fallback
	}
	return parsed
}

func boolPtr(v bool) *bool { return &v }
