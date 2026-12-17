package research

import (
	"net/netip"
	"regexp"
	"strings"

	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/types"
)

// Registrable-domain rules (spec S31 §4.8): a two-letter country label under one of these second labels
// keeps three labels, as in bbc.co.uk or example.com.au.
const (
	registrableDomainSeparator         = "."
	registrableDomainWWWPrefix         = "www."
	registrableCountryCodeLength       = 2
	registrableDomainLabelCount        = 2
	registrableCountryDomainLabelCount = 3
	minimumIndependentClaimDomains     = 2
)

// claimRateLimitWords mark a claim that sets a rate limit (§4.8).
var claimRateLimitWords = []string{"rate limit", "rate-limit", "ratelimit", "quota", "throttl"}

// claimRateLimitPattern matches "a number, up to two words, then per/a/each/every and a time unit" (§4.8),
// for example "100 requests per minute", "1,000/day" or "5 an hour".
var claimRateLimitPattern = regexp.MustCompile(`\b\d[\d,.]*\s*(?:[a-z]+\s+){0,2}(?:per|/|an|a|each|every)\s*(?:second|sec|minute|min|hour|hr|day|week|month)s?\b`)

// RegistrableDomain returns the part of a host that one owner registers (§4.8), so that two hosts of one
// site count as one source: developer.x.com and help.x.com are both x.com. An IP address is returned as is.
func RegistrableDomain(host string) string {
	domain := strings.TrimSuffix(strings.ToLower(host), registrableDomainSeparator)
	domain = strings.TrimPrefix(domain, registrableDomainWWWPrefix)
	if _, err := netip.ParseAddr(domain); err == nil {
		return domain
	}
	labels := strings.Split(domain, registrableDomainSeparator)
	if len(labels) <= registrableDomainLabelCount {
		return domain
	}
	topLabel := labels[len(labels)-1]
	secondLabel := labels[len(labels)-2]
	if len(topLabel) == registrableCountryCodeLength && isRegistrableCountrySecondLevel(secondLabel) {
		return strings.Join(labels[len(labels)-registrableCountryDomainLabelCount:], registrableDomainSeparator)
	}
	return strings.Join(labels[len(labels)-registrableDomainLabelCount:], registrableDomainSeparator)
}

// isRegistrableCountrySecondLevel reports whether a label is a common second level under a country code, such as
// "co" in bbc.co.uk.
func isRegistrableCountrySecondLevel(label string) bool {
	switch label {
	case "ac", "co", "com", "edu", "gov", "net", "or", "org", "ne", "go":
		return true
	}
	return false
}

// IsLoadBearingClaim reports whether a claim must be backed by two independent sources or one primary source:
// its level is "must", or it sets a rate limit (§4.8, D15).
func IsLoadBearingClaim(claim researchmodels.Claim) bool {
	if claim.Level == researchmodels.ClaimLevelMust {
		return true
	}
	normalizedClaim := NormalizeForMatching(claim.Fact)
	for _, word := range claimRateLimitWords {
		if strings.Contains(normalizedClaim, word) {
			return true
		}
	}
	return claimRateLimitPattern.MatchString(normalizedClaim)
}

// DecideClaimStatus applies the status table of §4.9 to a claim's checked sources. Corroboration is the number
// of distinct registrable domains among the supported sources. A found quote that was not judged is quote_checked:
// weaker proof that is never verified and never satisfies a load-bearing (must or rate-limit) claim (slice 13, S04-059).
func DecideClaimStatus(loadBearing bool, sources []types.SourceCheck, primaryHTTPSSupported bool) (status string, confidence string, corroboration int) {
	corroboration = countSupportedClaimDomains(sources)
	if !hasSupportedClaimSource(sources) {
		if everyClaimQuoteMissing(sources) {
			return researchmodels.ClaimStatusRejected, researchmodels.ClaimConfidenceLow, 0
		}
		if !loadBearing && hasQuoteCheckedClaimSource(sources) {
			return researchmodels.ClaimStatusQuoteChecked, researchmodels.ClaimConfidenceLow, countQuoteCheckedClaimDomains(sources)
		}
		return researchmodels.ClaimStatusUnverified, researchmodels.ClaimConfidenceLow, 0
	}
	stronglyBacked := corroboration >= minimumIndependentClaimDomains || primaryHTTPSSupported
	if stronglyBacked {
		return researchmodels.ClaimStatusVerified, researchmodels.ClaimConfidenceHigh, corroboration
	}
	if loadBearing {
		return researchmodels.ClaimStatusSingleSource, researchmodels.ClaimConfidenceMedium, corroboration
	}
	return researchmodels.ClaimStatusVerified, researchmodels.ClaimConfidenceMedium, corroboration
}

// hasQuoteCheckedClaimSource reports whether any source has a found quote that was not judged.
func hasQuoteCheckedClaimSource(sources []types.SourceCheck) bool {
	for _, source := range sources {
		if source.Outcome == SourceOutcomeQuoteChecked {
			return true
		}
	}
	return false
}

// countQuoteCheckedClaimDomains counts the distinct domains of quote_checked sources.
func countQuoteCheckedClaimDomains(sources []types.SourceCheck) int {
	domains := map[string]bool{}
	for _, source := range sources {
		if source.Outcome == SourceOutcomeQuoteChecked {
			domains[source.Domain] = true
		}
	}
	return len(domains)
}

// countSupportedClaimDomains counts the distinct domains of the supported sources.
func countSupportedClaimDomains(sources []types.SourceCheck) int {
	domains := map[string]bool{}
	for _, source := range sources {
		if source.Outcome == SourceOutcomeSupported {
			domains[source.Domain] = true
		}
	}
	return len(domains)
}

// hasSupportedClaimSource reports whether any source supports the claim.
func hasSupportedClaimSource(sources []types.SourceCheck) bool {
	for _, source := range sources {
		if source.Outcome == SourceOutcomeSupported {
			return true
		}
	}
	return false
}

// everyClaimQuoteMissing reports whether there are sources and every quote was missing from its page or unusable.
// Such a claim is rejected; any other failure (fetch, robots, judge) leaves it only unverified.
func everyClaimQuoteMissing(sources []types.SourceCheck) bool {
	if len(sources) == 0 {
		return false
	}
	for _, source := range sources {
		if source.Outcome != SourceOutcomeQuoteNotFound && source.Outcome != SourceOutcomeQuoteUnusable {
			return false
		}
	}
	return true
}
