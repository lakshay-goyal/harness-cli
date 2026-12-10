package research

import (
	"strings"
	"time"

	"harness_cli/internal/models/researchmodels"
)

// Recency rules (spec S31 §4.10, R20).
const (
	recencyMonths             = 12
	claimPublishedDayLayout   = "2006-01-02"
	claimPublishedMonthLayout = "2006-01"
)

// claimPricingWords mark a claim about money, which goes out of date like a platform claim does (§4.10).
// "price" also covers "pricing"; the last three are the dollar, euro and pound signs.
var claimPricingWords = []string{
	"price", "pricing", "cost", "fee", "per seat", "per month", "subscription", "usd", "$", "\u20ac", "\u00a3",
}

// ClaimRecencyApplies reports whether a claim can go out of date: platform claims and claims about prices.
func ClaimRecencyApplies(claim researchmodels.Claim) bool {
	if claim.Facet == researchmodels.ClaimFacetPlatform {
		return true
	}
	normalizedClaim := NormalizeForMatching(claim.Claim)
	for _, word := range claimPricingWords {
		if strings.Contains(normalizedClaim, word) {
			return true
		}
	}
	return false
}

// IsClaimStale reports whether the newest published date is older than 12 months before now, comparing whole
// days. A date is "2006-01-02" or "2006-01" (the first of the month). With no parseable date the claim is stale
// (fail closed, Q03).
func IsClaimStale(publishedDates []string, now time.Time) bool {
	newestDate, found := newestClaimPublishedDate(publishedDates)
	if !found {
		return true
	}
	cutoff := now.UTC().AddDate(0, -recencyMonths, 0)
	cutoffDay := time.Date(cutoff.Year(), cutoff.Month(), cutoff.Day(), 0, 0, 0, 0, time.UTC)
	return newestDate.Before(cutoffDay)
}

// newestClaimPublishedDate returns the newest date that parses, and whether any did.
func newestClaimPublishedDate(publishedDates []string) (time.Time, bool) {
	newestDate := time.Time{}
	found := false
	for _, publishedDate := range publishedDates {
		parsedDate, parsed := parseClaimPublishedDate(publishedDate)
		if !parsed {
			continue
		}
		if !found || parsedDate.After(newestDate) {
			newestDate = parsedDate
			found = true
		}
	}
	return newestDate, found
}

// parseClaimPublishedDate reads "2006-01-02" or "2006-01". Impossible dates such as month 13 or 30 February fail.
func parseClaimPublishedDate(publishedDate string) (time.Time, bool) {
	trimmedDate := strings.TrimSpace(publishedDate)
	if parsedDate, err := time.Parse(claimPublishedDayLayout, trimmedDate); err == nil {
		return parsedDate, true
	}
	if parsedDate, err := time.Parse(claimPublishedMonthLayout, trimmedDate); err == nil {
		return parsedDate, true
	}
	return time.Time{}, false
}
