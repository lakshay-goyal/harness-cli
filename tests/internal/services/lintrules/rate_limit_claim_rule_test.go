package lintrules_test

import (
	"testing"
	"time"

	lintrules "harness_cli/internal/services/lintrules"
	"harness_cli/internal/types"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/testutil"
)

// rateLimitBindsC7 is how every L0-06 message about publish binding C7 starts.
const rateLimitBindsC7 = "rate_limit of publish binds claim C7, "

// rateLimitTestCase is one lint input and the exact L0-06 findings it must give.
type rateLimitTestCase struct {
	name     string
	input    types.LintInput
	expected []designmodels.LintFinding
}

// rateLimitError builds one expected L0-06 error on publish (nodes[4] of the x-posting spec).
func rateLimitError(message string) designmodels.LintFinding {
	return policyFinding(lintrules.RateLimitClaimRuleID, designmodels.LintSeverityError, "publish", "nodes[4].rate_limit", message)
}

// rateLimitWarning builds one expected L0-06 warning on publish.
func rateLimitWarning(message string) designmodels.LintFinding {
	return policyFinding(lintrules.RateLimitClaimRuleID, designmodels.LintSeverityWarning, "publish", "nodes[4].rate_limit", message)
}

// rateLimitTooOld is the error for a platform claim whose newest source date is shownDate.
func rateLimitTooOld(shownDate string) designmodels.LintFinding {
	return rateLimitError(rateLimitBindsC7 + "whose newest source is from " + shownDate + ", more than 12 months ago; re-check it")
}

// rateLimitNoReadableDate is the error for a platform claim without a readable source date.
func rateLimitNoReadableDate() designmodels.LintFinding {
	return rateLimitError(rateLimitBindsC7 + "which has no readable source date")
}

// rateLimitRunCases checks every case with a freshly built L0-06 rule.
func rateLimitRunCases(t *testing.T, testCases []rateLimitTestCase) {
	t.Helper()

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rule := lintrules.NewRateLimitClaimRule()

			findings := policyCheckWithoutPanic(t, rule, testCase.input)

			policyAssertFindings(t, testCase.expected, findings)
		})
	}
}

// rateLimitInput is the x-posting input with these claims and this lint time.
func rateLimitInput(t *testing.T, claims []researchmodels.Claim, now time.Time) types.LintInput {
	t.Helper()

	input := policyTestInput(t, "x_posting_valid.yaml")
	input.Claims = claims
	input.Now = now
	return input
}

// rateLimitInputWithValue is the x-posting input with this rate_limit on publish.
func rateLimitInputWithValue(t *testing.T, rateLimit string) types.LintInput {
	t.Helper()

	input := policyTestInput(t, "x_posting_valid.yaml")
	input.Spec.Nodes[4].RateLimit = rateLimit
	return input
}

// rateLimitClaim returns the x-posting claim C7.
func rateLimitClaim() researchmodels.Claim {
	return testutil.NewXPostingClaims()[0]
}

// rateLimitClaimWithStatus returns C7 with this status.
func rateLimitClaimWithStatus(status string) researchmodels.Claim {
	claim := rateLimitClaim()
	claim.Status = status
	return claim
}

// rateLimitClaimWithSources returns C7 with this facet and these sources.
func rateLimitClaimWithSources(facet string, sources []researchmodels.ClaimSource) researchmodels.Claim {
	claim := rateLimitClaim()
	claim.Facet = facet
	claim.Sources = sources
	return claim
}

// rateLimitSource returns one source with these published and retrieved dates.
func rateLimitSource(published string, retrieved string) researchmodels.ClaimSource {
	return researchmodels.ClaimSource{URL: "https://example.com/x-api/rate-limits", Quote: "Posts are limited", Published: published, Retrieved: retrieved}
}

// rateLimitPlatformClaim returns C7 as a platform claim with one source of these dates.
func rateLimitPlatformClaim(published string, retrieved string) []researchmodels.Claim {
	return []researchmodels.Claim{rateLimitClaimWithSources(researchmodels.ClaimFacetPlatform, []researchmodels.ClaimSource{rateLimitSource(published, retrieved)})}
}

// rateLimitClaimWithAppliesTo returns C7 with this applies_to list.
func rateLimitClaimWithAppliesTo(appliesTo []string) []researchmodels.Claim {
	claim := rateLimitClaim()
	claim.AppliesTo = appliesTo
	return []researchmodels.Claim{claim}
}

// T11 (R12, E19, E20, E30; finder EC26, EC27, EC28): the value must name a claim that exists; the first copy of an id wins.
func TestRateLimitClaimRuleRejectsBadOrMissingClaimReferences(t *testing.T) {
	rule := lintrules.NewRateLimitClaimRule()
	badForm := rateLimitError("rate_limit of publish must look like research://claims/C7")
	rejectedCopy := rateLimitClaimWithStatus(researchmodels.ClaimStatusRejected)

	if rule.ID() != "L0-06" || lintrules.RateLimitClaimRuleID != "L0-06" {
		t.Errorf("expected rule id L0-06, got %q (constant %q)", rule.ID(), lintrules.RateLimitClaimRuleID)
	}
	if rule.Title() != "rate-limit-bound-to-verified-claim" {
		t.Errorf("expected title rate-limit-bound-to-verified-claim, got %q", rule.Title())
	}
	rateLimitRunCases(t, []rateLimitTestCase{
		{
			name:     "seeded spec binds C99",
			input:    policyTestInput(t, "lint_l0_06_rate_limit_unknown_claim.yaml"),
			expected: []designmodels.LintFinding{rateLimitError("rate_limit of publish binds claim C99, which is not in research/claims.jsonl")},
		},
		{name: "valid spec", input: policyTestInput(t, "x_posting_valid.yaml"), expected: nil},
		{name: "blank rate_limit is not checked", input: rateLimitInputWithValue(t, "   "), expected: nil},
		{name: "empty rate_limit is not checked", input: rateLimitInputWithValue(t, ""), expected: nil},
		{name: "named claim", input: rateLimitInputWithValue(t, "research://claims/x-post-limits"), expected: []designmodels.LintFinding{badForm}},
		{name: "web address", input: rateLimitInputWithValue(t, "https://api.x.com/limits"), expected: []designmodels.LintFinding{badForm}},
		{name: "claim zero", input: rateLimitInputWithValue(t, "research://claims/C0"), expected: []designmodels.LintFinding{badForm}},
		{name: "leading zero", input: rateLimitInputWithValue(t, "research://claims/C01"), expected: []designmodels.LintFinding{badForm}},
		{name: "lower-case c", input: rateLimitInputWithValue(t, "research://claims/c7"), expected: []designmodels.LintFinding{badForm}},
		{name: "trailing slash", input: rateLimitInputWithValue(t, "research://claims/C7/"), expected: []designmodels.LintFinding{badForm}},
		{name: "trailing space", input: rateLimitInputWithValue(t, "research://claims/C7 "), expected: []designmodels.LintFinding{badForm}},
		{
			name:     "claims empty",
			input:    rateLimitInput(t, nil, testutil.FixedTime),
			expected: []designmodels.LintFinding{rateLimitError(rateLimitBindsC7 + "which is not in research/claims.jsonl")},
		},
		{
			name:     "first of two C7 claims is verified",
			input:    rateLimitInput(t, []researchmodels.Claim{rateLimitClaim(), rejectedCopy}, testutil.FixedTime),
			expected: nil,
		},
		{
			name:     "first of two C7 claims is rejected",
			input:    rateLimitInput(t, []researchmodels.Claim{rejectedCopy, rateLimitClaim()}, testutil.FixedTime),
			expected: []designmodels.LintFinding{rateLimitError(rateLimitBindsC7 + "which is rejected, not verified")},
		},
	})
}

// T12 (R12, E21–E28; finder EC29, EC34): the claim must be verified, not stale, and, for platform claims, recent.
func TestRateLimitClaimRuleNeedsAVerifiedFreshClaim(t *testing.T) {
	staleClaim := rateLimitClaim()
	staleClaim.Stale = true
	staleLegalClaim := rateLimitClaimWithSources(researchmodels.ClaimFacetLegal, []researchmodels.ClaimSource{rateLimitSource("2026-06", "2026-11-27")})
	staleLegalClaim.Stale = true
	oldLegalClaim := rateLimitClaimWithSources(researchmodels.ClaimFacetLegal, []researchmodels.ClaimSource{rateLimitSource("2019-01", "2026-11-27")})

	rateLimitRunCases(t, []rateLimitTestCase{
		{
			name:     "blank status shows as unverified",
			input:    rateLimitInput(t, []researchmodels.Claim{rateLimitClaimWithStatus("")}, testutil.FixedTime),
			expected: []designmodels.LintFinding{rateLimitError(rateLimitBindsC7 + "which is unverified, not verified")},
		},
		{
			name:     "single source",
			input:    rateLimitInput(t, []researchmodels.Claim{rateLimitClaimWithStatus(researchmodels.ClaimStatusSingleSource)}, testutil.FixedTime),
			expected: []designmodels.LintFinding{rateLimitError(rateLimitBindsC7 + "which is single_source, not verified")},
		},
		{
			name:     "rejected",
			input:    rateLimitInput(t, []researchmodels.Claim{rateLimitClaimWithStatus(researchmodels.ClaimStatusRejected)}, testutil.FixedTime),
			expected: []designmodels.LintFinding{rateLimitError(rateLimitBindsC7 + "which is rejected, not verified")},
		},
		{
			name:     "capitalised Verified is not verified",
			input:    rateLimitInput(t, []researchmodels.Claim{rateLimitClaimWithStatus("Verified")}, testutil.FixedTime),
			expected: []designmodels.LintFinding{rateLimitError(rateLimitBindsC7 + "which is Verified, not verified")},
		},
		{
			name:     "stale platform claim",
			input:    rateLimitInput(t, []researchmodels.Claim{staleClaim}, testutil.FixedTime),
			expected: []designmodels.LintFinding{rateLimitError(rateLimitBindsC7 + "which is marked stale; re-check it")},
		},
		{
			name:     "stale legal claim",
			input:    rateLimitInput(t, []researchmodels.Claim{staleLegalClaim}, testutil.FixedTime),
			expected: []designmodels.LintFinding{rateLimitError(rateLimitBindsC7 + "which is marked stale; re-check it")},
		},
		{
			name:     "platform claim published 2025-10 is too old",
			input:    rateLimitInput(t, rateLimitPlatformClaim("2025-10", "2026-11-27"), testutil.FixedTime),
			expected: []designmodels.LintFinding{rateLimitTooOld("2025-10-01")},
		},
		{
			name:     "platform claim published 2025-12 is recent enough",
			input:    rateLimitInput(t, rateLimitPlatformClaim("2025-12", "2026-11-27"), testutil.FixedTime),
			expected: nil,
		},
		{
			name:     "no published date, retrieved yesterday",
			input:    rateLimitInput(t, rateLimitPlatformClaim("", "2026-11-27"), testutil.FixedTime),
			expected: nil,
		},
		{
			name:     "unreadable dates only",
			input:    rateLimitInput(t, rateLimitPlatformClaim("soon", "soon"), testutil.FixedTime),
			expected: []designmodels.LintFinding{rateLimitNoReadableDate()},
		},
		{
			name:     "legal claim from 2019 has no age limit",
			input:    rateLimitInput(t, []researchmodels.Claim{oldLegalClaim}, testutil.FixedTime),
			expected: nil,
		},
		{
			name:     "lint time not set for a platform claim",
			input:    rateLimitInput(t, testutil.NewXPostingClaims(), time.Time{}),
			expected: []designmodels.LintFinding{rateLimitError(rateLimitBindsC7 + "but the lint time is not set, so its age is unknown")},
		},
		{
			name:     "lint time not set for a legal claim",
			input:    rateLimitInput(t, []researchmodels.Claim{oldLegalClaim}, time.Time{}),
			expected: nil,
		},
	})
}

// T13 (R13, E29; finder EC35): a passing claim that applies to other nodes gives one warning.
func TestRateLimitClaimRuleWarnsWhenTheClaimAppliesToOtherNodes(t *testing.T) {
	rateLimitRunCases(t, []rateLimitTestCase{
		{
			name:     "applies to draft only",
			input:    rateLimitInput(t, rateLimitClaimWithAppliesTo([]string{"draft"}), testutil.FixedTime),
			expected: []designmodels.LintFinding{rateLimitWarning(rateLimitBindsC7 + "which applies to draft, not publish")},
		},
		{
			name:     "applies to two other nodes",
			input:    rateLimitInput(t, rateLimitClaimWithAppliesTo([]string{"draft", "record"}), testutil.FixedTime),
			expected: []designmodels.LintFinding{rateLimitWarning(rateLimitBindsC7 + "which applies to draft, record, not publish")},
		},
		{
			name:     "name with a control character is quoted",
			input:    rateLimitInput(t, rateLimitClaimWithAppliesTo([]string{"dr\x1baft"}), testutil.FixedTime),
			expected: []designmodels.LintFinding{rateLimitWarning(rateLimitBindsC7 + `which applies to "dr\x1baft", not publish`)},
		},
		{name: "empty applies_to", input: rateLimitInput(t, rateLimitClaimWithAppliesTo([]string{}), testutil.FixedTime), expected: nil},
		{name: "nil applies_to", input: rateLimitInput(t, rateLimitClaimWithAppliesTo(nil), testutil.FixedTime), expected: nil},
		{name: "applies to publish among others", input: rateLimitInput(t, rateLimitClaimWithAppliesTo([]string{"draft", "publish"}), testutil.FixedTime), expected: nil},
	})
}

// T32 (R12; finder EC30, EC31): the age limit is date.Before(Now.AddDate(0, -12, 0)), compared as instants.
func TestRateLimitClaimRuleAppliesTheTwelveMonthLimitExactly(t *testing.T) {
	midnightNow := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	leapDayNow := time.Date(2028, 2, 29, 0, 0, 0, 0, time.UTC)
	plusFiveHoursNow := time.Date(2026, 11, 28, 1, 0, 0, 0, time.FixedZone("UTC+5", 5*60*60))

	rateLimitRunCases(t, []rateLimitTestCase{
		{
			name:     "same day one year earlier is older than 09:00 on that day",
			input:    rateLimitInput(t, rateLimitPlatformClaim("2025-11-28", ""), testutil.FixedTime),
			expected: []designmodels.LintFinding{rateLimitTooOld("2025-11-28")},
		},
		{name: "one day later passes", input: rateLimitInput(t, rateLimitPlatformClaim("2025-11-29", ""), testutil.FixedTime), expected: nil},
		{name: "exact limit at midnight passes", input: rateLimitInput(t, rateLimitPlatformClaim("2025-11-28", ""), midnightNow), expected: nil},
		{
			name:     "leap day now: 2027-02-28 is before 2027-03-01",
			input:    rateLimitInput(t, rateLimitPlatformClaim("2027-02-28", ""), leapDayNow),
			expected: []designmodels.LintFinding{rateLimitTooOld("2027-02-28")},
		},
		{name: "leap day now: 2027-03-01 passes", input: rateLimitInput(t, rateLimitPlatformClaim("2027-03-01", ""), leapDayNow), expected: nil},
		{name: "now in another zone: 2025-11-28 passes", input: rateLimitInput(t, rateLimitPlatformClaim("2025-11-28", ""), plusFiveHoursNow), expected: nil},
		{
			name:     "now in another zone: 2025-11-27 is too old",
			input:    rateLimitInput(t, rateLimitPlatformClaim("2025-11-27", ""), plusFiveHoursNow),
			expected: []designmodels.LintFinding{rateLimitTooOld("2025-11-27")},
		},
	})
}

// T33 (R12, D11; finder EC31, EC32): only YYYY-MM-DD and YYYY-MM are read, and a set but unreadable published date
// does not fall back to retrieved.
func TestRateLimitClaimRuleReadsOnlyDayAndMonthDates(t *testing.T) {
	rateLimitRunCases(t, []rateLimitTestCase{
		{name: "month without a leading zero", input: rateLimitInput(t, rateLimitPlatformClaim("2026-6", ""), testutil.FixedTime), expected: []designmodels.LintFinding{rateLimitNoReadableDate()}},
		{name: "day that does not exist", input: rateLimitInput(t, rateLimitPlatformClaim("2026-06-31", ""), testutil.FixedTime), expected: []designmodels.LintFinding{rateLimitNoReadableDate()}},
		{name: "RFC 3339 time", input: rateLimitInput(t, rateLimitPlatformClaim("2026-06-01T00:00:00Z", ""), testutil.FixedTime), expected: []designmodels.LintFinding{rateLimitNoReadableDate()}},
		{name: "unreadable published, readable retrieved", input: rateLimitInput(t, rateLimitPlatformClaim("soon", "2026-11-27"), testutil.FixedTime), expected: []designmodels.LintFinding{rateLimitNoReadableDate()}},
		{name: "no source at all", input: rateLimitInput(t, []researchmodels.Claim{rateLimitClaimWithSources(researchmodels.ClaimFacetPlatform, nil)}, testutil.FixedTime), expected: []designmodels.LintFinding{rateLimitNoReadableDate()}},
		{name: "day date", input: rateLimitInput(t, rateLimitPlatformClaim("2026-06-15", ""), testutil.FixedTime), expected: nil},
	})
}

// T34 (R12, D11; finder EC33): with several sources the newest readable date counts.
func TestRateLimitClaimRuleUsesTheNewestReadableSourceDate(t *testing.T) {
	oldThenNew := []researchmodels.ClaimSource{rateLimitSource("2019-01", ""), rateLimitSource("2026-06", "")}
	newThenOld := []researchmodels.ClaimSource{rateLimitSource("2026-06", ""), rateLimitSource("2019-01", "")}
	oldThenUnreadable := []researchmodels.ClaimSource{rateLimitSource("2019-01", ""), rateLimitSource("soon", "")}
	unreadableThenRetrieved := []researchmodels.ClaimSource{rateLimitSource("soon", ""), rateLimitSource("", "2026-11-27")}

	rateLimitRunCases(t, []rateLimitTestCase{
		{name: "old then new", input: rateLimitInput(t, []researchmodels.Claim{rateLimitClaimWithSources(researchmodels.ClaimFacetPlatform, oldThenNew)}, testutil.FixedTime), expected: nil},
		{name: "new then old", input: rateLimitInput(t, []researchmodels.Claim{rateLimitClaimWithSources(researchmodels.ClaimFacetPlatform, newThenOld)}, testutil.FixedTime), expected: nil},
		{
			name:     "old then unreadable",
			input:    rateLimitInput(t, []researchmodels.Claim{rateLimitClaimWithSources(researchmodels.ClaimFacetPlatform, oldThenUnreadable)}, testutil.FixedTime),
			expected: []designmodels.LintFinding{rateLimitTooOld("2019-01-01")},
		},
		{name: "unreadable then retrieved", input: rateLimitInput(t, []researchmodels.Claim{rateLimitClaimWithSources(researchmodels.ClaimFacetPlatform, unreadableThenRetrieved)}, testutil.FixedTime), expected: nil},
	})
}

// ablationRateLimitPrefix starts every L0-06 message the no-research ablation turns into a warning (S75 R17).
const ablationRateLimitPrefix = "ablated (no-research): "

// T21 (S75 R17, R35, D07, E10; finder E33): under no-research every L0-06 error becomes a warning whose message is
// "ablated (no-research): " + the S23 message; warnings, the rule id and the title stay; for l1-only, a blank or
// any other name the rule gives exactly what NewRateLimitClaimRule gives.
func TestAblatedRateLimitClaimRuleTurnsErrorsIntoAblatedWarnings(t *testing.T) {
	badForm := "rate_limit of publish must look like research://claims/C7"
	staleClaim := rateLimitClaim()
	staleClaim.Stale = true
	testCases := []struct {
		name     string
		input    types.LintInput
		expected []designmodels.LintFinding
	}{
		{name: "rate_limit 100/day (E10)", input: rateLimitInputWithValue(t, "100/day"),
			expected: []designmodels.LintFinding{rateLimitWarning(ablationRateLimitPrefix + badForm)}},
		{name: "claim not in claims.jsonl", input: rateLimitInput(t, nil, testutil.FixedTime),
			expected: []designmodels.LintFinding{rateLimitWarning(ablationRateLimitPrefix + rateLimitBindsC7 + "which is not in research/claims.jsonl")}},
		{name: "unknown claim C99", input: policyTestInput(t, "lint_l0_06_rate_limit_unknown_claim.yaml"),
			expected: []designmodels.LintFinding{rateLimitWarning(ablationRateLimitPrefix + "rate_limit of publish binds claim C99, which is not in research/claims.jsonl")}},
		{name: "rejected claim", input: rateLimitInput(t, []researchmodels.Claim{rateLimitClaimWithStatus(researchmodels.ClaimStatusRejected)}, testutil.FixedTime),
			expected: []designmodels.LintFinding{rateLimitWarning(ablationRateLimitPrefix + rateLimitBindsC7 + "which is rejected, not verified")}},
		{name: "warning stays as S23 wrote it", input: rateLimitInput(t, rateLimitClaimWithAppliesTo([]string{"draft"}), testutil.FixedTime),
			expected: []designmodels.LintFinding{rateLimitWarning(rateLimitBindsC7 + "which applies to draft, not publish")}},
		{name: "valid spec gives nothing", input: policyTestInput(t, "x_posting_valid.yaml"), expected: nil},
		{name: "empty rate_limit gives nothing (finder E33)", input: rateLimitInputWithValue(t, ""), expected: nil},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			rule := lintrules.NewAblatedRateLimitClaimRule(benchmodels.AblationNoResearch)

			findings := policyCheckWithoutPanic(t, rule, testCase.input)

			policyAssertFindings(t, testCase.expected, findings)
			if rule.ID() != lintrules.RateLimitClaimRuleID || rule.Title() != "rate-limit-bound-to-verified-claim" {
				t.Errorf("expected id L0-06 and the S23 title, got %q %q", rule.ID(), rule.Title())
			}
		})
	}

	staleInput := rateLimitInput(t, []researchmodels.Claim{staleClaim}, testutil.FixedTime)
	otherInputs := []types.LintInput{
		rateLimitInputWithValue(t, "100/day"),
		rateLimitInput(t, nil, testutil.FixedTime),
		staleInput,
		rateLimitInput(t, rateLimitClaimWithAppliesTo([]string{"draft"}), testutil.FixedTime),
		policyTestInput(t, "x_posting_valid.yaml"),
	}
	for _, name := range []string{benchmodels.AblationL1Only, "", "No-Research", "bogus"} {
		t.Run("ablation ["+name+"] equals the S23 rule", func(t *testing.T) {
			rule := lintrules.NewAblatedRateLimitClaimRule(name)
			plainRule := lintrules.NewRateLimitClaimRule()

			for _, input := range otherInputs {
				findings := policyCheckWithoutPanic(t, rule, input)

				policyAssertFindings(t, policyCheckWithoutPanic(t, plainRule, input), findings)
			}
			if rule.ID() != lintrules.RateLimitClaimRuleID || rule.Title() != plainRule.Title() {
				t.Errorf("expected the S23 id and title, got %q %q", rule.ID(), rule.Title())
			}
		})
	}
}
