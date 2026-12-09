package services

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"time"

	"harness_cli/internal/models"
)

// Why a claim was due for a re-check.
const (
	ClaimDueReasonMarkedStale    = "marked_stale"
	ClaimDueReasonNeverChecked   = "never_checked"
	ClaimDueReasonCheckedTooLong = "checked_over_12_months_ago"
	ClaimDueReasonAllRequested   = "all_requested"
)

// claimRecheckMonths is how old a confirmation may get before the claim is due again.
const claimRecheckMonths = 12

// DueClaim is one claim that needs a re-check and why.
type DueClaim struct {
	Claim      models.Claim
	Reason     string   // ClaimDueReason...
	BoundNodes []string // RateLimitBoundNodes
	position   int      // index in the saved claims, so a save puts the claim back in its place
}

// SelectDueClaims returns the claims that need a re-check, in input order. spec may be nil.
func SelectDueClaims(claims []models.Claim, spec *models.WorkflowSpec, all bool, now time.Time) []DueClaim {
	dueClaims := []DueClaim{}
	cutoff := now.UTC().AddDate(0, -claimRecheckMonths, 0)
	for position, claim := range claims {
		if claim.Status == models.ClaimStatusRejected {
			continue
		}
		boundNodes := RateLimitBoundNodes(spec, claim.ID)
		inScope := ClaimRecencyApplies(claim) || len(boundNodes) > 0
		reason := claimDueReason(claim, inScope, all, cutoff)
		if reason == "" {
			continue
		}
		dueClaims = append(dueClaims, DueClaim{Claim: claim, Reason: reason, BoundNodes: boundNodes, position: position})
	}
	return dueClaims
}

// claimDueReason returns the first reason the claim is due, or "" when it is not due.
func claimDueReason(claim models.Claim, inScope bool, all bool, cutoff time.Time) string {
	if claim.Stale {
		return ClaimDueReasonMarkedStale
	}
	if inScope && claim.CheckedAt == nil {
		return ClaimDueReasonNeverChecked
	}
	if inScope && claim.CheckedAt.Before(cutoff) {
		return ClaimDueReasonCheckedTooLong
	}
	if all {
		return ClaimDueReasonAllRequested
	}
	return ""
}

// RateLimitBoundNodes returns the ids of the nodes whose rate_limit cites the claim, in spec order.
// A nil spec binds nothing. The result is never nil.
func RateLimitBoundNodes(spec *models.WorkflowSpec, claimID string) []string {
	boundNodes := []string{}
	if spec == nil {
		return boundNodes
	}
	for _, node := range spec.Nodes {
		if node.RateLimit == claimReferencePrefix+claimID {
			boundNodes = append(boundNodes, node.ID)
		}
	}
	return boundNodes
}

// Paths that name a broken rule in the researcher's answer (spec S65 §4.5).
const (
	claimRecheckPathOutput = "output"
	claimRecheckPathFacet  = "facet"
	claimRecheckPathClaims = "claims"
	claimRecheckPathFirst  = "claims[0]"
	// claimRecheckProblemSeparator splits "<path>: <problem>" lines made by checkFacetClaim.
	claimRecheckProblemSeparator = ": "
)

// claimRecheckOutput mirrors S30's facet output for one claim.
type claimRecheckOutput struct {
	Facet  string                    `json:"facet"`
	Claims []claimRecheckOutputClaim `json:"claims"`
}

// claimRecheckOutputClaim is the one claim the researcher wrote. Forge sets every other field.
type claimRecheckOutputClaim struct {
	Claim     string                     `json:"claim"`
	Level     string                     `json:"level"`
	Sources   []claimRecheckOutputSource `json:"sources"`
	AppliesTo []string                   `json:"applies_to"`
}

// claimRecheckOutputSource is one source of the answered claim.
type claimRecheckOutputSource struct {
	URL       string `json:"url"`
	Quote     string `json:"quote"`
	Published string `json:"published"`
	Primary   bool   `json:"primary"`
}

// decodeClaimRecheckOutput returns the one claim, nil for an empty list, or the first broken rule's path.
func decodeClaimRecheckOutput(outputJSON []byte, facet string) (*claimRecheckOutputClaim, string) {
	output, isOneObject := decodeClaimRecheckObject(outputJSON)
	if !isOneObject {
		return nil, claimRecheckPathOutput
	}
	if output.Facet != facet {
		return nil, claimRecheckPathFacet
	}
	if output.Claims == nil || len(output.Claims) > 1 {
		return nil, claimRecheckPathClaims
	}
	if len(output.Claims) == 0 {
		return nil, ""
	}
	if brokenPath := checkClaimRecheckAnswer(output.Claims[0]); brokenPath != "" {
		return nil, brokenPath
	}
	return &output.Claims[0], ""
}

// decodeClaimRecheckObject reads exactly one JSON object, with no unknown field and no data after it.
func decodeClaimRecheckObject(outputJSON []byte) (claimRecheckOutput, bool) {
	if strings.TrimSpace(string(outputJSON)) == "null" {
		return claimRecheckOutput{}, false
	}
	decoder := json.NewDecoder(bytes.NewReader(outputJSON))
	decoder.DisallowUnknownFields()
	var output claimRecheckOutput
	if err := decoder.Decode(&output); err != nil {
		return claimRecheckOutput{}, false
	}
	var trailingValue json.RawMessage
	if err := decoder.Decode(&trailingValue); err != io.EOF {
		return claimRecheckOutput{}, false
	}
	return output, true
}

// checkClaimRecheckAnswer applies S30's field rules to the answered claim and returns the broken path, or "".
func checkClaimRecheckAnswer(answer claimRecheckOutputClaim) string {
	facetClaim := facetClaimOutput{Claim: answer.Claim, Level: answer.Level, AppliesTo: answer.AppliesTo}
	for _, source := range answer.Sources {
		facetClaim.Sources = append(facetClaim.Sources, facetSourceOutput(source))
	}
	problem := checkFacetClaim(facetClaim, claimRecheckPathFirst)
	if problem == "" {
		return ""
	}
	brokenPath, _, _ := strings.Cut(problem, claimRecheckProblemSeparator)
	return brokenPath
}

// newClaimRecheckCandidate builds the claim given to CheckClaim: the old identity with the answer's text,
// level, sources and applies_to, and every verification field reset.
func newClaimRecheckCandidate(oldClaim models.Claim, answer claimRecheckOutputClaim, now time.Time) models.Claim {
	retrievedDate := now.UTC().Format(researchDateLayout)
	candidateSources := []models.ClaimSource{}
	for _, source := range answer.Sources {
		candidateSources = append(candidateSources, models.ClaimSource{
			URL: source.URL, Quote: source.Quote, Retrieved: retrievedDate, Published: source.Published, Primary: source.Primary,
		})
	}
	appliesTo := answer.AppliesTo
	if len(appliesTo) == 0 {
		appliesTo = oldClaim.AppliesTo
	}
	return models.Claim{
		ID:            oldClaim.ID,
		Facet:         oldClaim.Facet,
		Claim:         strings.TrimSpace(answer.Claim),
		Level:         answer.Level,
		Sources:       candidateSources,
		Corroboration: 0,
		Confidence:    models.ClaimConfidenceLow,
		AppliesTo:     appliesTo,
		Status:        models.ClaimStatusUnverified,
		CheckedAt:     nil,
		Stale:         false,
		SchemaVersion: oldClaim.SchemaVersion,
	}
}

// ClaimValueChanged reports whether the claim's level or normalised text differs.
func ClaimValueChanged(oldClaim models.Claim, newClaim models.Claim) bool {
	if oldClaim.Level != newClaim.Level {
		return true
	}
	return normalizeClaimRecheckText(oldClaim.Claim) != normalizeClaimRecheckText(newClaim.Claim)
}

// normalizeClaimRecheckText lower-cases, collapses white space, trims and drops one trailing period.
func normalizeClaimRecheckText(text string) string {
	collapsed := strings.Join(strings.Fields(strings.ToLower(text)), " ")
	return strings.TrimSuffix(collapsed, ".")
}

// claimUnconfirmedReason says why S31's verdict does not confirm the claim, or "" when it does.
// Only a verified claim with sources that are not too old is confirmed (S65 D06, D17).
func claimUnconfirmedReason(checkedClaim models.Claim) string {
	if checkedClaim.Status != models.ClaimStatusVerified {
		return claimReasonNotVerified + checkedClaim.Status
	}
	if checkedClaim.Stale {
		return claimReasonStaleSource
	}
	return ""
}

// pendingChangedClaimIDs returns the claim ids of claim_changed audit entries that came after the newest
// approved verify_thresholds gate (a change at the same instant still counts) and that a node of the spec is bound to, once each, in audit order.
func pendingChangedClaimIDs(auditEntries []models.AuditEntry, gates []models.GateRecord, spec *models.WorkflowSpec) []string {
	lastVerifiedAt := newestApprovedVerificationTime(gates)
	pendingIDs := []string{}
	for _, entry := range auditEntries {
		if entry.Kind != AuditKindClaimChanged || entry.At.Before(lastVerifiedAt) {
			continue
		}
		if len(RateLimitBoundNodes(spec, entry.Subject)) == 0 || researchListHas(pendingIDs, entry.Subject) {
			continue
		}
		pendingIDs = append(pendingIDs, entry.Subject)
	}
	return pendingIDs
}

// newestApprovedVerificationTime is the DecidedAt of the newest approved verify_thresholds gate.
// With no such gate it is the zero time, so every audit entry counts as newer.
func newestApprovedVerificationTime(gates []models.GateRecord) time.Time {
	newestTime := time.Time{}
	for _, gate := range gates {
		if gate.Gate == models.GateVerifyThresholds && gate.Decision == models.GateDecisionApproved && gate.DecidedAt.After(newestTime) {
			newestTime = gate.DecidedAt
		}
	}
	return newestTime
}
