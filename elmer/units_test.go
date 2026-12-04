// SPDX-License-Identifier: GPL-2.0-only

package elmer

import (
	"math"
	"strings"
	"testing"
)

func TestEngineeringToSIConversions(t *testing.T) {
	if got := GPaToPa(210); got != 2.1e11 {
		t.Errorf("GPaToPa(210) = %v, want 2.1e11", got)
	}
	if got := MPaToPa(10); got != 1.0e7 {
		t.Errorf("MPaToPa(10) = %v, want 1e7", got)
	}
	if got := PaToMPa(2.384e8); math.Abs(got-238.4) > 1e-9 {
		t.Errorf("PaToMPa(2.384e8) = %v, want 238.4", got)
	}
	if got := MMToM(5); math.Abs(got-0.005) > 1e-12 {
		t.Errorf("MMToM(5) = %v, want 0.005", got)
	}
	if got := MToMM(0.0025); math.Abs(got-2.5) > 1e-12 {
		t.Errorf("MToMM(0.0025) = %v, want 2.5", got)
	}
	if got := GCm3ToKgM3(7.9); got != 7900 {
		t.Errorf("GCm3ToKgM3(7.9) = %v, want 7900", got)
	}
	if got := HeatPowerToFluxWM2(50, 0.02); math.Abs(got-2500) > 1e-9 {
		t.Errorf("HeatPowerToFluxWM2(50, 0.02) = %v, want 2500", got)
	}
	if got := HeatPowerToFluxWM2(50, 0); got != 50 {
		t.Errorf("HeatPowerToFluxWM2(50, 0) = %v, want 50", got)
	}
}

func TestParseEngineeringInputConversionsAndErrors(t *testing.T) {
	cases := []struct {
		raw    string
		target string
		want   float64
	}{
		{"210", "GPa", 210},
		{"210 GPa", "GPa", 210},
		{"210000 MPa", "GPa", 210},
		{"2.1e11 Pa", "GPa", 210},
		{"10 MPa", "MPa", 10},
		{"0.01 GPa", "MPa", 10},
		{"1.5 kN", "N", 1500},
		{"0.05 kW", "W", 50},
		{"350 K", "K", 350},
		{"25 °C", "K", 298.15},
		{"25 degC", "K", 298.15},
		{"0.012 kV", "V", 12},
		{"5 mm", "mm", 5},
		{"0.5 cm", "mm", 5},
		{"0.005 m", "mm", 5},
		{"7900 kg/m³", "g/cm³", 7.9},
		{"45 W/(m·K)", "W/(m·K)", 45},
		{"0.3", "", 0.3},
	}
	for _, tc := range cases {
		got, err := ParseEngineeringInput(tc.raw, tc.target)
		if err != nil {
			t.Fatalf("ParseEngineeringInput(%q, %q) unexpected error: %v", tc.raw, tc.target, err)
		}
		if math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("ParseEngineeringInput(%q, %q) = %v, want %v", tc.raw, tc.target, got, tc.want)
		}
	}

	errCases := []struct {
		raw, target, wantSub string
	}{
		{"", "GPa", "empty"},
		{"abc", "MPa", "invalid number"},
		{"12 V", "GPa", "incompatible"},
		{"100 F", "K", "incompatible"},
		{"10 bar", "unknown_unit", "unknown target unit"},
	}
	for _, tc := range errCases {
		if _, err := ParseEngineeringInput(tc.raw, tc.target); err == nil || !strings.Contains(err.Error(), tc.wantSub) {
			t.Errorf("ParseEngineeringInput(%q, %q) error = %v, want substring %q", tc.raw, tc.target, err, tc.wantSub)
		}
	}
}
