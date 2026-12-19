package researchmodels

import "time"

// CurrentClaimSchemaVersion is the version of one line of research/claims.jsonl.
// Bump it (and add a migration) whenever the shape of Claim changes.
const CurrentClaimSchemaVersion = 2

// The research facets a claim can come from (PRD §9.1).
const (
	ClaimFacetBestPractice = "best_practice"
	ClaimFacetPlatform     = "platform"
	ClaimFacetLegal        = "legal"
	ClaimFacetFailureModes = "failure_modes"
	ClaimFacetPriorArt     = "prior_art"
	ClaimFacetBenchmarks   = "benchmarks"
)

// How strongly a claim binds the design.
const (
	ClaimLevelMust   = "must"
	ClaimLevelShould = "should"
	ClaimLevelCould  = "could"
	ClaimLevelInfo   = "info"
)

// How sure research is about a claim.
const (
	ClaimConfidenceHigh   = "high"
	ClaimConfidenceMedium = "medium"
	ClaimConfidenceLow    = "low"
)

// Where a claim is in quote checking (S31 sets it).
const (
	ClaimStatusUnverified   = "unverified"
	ClaimStatusVerified     = "verified"
	ClaimStatusSingleSource = "single_source"
	ClaimStatusRejected     = "rejected"
	// ClaimStatusQuoteChecked marks a fact whose quote was found on its page but which was not sent to the judge:
	// weaker proof than verified (slice 13). It never satisfies a must or load-bearing rule.
	ClaimStatusQuoteChecked = "quote_checked"
)

// ClaimUncheckedReasonJudgeError says why a claim is still unverified after a quote check: the judge could not
// check it (feature 009). The reason is empty when the claim was checked.
const ClaimUncheckedReasonJudgeError = "judge_error"

// Claim is one cited statement from research: one line of research/claims.jsonl.
// Field order matches the PRD §9.2 example line so that line round-trips byte for byte.
type Claim struct {
	ID              string        `json:"id"` // C1, C2, …
	Facet           string        `json:"facet"`
	Fact            string        `json:"fact"`              // the page's claim, checked against the quote
	Meaning         string        `json:"meaning,omitempty"` // advice for this project, never checked
	Level           string        `json:"level"`
	Sources         []ClaimSource `json:"sources"`
	Corroboration   int           `json:"corroboration"`
	Confidence      string        `json:"confidence"`
	AppliesTo       []string      `json:"applies_to"`
	Status          string        `json:"status,omitempty"`
	CheckedAt       *time.Time    `json:"checked_at,omitempty"`
	Stale           bool          `json:"stale,omitempty"`
	UncheckedReason string        `json:"unchecked_reason,omitempty"` // ClaimUncheckedReasonJudgeError or ""
	SchemaVersion   int           `json:"schema_version,omitempty"`
}

// ClaimSource is one page that backs a claim, with the exact quote taken from it.
type ClaimSource struct {
	URL       string `json:"url"`
	Quote     string `json:"quote"`
	Retrieved string `json:"retrieved"`           // YYYY-MM-DD
	Published string `json:"published,omitempty"` // YYYY-MM-DD or YYYY-MM
	Primary   bool   `json:"primary,omitempty"`   // official docs or the statute itself
	// QuoteCopied marks a quote Go copied from a read_page paragraph (S10 step 4, S04-049).
	QuoteCopied bool `json:"quote_copied,omitempty"`
	// Source names a non-web origin, such as "template" for a fact known when a template was released (S04 step 1).
	Source string `json:"source,omitempty"`
}
