package monitor

import (
	"strings"
	"time"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/research"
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
	Claim      researchmodels.Claim
	Reason     string   // ClaimDueReason...
	BoundNodes []string // RateLimitBoundNodes
	position   int      // index in the saved claims, so a save puts the claim back in its place
}

// SelectDueClaims returns the claims that need a re-check, in input order. spec may be nil.
func SelectDueClaims(claims []researchmodels.Claim, spec *designmodels.WorkflowSpec, all bool, now time.Time) []DueClaim {
	dueClaims := []DueClaim{}
	cutoff := now.UTC().AddDate(0, -claimRecheckMonths, 0)
	for position, claim := range claims {
		if claim.Status == researchmodels.ClaimStatusRejected {
			continue
		}
		boundNodes := RateLimitBoundNodes(spec, claim.ID)
		inScope := research.ClaimRecencyApplies(claim) || len(boundNodes) > 0
		reason := claimDueReason(claim, inScope, all, cutoff)
		if reason == "" {
			continue
		}
		dueClaims = append(dueClaims, DueClaim{Claim: claim, Reason: reason, BoundNodes: boundNodes, position: position})
	}
	return dueClaims
}

// claimDueReason returns the first reason the claim is due, or "" when it is not due.
func claimDueReason(claim researchmodels.Claim, inScope bool, all bool, cutoff time.Time) string {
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
func RateLimitBoundNodes(spec *designmodels.WorkflowSpec, claimID string) []string {
	boundNodes := []string{}
	if spec == nil {
		return boundNodes
	}
	for _, node := range spec.Nodes {
		if node.RateLimit == design.ClaimReferencePrefix+claimID {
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
	// claimRecheckProblemSeparator splits "<path>: <problem>" lines made by research.CheckFacetClaim.
	claimRecheckProblemSeparator = ": "
)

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

// checkClaimRecheckAnswer applies S30's field rules to the answered claim and returns the broken path, or "".
func checkClaimRecheckAnswer(answer claimRecheckOutputClaim) string {
	facetClaim := research.FacetClaimOutput{Claim: answer.Claim, Level: answer.Level, AppliesTo: answer.AppliesTo}
	for _, source := range answer.Sources {
		facetClaim.Sources = append(facetClaim.Sources, research.FacetSourceOutput(source))
	}
	problem := research.CheckFacetClaim(facetClaim, claimRecheckPathFirst)
	if problem == "" {
		return ""
	}
	brokenPath, _, _ := strings.Cut(problem, claimRecheckProblemSeparator)
	return brokenPath
}

// ClaimValueChanged reports whether the claim's level or normalised text differs.
func ClaimValueChanged(oldClaim researchmodels.Claim, newClaim researchmodels.Claim) bool {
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
func claimUnconfirmedReason(checkedClaim researchmodels.Claim) string {
	if checkedClaim.Status != researchmodels.ClaimStatusVerified {
		return claimReasonNotVerified + checkedClaim.Status
	}
	if checkedClaim.Stale {
		return claimReasonStaleSource
	}
	return ""
}

// pendingChangedClaimIDs returns the claim ids of claim_changed audit entries that came after the newest
// approved verify_thresholds gate (a change at the same instant still counts) and that a node of the spec is bound to, once each, in audit order.
func pendingChangedClaimIDs(auditEntries []sharedmodels.AuditEntry, gates []sharedmodels.GateRecord, spec *designmodels.WorkflowSpec) []string {
	lastVerifiedAt := newestApprovedVerificationTime(gates)
	pendingIDs := []string{}
	for _, entry := range auditEntries {
		if entry.Kind != AuditKindClaimChanged || entry.At.Before(lastVerifiedAt) {
			continue
		}
		if len(RateLimitBoundNodes(spec, entry.Subject)) == 0 || research.ResearchListHas(pendingIDs, entry.Subject) {
			continue
		}
		pendingIDs = append(pendingIDs, entry.Subject)
	}
	return pendingIDs
}

// newestApprovedVerificationTime is the DecidedAt of the newest approved verify_thresholds gate.
// With no such gate it is the zero time, so every audit entry counts as newer.
func newestApprovedVerificationTime(gates []sharedmodels.GateRecord) time.Time {
	newestTime := time.Time{}
	for _, gate := range gates {
		if gate.Gate == sharedmodels.GateVerifyThresholds && gate.Decision == sharedmodels.GateDecisionApproved && gate.DecidedAt.After(newestTime) {
			newestTime = gate.DecidedAt
		}
	}
	return newestTime
}
