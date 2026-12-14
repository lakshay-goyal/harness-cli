package lintrules

import (
	"fmt"
	"sort"
	"strings"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// DAGRuleID is the id of the rule that checks the graph's shape.
const DAGRuleID = "L0-01"

// dagRuleTitle is the short name of L0-01.
const dagRuleTitle = "dag-acyclic-and-reachable"

// dagRule is L0-01: the graph is well formed, starts from the trigger, reaches every node,
// and has no cycle except through a map node (PRD §10.1).
type dagRule struct{}

// NewDAGRule builds the L0-01 rule.
func NewDAGRule() types.Rule {
	return dagRule{}
}

// ID returns "L0-01".
func (rule dagRule) ID() string { return DAGRuleID }

// Title returns "dag-acyclic-and-reachable".
func (rule dagRule) Title() string { return dagRuleTitle }

// Check runs the L0-01 checks in order: structure, triggers, entry nodes and reachability, cycles.
func (rule dagRule) Check(input types.LintInput) []designmodels.LintFinding {
	spec := input.Spec
	// 1. A spec without nodes has no graph to check.
	if spec == nil || len(spec.Nodes) == 0 {
		return []designmodels.LintFinding{dagError("", "nodes", "the spec has no nodes")}
	}
	graph := buildSpecGraph(spec)

	// 2. Every node has its own id, and every edge joins two known nodes.
	findings := checkDAGNodeIDs(spec, graph)
	findings = append(findings, checkDAGEdgeEnds(spec, graph)...)
	// 3. There is a trigger, and at most one trigger node, which nothing feeds.
	findings = append(findings, checkDAGTriggers(spec, graph)...)
	// 4. Some node can start the run, and every node is reached from one.
	findings = append(findings, checkDAGReachability(spec, graph)...)
	// 5. Every cycle passes through a map node.
	findings = append(findings, checkDAGCycles(spec, graph)...)
	return findings
}

// dagError builds one L0-01 error finding.
func dagError(nodeID string, path string, message string) designmodels.LintFinding {
	return newLintFinding(DAGRuleID, designmodels.LintSeverityError, nodeID, path, message)
}

// checkDAGNodeIDs reports every node with a blank id and every later copy of an id.
func checkDAGNodeIDs(spec *designmodels.WorkflowSpec, graph specGraph) []designmodels.LintFinding {
	var findings []designmodels.LintFinding
	for index, node := range spec.Nodes {
		if isBlank(node.ID) {
			findings = append(findings, dagError("", nodePath(index), fmt.Sprintf("node at %s has no id", nodePath(index))))
			continue
		}
		firstIndex := graph.nodeIndex[node.ID]
		if firstIndex != index {
			message := fmt.Sprintf("node id %s is used twice (first at %s)", DisplayName(node.ID), nodePath(firstIndex))
			findings = append(findings, dagError(node.ID, nodePath(index), message))
		}
	}
	return findings
}

// checkDAGEdgeEnds reports every edge with a blank end or an end that names no node.
// The graph has already left these edges out, so later checks ignore them.
func checkDAGEdgeEnds(spec *designmodels.WorkflowSpec, graph specGraph) []designmodels.LintFinding {
	var findings []designmodels.LintFinding
	for edgeIndex, edge := range spec.Edges {
		message := describeDAGEdgeProblem(edgeIndex, edge, graph)
		if message == "" {
			continue
		}
		findings = append(findings, dagError("", fmt.Sprintf("edges[%d]", edgeIndex), message))
	}
	return findings
}

// describeDAGEdgeProblem returns the message for the edge's first problem, or "" when the edge is valid.
func describeDAGEdgeProblem(edgeIndex int, edge [2]string, graph specGraph) string {
	if isBlank(edge[0]) || isBlank(edge[1]) {
		return fmt.Sprintf("edge %d has a blank end", edgeIndex)
	}
	for _, end := range edge {
		if !graph.isKnownNode(end) {
			return fmt.Sprintf("edge %d points to unknown node %s", edgeIndex, DisplayName(end))
		}
	}
	return ""
}

// checkDAGTriggers reports a missing top-level trigger, every extra trigger node and every fed trigger node.
func checkDAGTriggers(spec *designmodels.WorkflowSpec, graph specGraph) []designmodels.LintFinding {
	var findings []designmodels.LintFinding
	if isBlank(spec.Trigger.Type) {
		findings = append(findings, dagError("", "trigger", "the spec has no trigger"))
	}

	firstTriggerID := ""
	for index, node := range spec.Nodes {
		if node.Kind != designmodels.NodeKindTrigger || !graph.isFirstNodeWithID(index, node.ID) {
			continue
		}
		if firstTriggerID == "" {
			firstTriggerID = node.ID
		} else {
			message := fmt.Sprintf("only one trigger node is allowed; %s is another (first is %s)", DisplayName(node.ID), DisplayName(firstTriggerID))
			findings = append(findings, dagError(node.ID, nodePath(index), message))
		}
		if graph.incomingCount[node.ID] > 0 {
			message := fmt.Sprintf("trigger node %s has an incoming edge", DisplayName(node.ID))
			findings = append(findings, dagError(node.ID, nodePath(index), message))
		}
	}
	return findings
}

// checkDAGReachability treats every node with no incoming edge as an entry node fed by the trigger.
// It reports a spec with no entry node, every isolated node, and every node no entry node reaches.
func checkDAGReachability(spec *designmodels.WorkflowSpec, graph specGraph) []designmodels.LintFinding {
	entryNodeIDs := findDAGEntryNodes(spec, graph)
	if len(entryNodeIDs) == 0 {
		return []designmodels.LintFinding{dagError("", "edges", "no node can start the workflow: every node has an incoming edge")}
	}
	reached := map[string]bool{}
	for _, entryNodeID := range entryNodeIDs {
		for nodeID := range graph.reachableFrom(entryNodeID) {
			reached[nodeID] = true
		}
	}

	var findings []designmodels.LintFinding
	for index, node := range spec.Nodes {
		if !graph.isFirstNodeWithID(index, node.ID) {
			continue
		}
		if len(spec.Nodes) >= 2 && graph.hasNoEdges(node.ID) {
			message := fmt.Sprintf("%s has no edges, so it is not connected to the workflow", DisplayName(node.ID))
			findings = append(findings, dagError(node.ID, nodePath(index), message))
			continue
		}
		if !reached[node.ID] {
			message := fmt.Sprintf("%s is not reachable from the trigger: no entry node leads to it", DisplayName(node.ID))
			findings = append(findings, dagError(node.ID, nodePath(index), message))
		}
	}
	return findings
}

// findDAGEntryNodes returns, in node order, the ids of the nodes with no incoming edge.
func findDAGEntryNodes(spec *designmodels.WorkflowSpec, graph specGraph) []string {
	var entryNodeIDs []string
	for index, node := range spec.Nodes {
		if graph.isFirstNodeWithID(index, node.ID) && graph.incomingCount[node.ID] == 0 {
			entryNodeIDs = append(entryNodeIDs, node.ID)
		}
	}
	return entryNodeIDs
}

// checkDAGCycles reports one error naming the nodes on cycles that do not pass through a map node.
// It leaves the map nodes out, removes every node that no remaining node feeds (Kahn's algorithm),
// then removes every node that feeds no remaining node, so nodes only downstream of a cycle are not blamed.
func checkDAGCycles(spec *designmodels.WorkflowSpec, graph specGraph) []designmodels.LintFinding {
	remaining := map[string]bool{}
	for index, node := range spec.Nodes {
		if graph.isFirstNodeWithID(index, node.ID) && node.Kind != designmodels.NodeKindMap {
			remaining[node.ID] = true
		}
	}
	removeDAGNodesWithoutLinks(remaining, findDAGPredecessors(graph))
	removeDAGNodesWithoutLinks(remaining, graph.successors)
	if len(remaining) == 0 {
		return nil
	}

	cycleNodeIDs := sortedDAGNodeIDs(remaining)
	shownNodeIDs := make([]string, 0, len(cycleNodeIDs))
	for _, nodeID := range cycleNodeIDs {
		shownNodeIDs = append(shownNodeIDs, DisplayName(nodeID))
	}
	message := fmt.Sprintf("nodes %s form a cycle that does not pass through a map node", strings.Join(shownNodeIDs, ", "))
	return []designmodels.LintFinding{dagError(cycleNodeIDs[0], "edges", message)}
}

// findDAGPredecessors turns the successor lists around: for each node, the nodes with an edge into it.
func findDAGPredecessors(graph specGraph) map[string][]string {
	predecessors := map[string][]string{}
	for from, nextNodes := range graph.successors {
		for _, to := range nextNodes {
			predecessors[to] = append(predecessors[to], from)
		}
	}
	return predecessors
}

// removeDAGNodesWithoutLinks removes, again and again, every remaining node whose links all point
// outside the remaining set, until no node can be removed. The links say which neighbours count.
func removeDAGNodesWithoutLinks(remaining map[string]bool, links map[string][]string) {
	for {
		removedAny := false
		for _, nodeID := range sortedDAGNodeIDs(remaining) {
			if hasDAGRemainingLink(links[nodeID], remaining) {
				continue
			}
			delete(remaining, nodeID)
			removedAny = true
		}
		if !removedAny {
			return
		}
	}
}

// hasDAGRemainingLink reports whether one of the linked nodes is still in the remaining set.
func hasDAGRemainingLink(linkedNodeIDs []string, remaining map[string]bool) bool {
	for _, linkedNodeID := range linkedNodeIDs {
		if remaining[linkedNodeID] {
			return true
		}
	}
	return false
}

// sortedDAGNodeIDs returns the ids of the set in byte order.
func sortedDAGNodeIDs(nodeIDs map[string]bool) []string {
	sortedIDs := make([]string, 0, len(nodeIDs))
	for nodeID := range nodeIDs {
		sortedIDs = append(sortedIDs, nodeID)
	}
	sort.Strings(sortedIDs)
	return sortedIDs
}
