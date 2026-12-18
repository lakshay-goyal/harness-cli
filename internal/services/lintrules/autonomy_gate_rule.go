package lintrules

import (
	"fmt"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/types"
)

// AutonomyGateRuleID is the id of the rule that checks human gates against the autonomy level.
const AutonomyGateRuleID = "L0-04"

// autonomyGateRuleTitle is the short name of L0-04.
const autonomyGateRuleTitle = "autonomy-human-gate"

// autonomyGateRule is L0-04: external writes have a human gate when the intent's autonomy level needs one
// (PRD §10.1, §14). L0 allows no external write, L1 and L2 need a human node before every external write,
// and L3 needs none but refuses irreversible financial actions (D05).
type autonomyGateRule struct{}

// NewAutonomyGateRule builds the L0-04 rule.
func NewAutonomyGateRule() types.Rule {
	return autonomyGateRule{}
}

// ID returns "L0-04".
func (rule autonomyGateRule) ID() string { return AutonomyGateRuleID }

// Title returns "autonomy-human-gate".
func (rule autonomyGateRule) Title() string { return autonomyGateRuleTitle }

// Check reads the autonomy level from the intent and runs the check that level needs.
// Without a known level it fails closed with one error (R04).
func (rule autonomyGateRule) Check(input types.LintInput) []designmodels.LintFinding {
	// 1. The autonomy level must be known.
	if input.Intent == nil {
		message := "cannot check human gates: intent.yaml is missing, so the autonomy level is unknown"
		return []designmodels.LintFinding{newAutonomyGateError("", "intent", message)}
	}
	autonomy := input.Intent.Autonomy

	// 2. Each level has its own check.
	switch autonomy {
	case intakemodels.AutonomyDraftOnly:
		return checkDraftOnlyWrites(input.Spec)
	case intakemodels.AutonomyApproveEach, intakemodels.AutonomyApproveFirstRuns:
		findings := checkGatedWrites(input.Spec, string(autonomy))
		return append(findings, checkHumanPolicies(input.Spec, string(autonomy))...)
	case intakemodels.AutonomyAutomatic:
		return checkFinancialActions(input.Intent.IrreversibleActions)
	}

	// 3. Any other value is not a level.
	message := fmt.Sprintf("cannot check human gates: autonomy %s is not L0, L1, L2 or L3", DisplayName(string(autonomy)))
	return []designmodels.LintFinding{newAutonomyGateError("", "intent.autonomy", message)}
}

// newAutonomyGateError builds one L0-04 error finding.
func newAutonomyGateError(nodeID string, path string, message string) designmodels.LintFinding {
	return newLintFinding(AutonomyGateRuleID, designmodels.LintSeverityError, nodeID, path, message)
}

// checkHumanPolicies checks the gate policy of every human node: L1 needs every_run on every path,
// L2 accepts every_run or first_runs, and an old spec missing policy warns at L2 with the fix in the text.
func checkHumanPolicies(spec *designmodels.WorkflowSpec, autonomy string) []designmodels.LintFinding {
	if spec == nil {
		return nil
	}
	var findings []designmodels.LintFinding
	for index, node := range spec.Nodes {
		if node.Kind != designmodels.NodeKindHuman || node.Human == nil {
			continue
		}
		findings = append(findings, checkHumanPolicyNode(spec, node, index, autonomy)...)
	}
	return findings
}

// checkHumanPolicyNode checks one human node's gate policy for the signed autonomy level.
func checkHumanPolicyNode(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, index int, autonomy string) []designmodels.LintFinding {
	policy := node.Human.Policy
	shownNodeID := DisplayName(node.ID)
	path := nodePath(index) + ".human.policy"
	switch policy {
	case designmodels.HumanGatePolicyEveryRun:
		return nil
	case designmodels.HumanGatePolicyFirstRuns:
		if autonomy != "L1" {
			return nil
		}
		message := fmt.Sprintf("human gate %s has policy first_runs, which approves only the first runs; autonomy L1 needs policy every_run; set human.policy to every_run or choose autonomy L2", shownNodeID)
		return []designmodels.LintFinding{newLintFinding(AutonomyGateRuleID, designmodels.LintSeverityError, node.ID, path, message)}
	case "":
		return missingHumanPolicyFindings(spec, node.ID, shownNodeID, path, autonomy)
	default:
		message := fmt.Sprintf("human gate %s has policy %s; set human.policy to every_run or first_runs", shownNodeID, DisplayName(policy))
		return []designmodels.LintFinding{newLintFinding(AutonomyGateRuleID, designmodels.LintSeverityError, node.ID, path, message)}
	}
}

// missingHumanPolicyFindings reports an old spec without a policy: error at L1 and when a target is known,
// warning for an old untargeted spec at L2.
func missingHumanPolicyFindings(spec *designmodels.WorkflowSpec, nodeID string, shownNodeID string, path string, autonomy string) []designmodels.LintFinding {
	if autonomy == "L1" {
		message := fmt.Sprintf("human gate %s has no policy; autonomy L1 needs every_run; set human.policy: every_run", shownNodeID)
		return []designmodels.LintFinding{newLintFinding(AutonomyGateRuleID, designmodels.LintSeverityError, nodeID, path, message)}
	}
	severity := designmodels.LintSeverityError
	if spec.Target == nil {
		severity = designmodels.LintSeverityWarning
	}
	message := fmt.Sprintf("human gate %s has no policy; set human.policy to every_run or first_runs", shownNodeID)
	return []designmodels.LintFinding{newLintFinding(AutonomyGateRuleID, severity, nodeID, path, message)}
}

// checkDraftOnlyWrites reports every external write, because L0 is draft-only (R05).
func checkDraftOnlyWrites(spec *designmodels.WorkflowSpec) []designmodels.LintFinding {
	if spec == nil {
		return nil
	}
	graph := buildSpecGraph(spec)

	var findings []designmodels.LintFinding
	for _, index := range externalWriteReportIndexes(spec, graph) {
		nodeID := spec.Nodes[index].ID
		message := fmt.Sprintf("autonomy L0 is draft-only, but %s makes an external write", DisplayName(nodeID))
		findings = append(findings, newAutonomyGateError(nodeID, nodePath(index), message))
	}
	return findings
}

// checkGatedWrites reports every external write that some path from a start node reaches without
// passing a human node (R06).
func checkGatedWrites(spec *designmodels.WorkflowSpec, autonomy string) []designmodels.LintFinding {
	if spec == nil {
		return nil
	}
	graph := buildSpecGraph(spec)
	ungated := ungatedNodes(spec, graph)

	var findings []designmodels.LintFinding
	for _, index := range externalWriteReportIndexes(spec, graph) {
		nodeID := spec.Nodes[index].ID
		if isGatedWrite(spec, graph, ungated, nodeID) {
			continue
		}
		message := fmt.Sprintf("%s makes an external write that can run without passing a human node (autonomy %s needs one)", DisplayName(nodeID), autonomy)
		findings = append(findings, newAutonomyGateError(nodeID, nodePath(index), message))
	}
	return findings
}

// isGatedWrite reports whether every path from a start node to the external write with this id passes a
// human node. It fails closed in two cases: a blank id has no edges, so nothing gates it; and when the
// first node with the id is a human node while a later copy is the write, the walk cannot tell the copies
// apart, so the write counts as ungated.
func isGatedWrite(spec *designmodels.WorkflowSpec, graph specGraph, ungated map[string]bool, nodeID string) bool {
	if isBlank(nodeID) || isHumanNode(spec, graph, nodeID) {
		return false
	}
	return !ungated[nodeID]
}

// checkFinancialActions reports every irreversible financial action, because L3 is not allowed with one (R07).
func checkFinancialActions(actions []intakemodels.IrreversibleAction) []designmodels.LintFinding {
	var findings []designmodels.LintFinding
	for index, action := range actions {
		if !action.Financial {
			continue
		}
		path := fmt.Sprintf("intent.irreversible_actions[%d]", index)
		message := fmt.Sprintf("autonomy L3 is not allowed with the irreversible financial action %s", DisplayName(action.Action))
		findings = append(findings, newAutonomyGateError("", path, message))
	}
	return findings
}

// externalWriteReportIndexes returns, in node order, the index to report for each external write that is not
// a human node. A node id is reported once, at the first index of that id; a blank id at its own index.
func externalWriteReportIndexes(spec *designmodels.WorkflowSpec, graph specGraph) []int {
	var reportIndexes []int
	reportedIDs := map[string]bool{}
	for index, node := range spec.Nodes {
		if node.Effects != designmodels.NodeEffectExternalWrite || node.Kind == designmodels.NodeKindHuman {
			continue
		}
		if isBlank(node.ID) {
			reportIndexes = append(reportIndexes, index)
			continue
		}
		if reportedIDs[node.ID] {
			continue
		}
		reportedIDs[node.ID] = true
		reportIndexes = append(reportIndexes, graph.nodeIndex[node.ID])
	}
	return reportIndexes
}

// ungatedNodes returns the ids that a walk along edges reaches from a start node without entering a human node.
// A human start node is never walked from, so it gates everything after it (D04, D06).
func ungatedNodes(spec *designmodels.WorkflowSpec, graph specGraph) map[string]bool {
	reached := map[string]bool{}
	queue := []string{}
	for _, startNodeID := range gateStartNodes(spec, graph) {
		if isHumanNode(spec, graph, startNodeID) || reached[startNodeID] {
			continue
		}
		reached[startNodeID] = true
		queue = append(queue, startNodeID)
	}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, next := range graph.successors[current] {
			if reached[next] || isHumanNode(spec, graph, next) {
				continue
			}
			reached[next] = true
			queue = append(queue, next)
		}
	}
	return reached
}

// gateStartNodes returns, in node order, the ids with no incoming edge. When every node has one (a cycle),
// every id is a start, so the check fails closed (D06).
func gateStartNodes(spec *designmodels.WorkflowSpec, graph specGraph) []string {
	var startNodeIDs []string
	var allNodeIDs []string
	for index, node := range spec.Nodes {
		if !graph.isFirstNodeWithID(index, node.ID) {
			continue
		}
		allNodeIDs = append(allNodeIDs, node.ID)
		if graph.incomingCount[node.ID] == 0 {
			startNodeIDs = append(startNodeIDs, node.ID)
		}
	}
	if len(startNodeIDs) == 0 {
		return allNodeIDs
	}
	return startNodeIDs
}

// isHumanNode reports whether the node the graph uses for this id is a human node.
func isHumanNode(spec *designmodels.WorkflowSpec, graph specGraph, nodeID string) bool {
	return spec.Nodes[graph.nodeIndex[nodeID]].Kind == designmodels.NodeKindHuman
}
