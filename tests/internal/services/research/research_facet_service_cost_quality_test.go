package research_test

import (
	"testing"

	"harness_cli/internal/types"
)

// M6: facets.json and the log line of a facet keep the cost mark: an unknown run and an estimate.
func TestRunFacetsKeepsTheCostMarksInTheRecordAndTheLog(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	for _, facet := range researchFacetTestOrder() {
		fixture.core.answers[facet] = facetFakeAnswer{structuredOutput: researchFacetValidOutput(facet, 1), costUSD: 0.1, costSource: types.CostSourceOpenRouterCost}
	}
	unknownFacet := researchFacetTestOrder()[0]
	estimateFacet := researchFacetTestOrder()[1]
	fixture.core.answers[unknownFacet] = facetFakeAnswer{structuredOutput: researchFacetValidOutput(unknownFacet, 1), costSource: types.CostSourceUnknown}
	fixture.core.answers[estimateFacet] = facetFakeAnswer{structuredOutput: researchFacetValidOutput(estimateFacet, 1), costUSD: 0.1, costSource: types.CostSourceClaudeListPrice}

	_, err := fixture.runFacets()

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	progress := researchFacetRequireProgress(t, fixture.memoryStore)
	if record := researchFacetRecord(t, progress, unknownFacet); !record.HasUnknownCost || record.CostIsEstimate {
		t.Errorf("expected the unknown mark only, got %+v", record.CostQuality)
	}
	if record := researchFacetRecord(t, progress, estimateFacet); record.HasUnknownCost || !record.CostIsEstimate {
		t.Errorf("expected the estimate mark only, got %+v", record.CostQuality)
	}
	if record := researchFacetRecord(t, progress, researchFacetTestOrder()[2]); record.HasUnknownCost || record.CostIsEstimate {
		t.Errorf("expected no mark for an exact cost, got %+v", record.CostQuality)
	}
	for _, line := range researchFacetLogLines(t, fixture.logBuffer) {
		hasUnknownCost, _ := line["has_unknown_cost"].(bool)
		costIsEstimate, _ := line["cost_is_estimate"].(bool)
		if line["facet"] == unknownFacet && !hasUnknownCost {
			t.Errorf("expected has_unknown_cost in the log line of %s, got %v", unknownFacet, line)
		}
		if line["facet"] == estimateFacet && !costIsEstimate {
			t.Errorf("expected cost_is_estimate in the log line of %s, got %v", estimateFacet, line)
		}
	}
}

// M6: the summary line "research facets finished" keeps the marks of the facets next to its dollars.
func TestRunFacetsSummaryLineKeepsTheCostMarks(t *testing.T) {
	fixture := newResearchFacetTestFixture()
	for _, facet := range researchFacetTestOrder() {
		fixture.core.answers[facet] = facetFakeAnswer{structuredOutput: researchFacetValidOutput(facet, 1), costUSD: 0.1, costSource: types.CostSourceOpenRouterCost}
	}
	unknownFacet := researchFacetTestOrder()[0]
	fixture.core.answers[unknownFacet] = facetFakeAnswer{structuredOutput: researchFacetValidOutput(unknownFacet, 1), costSource: types.CostSourceUnknown}
	estimateFacet := researchFacetTestOrder()[1]
	fixture.core.answers[estimateFacet] = facetFakeAnswer{structuredOutput: researchFacetValidOutput(estimateFacet, 1), costUSD: 0.1, costSource: types.CostSourceClaudeListPrice}

	if _, err := fixture.runFacets(); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	found := false
	for _, line := range researchFacetLogLines(t, fixture.logBuffer) {
		if line["msg"] != "research facets finished" {
			continue
		}
		found = true
		hasUnknownCost, _ := line["has_unknown_cost"].(bool)
		costIsEstimate, _ := line["cost_is_estimate"].(bool)
		if !hasUnknownCost || !costIsEstimate {
			t.Errorf("expected both marks on the summary line, got %v", line)
		}
	}
	if !found {
		t.Error("expected a summary line")
	}
}
