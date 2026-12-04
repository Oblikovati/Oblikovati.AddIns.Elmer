// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"fmt"
	"strconv"
	"strings"
)

// modelUnitM is the host length unit expressed in metres: the kernel length unit is the
// centimetre (1 model unit = 0.01 m, see ADR-0042 / units of measure #146 in the host
// repo). ElmerSolver's SIF decks and meshfmt.Mesh use SI (metres/Pa/W/K/V).
const modelUnitM = 0.01

// Engineering-to-SI scale factors used across the panel, mesher, deck writer, and legend.
const (
	gpaToPaScale    = 1.0e9
	mpaToPaScale    = 1.0e6
	mmToMScale      = 1.0e-3
	gcm3ToKgM3Scale = 1.0e3
	kelvinZeroC     = 273.15
)

// GPaToPa converts an engineering modulus in gigapascals to SI pascals.
//
// Example:
//
//	pa := elmer.GPaToPa(210) // 2.1e11
func GPaToPa(gpa float64) float64 {
	return gpa * gpaToPaScale
}

// MPaToPa converts an engineering stress or pressure in megapascals to SI pascals.
//
// Example:
//
//	pa := elmer.MPaToPa(10) // 1e7
func MPaToPa(mpa float64) float64 {
	return mpa * mpaToPaScale
}

// PaToMPa converts an SI stress in pascals to megapascals for HUD display.
//
// Example:
//
//	mpa := elmer.PaToMPa(2.384e8) // 238.4
func PaToMPa(pa float64) float64 {
	return pa / mpaToPaScale
}

// MMToM converts an engineering length in millimetres to SI metres.
//
// Example:
//
//	m := elmer.MMToM(5) // 0.005
func MMToM(mm float64) float64 {
	return mm * mmToMScale
}

// MToMM converts an SI length or displacement in metres to millimetres for HUD display.
//
// Example:
//
//	mm := elmer.MToMM(0.001) // 1.0
func MToMM(m float64) float64 {
	return m / mmToMScale
}

// GCm3ToKgM3 converts an engineering density in g/cm³ to SI kg/m³.
//
// Example:
//
//	rho := elmer.GCm3ToKgM3(7.9) // 7900
func GCm3ToKgM3(gcm3 float64) float64 {
	return gcm3 * gcm3ToKgM3Scale
}

// HeatPowerToFluxWM2 converts an engineering heat load in watts over areaM2 (m²) into SI
// heat flux (W/m²). Non-positive areas default to unit area (1 m²).
//
// Example:
//
//	flux := elmer.HeatPowerToFluxWM2(50, 0.01) // 5000
func HeatPowerToFluxWM2(watts, areaM2 float64) float64 {
	if areaM2 <= 0 {
		return watts
	}
	return watts / areaM2
}

// ParseEngineeringInput parses a user-entered value (bare number or number + unit suffix)
// and normalizes it into targetUnit ("GPa", "MPa", "N", "W", "K", "V", "mm", "g/cm³",
// "W/(m·K)", or ""). Incompatible suffixes return an error naming the offending input.
//
// Example:
//
//	gpa, err := elmer.ParseEngineeringInput("210000 MPa", "GPa") // 210, nil
func ParseEngineeringInput(raw, targetUnit string) (float64, error) {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return 0, fmt.Errorf("elmer: empty input %q, want numeric value in %q", raw, targetUnit)
	}
	val, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0, fmt.Errorf("elmer: invalid number in %q (expected numeric value in %q): %w", raw, targetUnit, err)
	}
	if len(fields) == 1 || targetUnit == "" {
		return val, nil
	}
	suffix := strings.Join(fields[1:], "")
	return convertUnitSuffix(val, suffix, targetUnit, raw)
}

var linearUnitScales = map[string]map[string]float64{
	"GPa":     {"gpa": 1, "mpa": 1e-3, "kpa": 1e-6, "pa": 1e-9},
	"MPa":     {"mpa": 1, "gpa": 1e3, "kpa": 1e-3, "pa": 1e-6},
	"N":       {"n": 1, "kn": 1e3, "mn": 1e-3},
	"W":       {"w": 1, "kw": 1e3, "mw": 1e-3},
	"V":       {"v": 1, "kv": 1e3, "mv": 1e-3},
	"mm":      {"mm": 1, "cm": 10, "m": 1000},
	"g/cm³":   {"g/cm³": 1, "g/cm3": 1, "kg/m³": 1e-3, "kg/m3": 1e-3},
	"W/(m·K)": {"w/(m·k)": 1, "w/(m*k)": 1, "w/mk": 1},
}

func convertUnitSuffix(val float64, suffix, targetUnit, raw string) (float64, error) {
	norm := strings.ToLower(suffix)
	if targetUnit == "K" {
		return convertTemperatureSuffix(val, norm, raw)
	}
	table, ok := linearUnitScales[targetUnit]
	if !ok {
		return 0, fmt.Errorf("elmer: unknown target unit %q for input %q", targetUnit, raw)
	}
	factor, ok := table[norm]
	if !ok {
		return 0, fmt.Errorf("elmer: unit %q in %q is incompatible with expected %q", suffix, raw, targetUnit)
	}
	return val * factor, nil
}

func convertTemperatureSuffix(val float64, normSuffix, raw string) (float64, error) {
	switch normSuffix {
	case "k":
		return val, nil
	case "c", "°c", "degc":
		return val + kelvinZeroC, nil
	default:
		return 0, fmt.Errorf("elmer: temperature unit in %q is incompatible with expected \"K\" (or °C)", raw)
	}
}
