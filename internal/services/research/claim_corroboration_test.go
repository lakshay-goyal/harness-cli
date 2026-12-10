package research

import (
	"testing"

	"harness_cli/internal/models/researchmodels"
)

// T17
func TestRegistrableDomainAndLoadBearingRules(t *testing.T) {
	t.Run("registrable domain", func(t *testing.T) {
		testCases := []struct {
			host     string
			expected string
		}{
			{"developer.x.com", "x.com"},
			{"help.x.com", "x.com"},
			{"www.ico.org.uk", "ico.org.uk"},
			{"news.bbc.co.uk", "bbc.co.uk"},
			{"gov.uk", "gov.uk"},
			{"8.8.8.8", "8.8.8.8"},
			{"2606:4700::1", "2606:4700::1"},
			{"www.example.com", "example.com"},
			{"Developer.X.COM.", "x.com"},
			{"localhost", "localhost"},
			{"shop.example.com.au", "example.com.au"},
			{"a.b.example.de", "example.de"},
			{"support.google.com", "google.com"},
		}
		for _, testCase := range testCases {
			t.Run(testCase.host, func(t *testing.T) {
				domain := RegistrableDomain(testCase.host)

				if domain != testCase.expected {
					t.Errorf("expected %q, got %q", testCase.expected, domain)
				}
			})
		}
	})

	t.Run("load-bearing claims", func(t *testing.T) {
		testCases := []struct {
			name      string
			level     string
			claimText string
			expected  bool
		}{
			{"must is always load-bearing", researchmodels.ClaimLevelMust, "Use a friendly tone", true},
			{"rate per minute", researchmodels.ClaimLevelShould, "Limit is 100 requests per minute", true},
			{"rate limit words", researchmodels.ClaimLevelInfo, "A rate limit applies to bulk sends", true},
			{"rate-limit with a hyphen", researchmodels.ClaimLevelCould, "The rate-limit resets daily", true},
			{"quota", researchmodels.ClaimLevelShould, "Each project has a quota", true},
			{"throttling", researchmodels.ClaimLevelShould, "Throttling happens after bursts", true},
			{"number with a comma and a slash", researchmodels.ClaimLevelShould, "You can send 1,000/day", true},
			{"an hour", researchmodels.ClaimLevelShould, "Retry at most 5 an hour", true},
			{"decimal each second", researchmodels.ClaimLevelShould, "Allows 2.5 calls each second", true},
			{"pricing is not load-bearing", researchmodels.ClaimLevelShould, "It costs $5", false},
			{"plain advice", researchmodels.ClaimLevelShould, "Use a friendly tone", false},
			{"a number without a rate", researchmodels.ClaimLevelCould, "The API has 3 endpoints", false},
		}
		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				claim := researchmodels.Claim{ID: "C1", Facet: researchmodels.ClaimFacetPlatform, Claim: testCase.claimText, Level: testCase.level}

				loadBearing := IsLoadBearingClaim(claim)

				if loadBearing != testCase.expected {
					t.Errorf("expected load-bearing %v for %q, got %v", testCase.expected, testCase.claimText, loadBearing)
				}
			})
		}
	})
}

// claimCorroborationSource builds one SourceCheck with a domain and an outcome.
func claimCorroborationSource(domain string, outcome string) SourceCheck {
	return SourceCheck{URL: "https://" + domain + "/page", Domain: domain, Outcome: outcome}
}

// T18
func TestDecideClaimStatusFollowsTheStatusTable(t *testing.T) {
	testCases := []struct {
		name                  string
		loadBearing           bool
		sources               []SourceCheck
		primaryHTTPSSupported bool
		expectedStatus        string
		expectedConfidence    string
		expectedCorroboration int
	}{
		{
			"load-bearing with two supported domains",
			true,
			[]SourceCheck{claimCorroborationSource("a.com", SourceOutcomeSupported), claimCorroborationSource("b.org", SourceOutcomeSupported)},
			false, researchmodels.ClaimStatusVerified, researchmodels.ClaimConfidenceHigh, 2,
		},
		{
			"load-bearing with a supported primary https source",
			true,
			[]SourceCheck{claimCorroborationSource("a.com", SourceOutcomeSupported)},
			true, researchmodels.ClaimStatusVerified, researchmodels.ClaimConfidenceHigh, 1,
		},
		{
			"load-bearing with one supported source",
			true,
			[]SourceCheck{claimCorroborationSource("a.com", SourceOutcomeSupported)},
			false, researchmodels.ClaimStatusSingleSource, researchmodels.ClaimConfidenceMedium, 1,
		},
		{
			"load-bearing with two hosts under one domain",
			true,
			[]SourceCheck{claimCorroborationSource("x.com", SourceOutcomeSupported), claimCorroborationSource("x.com", SourceOutcomeSupported)},
			false, researchmodels.ClaimStatusSingleSource, researchmodels.ClaimConfidenceMedium, 1,
		},
		{
			"load-bearing with a non-primary http source",
			true,
			[]SourceCheck{claimCorroborationSource("a.com", SourceOutcomeSupported)},
			false, researchmodels.ClaimStatusSingleSource, researchmodels.ClaimConfidenceMedium, 1,
		},
		{
			"load-bearing counts only supported domains",
			true,
			[]SourceCheck{claimCorroborationSource("a.com", SourceOutcomeSupported), claimCorroborationSource("b.org", SourceOutcomeNotSupported)},
			false, researchmodels.ClaimStatusSingleSource, researchmodels.ClaimConfidenceMedium, 1,
		},
		{
			"not load-bearing with two supported domains",
			false,
			[]SourceCheck{claimCorroborationSource("a.com", SourceOutcomeSupported), claimCorroborationSource("b.org", SourceOutcomeSupported)},
			false, researchmodels.ClaimStatusVerified, researchmodels.ClaimConfidenceHigh, 2,
		},
		{
			"not load-bearing with a supported primary https source",
			false,
			[]SourceCheck{claimCorroborationSource("a.com", SourceOutcomeSupported)},
			true, researchmodels.ClaimStatusVerified, researchmodels.ClaimConfidenceHigh, 1,
		},
		{
			"not load-bearing with one supported source",
			false,
			[]SourceCheck{claimCorroborationSource("a.com", SourceOutcomeSupported)},
			false, researchmodels.ClaimStatusVerified, researchmodels.ClaimConfidenceMedium, 1,
		},
		{
			"every quote missing or unusable",
			true,
			[]SourceCheck{claimCorroborationSource("a.com", SourceOutcomeQuoteNotFound), claimCorroborationSource("b.org", SourceOutcomeQuoteUnusable)},
			false, researchmodels.ClaimStatusRejected, researchmodels.ClaimConfidenceLow, 0,
		},
		{
			"not supported",
			false,
			[]SourceCheck{claimCorroborationSource("a.com", SourceOutcomeNotSupported)},
			false, researchmodels.ClaimStatusUnverified, researchmodels.ClaimConfidenceLow, 0,
		},
		{
			"fetch failed plus quote not found",
			false,
			[]SourceCheck{claimCorroborationSource("a.com", SourceOutcomeFetchFailed), claimCorroborationSource("b.org", SourceOutcomeQuoteNotFound)},
			false, researchmodels.ClaimStatusUnverified, researchmodels.ClaimConfidenceLow, 0,
		},
		{
			"judge error",
			false,
			[]SourceCheck{claimCorroborationSource("a.com", SourceOutcomeJudgeError)},
			false, researchmodels.ClaimStatusUnverified, researchmodels.ClaimConfidenceLow, 0,
		},
		{
			"robots and unsupported content",
			true,
			[]SourceCheck{claimCorroborationSource("a.com", SourceOutcomeRobotsDisallowed), claimCorroborationSource("b.org", SourceOutcomeUnsupportedContent)},
			false, researchmodels.ClaimStatusUnverified, researchmodels.ClaimConfidenceLow, 0,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			status, confidence, corroboration := DecideClaimStatus(testCase.loadBearing, testCase.sources, testCase.primaryHTTPSSupported)

			if status != testCase.expectedStatus || confidence != testCase.expectedConfidence || corroboration != testCase.expectedCorroboration {
				t.Errorf("expected %s/%s/%d, got %s/%s/%d",
					testCase.expectedStatus, testCase.expectedConfidence, testCase.expectedCorroboration,
					status, confidence, corroboration)
			}
		})
	}
}
