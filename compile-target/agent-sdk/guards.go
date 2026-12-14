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
)

// The exact reasons of S58 §4.4 (node id and field are given where the error is made).
const (
	agentUnsupportedNeedsOneAgentReason = "the agent-sdk target needs exactly one agent node; found %d"
	agentUnsupportedOtherKindReason     = "the agent-sdk target compiles one agent node and at most one trigger node; node kind is %q; use --target typescript"
	agentUnsupportedSecondTriggerReason = "the agent-sdk target allows at most one trigger node"
	agentUnsupportedOnlyEdgeReason      = "the only edge allowed is [%s, %s]"
	agentUnsupportedNoEdgesReason       = "the agent-sdk target allows no edges"
	agentUnsupportedFieldReason         = "field %s cannot be compiled by the agent-sdk target"
	agentUnsupportedToolNotAllowed      = `tool %q is not allowed; use Edit, Glob, Grep, NotebookEdit, Read, WebFetch, WebSearch, Write or mcp:<connector>/<operation>`
	agentUnsupportedMCPGrammarReason    = `mcp tool must look like mcp:<connector>/<operation> with connector [a-z0-9][a-z0-9-]* and operation [A-Za-z0-9][A-Za-z0-9_-]*, without "__"`
	agentUnsupportedToolTwiceReason     = "tool %q is listed twice"
	agentUnsupportedToolChangesFiles    = "tool %q changes files, so effects must be write or external_write"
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
var agentSDKAllowedBuiltinTools = []string{"Edit", "Glob", "Grep", "NotebookEdit", "Read", "WebFetch", "WebSearch", "Write"}

// agentSDKFileChangingTools need effects write or external_write (D10).
var agentSDKFileChangingTools = []string{"Edit", "NotebookEdit", "Write"}

// agentSDKMCPToolPattern is the grammar of an mcp tool: mcp:<connector>/<operation>.
var agentSDKMCPToolPattern = regexp.MustCompile(`^mcp:([a-z0-9][a-z0-9-]*)/([A-Za-z0-9][A-Za-z0-9_-]*)$`)

// AgentToolSet is what the agent's tool list maps to.
type AgentToolSet struct {
	BuiltinTools  []string
	AllowedTools  []string
	SpecTools     []string
	MCPConnectors []string
}

// AgentInputBinding names the trigger node's output, or one field of it.
type AgentInputBinding struct {
	Node  string `json:"node"`
	Field string `json:"field,omitempty"`
}

// findAgentRoot returns the one agent node and the id of the trigger node ("" when there is none) (R02).
func findAgentRoot(spec *designmodels.WorkflowSpec) (designmodels.SpecNode, string, error) {
	agentNodes := []designmodels.SpecNode{}
	for _, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindAgent {
			agentNodes = append(agentNodes, node)
		}
	}
	if len(agentNodes) != 1 {
		return designmodels.SpecNode{}, "", builderrors.NewErrCompileSpecUnsupported(agentUnsupportedNodesName, "kind", fmt.Sprintf(agentUnsupportedNeedsOneAgentReason, len(agentNodes)))
	}
	triggerNodeIdentifier := ""
	for _, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindAgent {
			continue
		}
		if node.Kind != designmodels.NodeKindTrigger {
			return designmodels.SpecNode{}, "", builderrors.NewErrCompileSpecUnsupported(node.ID, "kind", fmt.Sprintf(agentUnsupportedOtherKindReason, node.Kind))
		}
		if triggerNodeIdentifier != "" {
			return designmodels.SpecNode{}, "", builderrors.NewErrCompileSpecUnsupported(node.ID, "kind", agentUnsupportedSecondTriggerReason)
		}
		triggerNodeIdentifier = node.ID
	}
	return agentNodes[0], triggerNodeIdentifier, nil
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

// checkAgentUnmappableFields refuses the node fields the agent-sdk target cannot compile (R04).
func checkAgentUnmappableFields(node designmodels.SpecNode) error {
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
		{"on_fail", strings.TrimSpace(node.OnFail) != ""},
	}
	for _, field := range fieldIsSet {
		if field.isSet {
			return builderrors.NewErrCompileSpecUnsupported(node.ID, field.name, fmt.Sprintf(agentUnsupportedFieldReason, field.name))
		}
	}
	return nil
}

// MapAgentTools maps the tool list to SDK names and checks the grammar, duplicates and effects (R05, R06).
func MapAgentTools(node designmodels.SpecNode) (AgentToolSet, error) {
	toolSet := AgentToolSet{BuiltinTools: []string{}, AllowedTools: []string{}, SpecTools: append([]string{}, node.Tools...), MCPConnectors: []string{}}
	seenTools := map[string]bool{}
	connectorSeen := map[string]bool{}
	for _, toolName := range node.Tools {
		sdkName, connector, err := mapOneAgentTool(node, toolName)
		if err != nil {
			return AgentToolSet{}, err
		}
		if seenTools[toolName] {
			return AgentToolSet{}, builderrors.NewErrCompileSpecUnsupported(node.ID, "tools", fmt.Sprintf(agentUnsupportedToolTwiceReason, toolName))
		}
		seenTools[toolName] = true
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
	if err := checkAgentFileToolsHaveWriteEffects(node); err != nil {
		return AgentToolSet{}, err
	}
	return toolSet, nil
}

// mapOneAgentTool returns the SDK name of one tool and, for an mcp tool, its connector ("" for a built-in tool).
func mapOneAgentTool(node designmodels.SpecNode, toolName string) (string, string, error) {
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

// checkAgentFileToolsHaveWriteEffects refuses a file-changing tool when effects is not write or external_write (R06).
func checkAgentFileToolsHaveWriteEffects(node designmodels.SpecNode) error {
	if node.Effects == designmodels.NodeEffectWrite || node.Effects == designmodels.NodeEffectExternalWrite {
		return nil
	}
	for _, toolName := range node.Tools {
		if agentSDKListContains(agentSDKFileChangingTools, toolName) {
			return builderrors.NewErrCompileSpecUnsupported(node.ID, "effects", fmt.Sprintf(agentUnsupportedToolChangesFiles, toolName))
		}
	}
	return nil
}

// MapAgentInputs accepts only <trigger>.out and <trigger>.out.fired_at, as a map the JSON sorts by input name (R09).
func MapAgentInputs(node designmodels.SpecNode, triggerNodeIdentifier string) (map[string]AgentInputBinding, error) {
	bindings := map[string]AgentInputBinding{}
	for inputName, bindingText := range node.In {
		binding, isValid := parseAgentInputBinding(bindingText, triggerNodeIdentifier)
		if !isValid {
			reason := fmt.Sprintf(agentUnsupportedInputReason, triggerNodeIdentifier, triggerNodeIdentifier)
			return nil, builderrors.NewErrCompileSpecUnsupported(node.ID, "in", reason)
		}
		bindings[inputName] = binding
	}
	return bindings, nil
}

// parseAgentInputBinding reads "<trigger>.out" or "<trigger>.out.fired_at".
func parseAgentInputBinding(bindingText string, triggerNodeIdentifier string) (AgentInputBinding, bool) {
	if triggerNodeIdentifier == "" {
		return AgentInputBinding{}, false
	}
	trimmedText := strings.TrimSpace(bindingText)
	if trimmedText == triggerNodeIdentifier+".out" {
		return AgentInputBinding{Node: triggerNodeIdentifier}, true
	}
	if trimmedText == triggerNodeIdentifier+".out.fired_at" {
		return AgentInputBinding{Node: triggerNodeIdentifier, Field: "fired_at"}, true
	}
	return AgentInputBinding{}, false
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
