// SPDX-License-Identifier: GPL-2.0-only

package vtu

import (
	"encoding/xml"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
)

// Result holds one ElmerSolver VTU snapshot: node coordinates in file order, plus every
// PointData field keyed by its original DataArray Name.
type Result struct {
	Points [][3]float64
	fields map[string]dataArray
}

type dataArray struct {
	values []float64
	comps  int
}

type vtkFile struct {
	Grid unstructuredGridXML `xml:"UnstructuredGrid"`
}

type unstructuredGridXML struct {
	Pieces []pieceXML `xml:"Piece"`
}

type pieceXML struct {
	NumberOfPoints int          `xml:"NumberOfPoints,attr"`
	PointData      pointDataXML `xml:"PointData"`
	Points         pointsXML    `xml:"Points"`
}

type pointDataXML struct {
	Arrays []dataArrayXML `xml:"DataArray"`
}

type pointsXML struct {
	Array dataArrayXML `xml:"DataArray"`
}

type dataArrayXML struct {
	Name       string `xml:"Name,attr"`
	Components int    `xml:"NumberOfComponents,attr"`
	Format     string `xml:"format,attr"`
	FormatUp   string `xml:"FORMAT,attr"`
	Text       string `xml:",chardata"`
}

// ReadFile parses path as an ElmerSolver-written ASCII VTU, supporting one or more
// <Piece> blocks and case-insensitive format attributes.
//
// Example:
//
//	r, err := vtu.ReadFile("case_t0001.vtu")
//	vonMises, comps, ok := r.Field("von mises")
func ReadFile(path string) (*Result, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("vtu: read %s: %w", path, err)
	}
	var doc vtkFile
	if err := xml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("vtu: parse %s as VTU XML: %w", path, err)
	}
	res, err := resultFromPieces(doc.Grid.Pieces)
	if err != nil {
		return nil, fmt.Errorf("vtu: %s: %w", path, err)
	}
	return res, nil
}

func resultFromPieces(pieces []pieceXML) (*Result, error) {
	if len(pieces) == 0 {
		return &Result{fields: make(map[string]dataArray)}, nil
	}
	merged := &Result{fields: make(map[string]dataArray)}
	for _, p := range pieces {
		pts, err := parsePoints(p.Points.Array, p.NumberOfPoints)
		if err != nil {
			return nil, err
		}
		flds, err := parseFields(p.PointData.Arrays, len(pts))
		if err != nil {
			return nil, err
		}
		merged.Points = append(merged.Points, pts...)
		for name, d := range flds {
			cur := merged.fields[name]
			cur.comps = d.comps
			cur.values = append(cur.values, d.values...)
			merged.fields[name] = cur
		}
	}
	return merged, nil
}

func parsePoints(arr dataArrayXML, declared int) ([][3]float64, error) {
	vals, err := parseAsciiArray(arr)
	if err != nil {
		return nil, err
	}
	if len(vals)%3 != 0 {
		return nil, fmt.Errorf("vtu: Points array has %d values, want a multiple of 3 (x,y,z per node)", len(vals))
	}
	if len(vals) == 0 && declared > 0 {
		return nil, fmt.Errorf("vtu: Points DataArray is missing or empty, but Piece declares NumberOfPoints=%d", declared)
	}
	pts := make([][3]float64, len(vals)/3)
	for i := range pts {
		pts[i] = [3]float64{vals[3*i], vals[3*i+1], vals[3*i+2]}
	}
	return pts, nil
}

func parseFields(arrs []dataArrayXML, nPoints int) (map[string]dataArray, error) {
	fields := make(map[string]dataArray, len(arrs))
	for _, a := range arrs {
		vals, err := parseAsciiArray(a)
		if err != nil {
			return nil, err
		}
		comps := componentsOf(a)
		if err := checkFieldShape(a.Name, len(vals), comps, nPoints); err != nil {
			return nil, err
		}
		fields[a.Name] = dataArray{values: vals, comps: comps}
	}
	return fields, nil
}

func checkFieldShape(name string, gotLen, comps, nPoints int) error {
	want := comps * nPoints
	if gotLen != want {
		return fmt.Errorf("vtu: DataArray %q has %d values, want %d (%d comps x %d points)",
			name, gotLen, want, comps, nPoints)
	}
	return nil
}

func componentsOf(a dataArrayXML) int {
	if a.Components == 0 {
		return 1
	}
	return a.Components
}

func parseAsciiArray(a dataArrayXML) ([]float64, error) {
	format := a.Format
	if format == "" {
		format = a.FormatUp
	}
	if format != "" && !strings.EqualFold(format, "ascii") {
		return nil, fmt.Errorf("vtu: DataArray %q has format %q, want \"ascii\" "+
			"(the deck's ResultOutput solver must set Binary Output = False)", a.Name, format)
	}
	tokens := strings.Fields(a.Text)
	vals := make([]float64, len(tokens))
	for i, s := range tokens {
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil, fmt.Errorf("vtu: DataArray %q value %d (%q) is not a float: %w", a.Name, i, s, err)
		}
		vals[i] = v
	}
	return vals, nil
}

// Field looks up a point-data field by name, matching case- and space/underscore-insensitively.
func (r *Result) Field(name string) ([]float64, int, bool) {
	want := normalizeFieldName(name)
	for storedName, d := range r.fields {
		if normalizeFieldName(storedName) == want {
			return d.values, d.comps, true
		}
	}
	return nil, 0, false
}

func normalizeFieldName(name string) string {
	stripped := strings.NewReplacer(" ", "", "_", "").Replace(name)
	return strings.ToLower(stripped)
}

// NaNCheck reports an error if any point coordinate or field entry contains NaN or +-Inf.
func (r *Result) NaNCheck() error {
	for i, p := range r.Points {
		for k, v := range p {
			if math.IsNaN(v) || math.IsInf(v, 0) {
				return fmt.Errorf("vtu: point %d coord %d is non-finite: %v", i, k, v)
			}
		}
	}
	for name, d := range r.fields {
		if i, bad := firstNonFinite(d.values); bad {
			return fmt.Errorf("vtu: field %q has a non-finite value at index %d: %v", name, i, d.values[i])
		}
	}
	return nil
}

func firstNonFinite(vals []float64) (int, bool) {
	for i, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return i, true
		}
	}
	return 0, false
}
