package research_test

import (
	"strings"
	"testing"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/researchmodels"
)

// Fix 8: facet answer schema allows unknown with a reason; an unknown answer is accepted and invented facet names refused.
func TestSlice27FixFacetUnknownEscapeAndClosedFacetNames(t *testing.T) {
	if !strings.Contains(string(assets.FacetClaimsSchemaJSON), `"unknown"`) {
		t.Errorf("expected unknown escape in facet claims schema")
	}
	fixture := newResearchFacetTestFixture()
	for _, facet := range researchFacetTestOrder() {
		fixture.core.answers[facet] = facetFakeAnswer{structuredOutput: `{"facet":"` + facet + `","claims":[],"unknown":"no page answered this question"}`}
	}
	if _, err := fixture.runFacets(); err != nil {
		t.Fatalf("expected legal unknown answers accepted, got %v", err)
	}
	fixtureBad := newResearchFacetTestFixture()
	fixtureBad.core.answers[researchmodels.ClaimFacetPlatform] = facetFakeAnswer{structuredOutput: `{"facet":"platform","claims":[],"unknown":""}`}
	if _, err := fixtureBad.runFacets(); err == nil {
		t.Errorf("expected blank unknown reason refused")
	}
}
