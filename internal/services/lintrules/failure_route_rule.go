package lintrules

import (
	"fmt"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// FailureRouteRuleID is the id of the rule that checks failure routes.
const FailureRouteRuleID = "L0-13"

// failureRouteRuleTitle is the short name of L0-13.
const failureRouteRuleTitle = "failure-route"

// failureRouteRule is L0-13: a failure route can run on failure, and a failure step does not run on success.
type failureRouteRule struct{}

// NewFailureRouteRule builds the L0-13 rule.
func NewFailureRouteRule() types.Rule {
	return failureRouteRule{}
}

// ID returns "L0-13".
func (rule failureRouteRule) ID() string { return FailureRouteRuleID }

// Title returns "failure-route".
func (rule failureRouteRule) Title() string { return failureRouteRuleTitle }

// Check reports invalid on_fail text, routes that can never run, and failure steps on the success path.
func (rule failureRouteRule) Check(input types.LintInput) []designmodels.LintFinding {
	spec := input.Spec
	if spec == nil {
		return nil
	}
	graph := buildSpecGraph(spec)
	successReachable := reachableOnSuccess(spec, graph)
	var findings []designmodels.LintFinding
	for index, node := range spec.Nodes {
		if !graph.isFirstNodeWithID(index, node.ID) || isBlank(node.OnFail) {
			continue
		}
		if finding, hasFinding := failureRouteFinding(spec, graph, successReachable, index, node); hasFinding {
			findings = append(findings, finding)
		}
	}
	return findings
}

// failureRouteFinding returns the finding for one node's failure route, when it has one.
func failureRouteFinding(spec *designmodels.WorkflowSpec, graph specGraph, successReachable map[string]bool, index int, node designmodels.SpecNode) (designmodels.LintFinding, bool) {
	path := nodePath(index) + ".on_fail"
	if !definitions.HasKnownOnFailForm(node.OnFail) {
		message := fmt.Sprintf("on_fail %s of %s is not stop or route(<node>); use stop or route(<node>)", DisplayName(node.OnFail), DisplayName(node.ID))
		return newS05Finding(FailureRouteRuleID, spec, node.ID, path, message), true
	}
	target, isRoute := definitions.OnFailRouteText(node.OnFail)
	if !isRoute || isBlank(target) {
		return designmodels.LintFinding{}, false
	}
	if !graph.isKnownNode(target) {
		message := fmt.Sprintf("on_fail of %s routes to unknown node %s; route to a node of this design or use stop", DisplayName(node.ID), DisplayName(target))
		return newS05Finding(FailureRouteRuleID, spec, node.ID, path, message), true
	}
	if target == node.ID {
		message := fmt.Sprintf("failure route of %s points to itself and can never run; route to another node or use stop", DisplayName(node.ID))
		return newS05Finding(FailureRouteRuleID, spec, node.ID, path, message), true
	}
	if !hasEdge(spec, node.ID, target) {
		message := fmt.Sprintf("failure route from %s to %s can never run because there is no edge [%s, %s]; add the edge or remove route(%s)", DisplayName(node.ID), DisplayName(target), node.ID, target, target)
		return newS05Finding(FailureRouteRuleID, spec, node.ID, path, message), true
	}
	if graph.reachableFrom(target)[node.ID] {
		message := fmt.Sprintf("failure route from %s to %s can never run because %s runs before %s; route to a later failure step", DisplayName(node.ID), DisplayName(target), DisplayName(target), DisplayName(node.ID))
		return newS05Finding(FailureRouteRuleID, spec, node.ID, path, message), true
	}
	if successReachable[target] {
		message := fmt.Sprintf("failure step %s of %s is also on the success path; remove the success edge into %s, route to a later failure step, or use stop", DisplayName(target), DisplayName(node.ID), DisplayName(target))
		return newS05Finding(FailureRouteRuleID, spec, node.ID, path, message), true
	}
	return designmodels.LintFinding{}, false
}

// hasEdge reports whether the spec edges include from → to.
func hasEdge(spec *designmodels.WorkflowSpec, from string, to string) bool {
	for _, edge := range spec.Edges {
		if edge[0] == from && edge[1] == to {
			return true
		}
	}
	return false
}

// reachableOnSuccess returns the nodes reachable from an entry node on success edges, where a failure-route
// edge is not opened when the step has another successor.
func reachableOnSuccess(spec *designmodels.WorkflowSpec, graph specGraph) map[string]bool {
	successors := successSuccessors(spec, graph)
	reached := map[string]bool{}
	queue := []string{}
	for index, node := range spec.Nodes {
		if graph.isFirstNodeWithID(index, node.ID) && graph.incomingCount[node.ID] == 0 {
			reached[node.ID] = true
			queue = append(queue, node.ID)
		}
	}
	return reachFromQueue(reached, queue, successors)
}

// successSuccessors builds the success-only edge map, trimming failure-route edges when another successor exists.
func successSuccessors(spec *designmodels.WorkflowSpec, graph specGraph) map[string][]string {
	successors := map[string][]string{}
	owners := map[string]bool{}
	for _, edge := range spec.Edges {
		from, to := edge[0], edge[1]
		if !graph.isKnownNode(from) || !graph.isKnownNode(to) {
			continue
		}
		owners[from] = true
		successors[from] = append(successors[from], to)
	}
	for nodeID := range owners {
		trimFailureRouteEdge(spec, graph, nodeID, successors)
	}
	return successors
}

// trimFailureRouteEdge drops a node's failure-route edge when another successor keeps the success path open.
func trimFailureRouteEdge(spec *designmodels.WorkflowSpec, graph specGraph, nodeID string, successors map[string][]string) {
	routeTarget, hasRoute := nodeRouteTarget(spec, graph, nodeID)
	if !hasRoute {
		return
	}
	kept := []string{}
	for _, successor := range successors[nodeID] {
		if successor != routeTarget {
			kept = append(kept, successor)
		}
	}
	if len(kept) > 0 {
		successors[nodeID] = kept
	}
}

// reachFromQueue returns every node reachable from the queue by breadth-first search.
func reachFromQueue(reached map[string]bool, queue []string, successors map[string][]string) map[string]bool {
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, next := range successors[current] {
			if reached[next] {
				continue
			}
			reached[next] = true
			queue = append(queue, next)
		}
	}
	return reached
}
