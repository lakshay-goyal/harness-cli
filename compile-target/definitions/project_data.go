package definitions

import (
	"encoding/json"
	"strings"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// specVersionPrefix and specVersionHashLength build a workflow version before S56 versions exist: spec-<12 hex>.
const (
	specVersionPrefix     = "spec-"
	specVersionHashLength = 12
)

// BuildProjectTemplateData checks every spec part the target maps and builds the project and node template data.
func BuildProjectTemplateData(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, specHash string, orderedNodes []designmodels.SpecNode) (types.ProjectTemplateData, map[string]types.NodeTemplateData, error) {
	triggerJSON, err := buildTriggerJSON(spec.Trigger, intent)
	if err != nil {
		return types.ProjectTemplateData{}, nil, err
	}
	schemaTypes, schemasJSON, err := buildSchemaOutputs(spec)
	if err != nil {
		return types.ProjectTemplateData{}, nil, err
	}
	nodeDataByID, err := buildEveryNodeTemplateData(spec, orderedNodes)
	if err != nil {
		return types.ProjectTemplateData{}, nil, err
	}
	connectorsExampleJSON, err := BuildConnectorsExampleJSON(spec)
	if err != nil {
		return types.ProjectTemplateData{}, nil, err
	}
	projectData := types.ProjectTemplateData{
		SpecID:                spec.ID,
		SpecIDJSON:            shared.JSONText(spec.ID),
		SpecHash:              specHash,
		SpecHashJSON:          shared.JSONText(specHash),
		Version:               SpecVersionFor(specHash),
		VersionJSON:           shared.JSONText(SpecVersionFor(specHash)),
		NodeCount:             len(spec.Nodes),
		Nodes:                 nodeDataInRunOrder(orderedNodes, nodeDataByID),
		TriggerJSON:           triggerJSON,
		OrderJSON:             shared.JSONText(nodeIdentifiers(orderedNodes)),
		EdgesJSON:             shared.JSONText(edgesOrEmpty(spec.Edges)),
		SchemaTypes:           schemaTypes,
		SchemasJSON:           schemasJSON,
		ConnectorsExampleJSON: connectorsExampleJSON,
		NotifyTargetJSON:      shared.JSONText(failureNotifyTarget(spec, intent)),
		SecretsJSON:           shared.JSONText(secretsOrEmpty(spec.Secrets)),
	}
	return projectData, nodeDataByID, nil
}

// secretsOrEmpty returns the spec's secret names, or an empty list (never JSON null).
func secretsOrEmpty(secrets []string) []string {
	if secrets == nil {
		return []string{}
	}
	return secrets
}

// failureNotifyTarget is where the generated workflow reports a failed run (S53 decision F; S44 looks for this notice in
// the ledger). The default notice is words, so it becomes the built-in log target: otherwise no failed run would be logged.
// A design may also have its own log.write step on a failure route; the runtimes then leave their own line out.
func failureNotifyTarget(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) string {
	notice := FailureNotice(spec, intent)
	if shared.IsDefaultFailureNotice(notice) {
		return logNotifyTarget
	}
	return notice
}

// contractFailurePolicy and contractFailureNotify are the on_error.notify texts that mean "the notice of the contract".
const (
	contractFailurePolicy = "intent.failure_policy"
	contractFailureNotify = "intent.failure_policy.notify"
)

// FailureNotice is the spec's on_error.notify, else the intent's failure_policy.notify, else "". A spec that refers to
// the contract instead of naming a notice gets the contract's notice.
func FailureNotice(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) string {
	designNotice := ""
	if spec.OnError != nil {
		designNotice = strings.TrimSpace(spec.OnError.Notify)
	}
	refersToContract := designNotice == contractFailurePolicy || designNotice == contractFailureNotify
	if designNotice != "" && !refersToContract {
		return designNotice
	}
	if intent != nil {
		return strings.TrimSpace(intent.FailurePolicy.Notify)
	}
	return ""
}

// logNotifyTarget is the built-in target of a product: one line per failed run in logs/failures.log.
const logNotifyTarget = "log:"

// notifyConnectorEnd ends the connector name of a notify target such as "slack:#ops".
const notifyConnectorEnd = ":"

// UsesConnectors reports whether the workflow starts an MCP server: a node uses a connector, or a failed run is
// reported through a connector. The built-in "log:" target is not a connector.
func UsesConnectors(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) bool {
	target := failureNotifyTarget(spec, intent)
	if strings.HasPrefix(target, logNotifyTarget) {
		target = ""
	}
	return NodesUseConnectors(spec) || strings.Contains(target, notifyConnectorEnd)
}

// NodesUseConnectors reports whether a node itself starts an MCP server. Without one a missing MCP client only stops
// the notice of a failed run, never the work.
func NodesUseConnectors(spec *designmodels.WorkflowSpec) bool {
	for _, node := range spec.Nodes {
		if strings.TrimSpace(node.Uses) != "" {
			return true
		}
	}
	return false
}

// CallsAModel reports whether any node of the spec is an llm or agent node.
func CallsAModel(spec *designmodels.WorkflowSpec) bool {
	for _, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindLLM || node.Kind == designmodels.NodeKindAgent {
			return true
		}
	}
	return false
}

// buildEveryNodeTemplateData builds the template data of every node, in spec order.
func buildEveryNodeTemplateData(spec *designmodels.WorkflowSpec, orderedNodes []designmodels.SpecNode) (map[string]types.NodeTemplateData, error) {
	runPositions := runPositionsOf(orderedNodes)
	nodeDataByID := map[string]types.NodeTemplateData{}
	for _, node := range spec.Nodes {
		definitionJSON, err := buildNodeDefinition(spec, node, runPositions)
		if err != nil {
			return nil, err
		}
		nodeDataByID[node.ID] = types.NodeTemplateData{
			ID:             node.ID,
			Kind:           node.Kind,
			DefinitionJSON: definitionJSON,
			PromptFile:     promptFileFor(node),
			PromptText:     PromptStubText(node),
			HasBody:        NodeKindHasBody(node.Kind),
		}
	}
	return nodeDataByID, nil
}

// nodeDataInRunOrder returns the node template data in run order.
func nodeDataInRunOrder(orderedNodes []designmodels.SpecNode, nodeDataByID map[string]types.NodeTemplateData) []types.NodeTemplateData {
	orderedData := []types.NodeTemplateData{}
	for _, node := range orderedNodes {
		orderedData = append(orderedData, nodeDataByID[node.ID])
	}
	return orderedData
}

// nodeIdentifiers returns the ids of the nodes, in the order given.
func nodeIdentifiers(nodes []designmodels.SpecNode) []string {
	identifiers := []string{}
	for _, node := range nodes {
		identifiers = append(identifiers, node.ID)
	}
	return identifiers
}

// edgesOrEmpty returns the edges, or an empty list (never JSON null) when there are none.
func edgesOrEmpty(edges [][2]string) [][2]string {
	if edges == nil {
		return [][2]string{}
	}
	return edges
}

// SpecVersionFor returns "spec-" plus the first 12 characters of the spec hash.
func SpecVersionFor(specHash string) string {
	if len(specHash) < specVersionHashLength {
		return specVersionPrefix + specHash
	}
	return specVersionPrefix + specHash[:specVersionHashLength]
}

// connectorsExample is connectors.example.json.
type connectorsExample struct {
	SchemaVersion int                            `json:"schema_version"`
	Connectors    map[string]connectorStartEntry `json:"connectors"`
}

// connectorStartEntry says how to start one MCP server; the example leaves both fields empty.
type connectorStartEntry struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

// BuildConnectorsExampleJSON lists every connector the spec uses, each with an empty command, as indented JSON.
func BuildConnectorsExampleJSON(spec *designmodels.WorkflowSpec) (string, error) {
	connectors := []string{}
	for _, node := range spec.Nodes {
		if strings.TrimSpace(node.Uses) == "" {
			continue
		}
		// buildEveryNodeTemplateData has already refused a bad uses; the check stays so no error is ignored.
		connector, _, err := parseUses(node)
		if err != nil {
			return "", err
		}
		connectors = append(connectors, connector)
	}
	return connectorsExampleJSON(connectors)
}

// BuildConnectorsExampleJSONForConnectors lists the given connectors, each with an empty command, as indented JSON.
// A fixed struct of strings and lists always encodes, so an encoding failure falls back to "{}".
func BuildConnectorsExampleJSONForConnectors(connectors []string) string {
	exampleJSON, err := connectorsExampleJSON(connectors)
	if err != nil {
		return "{}"
	}
	return exampleJSON
}

// connectorsExampleJSON builds connectors.example.json for the connector names.
func connectorsExampleJSON(connectors []string) (string, error) {
	example := connectorsExample{SchemaVersion: 1, Connectors: map[string]connectorStartEntry{}}
	for _, connector := range connectors {
		example.Connectors[connector] = connectorStartEntry{Command: "", Args: []string{}}
	}
	encoded, err := json.MarshalIndent(example, "", "  ")
	if err != nil {
		return "", builderrors.NewErrRenderingTemplate("connectors.example.json", err)
	}
	return string(encoded), nil
}
