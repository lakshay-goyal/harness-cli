package research

import (
	"testing"

	"harness_cli/internal/models"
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
				stale := IsClaimStale(testCase.publishedDates, testutil.FixedTime)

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
			{"platform claim", models.ClaimFacetPlatform, "Use OAuth 2", true},
			{"legal claim without pricing", models.ClaimFacetLegal, "Keep consent records", false},
			{"pricing word on best practice", models.ClaimFacetBestPractice, "Pricing is per seat", true},
			{"cost with a dollar", models.ClaimFacetBestPractice, "It costs $5", true},
			{"euro fee", models.ClaimFacetBenchmarks, "A €10 fee applies", true},
			{"pound sign", models.ClaimFacetPriorArt, "Plans start at £3", true},
			{"usd", models.ClaimFacetBestPractice, "Billed in USD", true},
			{"subscription", models.ClaimFacetFailureModes, "Subscription renewals fail silently", true},
			{"per month", models.ClaimFacetBestPractice, "Charged once per month", true},
			{"no pricing words", models.ClaimFacetBestPractice, "Write short emails", false},
		}
		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				claim := models.Claim{ID: "C1", Facet: testCase.facet, Claim: testCase.claimText, Level: models.ClaimLevelShould}

				applies := ClaimRecencyApplies(claim)

				if applies != testCase.expected {
					t.Errorf("expected recency applies=%v for %q, got %v", testCase.expected, testCase.claimText, applies)
				}
			})
		}
	})
}
