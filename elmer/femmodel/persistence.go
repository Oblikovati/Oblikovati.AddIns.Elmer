// SPDX-License-Identifier: GPL-2.0-only

package femmodel

import (
	"encoding/json"
	"fmt"
)

type analysisDTO struct {
	Version           int              `json:"version"`
	Solver            SolverObject     `json:"solver"`
	Mesh              MeshObject       `json:"mesh"`
	Material          MaterialObject   `json:"material"`
	Equations         []EquationObject `json:"equations"`
	EquationsExplicit bool             `json:"equationsExplicit"`
	LoadDefaults      LoadDefaults     `json:"loadDefaults"`
	Boundaries        []BoundaryObject `json:"boundaries,omitempty"`
}

// MarshalJSON serializes an Analysis aggregate to versioned JSON for study persistence.
//
// Example:
//
//	raw, err := analysis.MarshalJSON()
func (a *Analysis) MarshalJSON() ([]byte, error) {
	dto := analysisDTO{
		Version:           1,
		Solver:            a.solver,
		Mesh:              a.mesh,
		Material:          a.material,
		Equations:         a.Equations(),
		EquationsExplicit: a.equationsExplicit,
		LoadDefaults:      a.loadDefaults,
		Boundaries:        a.Boundaries(),
	}
	return json.Marshal(dto)
}

// UnmarshalAnalysis restores an Analysis aggregate from JSON produced by MarshalJSON.
//
// Example:
//
//	a, err := femmodel.UnmarshalAnalysis(raw)
func UnmarshalAnalysis(data []byte) (*Analysis, error) {
	var dto analysisDTO
	if err := json.Unmarshal(data, &dto); err != nil {
		return nil, fmt.Errorf("femmodel: unmarshal analysis JSON: %w", err)
	}
	if dto.Version != 1 {
		return nil, fmt.Errorf("femmodel: unsupported study schema version %d, want 1", dto.Version)
	}
	a := &Analysis{
		solver:            dto.Solver,
		mesh:              dto.Mesh,
		material:          dto.Material,
		equations:         dto.Equations,
		equationsExplicit: dto.EquationsExplicit,
		loadDefaults:      dto.LoadDefaults,
	}
	for _, bc := range dto.Boundaries {
		a.AddBoundary(bc)
	}
	return a, nil
}
