package definitions

import (
	"fmt"
	"sort"
	"strings"

	"harness_cli/internal/apperrors/builderrors"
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
		parts = AppendRefusal(parts, unsupportedSchemasName+"."+schemaName, checkSchemaNameShape(schemaName))
		parts = AppendNewRefusal(parts, spec, unsupportedSchemasName+"."+schemaName, checkSchemaNameNotReserved(schemaName))
	}
	// 4. Every node must name a model Forge knows and map to a node definition.
	for nodeIndex, node := range spec.Nodes {
		parts = append(parts, UnknownModelNameParts(node, NodePath(nodeIndex))...)
		if node.Block != "" {
			continue
		}
		parts = append(parts, findUnsupportedNodeParts(spec, node, NodePath(nodeIndex), runPositions)...)
	}
	return parts
}

// findUnsupportedNodeParts lists what is wrong with one node, in the order buildNodeDefinition checks it.
func findUnsupportedNodeParts(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, nodePath string, runPositions map[string]int) []types.UnsupportedSpecPart {
	parts := AppendRefusal(nil, nodePath+".id", checkNodeIDShape(node))
	parts = AppendNewRefusal(parts, spec, nodePath+".id", checkNodeIDLength(node))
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
		parts = AppendNewRefusal(parts, spec, nodePath+"."+onFailField, CheckOnFailForm(node))
		// Slice 14a (D45, D117): the four runtimes obey route(<id>) on every step, so it must name a direct successor.
		parts = AppendNewRefusal(parts, spec, nodePath+"."+onFailField, checkNonCheckOnFailSuccessor(spec, node))
	}
	return AppendRefusal(parts, nodePath+"."+nodeKindRuleField(node), checkNodeKindRules(spec, node))
}

// checkNonCheckOnFailSuccessor refuses route(<id>) on a step that is not a check unless <id> is a direct successor.
func checkNonCheckOnFailSuccessor(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) error {
	routeTarget, isRoute := OnFailRouteTarget(strings.TrimSpace(node.OnFail))
	if !isRoute || isDirectSuccessor(spec, node.ID, routeTarget) {
		return nil
	}
	return builderrors.NewErrCompileSpecUnsupported(node.ID, onFailField, unsupportedOnFailReason)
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

// IsOlderSpec reports whether the spec has no target: it was designed before the framework became a fixed field.
// The refusals that slice 8 added are only warnings for such a spec, so a project that built before still builds.
func IsOlderSpec(spec *designmodels.WorkflowSpec) bool {
	return spec == nil || spec.Target == nil
}

// AppendNewRefusal adds a refusal that is new in slice 8: an error for a spec with a target, a warning for an older one.
func AppendNewRefusal(parts []types.UnsupportedSpecPart, spec *designmodels.WorkflowSpec, path string, refusal error) []types.UnsupportedSpecPart {
	if refusal == nil {
		return parts
	}
	return append(parts, types.UnsupportedSpecPart{Path: path, Refusal: refusal, Warning: IsOlderSpec(spec)})
}

// FirstRefusal returns the error of the first refused part that is not a warning, or nil when there is none.
func FirstRefusal(parts []types.UnsupportedSpecPart) error {
	for _, part := range parts {
		if !part.Warning {
			return part.Refusal
		}
	}
	return nil
}

// onFailIgnoredNote ends the warning about an on_fail text: the older design still builds, and the text does nothing.
const onFailIgnoredNote = "; the generated project ignores this text"

// ProblemsOf turns the refused parts into spec problems, in the same order and with the same texts.
func ProblemsOf(parts []types.UnsupportedSpecPart) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	for _, part := range parts {
		message := part.Refusal.Error()
		if part.Warning && strings.HasSuffix(part.Path, "."+onFailField) {
			message += onFailIgnoredNote
		}
		problems = append(problems, designmodels.SpecValidationProblem{Path: part.Path, Message: message, Warning: part.Warning})
	}
	return problems
}
