package lintrules

import (
	"fmt"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/types"
)

// TraceabilityRuleID is the id of the rule that checks every success criterion traces to a node and a test.
const TraceabilityRuleID = "L0-07"

// traceabilityRuleTitle is the short name of L0-07.
const traceabilityRuleTitle = "success-criteria-traceable"

// traceabilityRule is L0-07: every success criterion of the intent is covered by at least one node with a
// verify block and, once the test index is filled, by at least one test (PRD §10.1, D12).
type traceabilityRule struct{}

// NewTraceabilityRule builds the L0-07 rule.
func NewTraceabilityRule() types.Rule {
	return traceabilityRule{}
}

// ID returns "L0-07".
func (rule traceabilityRule) ID() string { return TraceabilityRuleID }

// Title returns "success-criteria-traceable".
func (rule traceabilityRule) Title() string { return traceabilityRuleTitle }

// Check reports covers entries that name no criterion (in node order), then at most one problem per
// criterion (in intent order). Without criteria it fails closed with one error (R14).
func (rule traceabilityRule) Check(input types.LintInput) []designmodels.LintFinding {
	// 1. The success criteria must be known.
	if input.Intent == nil {
		message := "cannot check traceability: intent.yaml is missing, so the success criteria are unknown"
		return []designmodels.LintFinding{newTraceabilityError("", "intent", message)}
	}
	criteria := input.Intent.SuccessCriteria
	if len(criteria) == 0 {
		return []designmodels.LintFinding{newTraceabilityError("", "intent.success_criteria", "the intent has no success criteria")}
	}
	var nodes []designmodels.SpecNode
	if input.Spec != nil {
		nodes = input.Spec.Nodes
	}

	// 2. Every covers entry must name a criterion of the intent (R15).
	findings := checkUnknownCovers(nodes, criteria)
	// 3. Every criterion needs a covering node with a verify block, and a test once the index exists (R16, R17).
	for index, criterion := range criteria {
		message := describeCriterionProblem(criterion, nodes, input.TestIndex)
		if message == "" {
			continue
		}
		path := fmt.Sprintf("intent.success_criteria[%d]", index)
		findings = append(findings, newTraceabilityError("", path, message))
	}
	return findings
}

// newTraceabilityError builds one L0-07 error finding.
func newTraceabilityError(nodeID string, path string, message string) designmodels.LintFinding {
	return newLintFinding(TraceabilityRuleID, designmodels.LintSeverityError, nodeID, path, message)
}

// checkUnknownCovers reports every covers entry that is blank or names no criterion of the intent.
func checkUnknownCovers(nodes []designmodels.SpecNode, criteria []intakemodels.SuccessCriterion) []designmodels.LintFinding {
	criterionIDs := map[string]bool{}
	for _, criterion := range criteria {
		criterionIDs[criterion.ID] = true
	}

	var findings []designmodels.LintFinding
	for nodeIndex, node := range nodes {
		for coverIndex, criterionID := range node.Covers {
			if !isBlank(criterionID) && criterionIDs[criterionID] {
				continue
			}
			path := fmt.Sprintf("%s.covers[%d]", nodePath(nodeIndex), coverIndex)
			message := fmt.Sprintf("%s covers %s, which is not a success criterion of the intent", DisplayName(node.ID), DisplayName(criterionID))
			findings = append(findings, newTraceabilityError(node.ID, path, message))
		}
	}
	return findings
}

// describeCriterionProblem returns the criterion's first problem, or "" when it traces to a node and a test.
func describeCriterionProblem(criterion intakemodels.SuccessCriterion, nodes []designmodels.SpecNode, testIndex map[string][]string) string {
	shownCriterionID := DisplayName(criterion.ID)
	coveringNodeIDs, anyHasVerify := findCoveringNodes(criterion.ID, nodes)
	if len(coveringNodeIDs) == 0 {
		return fmt.Sprintf("success criterion %s is not covered by any node", shownCriterionID)
	}
	if !anyHasVerify {
		return fmt.Sprintf("success criterion %s is covered by %s, but none of them has a verify block", shownCriterionID, joinDisplayNames(coveringNodeIDs))
	}
	// An empty index means the project is not built yet, so there are no tests to look for (D12).
	if len(testIndex) > 0 && len(testIndex[criterion.ID]) == 0 {
		return fmt.Sprintf("success criterion %s has no test in the test index", shownCriterionID)
	}
	return ""
}

// findCoveringNodes returns, in node order and each once, the ids of the nodes that cover the criterion,
// and whether any of them has a verify block. A blank criterion id is never covered.
func findCoveringNodes(criterionID string, nodes []designmodels.SpecNode) ([]string, bool) {
	var coveringNodeIDs []string
	anyHasVerify := false
	if isBlank(criterionID) {
		return coveringNodeIDs, anyHasVerify
	}
	for _, node := range nodes {
		if !containsText(node.Covers, criterionID) {
			continue
		}
		if !containsText(coveringNodeIDs, node.ID) {
			coveringNodeIDs = append(coveringNodeIDs, node.ID)
		}
		if hasVerifyBlock(node.Verify) {
			anyHasVerify = true
		}
	}
	return coveringNodeIDs, anyHasVerify
}

// hasVerifyBlock reports whether the verify block lists fixtures, asserts, an eval set, a rubric,
// contract tests or mutants. Thresholds and k alone test nothing.
func hasVerifyBlock(verify designmodels.NodeVerify) bool {
	return len(verify.Fixtures) > 0 || len(verify.Assert) > 0 || verify.Evals != "" ||
		verify.Rubric != "" || len(verify.ContractTests) > 0 || len(verify.Mutants) > 0
}
