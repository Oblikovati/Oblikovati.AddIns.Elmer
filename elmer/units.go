// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

const modelUnitM = 0.01

const (
	gpaToPaScale    = 1.0e9
	mpaToPaScale    = 1.0e6
	mmToMScale      = 1.0e-3
	gcm3ToKgM3Scale = 1.0e3
	kelvinZeroC     = 273.15
)

// GPaToPa converts an engineering modulus in gigapascals to SI pascals.
func GPaToPa(gpa float64) float64 { return gpa * gpaToPaScale }

// MPaToPa converts an engineering stress or pressure in megapascals to SI pascals.
func MPaToPa(mpa float64) float64 { return mpa * mpaToPaScale }

// PaToMPa converts an SI stress in pascals to megapascals for HUD display.
func PaToMPa(pa float64) float64 { return pa / mpaToPaScale }

// MMToM converts an engineering length in millimetres to SI metres.
func MMToM(mm float64) float64 { return mm * mmToMScale }

// MToMM converts an SI length or displacement in metres to millimetres for HUD display.
func MToMM(m float64) float64 { return m / mmToMScale }

// GCm3ToKgM3 converts an engineering density in g/cm³ to SI kg/m³.
func GCm3ToKgM3(gcm3 float64) float64 { return gcm3 * gcm3ToKgM3Scale }

// HeatPowerToFluxWM2 converts an engineering heat load in watts over areaM2 (m²) into SI
// heat flux (W/m²). Non-positive areas default to unit area (1 m²).
func HeatPowerToFluxWM2(watts, areaM2 float64) float64 {
	if areaM2 <= 0 {
		return watts
	}
	return watts / areaM2
}

// ParseEngineeringInput parses a user-entered value (bare number or number + unit suffix,
// with or without whitespace) and normalizes it into targetUnit ("GPa", "MPa", "N", "W",
// "K", "V", "mm", "g/cm³", "W/(m·K)", "Pa·s", or ""). Rejects NaN/Inf and incompatible units.
//
// Example:
//
//	gpa, err := elmer.ParseEngineeringInput("210000 MPa", "GPa") // 210, nil
func ParseEngineeringInput(raw, targetUnit string) (float64, error) {
	numStr, suffix, err := splitNumericAndSuffix(raw, targetUnit)
	if err != nil {
		return 0, err
	}
	val, err := strconv.ParseFloat(numStr, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
		return 0, fmt.Errorf("elmer: invalid number in %q (expected finite numeric value in %q)", raw, targetUnit)
	}
	if suffix == "" || targetUnit == "" {
		return val, nil
	}
	return convertUnitSuffix(val, suffix, targetUnit, raw)
}

func splitNumericAndSuffix(raw, targetUnit string) (string, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", fmt.Errorf("elmer: empty input %q, want numeric value in %q", raw, targetUnit)
	}
	fields := strings.Fields(trimmed)
	if len(fields) > 1 {
		return fields[0], strings.Join(fields[1:], ""), nil
	}
	idx := numericPrefixEnd(trimmed)
	if idx == 0 {
		return trimmed, "", nil
	}
	return trimmed[:idx], strings.TrimSpace(trimmed[idx:]), nil
}

func numericPrefixEnd(s string) int {
	i := scanSign(s, 0)
	i, intDigits := scanDigits(s, i)
	fracDigits := 0
	if i < len(s) && s[i] == '.' {
		i, fracDigits = scanDigits(s, i+1)
	}
	if intDigits+fracDigits == 0 {
		return 0
	}
	return scanExponent(s, i)
}

func scanSign(s string, i int) int {
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		return i + 1
	}
	return i
}

func scanDigits(s string, i int) (int, int) {
	start := i
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return i, i - start
}

func scanExponent(s string, i int) int {
	if i >= len(s) || (s[i] != 'e' && s[i] != 'E') {
		return i
	}
	next := scanSign(s, i+1)
	end, count := scanDigits(s, next)
	if count == 0 {
		return i
	}
	return end
}

// exactUnitScales handles case-sensitive SI prefixes where 'M' (mega, 1e6) and 'm'
// (milli, 1e-3) must NOT be folded together by strings.ToLower.
var exactUnitScales = map[string]map[string]float64{
	"N": {"MN": 1e6, "mN": 1e-3},
	"W": {"MW": 1e6, "mW": 1e-3},
	"V": {"MV": 1e6, "mV": 1e-3},
}

var linearUnitScales = map[string]map[string]float64{
	"GPa":     {"gpa": 1, "mpa": 1e-3, "kpa": 1e-6, "pa": 1e-9},
	"MPa":     {"mpa": 1, "gpa": 1e3, "kpa": 1e-3, "pa": 1e-6},
	"N":       {"n": 1, "kn": 1e3},
	"W":       {"w": 1, "kw": 1e3},
	"V":       {"v": 1, "kv": 1e3},
	"mm":      {"mm": 1, "cm": 10, "m": 1000},
	"g/cm³":   {"g/cm³": 1, "g/cm3": 1, "kg/m³": 1e-3, "kg/m3": 1e-3},
	"W/(m·K)": {"w/(m·k)": 1, "w/(m*k)": 1, "w/mk": 1},
	"Pa·s":    {"pa·s": 1, "pa*s": 1, "pas": 1, "mpa·s": 1e-3, "cp": 1e-3},
}

func convertUnitSuffix(val float64, suffix, targetUnit, raw string) (float64, error) {
	if targetUnit == "K" {
		return convertTemperatureSuffix(val, strings.ToLower(suffix), raw)
	}
	if exact, ok := exactUnitScales[targetUnit]; ok {
		if factor, found := exact[suffix]; found {
			return val * factor, nil
		}
	}
	table, ok := linearUnitScales[targetUnit]
	if !ok {
		return 0, fmt.Errorf("elmer: unknown target unit %q for input %q", targetUnit, raw)
	}
	factor, ok := table[strings.ToLower(suffix)]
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
