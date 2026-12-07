// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"oblikovati.org/api/wire"
	"oblikovati.org/elmer/elmer/femmodel"
)

// resolveBodyMaterials queries the host material library for each solid body carrying a
// non-empty MaterialID, converting host material units into femmodel.MaterialObject and
// filling any zero/absent properties from fallback.
func (e *Engine) resolveBodyMaterials(solids []wire.BodyInfo, fallback femmodel.MaterialObject) map[int]femmodel.MaterialObject {
	if e.host == nil || len(solids) == 0 {
		return nil
	}
	out := make(map[int]femmodel.MaterialObject, len(solids))
	for i, b := range solids {
		if b.MaterialID == "" {
			continue
		}
		info, err := e.api.Materials().Get(b.MaterialID)
		if err != nil {
			continue
		}
		out[i+1] = materialObjectFromHost(info, fallback)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func materialObjectFromHost(info wire.MaterialInfo, fallback femmodel.MaterialObject) femmodel.MaterialObject {
	m := fallback
	if info.DisplayName != "" {
		m.Name = info.DisplayName
	} else if info.ID != "" {
		m.Name = info.ID
	}
	applyHostMechanical(&m, info)
	applyHostThermalAndEM(&m, info)
	return m
}

func applyHostMechanical(m *femmodel.MaterialObject, info wire.MaterialInfo) {
	if info.Mechanical.YoungsModulus > 0 {
		m.YoungGPa = info.Mechanical.YoungsModulus
	}
	if info.Mechanical.PoissonsRatio > 0 && info.Mechanical.PoissonsRatio < 0.5 {
		m.Poisson = info.Mechanical.PoissonsRatio
	}
	if info.Mechanical.YieldStrength > 0 {
		m.YieldMPa = info.Mechanical.YieldStrength
	}
	if info.Density > 0 {
		m.DensityGCm3 = info.Density
	}
}

func applyHostThermalAndEM(m *femmodel.MaterialObject, info wire.MaterialInfo) {
	if info.Thermal.Conductivity > 0 {
		m.ConductivityWMK = info.Thermal.Conductivity
	}
	if info.Thermal.SpecificHeat > 0 {
		m.HeatCapacityJkgK = info.Thermal.SpecificHeat
	}
	if info.Thermal.ExpansionCoeff != 0 {
		m.ThermalExpansion = info.Thermal.ExpansionCoeff
	}
	if info.Electrical.RelativePermittivity > 0 {
		m.RelPermittivity = info.Electrical.RelativePermittivity
	}
	if info.Electrical.Resistivity > 0 {
		m.ElectricConductivity = 1.0 / info.Electrical.Resistivity
	}
	if info.Magnetic.IsMagnetic() && info.Magnetic.RelativePermeability > 0 {
		m.RelPermeability = info.Magnetic.RelativePermeability
	}
}
