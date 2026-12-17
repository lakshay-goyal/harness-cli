package sharedmappers_test

import (
	"testing"

	sharedmappers "harness_cli/internal/mappers/sharedmappers"

	"harness_cli/internal/models/sharedmodels"
)

// T2, T6: the status DTO keeps the priced build cost, the legacy cost and the unknown tokens apart.
func TestToProjectStatusDTOKeepsLegacyAndUnknownCostSeparate(t *testing.T) {
	state := &sharedmodels.ProjectState{Name: "demo", BuildCostUSD: 1.5, LegacyBuildCostUSD: 0.42, UnknownCostTokens: 2000}

	statusDTO := sharedmappers.ToProjectStatusDTO(state)

	if statusDTO.BuildCostUSD != 1.5 || statusDTO.LegacyBuildCostUSD != 0.42 || statusDTO.UnknownCostTokens != 2000 {
		t.Errorf("expected 1.5, 0.42 and 2000, got %+v", statusDTO)
	}
}
