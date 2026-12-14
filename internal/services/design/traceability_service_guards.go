package design

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// guardTraceabilityContextNotDone stops the work before any read or write when the context is already done.
func guardTraceabilityContextNotDone(ctx context.Context) error {
	return ctx.Err()
}

// isCheckedBySimulation reports whether the L3 ledger assertions are evidence for the criterion.
// Only the exact check values count, so "Deterministic" or "simulated_clock" do not.
func isCheckedBySimulation(criterion intakemodels.SuccessCriterion) bool {
	return criterion.Check == intakemodels.CriterionCheckDeterministic || criterion.Check == intakemodels.CriterionCheckSimulatedClock
}

// hasVerifyBlock reports whether the node has a test: fixtures, assert, eval_set, rubric, contract_tests or mutants.
// Thresholds or k alone do not make a test.
func hasVerifyBlock(node designmodels.SpecNode) bool {
	verify := node.Verify
	return len(verify.Fixtures) > 0 ||
		len(verify.Assert) > 0 ||
		verify.Evals != "" ||
		verify.Rubric != "" ||
		len(verify.ContractTests) > 0 ||
		len(verify.Mutants) > 0
}

// traceabilityCriterionStatus combines the test and judge covers. A criterion with no node test is at best unknown,
// because PRD §10.1 asks for at least one node and one test.
func traceabilityCriterionStatus(criterion designmodels.TracedCriterion) sharedmodels.CheckStatus {
	status := shared.AggregateCriterionStatus(criterion)
	if !hasNodeTestCover(criterion) {
		return shared.CombineCheckStatuses([]sharedmodels.CheckStatus{status, sharedmodels.CheckStatusUnknown})
	}
	return status
}

// traceabilityCriterionNote picks the one note of a criterion that did not pass: the first matching §4.4 rule.
func traceabilityCriterionNote(criterion designmodels.TracedCriterion, judgeNote string) string {
	if criterion.Status == sharedmodels.CheckStatusPass {
		return ""
	}
	if judgeCoverStatus(criterion) != sharedmodels.CheckStatusPass && judgeNote != "" {
		return judgeNote
	}
	if !hasNodeCover(criterion) {
		return "no node covers " + criterion.ID
	}
	if !hasNodeTestCover(criterion) {
		return "no node test covers " + criterion.ID
	}
	return firstNotPassingCoverNote(criterion)
}

// firstNotPassingCoverNote names the first cover that failed, could not run, had no evidence or warned, in that order.
func firstNotPassingCoverNote(criterion designmodels.TracedCriterion) string {
	if coverID, found := firstCoverWithStatus(criterion, sharedmodels.CheckStatusFail); found {
		return coverID + " failed"
	}
	if coverID, found := firstCoverWithStatus(criterion, sharedmodels.CheckStatusErrorInfra); found {
		return coverID + " could not run"
	}
	if coverID, found := firstCoverWithStatus(criterion, sharedmodels.CheckStatusUnknown); found {
		return "no evidence from " + coverID
	}
	if coverID, found := firstCoverWithStatus(criterion, sharedmodels.CheckStatusWarn); found {
		return coverID + " passed with warnings"
	}
	return ""
}

// firstCoverWithStatus returns the id of the first cover, in cover order, that has the status.
func firstCoverWithStatus(criterion designmodels.TracedCriterion, status sharedmodels.CheckStatus) (string, bool) {
	for _, cover := range criterion.Covers {
		if cover.Status == status {
			return cover.ID, true
		}
	}
	return "", false
}

// judgeCoverStatus is the status of the criterion's holistic judge cover. Every built criterion has one;
// the unknown at the end is only a defensive default, so a missing judge cover is never a pass.
func judgeCoverStatus(criterion designmodels.TracedCriterion) sharedmodels.CheckStatus {
	for _, cover := range criterion.Covers {
		if cover.Kind == designmodels.CoverKindJudge {
			return cover.Status
		}
	}
	return sharedmodels.CheckStatusUnknown
}

// hasNodeCover reports whether some spec node covers the criterion.
func hasNodeCover(criterion designmodels.TracedCriterion) bool {
	for _, cover := range criterion.Covers {
		if cover.Kind == designmodels.CoverKindNode {
			return true
		}
	}
	return false
}

// hasNodeTestCover reports whether some node test (an L1: cover) covers the criterion.
func hasNodeTestCover(criterion designmodels.TracedCriterion) bool {
	for _, cover := range criterion.Covers {
		if cover.Kind == designmodels.CoverKindTest && strings.HasPrefix(cover.ID, NodeTestCoverPrefix) {
			return true
		}
	}
	return false
}

// checkGaps re-checks every adopted or pending gap, in gap-list order. Rejected, deferred and other gaps are left out.
func checkGaps(gapList *researchmodels.GapList, spec *designmodels.WorkflowSpec, evidence types.TraceabilityEvidence) []types.GapCheck {
	gapChecks := []types.GapCheck{}
	for _, gap := range gapList.Gaps {
		if gap.Decision == researchmodels.GapDecisionAdopted {
			gapChecks = append(gapChecks, checkAdoptedGap(gap, spec, evidence))
		}
		if gap.Decision == researchmodels.GapDecisionPending {
			gapChecks = append(gapChecks, checkPendingGap(gap))
		}
	}
	return gapChecks
}

// checkPendingGap holds a gap the user has not decided yet as unknown.
func checkPendingGap(gap researchmodels.Gap) types.GapCheck {
	return types.GapCheck{GapID: gap.ID, Status: sharedmodels.CheckStatusUnknown, Note: "gap " + gap.ID + " is still pending a decision"}
}

// checkAdoptedGap passes an adopted gap only when a node cites one of its claims, has a test, and that test passes.
func checkAdoptedGap(gap researchmodels.Gap, spec *designmodels.WorkflowSpec, evidence types.TraceabilityEvidence) types.GapCheck {
	if len(gap.ClaimIDs) == 0 {
		return failedGapCheck(gap, nil, "adopted gap "+gap.ID+" cites no claim, so no node can be traced to it")
	}
	implementing := implementingNodes(gap, spec)
	if len(implementing) == 0 {
		return failedGapCheck(gap, nil, "adopted gap "+gap.ID+" is not implemented: no node cites "+
			ClaimReferencePrefix+gap.ClaimIDs[0]+" ("+strings.Join(gap.ClaimIDs, ", ")+")")
	}
	implementingIDs := []string{}
	testedIDs := []string{}
	nodeTestStatuses := []sharedmodels.CheckStatus{}
	for _, node := range implementing {
		implementingIDs = append(implementingIDs, node.ID)
		if hasVerifyBlock(node) {
			testedIDs = append(testedIDs, node.ID)
			nodeTestStatuses = append(nodeTestStatuses, nodeTestStatus(node.ID, evidence))
		}
	}
	if len(testedIDs) == 0 {
		return failedGapCheck(gap, implementingIDs, "adopted gap "+gap.ID+" is implemented by "+
			strings.Join(implementingIDs, ", ")+" but no test exercises it")
	}
	gapCheck := types.GapCheck{GapID: gap.ID, Status: shared.CombineCheckStatuses(nodeTestStatuses), NodeIDs: implementingIDs}
	if gapCheck.Status != sharedmodels.CheckStatusPass {
		gapCheck.Note = "adopted gap " + gap.ID + ": the node tests of " + strings.Join(testedIDs, ", ") +
			" are " + string(gapCheck.Status)
	}
	return gapCheck
}

// failedGapCheck is a failed gap check with its implementing nodes and its note.
func failedGapCheck(gap researchmodels.Gap, nodeIDs []string, note string) types.GapCheck {
	return types.GapCheck{GapID: gap.ID, Status: sharedmodels.CheckStatusFail, NodeIDs: nodeIDs, Note: note}
}

// implementingNodes returns the spec nodes, in spec order and each once, that cite one of the gap's claims
// in rate_limit (exactly) or in one of their rules.
func implementingNodes(gap researchmodels.Gap, spec *designmodels.WorkflowSpec) []designmodels.SpecNode {
	implementing := []designmodels.SpecNode{}
	for _, node := range spec.Nodes {
		for _, claimID := range gap.ClaimIDs {
			if nodeCitesClaim(node, claimID) {
				implementing = append(implementing, node)
				break
			}
		}
	}
	return implementing
}

// nodeCitesClaim reports whether rate_limit equals the claim reference or a rule cites the claim.
func nodeCitesClaim(node designmodels.SpecNode, claimID string) bool {
	if node.RateLimit == ClaimReferencePrefix+claimID {
		return true
	}
	for _, rule := range node.Rules {
		if citesClaim(rule, claimID) {
			return true
		}
	}
	return false
}

// citesClaim reports whether the text holds research://claims/<id> not followed by a letter or digit,
// so a rule citing C12 does not cite C1. Matching is case-sensitive and checks every occurrence.
func citesClaim(text, claimID string) bool {
	reference := ClaimReferencePrefix + claimID
	searchFrom := 0
	// The loop ends when no further occurrence is found or when one stands on its own.
	for {
		foundAt := strings.Index(text[searchFrom:], reference)
		if foundAt < 0 {
			return false
		}
		referenceEnd := searchFrom + foundAt + len(reference)
		if !continuesWithLetterOrDigit(text, referenceEnd) {
			return true
		}
		searchFrom = searchFrom + foundAt + 1
	}
}

// continuesWithLetterOrDigit reports whether the character at the position is a letter or a digit.
func continuesWithLetterOrDigit(text string, position int) bool {
	if position >= len(text) {
		return false
	}
	nextCharacter, _ := utf8.DecodeRuneInString(text[position:])
	return unicode.IsLetter(nextCharacter) || unicode.IsDigit(nextCharacter)
}
