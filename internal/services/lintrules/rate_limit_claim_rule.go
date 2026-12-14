package lintrules

import (
	"fmt"
	"strings"
	"time"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/types"
)

// RateLimitClaimRuleID is the id of the rule that checks every rate limit is bound to a verified claim.
const RateLimitClaimRuleID = "L0-06"

// rateLimitClaimRuleTitle is the short name of L0-06.
const rateLimitClaimRuleTitle = "rate-limit-bound-to-verified-claim"

// claimReferencePrefix starts every rate_limit value: "research://claims/C7".
const claimReferencePrefix = "research://claims/"

// platformClaimMaxAgeMonths is how old the newest source of a platform claim may be (PRD §9.2).
const platformClaimMaxAgeMonths = 12

// Date layouts a claim source may use: a full day, or a month that means its first day (D11).
const (
	claimDayLayout   = "2006-01-02"
	claimMonthLayout = "2006-01"
)

// rateLimitClaimRule is L0-06: every rate_limit names a research claim that exists, is verified, is not
// stale and, for a platform claim, is recent (PRD §9.2, §10.1).
type rateLimitClaimRule struct{}

// NewRateLimitClaimRule builds the L0-06 rule.
func NewRateLimitClaimRule() types.Rule {
	return rateLimitClaimRule{}
}

// ID returns "L0-06".
func (rule rateLimitClaimRule) ID() string { return RateLimitClaimRuleID }

// Title returns "rate-limit-bound-to-verified-claim".
func (rule rateLimitClaimRule) Title() string { return rateLimitClaimRuleTitle }

// Check gives each node with a rate_limit at most one finding: the first problem of its claim, or a warning
// when the claim applies to other nodes.
func (rule rateLimitClaimRule) Check(input types.LintInput) []designmodels.LintFinding {
	spec := input.Spec
	if spec == nil {
		return nil
	}

	var findings []designmodels.LintFinding
	for index, node := range spec.Nodes {
		if isBlank(node.RateLimit) {
			continue
		}
		severity, message := checkRateLimitClaim(node, input)
		if message == "" {
			continue
		}
		findings = append(findings, newLintFinding(RateLimitClaimRuleID, severity, node.ID, nodePath(index)+".rate_limit", message))
	}
	return findings
}

// noResearchRateLimitPrefix starts every L0-06 message the no-research ablation turns into a warning (S75 R17).
const noResearchRateLimitPrefix = benchmodels.AblationNotePrefix + benchmodels.AblationNoResearch + "): "

// noResearchRateLimitClaimRule is L0-06 under the no-research ablation: with no research there are no claims,
// so every L0-06 error becomes a warning marked as ablated, never a pass (S75 D07).
type noResearchRateLimitClaimRule struct {
	plainRule rateLimitClaimRule
}

// NewAblatedRateLimitClaimRule returns L0-06 with errors turned into "ablated (<name>): " warnings for
// no-research only (S75 R17). For any other name it returns the plain S23 rule.
func NewAblatedRateLimitClaimRule(ablation string) types.Rule {
	if ablation != benchmodels.AblationNoResearch {
		return NewRateLimitClaimRule()
	}
	return noResearchRateLimitClaimRule{plainRule: rateLimitClaimRule{}}
}

// ID returns "L0-06".
func (rule noResearchRateLimitClaimRule) ID() string { return RateLimitClaimRuleID }

// Title returns "rate-limit-bound-to-verified-claim".
func (rule noResearchRateLimitClaimRule) Title() string { return rateLimitClaimRuleTitle }

// Check runs the S23 check and turns each error into a warning whose message starts with the ablated prefix.
func (rule noResearchRateLimitClaimRule) Check(input types.LintInput) []designmodels.LintFinding {
	findings := rule.plainRule.Check(input)
	for index, finding := range findings {
		if finding.Severity != designmodels.LintSeverityError {
			continue
		}
		findings[index].Severity = designmodels.LintSeverityWarning
		findings[index].Message = noResearchRateLimitPrefix + finding.Message
	}
	return findings
}

// checkRateLimitClaim returns the severity and message of the node's first rate-limit problem, or "" when there is none.
func checkRateLimitClaim(node designmodels.SpecNode, input types.LintInput) (string, string) {
	shownNodeID := DisplayName(node.ID)
	// 1. The value must name a claim by its id.
	claimID, isReference := parseClaimReference(node.RateLimit)
	if !isReference {
		return designmodels.LintSeverityError, fmt.Sprintf("rate_limit of %s must look like research://claims/C7", shownNodeID)
	}
	binding := fmt.Sprintf("rate_limit of %s binds claim %s, ", shownNodeID, DisplayName(claimID))
	// 2. The claim must exist.
	claim, found := findClaim(input.Claims, claimID)
	if !found {
		return designmodels.LintSeverityError, binding + "which is not in research/claims.jsonl"
	}
	// 3. The claim must be verified, current and recent enough.
	if problem := describeClaimTrustProblem(claim, input.Now); problem != "" {
		return designmodels.LintSeverityError, binding + problem
	}
	// 4. The claim should be about this node.
	if len(claim.AppliesTo) > 0 && !containsText(claim.AppliesTo, node.ID) {
		return designmodels.LintSeverityWarning, binding + fmt.Sprintf("which applies to %s, not %s", joinDisplayNames(claim.AppliesTo), shownNodeID)
	}
	return "", ""
}

// describeClaimTrustProblem returns why the claim cannot set a rate limit, or "" when it can (D10, D11).
func describeClaimTrustProblem(claim researchmodels.Claim, now time.Time) string {
	if claim.Status != researchmodels.ClaimStatusVerified {
		status := claim.Status
		if status == "" {
			status = researchmodels.ClaimStatusUnverified
		}
		return fmt.Sprintf("which is %s, not verified", DisplayName(status))
	}
	if claim.Stale {
		return "which is marked stale; re-check it"
	}
	if claim.Facet != researchmodels.ClaimFacetPlatform {
		return ""
	}
	if now.IsZero() {
		return "but the lint time is not set, so its age is unknown"
	}
	newestDate, readable := newestClaimDate(claim)
	if !readable {
		return "which has no readable source date"
	}
	if newestDate.Before(now.AddDate(0, -platformClaimMaxAgeMonths, 0)) {
		return fmt.Sprintf("whose newest source is from %s, more than %d months ago; re-check it", newestDate.Format(claimDayLayout), platformClaimMaxAgeMonths)
	}
	return ""
}

// parseClaimReference returns the claim id of "research://claims/C7" ("C7"). The id must match C[1-9][0-9]*.
func parseClaimReference(value string) (string, bool) {
	if !strings.HasPrefix(value, claimReferencePrefix) {
		return "", false
	}
	claimID := strings.TrimPrefix(value, claimReferencePrefix)
	if len(claimID) < 2 || claimID[0] != 'C' || claimID[1] == '0' {
		return "", false
	}
	for _, character := range claimID[1:] {
		if character < '0' || character > '9' {
			return "", false
		}
	}
	return claimID, true
}

// findClaim returns the first claim with this id.
func findClaim(claims []researchmodels.Claim, claimID string) (researchmodels.Claim, bool) {
	for _, claim := range claims {
		if claim.ID == claimID {
			return claim, true
		}
	}
	return researchmodels.Claim{}, false
}

// newestClaimDate returns the newest readable source date of the claim. Each source uses published when it
// is set, else retrieved; a set but unreadable published date does not fall back to retrieved.
func newestClaimDate(claim researchmodels.Claim) (time.Time, bool) {
	var newestDate time.Time
	found := false
	for _, source := range claim.Sources {
		dateText := source.Published
		if dateText == "" {
			dateText = source.Retrieved
		}
		sourceDate, readable := parseClaimDate(dateText)
		if !readable {
			continue
		}
		if !found || sourceDate.After(newestDate) {
			newestDate = sourceDate
			found = true
		}
	}
	return newestDate, found
}

// parseClaimDate reads a YYYY-MM-DD or YYYY-MM date as UTC midnight; YYYY-MM means the first day of the month.
func parseClaimDate(dateText string) (time.Time, bool) {
	if parsedDate, err := time.Parse(claimDayLayout, dateText); err == nil {
		return parsedDate, true
	}
	if parsedDate, err := time.Parse(claimMonthLayout, dateText); err == nil {
		return parsedDate, true
	}
	return time.Time{}, false
}

// joinDisplayNames shows each text through DisplayName and joins them with ", ".
func joinDisplayNames(texts []string) string {
	shownTexts := make([]string, 0, len(texts))
	for _, text := range texts {
		shownTexts = append(shownTexts, DisplayName(text))
	}
	return strings.Join(shownTexts, ", ")
}
