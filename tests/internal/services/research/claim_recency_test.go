package research_test

import (
	"testing"

	research "harness_cli/internal/services/research"

	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/testutil"
)

// T19
func TestClaimRecencyFlagsOldPlatformAndPricingClaims(t *testing.T) {
	t.Run("staleness by published date", func(t *testing.T) {
		testCases := []struct {
			name           string
			publishedDates []string
			expectedStale  bool
		}{
			{"one day older than 12 months", []string{"2025-11-27"}, true},
			{"exactly 12 months", []string{"2025-11-28"}, false},
			{"month only, older", []string{"2025-11"}, true},
			{"month only, recent", []string{"2026-01"}, false},
			{"empty date", []string{""}, true},
			{"free text", []string{"last year"}, true},
			{"no dates", []string{}, true},
			{"month 13 does not parse", []string{"2025-13"}, true},
			{"30 February does not parse", []string{"2025-02-30"}, true},
			{"the newest date counts", []string{"2019-01", "2026-05-01"}, false},
			{"garbage next to a recent month", []string{"garbage", "2026-02"}, false},
		}
		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				stale := research.IsClaimStale(testCase.publishedDates, testutil.FixedTime)

				if stale != testCase.expectedStale {
					t.Errorf("expected stale=%v for %v, got %v", testCase.expectedStale, testCase.publishedDates, stale)
				}
			})
		}
	})

	t.Run("which claims recency applies to", func(t *testing.T) {
		testCases := []struct {
			name      string
			facet     string
			claimText string
			expected  bool
		}{
			{"platform claim", researchmodels.ClaimFacetPlatform, "Use OAuth 2", true},
			{"legal claim without pricing", researchmodels.ClaimFacetLegal, "Keep consent records", false},
			{"pricing word on best practice", researchmodels.ClaimFacetBestPractice, "Pricing is per seat", true},
			{"cost with a dollar", researchmodels.ClaimFacetBestPractice, "It costs $5", true},
			{"euro fee", researchmodels.ClaimFacetBenchmarks, "A €10 fee applies", true},
			{"pound sign", researchmodels.ClaimFacetPriorArt, "Plans start at £3", true},
			{"usd", researchmodels.ClaimFacetBestPractice, "Billed in USD", true},
			{"subscription", researchmodels.ClaimFacetFailureModes, "Subscription renewals fail silently", true},
			{"per month", researchmodels.ClaimFacetBestPractice, "Charged once per month", true},
			{"no pricing words", researchmodels.ClaimFacetBestPractice, "Write short emails", false},
		}
		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				claim := researchmodels.Claim{ID: "C1", Facet: testCase.facet, Claim: testCase.claimText, Level: researchmodels.ClaimLevelShould}

				applies := research.ClaimRecencyApplies(claim)

				if applies != testCase.expected {
					t.Errorf("expected recency applies=%v for %q, got %v", testCase.expected, testCase.claimText, applies)
				}
			})
		}
	})
}
