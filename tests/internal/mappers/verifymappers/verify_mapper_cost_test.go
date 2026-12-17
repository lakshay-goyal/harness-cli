package verifymappers_test

import (
	"encoding/json"
	"strings"
	"testing"

	verifymappers "harness_cli/internal/mappers/verifymappers"
)

// The verify output keeps the cost marks: unknown tokens, legacy cost, an unknown run and an estimate.
func TestToVerifyReportDTOCopiesAllFourCostMarks(t *testing.T) {
	report := verifyMapperReport()
	report.Cost.BuildUnknownCostTokens = 1200
	report.Cost.LegacyBuildUSD = 0.5
	report.Cost.HasUnknownCost = true
	report.Cost.CostIsEstimate = true

	reportDTO := verifymappers.ToVerifyReportDTO(report, "report.json", "", true)

	if reportDTO.BuildUnknownCostTokens != 1200 || reportDTO.LegacyBuildUSD != 0.5 {
		t.Errorf("expected unknown tokens 1200 and legacy 0.5, got %d and %v", reportDTO.BuildUnknownCostTokens, reportDTO.LegacyBuildUSD)
	}
	if !reportDTO.HasUnknownCost || !reportDTO.CostIsEstimate {
		t.Errorf("expected both marks to be true, got unknown=%v estimate=%v", reportDTO.HasUnknownCost, reportDTO.CostIsEstimate)
	}
	encoded, err := json.Marshal(reportDTO)
	if err != nil {
		t.Fatal(err)
	}
	for _, wanted := range []string{`"has_unknown_cost":true`, `"cost_is_estimate":true`, `"build_unknown_cost_tokens":1200`, `"legacy_build_usd":0.5`} {
		if !strings.Contains(string(encoded), wanted) {
			t.Errorf("expected json to contain %s, got %s", wanted, encoded)
		}
	}
}
