package definitions

import (
	"fmt"
	"sort"
	"strings"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// FindUnsupportedParts lists every part of the spec the TypeScript and Python targets cannot map, in a fixed order:
// repeated node ids, edges, trigger, schemas by name, then nodes in spec order. It runs the same check functions the
// build runs, so the two cannot disagree. A nil spec is checked as an empty one.
func FindUnsupportedParts(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) []types.UnsupportedSpecPart {
	if spec == nil {
		spec = &designmodels.WorkflowSpec{}
	}
	// 1. The node ids and the edges must give a run order; without one the run positions stay nil.
	parts := append(findRepeatedNodeIDs(spec), findUnknownEdgeNodes(spec)...)
	var runPositions map[string]int
	orderedNodes, orderError := OrderNodes(spec)
	if orderError == nil {
		runPositions = runPositionsOf(orderedNodes)
	}
	if len(parts) == 0 {
		parts = AppendRefusal(parts, UnsupportedEdgesName, orderError)
	}
	// 2. A schedule or poll trigger needs a time zone.
	_, timeZoneError := TriggerTimeZone(spec.Trigger, intent)
	parts = AppendRefusal(parts, UnsupportedTimeZonePath, timeZoneError)
	// 3. Every schema name becomes a type name.
	for _, schemaName := range shared.SortedSchemaNames(spec.Schemas) {
		parts = AppendRefusal(parts, unsupportedSchemasName+"."+schemaName, checkSchemaName(schemaName))
	}
	// 4. Every node must map to a node definition.
	for nodeIndex, node := range spec.Nodes {
		parts = append(parts, findUnsupportedNodeParts(spec, node, NodePath(nodeIndex), runPositions)...)
	}
	return parts
}

// findUnsupportedNodeParts lists what is wrong with one node, in the order buildNodeDefinition checks it.
func findUnsupportedNodeParts(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, nodePath string, runPositions map[string]int) []types.UnsupportedSpecPart {
	parts := AppendRefusal(nil, nodePath+".id", checkNodeID(node))
	if strings.TrimSpace(node.Uses) != "" {
		_, _, usesError := parseUses(node)
		parts = AppendRefusal(parts, nodePath+".uses", usesError)
	}
	for _, inputName := range SortedInputNames(node) {
		_, inputError := parseInputBinding(node, node.In[inputName], runPositions)
		parts = AppendRefusal(parts, nodePath+".in."+inputName, inputError)
	}
	_, keyError := parseIdempotencyKey(node, runPositions)
	parts = AppendRefusal(parts, nodePath+".idempotency_key", keyError)
	parts = append(parts, findUnsupportedRetryParts(node, nodePath)...)
	_, timeoutError := durationMilliseconds(node.ID, "timeout", node.Timeout, 0)
	parts = AppendRefusal(parts, nodePath+".timeout", timeoutError)
	if node.Human != nil {
		_, humanTimeoutError := durationMilliseconds(node.ID, "human.timeout", node.Human.Timeout, defaultHumanTimeout)
		parts = AppendRefusal(parts, nodePath+".human.timeout", humanTimeoutError)
	}
	if node.Kind != designmodels.NodeKindCheck { // the rule of a check node below is stricter
		parts = AppendRefusal(parts, nodePath+"."+onFailField, CheckOnFailForm(node))
	}
	return AppendRefusal(parts, nodePath+"."+nodeKindRuleField(node), checkNodeKindRules(spec, node))
}

// findUnsupportedRetryParts lists a too high retry.max and every retry.on entry the runtime cannot recognise.
func findUnsupportedRetryParts(node designmodels.SpecNode, nodePath string) []types.UnsupportedSpecPart {
	if node.Retry == nil {
		return nil
	}
	parts := AppendRefusal(nil, nodePath+".retry.max", checkRetryMax(node))
	for eventIndex, retryOn := range node.Retry.On {
		parts = AppendRefusal(parts, fmt.Sprintf("%s.retry.on[%d]", nodePath, eventIndex), checkRetryOn(node, retryOn))
	}
	return parts
}

// nodeKindRuleField is the field checkNodeKindRules looks at: on_fail for a check node, else the output schema.
func nodeKindRuleField(node designmodels.SpecNode) string {
	if node.Kind == designmodels.NodeKindCheck {
		return onFailField
	}
	return "out.schema"
}

// runPositionsOf returns the place of each node in the run order.
func runPositionsOf(orderedNodes []designmodels.SpecNode) map[string]int {
	runPositions := map[string]int{}
	for position, node := range orderedNodes {
		runPositions[node.ID] = position
	}
	return runPositions
}

// NodePath is the spec path of a node, for example "nodes[2]".
func NodePath(nodeIndex int) string {
	return fmt.Sprintf("nodes[%d]", nodeIndex)
}

// SortedInputNames returns a node's input names in byte order, so the first problem is always the same.
func SortedInputNames(node designmodels.SpecNode) []string {
	inputNames := []string{}
	for inputName := range node.In {
		inputNames = append(inputNames, inputName)
	}
	sort.Strings(inputNames)
	return inputNames
}

// AppendRefusal adds one refused spec part to the list; a nil refusal adds nothing.
func AppendRefusal(parts []types.UnsupportedSpecPart, path string, refusal error) []types.UnsupportedSpecPart {
	if refusal == nil {
		return parts
	}
	return append(parts, types.UnsupportedSpecPart{Path: path, Refusal: refusal})
}

// FirstRefusal returns the error of the first refused part, or nil when there is none.
func FirstRefusal(parts []types.UnsupportedSpecPart) error {
	if len(parts) == 0 {
		return nil
	}
	return parts[0].Refusal
}

// ProblemsOf turns the refused parts into spec problems, in the same order and with the same texts.
func ProblemsOf(parts []types.UnsupportedSpecPart) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	for _, part := range parts {
		problems = append(problems, designmodels.SpecValidationProblem{Path: part.Path, Message: part.Refusal.Error()})
	}
	return problems
}
