package n8n

import (
	"encoding/json"
	"sort"
	"strings"
	"unicode"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
)

// n8nRequiredNodeKeys are the catalog entries every n8n compile needs, in the order they are checked.
var n8nRequiredNodeKeys = []string{
	N8nCatalogKeyScheduleTrigger, N8nCatalogKeyWebhook, N8nCatalogKeyManualTrigger, N8nCatalogKeyHTTPRequest, N8nCatalogKeyCode,
	N8nCatalogKeyWait, N8nCatalogKeyLLMChain, N8nCatalogKeyAnthropicChatModel, N8nCatalogKeyDataTable,
}

// N8nExpressionPrefix starts a parameter string that n8n evaluates as an expression when the workflow runs.
const N8nExpressionPrefix = "="

// n8nConnectorPrefix starts the uses text of an action node: mcp:<connector>/<operation>.
const n8nConnectorPrefix = "mcp:"

// The exact problem texts of spec section 4.5.
const (
	n8nProblemPollTrigger  = "trigger: poll triggers have no n8n form; use a schedule trigger and a read action"
	n8nProblemEveryTrigger = "trigger: n8n needs a cron schedule; write the trigger with cron instead of every"
	n8nProblemCronEquals   = `trigger: cron must not start with "="; n8n would run it as an expression`
)

// DecodeN8nCatalog decodes the catalog JSON and checks every rule of spec requirement R01.
func DecodeN8nCatalog(nodeTypesJSON []byte) (buildmodels.N8nNodeTypeCatalog, error) {
	var catalog buildmodels.N8nNodeTypeCatalog
	if err := json.Unmarshal(nodeTypesJSON, &catalog); err != nil {
		return buildmodels.N8nNodeTypeCatalog{}, builderrors.NewErrN8nNodeTypesInvalid("it is not valid JSON: " + err.Error())
	}
	if catalog.SchemaVersion != buildmodels.CurrentN8nNodeTypeCatalogVersion {
		return buildmodels.N8nNodeTypeCatalog{}, builderrors.NewErrN8nNodeTypesInvalid("schema_version must be 1")
	}
	if reason := findN8nCatalogProblem(catalog); reason != "" {
		return buildmodels.N8nNodeTypeCatalog{}, builderrors.NewErrN8nNodeTypesInvalid(reason)
	}
	return catalog, nil
}

// findN8nCatalogProblem returns the first problem of a decoded catalog, or "" when it is fine.
func findN8nCatalogProblem(catalog buildmodels.N8nNodeTypeCatalog) string {
	for _, key := range n8nRequiredNodeKeys {
		entry, exists := catalog.Nodes[key]
		if !exists {
			return "nodes." + key + " is missing"
		}
		if reason := findN8nEntryProblem("nodes."+key, entry.Type, entry.TypeVersion); reason != "" {
			return reason
		}
	}
	if catalog.Nodes[N8nCatalogKeyAnthropicChatModel].CredentialType == "" {
		return "nodes.anthropic_chat_model credential_type is blank"
	}
	for _, key := range SortedN8nConnectorKeys(catalog.Connectors) {
		entry := catalog.Connectors[key]
		if reason := findN8nEntryProblem("connectors."+key, entry.Type, entry.TypeVersion); reason != "" {
			return reason
		}
		if strings.TrimSpace(entry.CredentialType) == "" {
			return "connectors." + key + " credential_type is blank"
		}
	}
	return ""
}

// SortedN8nConnectorKeys returns the connector names in byte order, so the first problem is always the same.
func SortedN8nConnectorKeys(connectors map[string]buildmodels.N8nConnectorNodeType) []string {
	keys := []string{}
	for key := range connectors {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// findN8nEntryProblem checks the type and type version every catalog entry must have.
func findN8nEntryProblem(label string, typeName string, typeVersion float64) string {
	if strings.TrimSpace(typeName) == "" {
		return label + " type is blank"
	}
	if typeVersion <= 0 {
		return label + " type_version must be above 0"
	}
	return ""
}

// findN8nUnsupported lists every construct that cannot become an n8n workflow: trigger, nodes, then edges.
// A nil spec is checked as an empty one.
func findN8nUnsupported(spec *designmodels.WorkflowSpec) []designmodels.SpecValidationProblem {
	if spec == nil {
		spec = &designmodels.WorkflowSpec{}
	}
	problems := findN8nTriggerProblems(spec.Trigger)
	for nodeIndex, node := range spec.Nodes {
		nodePath := definitions.NodePath(nodeIndex)
		if node.Block == "" {
			problems = append(problems, findN8nNodeProblems(node, nodePath)...)
		}
		problems = append(problems, definitions.ProblemsOf(definitions.UnknownModelNameParts(node, nodePath))...)
		problems = append(problems, findN8nOnFailProblems(spec, node, nodePath)...)
	}
	problems = append(problems, findN8nCycleProblems(spec)...)
	for _, part := range definitions.BlockProblems(spec, "n8n") {
		problems = append(problems, designmodels.SpecValidationProblem{Path: part.Path, Message: part.Refusal.Error(), Warning: part.Warning})
	}
	return problems
}

// n8nProblemTexts returns the text of each problem that is not a warning, in order, for the error Compile returns.
func n8nProblemTexts(problems []designmodels.SpecValidationProblem) []string {
	texts := []string{}
	for _, problem := range problems {
		if !problem.Warning {
			texts = append(texts, problem.Message)
		}
	}
	return texts
}

// n8nProblem is one problem at a path of the spec.
func n8nProblem(path string, message string) designmodels.SpecValidationProblem {
	return designmodels.SpecValidationProblem{Path: path, Message: message}
}

// findN8nTriggerProblems lists the problems of the top-level trigger.
func findN8nTriggerProblems(trigger designmodels.SpecTrigger) []designmodels.SpecValidationProblem {
	problems := []designmodels.SpecValidationProblem{}
	if trigger.Type == designmodels.SpecTriggerPoll {
		problems = append(problems, n8nProblem("trigger.type", n8nProblemPollTrigger))
	}
	if trigger.Type == designmodels.SpecTriggerSchedule && strings.TrimSpace(trigger.Every) != "" {
		problems = append(problems, n8nProblem("trigger.every", n8nProblemEveryTrigger))
	}
	if startsWithN8nExpression(trigger.Cron) {
		problems = append(problems, n8nProblem("trigger.cron", n8nProblemCronEquals))
	}
	return problems
}

// findN8nNodeProblems lists the problems of one spec node: a kind without an n8n form, or a field n8n cannot use.
func findN8nNodeProblems(node designmodels.SpecNode, nodePath string) []designmodels.SpecValidationProblem {
	nodeLabel := n8nNodeLabel(node)
	switch node.Kind {
	case designmodels.NodeKindAgent:
		return []designmodels.SpecValidationProblem{n8nProblem(nodePath+".kind", nodeLabel+"agent nodes compile with --target agent-sdk")}
	case designmodels.NodeKindBranch:
		return []designmodels.SpecValidationProblem{n8nProblem(nodePath+".kind", nodeLabel+"branch conditions have no n8n form yet; use --target typescript")}
	case designmodels.NodeKindMap:
		return []designmodels.SpecValidationProblem{n8nProblem(nodePath+".kind", nodeLabel+"map nodes have no n8n form yet; use --target typescript")}
	case designmodels.NodeKindAction:
		if _, _, isValid := splitN8nConnectorUses(node.Uses); !isValid {
			return []designmodels.SpecValidationProblem{n8nProblem(nodePath+".uses", nodeLabel+"uses must look like mcp:<connector>/<operation>")}
		}
	case designmodels.NodeKindLLM:
		if startsWithN8nExpression(node.Model) {
			return []designmodels.SpecValidationProblem{n8nProblem(nodePath+".model", nodeLabel+`model must not start with "="; n8n would run it as an expression`)}
		}
	}
	return nil
}

// findN8nOnFailProblems refuses an on_fail text that is neither stop nor route(<node id>). n8n has no place for free
// text, so without this check the instruction would be dropped and nobody would know. The rule is new in slice 8: for a
// spec without a target the problem is only a warning.
func findN8nOnFailProblems(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, nodePath string) []designmodels.SpecValidationProblem {
	// Block nodes have their on_fail checked with the shared block rules (BlockProblems).
	if node.Block != "" {
		return nil
	}
	// Slice 19 wires route(x) on every n8n step through the node's error output (onError: continueErrorOutput).
	if definitions.HasKnownOnFailForm(node.OnFail) {
		routeTarget, isRoute := definitions.OnFailRouteTarget(strings.TrimSpace(node.OnFail))
		if !isRoute || n8nDirectSuccessorExists(spec, node.ID, routeTarget) {
			return nil
		}
	}
	message := n8nNodeLabel(node) + "on_fail must be stop or route(<direct successor>); n8n would ignore any other text"
	problem := n8nProblem(nodePath+".on_fail", message)
	problem.Warning = definitions.IsOlderSpec(spec)
	return []designmodels.SpecValidationProblem{problem}
}

// n8nDirectSuccessorExists reports whether to names a spec node and an edge goes straight to it from the node named by from.
func n8nDirectSuccessorExists(spec *designmodels.WorkflowSpec, from string, to string) bool {
	hasTarget := false
	for _, node := range spec.Nodes {
		if node.ID == to {
			hasTarget = true
			break
		}
	}
	if !hasTarget {
		return false
	}
	for _, edge := range spec.Edges {
		if edge[0] == from && edge[1] == to {
			return true
		}
	}
	return false
}

// n8nNodeLabel starts a problem text with the node it is about, for example `node "guard" (check): `.
func n8nNodeLabel(node designmodels.SpecNode) string {
	return `node "` + node.ID + `" (` + node.Kind + "): "
}

// startsWithN8nExpression reports whether n8n would read this text as an expression.
func startsWithN8nExpression(text string) bool {
	return strings.HasPrefix(strings.TrimSpace(text), N8nExpressionPrefix)
}

// splitN8nConnectorUses splits "mcp:<connector>/<operation>"; both parts must be one word.
func splitN8nConnectorUses(uses string) (string, string, bool) {
	if !strings.HasPrefix(uses, n8nConnectorPrefix) {
		return "", "", false
	}
	parts := strings.Split(strings.TrimPrefix(uses, n8nConnectorPrefix), "/")
	if len(parts) != 2 || !isN8nWord(parts[0]) || !isN8nWord(parts[1]) {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// isN8nWord reports whether text is not empty and holds no white space.
func isN8nWord(text string) bool {
	if text == "" {
		return false
	}
	return strings.IndexFunc(text, unicode.IsSpace) < 0
}

// findN8nCycleProblems returns one problem naming every node that sits on a cycle, in spec order.
func findN8nCycleProblems(spec *designmodels.WorkflowSpec) []designmodels.SpecValidationProblem {
	targetsByNode := map[string][]string{}
	for _, edge := range spec.Edges {
		targetsByNode[edge[0]] = append(targetsByNode[edge[0]], edge[1])
	}
	cycleMembers := []string{}
	for _, node := range spec.Nodes {
		if canReachItself(node.ID, targetsByNode) {
			cycleMembers = append(cycleMembers, node.ID)
		}
	}
	if len(cycleMembers) == 0 {
		return nil
	}
	message := "edges: the edges form a cycle through " + strings.Join(cycleMembers, ", ")
	return []designmodels.SpecValidationProblem{n8nProblem(definitions.UnsupportedEdgesName, message)}
}

// canReachItself reports whether following edges from a node leads back to it.
func canReachItself(start string, targetsByNode map[string][]string) bool {
	visited := map[string]bool{}
	pending := append([]string{}, targetsByNode[start]...)
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if current == start {
			return true
		}
		if visited[current] {
			continue
		}
		visited[current] = true
		pending = append(pending, targetsByNode[current]...)
	}
	return false
}
