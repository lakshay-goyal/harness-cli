package agentsdk

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"harness_cli/compile-target/definitions"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/types"
)

// The exact reasons of S58 §4.4 (node id and field are given where the error is made).
const (
	agentUnsupportedNeedsOneAgentReason = "the agent-sdk target needs exactly one agent node; found %d"
	agentUnsupportedOtherKindReason     = "the agent-sdk target compiles one agent node and at most one trigger node; node kind is %q; use --target typescript"
	agentUnsupportedSecondTriggerReason = "the agent-sdk target allows at most one trigger node"
	agentUnsupportedOnlyEdgeReason      = "the only edge allowed is [%s, %s]"
	agentUnsupportedNoEdgesReason       = "the agent-sdk target allows no edges"
	agentUnsupportedFieldReason         = "field %s cannot be compiled by the agent-sdk target"
	agentUnsupportedToolNotAllowed      = `tool %q is not allowed; use Glob, Grep, Read, WebFetch, WebSearch or mcp:<connector>/<operation>`
	agentUnsupportedToolForbiddenReason = `tool %q writes files or sends messages; an agent never gets a write or send tool`
	agentUnsupportedMCPGrammarReason    = `mcp tool must look like mcp:<connector>/<operation> with connector [a-z0-9][a-z0-9-]* and operation [A-Za-z0-9][A-Za-z0-9_-]*, without "__"`
	agentUnsupportedToolTwiceReason     = "tool %q is listed twice"
	agentUnsupportedOutputSchemaReason  = "agent output schema %q must exist and be an object"
	agentUnsupportedInputReason         = "an agent input must bind the trigger node as %s.out or %s.out.fired_at"
	agentUnsupportedTimeoutReason       = "timeout must be a positive Go duration"
)

// Names the unsupported errors use when no single node is at fault.
const (
	agentUnsupportedNodesName = "nodes"
	agentMCPToolPrefix        = "mcp:"
	agentMCPSDKToolPrefix     = "mcp__"
	agentMCPSDKToolSeparator  = "__"
)

// agentSDKAllowedBuiltinTools are the built-in tools a compiled agent may use (D09), in byte order.
// Write, Edit and NotebookEdit are never allowed: an agent returns data and the engine writes it.
var agentSDKAllowedBuiltinTools = []string{"Glob", "Grep", "Read", "WebFetch", "WebSearch"}

// agentSDKMCPToolPattern is the grammar of an mcp tool: mcp:<connector>/<operation>.
var agentSDKMCPToolPattern = regexp.MustCompile(`^mcp:([a-z0-9][a-z0-9-]*)/([A-Za-z0-9][A-Za-z0-9_-]*)$`)

// agentSDKStepMCPToolPattern is the grammar of the engine step's SDK spelling: mcp__<connector>__<operation>.
var agentSDKStepMCPToolPattern = regexp.MustCompile(`^mcp__([a-z0-9][a-z0-9-]*)__([A-Za-z0-9][A-Za-z0-9_-]*)$`)

// agentForbiddenCompoundAllowTokens are read-only names whose start or end happens to spell a forbidden word.
var agentForbiddenCompoundAllowTokens = map[string]bool{"postings": true, "credit": true}

// agentStepToolProblem checks one engine agent.task tool name against the shared grammar, builtin and forbidden rules.
func agentStepToolProblem(toolName string) string {
	if agentToolIsForbidden(toolName) {
		return fmt.Sprintf(agentUnsupportedToolForbiddenReason, toolName)
	}
	if strings.HasPrefix(toolName, agentMCPToolPrefix) {
		match := agentSDKMCPToolPattern.FindStringSubmatch(toolName)
		if len(match) == 0 || strings.Contains(match[2], agentMCPSDKToolSeparator) {
			return agentUnsupportedMCPGrammarReason
		}
		return ""
	}
	if strings.HasPrefix(toolName, agentMCPSDKToolPrefix) {
		match := agentSDKStepMCPToolPattern.FindStringSubmatch(toolName)
		if len(match) == 0 || strings.Contains(match[2], agentMCPSDKToolSeparator) {
			return agentUnsupportedMCPGrammarReason
		}
		return ""
	}
	if agentStepBuiltinToolAllowed(toolName) {
		return ""
	}
	return fmt.Sprintf(agentUnsupportedToolNotAllowed, toolName)
}

// agentStepBuiltinToolAllowed reports whether an engine agent.task builtin is one of the allowed read tools, in its
// SDK name or friendly step spelling.
func agentStepBuiltinToolAllowed(toolName string) bool {
	if toolName == "" || strings.TrimSpace(toolName) != toolName {
		return false
	}
	normalized := strings.NewReplacer("-", "", "_", "", " ", "").Replace(strings.ToLower(toolName))
	return agentSDKListContains([]string{"read", "glob", "grep", "websearch", "webfetch"}, normalized)
}

// findUnsupportedParts lists every part of the spec the agent-sdk target cannot compile, in a fixed order: the node
// kinds, the edges, the agent node, then the trigger. Compile refuses the first one. A nil spec is checked as an
// empty one.
func findUnsupportedParts(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) []types.UnsupportedSpecPart {
	if spec == nil {
		spec = &designmodels.WorkflowSpec{}
	}
	// 1. The work must be one agent node fed by at most one trigger node; the other checks need that shape.
	if parts := findUnsupportedRootParts(spec); len(parts) > 0 {
		return parts
	}
	agentIndex, triggerNodeIdentifier := agentRootOf(spec)
	agentNode := spec.Nodes[agentIndex]
	agentPath := definitions.NodePath(agentIndex)
	// 2. Only the edge [trigger, agent] may exist.
	parts := definitions.AppendRefusal(nil, definitions.UnsupportedEdgesName, checkAgentEdges(spec, agentNode.ID, triggerNodeIdentifier))
	// 3. The agent node: fields the target cannot compile, tools, effects, output schema, timeout and inputs.
	parts = append(parts, findUnmappableFieldParts(agentNode, agentPath)...)
	parts = append(parts, findUnsupportedToolParts(agentNode, agentPath)...)
	_, outputSchemaError := AgentOutputSchema(spec, agentNode)
	parts = definitions.AppendRefusal(parts, agentPath+".out.schema", outputSchemaError)
	_, timeoutError := AgentTimeoutMilliseconds(agentNode)
	parts = definitions.AppendRefusal(parts, agentPath+".timeout", timeoutError)
	parts = append(parts, findUnsupportedInputParts(agentNode, agentPath, triggerNodeIdentifier)...)
	// 4. The trigger node: its on_fail must have a known form. The Agent SDK engine wires stop and route on every
	// step (slice 22), so a route is accepted here like on the shared Node engine.
	for nodeIndex, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindTrigger {
			parts = definitions.AppendNewRefusal(parts, spec, definitions.NodePath(nodeIndex)+".on_fail", definitions.CheckOnFailForm(node))
		}
	}
	// 5. A schedule or poll trigger needs a time zone.
	_, triggerError := AgentTrigger(spec, intent)
	return definitions.AppendRefusal(parts, definitions.UnsupportedTimeZonePath, triggerError)
}

// findUnsupportedRootParts lists a wrong number of agent nodes, every node of another kind and every extra trigger
// node (R02).
func findUnsupportedRootParts(spec *designmodels.WorkflowSpec) []types.UnsupportedSpecPart {
	parts := definitions.AppendRefusal(nil, agentUnsupportedNodesName, checkExactlyOneAgent(spec))
	triggerWasFound := false
	for nodeIndex, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindAgent {
			continue
		}
		parts = definitions.AppendRefusal(parts, definitions.NodePath(nodeIndex)+".kind", checkIsOnlyTrigger(node, triggerWasFound))
		triggerWasFound = triggerWasFound || node.Kind == designmodels.NodeKindTrigger
	}
	return parts
}

// checkExactlyOneAgent refuses a spec with no agent node or with several.
func checkExactlyOneAgent(spec *designmodels.WorkflowSpec) error {
	agentCount := 0
	for _, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindAgent {
			agentCount++
		}
	}
	if agentCount == 1 {
		return nil
	}
	return builderrors.NewErrCompileSpecUnsupported(agentUnsupportedNodesName, "kind", fmt.Sprintf(agentUnsupportedNeedsOneAgentReason, agentCount))
}

// checkIsOnlyTrigger refuses a node beside the agent that is not a trigger, or that is the second trigger.
func checkIsOnlyTrigger(node designmodels.SpecNode, triggerWasFound bool) error {
	if node.Kind != designmodels.NodeKindTrigger {
		return builderrors.NewErrCompileSpecUnsupported(node.ID, "kind", fmt.Sprintf(agentUnsupportedOtherKindReason, node.Kind))
	}
	if triggerWasFound {
		return builderrors.NewErrCompileSpecUnsupported(node.ID, "kind", agentUnsupportedSecondTriggerReason)
	}
	return nil
}

// findAgentRoot returns the one agent node and the id of the trigger node ("" when there is none) (R02).
func findAgentRoot(spec *designmodels.WorkflowSpec) (designmodels.SpecNode, string, error) {
	if err := definitions.FirstRefusal(findUnsupportedRootParts(spec)); err != nil {
		return designmodels.SpecNode{}, "", err
	}
	agentIndex, triggerNodeIdentifier := agentRootOf(spec)
	return spec.Nodes[agentIndex], triggerNodeIdentifier, nil
}

// agentRootOf returns the index of the agent node and the id of the trigger node ("" when there is none).
// Call it only after findUnsupportedRootParts found nothing.
func agentRootOf(spec *designmodels.WorkflowSpec) (int, string) {
	agentIndex := 0
	triggerNodeIdentifier := ""
	for nodeIndex, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindAgent {
			agentIndex = nodeIndex
			continue
		}
		triggerNodeIdentifier = node.ID
	}
	return agentIndex, triggerNodeIdentifier
}

// checkAgentEdges accepts no edge, or the single edge [trigger, agent] (R03).
func checkAgentEdges(spec *designmodels.WorkflowSpec, agentIdentifier string, triggerNodeIdentifier string) error {
	if len(spec.Edges) == 0 {
		return nil
	}
	if triggerNodeIdentifier == "" {
		return builderrors.NewErrCompileSpecUnsupported(definitions.UnsupportedEdgesName, definitions.UnsupportedEdgesName, agentUnsupportedNoEdgesReason)
	}
	if len(spec.Edges) == 1 && spec.Edges[0] == [2]string{triggerNodeIdentifier, agentIdentifier} {
		return nil
	}
	return builderrors.NewErrCompileSpecUnsupported(definitions.UnsupportedEdgesName, definitions.UnsupportedEdgesName, fmt.Sprintf(agentUnsupportedOnlyEdgeReason, triggerNodeIdentifier, agentIdentifier))
}

// findUnmappableFieldParts lists the node fields the agent-sdk target cannot compile (R04).
func findUnmappableFieldParts(node designmodels.SpecNode, nodePath string) []types.UnsupportedSpecPart {
	fieldIsSet := []struct {
		name  string
		isSet bool
	}{
		{"uses", strings.TrimSpace(node.Uses) != ""},
		{"retry", node.Retry != nil},
		{"idempotency_key", strings.TrimSpace(node.IdempotencyKey) != ""},
		{"replay", strings.TrimSpace(node.Replay) != ""},
		{"human", node.Human != nil},
		{"rules", len(node.Rules) > 0},
		// on_fail is compiled on the shared Node engine, so route and stop are valid here (slice 22).
		{"on_fail", strings.TrimSpace(node.OnFail) != "" && !isRouteOnFail(node.OnFail)},
	}
	parts := []types.UnsupportedSpecPart{}
	for _, field := range fieldIsSet {
		if field.isSet {
			refusal := builderrors.NewErrCompileSpecUnsupported(node.ID, field.name, fmt.Sprintf(agentUnsupportedFieldReason, field.name))
			parts = definitions.AppendRefusal(parts, nodePath+"."+field.name, refusal)
		}
	}
	return parts
}

// isRouteOnFail reports whether the on_fail text is route(<id>).
func isRouteOnFail(onFail string) bool {
	_, isRoute := definitions.OnFailRouteTarget(strings.TrimSpace(onFail))
	return isRoute
}

// findUnsupportedToolParts lists every tool an agent may not use, with a wrong name or listed twice (R05, R06).
func findUnsupportedToolParts(node designmodels.SpecNode, nodePath string) []types.UnsupportedSpecPart {
	parts := []types.UnsupportedSpecPart{}
	seenTools := map[string]bool{}
	for toolIndex, toolName := range node.Tools {
		_, _, toolError := mapOneAgentTool(node, toolName)
		if toolError == nil && seenTools[toolName] {
			toolError = builderrors.NewErrCompileSpecUnsupported(node.ID, "tools", fmt.Sprintf(agentUnsupportedToolTwiceReason, toolName))
		}
		seenTools[toolName] = true
		parts = definitions.AppendRefusal(parts, fmt.Sprintf("%s.tools[%d]", nodePath, toolIndex), toolError)
	}
	return parts
}

// MapAgentTools maps the tool list to SDK names and checks the grammar, duplicates and effects (R05, R06).
func MapAgentTools(node designmodels.SpecNode) (types.AgentToolSet, error) {
	if err := definitions.FirstRefusal(findUnsupportedToolParts(node, "")); err != nil {
		return types.AgentToolSet{}, err
	}
	toolSet := types.AgentToolSet{BuiltinTools: []string{}, AllowedTools: []string{}, SpecTools: append([]string{}, node.Tools...), MCPConnectors: []string{}}
	connectorSeen := map[string]bool{}
	for _, toolName := range node.Tools {
		sdkName, connector, err := mapOneAgentTool(node, toolName)
		if err != nil {
			return types.AgentToolSet{}, err
		}
		toolSet.AllowedTools = append(toolSet.AllowedTools, sdkName)
		if connector == "" {
			toolSet.BuiltinTools = append(toolSet.BuiltinTools, toolName)
			continue
		}
		if !connectorSeen[connector] {
			connectorSeen[connector] = true
			toolSet.MCPConnectors = append(toolSet.MCPConnectors, connector)
		}
	}
	sort.Strings(toolSet.MCPConnectors)
	return toolSet, nil
}

// mapOneAgentTool returns the SDK name of one tool and, for an mcp tool, its connector ("" for a built-in tool).
func mapOneAgentTool(node designmodels.SpecNode, toolName string) (string, string, error) {
	if agentToolIsForbidden(toolName) {
		return "", "", builderrors.NewErrCompileSpecUnsupported(node.ID, "tools", fmt.Sprintf(agentUnsupportedToolForbiddenReason, toolName))
	}
	if strings.HasPrefix(toolName, agentMCPToolPrefix) {
		match := agentSDKMCPToolPattern.FindStringSubmatch(toolName)
		if len(match) == 0 || strings.Contains(match[2], agentMCPSDKToolSeparator) {
			return "", "", builderrors.NewErrCompileSpecUnsupported(node.ID, "tools", agentUnsupportedMCPGrammarReason)
		}
		return agentMCPSDKToolPrefix + match[1] + agentMCPSDKToolSeparator + match[2], match[1], nil
	}
	if !agentSDKListContains(agentSDKAllowedBuiltinTools, toolName) {
		return "", "", builderrors.NewErrCompileSpecUnsupported(node.ID, "tools", fmt.Sprintf(agentUnsupportedToolNotAllowed, toolName))
	}
	return toolName, "", nil
}

// MapAgentInputs accepts only <trigger>.out and <trigger>.out.fired_at, as a map the JSON sorts by input name (R09).
func MapAgentInputs(node designmodels.SpecNode, triggerNodeIdentifier string) (map[string]types.AgentInputBinding, error) {
	bindings := map[string]types.AgentInputBinding{}
	for _, inputName := range definitions.SortedInputNames(node) {
		binding, err := parseAgentInputBinding(node, node.In[inputName], triggerNodeIdentifier)
		if err != nil {
			return nil, err
		}
		bindings[inputName] = binding
	}
	return bindings, nil
}

// findUnsupportedInputParts lists every input that does not bind the trigger node (R09).
func findUnsupportedInputParts(node designmodels.SpecNode, nodePath string, triggerNodeIdentifier string) []types.UnsupportedSpecPart {
	parts := []types.UnsupportedSpecPart{}
	for _, inputName := range definitions.SortedInputNames(node) {
		_, inputError := parseAgentInputBinding(node, node.In[inputName], triggerNodeIdentifier)
		parts = definitions.AppendRefusal(parts, nodePath+".in."+inputName, inputError)
	}
	return parts
}

// parseAgentInputBinding reads "<trigger>.out" or "<trigger>.out.fired_at".
func parseAgentInputBinding(node designmodels.SpecNode, bindingText string, triggerNodeIdentifier string) (types.AgentInputBinding, error) {
	trimmedText := strings.TrimSpace(bindingText)
	if triggerNodeIdentifier != "" && trimmedText == triggerNodeIdentifier+".out" {
		return types.AgentInputBinding{Node: triggerNodeIdentifier}, nil
	}
	if triggerNodeIdentifier != "" && trimmedText == triggerNodeIdentifier+".out.fired_at" {
		return types.AgentInputBinding{Node: triggerNodeIdentifier, Field: "fired_at"}, nil
	}
	reason := fmt.Sprintf(agentUnsupportedInputReason, triggerNodeIdentifier, triggerNodeIdentifier)
	return types.AgentInputBinding{}, builderrors.NewErrCompileSpecUnsupported(node.ID, "in", reason)
}

// AgentTimeoutMilliseconds turns the node timeout into whole milliseconds; blank gives 0 (R10).
// A positive timeout below one millisecond rounds up to 1, so a timeout never turns into "no timeout".
func AgentTimeoutMilliseconds(node designmodels.SpecNode) (int64, error) {
	if strings.TrimSpace(node.Timeout) == "" {
		return 0, nil
	}
	duration, err := time.ParseDuration(strings.TrimSpace(node.Timeout))
	if err != nil || duration <= 0 {
		return 0, builderrors.NewErrCompileSpecUnsupported(node.ID, "timeout", agentUnsupportedTimeoutReason)
	}
	if duration < time.Millisecond {
		return 1, nil
	}
	return duration.Milliseconds(), nil
}

// agentSDKListContains reports whether a list holds the text.
func agentSDKListContains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}
