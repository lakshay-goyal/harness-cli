package definitions

import (
	"encoding/json"
	"strings"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/shared"
)

// specVersionPrefix and specVersionHashLength build a workflow version before S56 versions exist: spec-<12 hex>.
const (
	specVersionPrefix     = "spec-"
	specVersionHashLength = 12
)

// ProjectTemplateData is what every project template may use.
type ProjectTemplateData struct {
	SpecID                string
	SpecIDJSON            string
	SpecHash              string
	SpecHashJSON          string // SpecHash as a JSON string, so templates never paste raw text into code (D19)
	Version               string // "spec-" + the first 12 hex of the spec hash
	VersionJSON           string // Version as a JSON string
	NodeCount             int
	Nodes                 []NodeTemplateData // in run order
	TriggerJSON           string
	OrderJSON             string // node ids in run order, as a JSON list
	EdgesJSON             string // the spec's edges, in spec order, as a JSON list of pairs
	SchemaTypes           string
	SchemasJSON           string
	ConnectorsExampleJSON string // connectors.example.json: one empty entry per connector used
	NotifyTargetJSON      string // where a failed run is reported, e.g. "slack:#ops", as a JSON string ("" for none)
}

// NodeTemplateData is what every node template may use.
type NodeTemplateData struct {
	ID             string
	Kind           string
	DefinitionJSON string
	PromptFile     string
	PromptText     string // the llm prompt stub's text
	HasBody        bool
}

// BuildProjectTemplateData checks every spec part the target maps and builds the project and node template data.
func BuildProjectTemplateData(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, specHash string, orderedNodes []designmodels.SpecNode) (ProjectTemplateData, map[string]NodeTemplateData, error) {
	triggerJSON, err := buildTriggerJSON(spec.Trigger, intent)
	if err != nil {
		return ProjectTemplateData{}, nil, err
	}
	schemaTypes, schemasJSON, err := buildSchemaOutputs(spec)
	if err != nil {
		return ProjectTemplateData{}, nil, err
	}
	nodeDataByID, err := buildEveryNodeTemplateData(spec, orderedNodes)
	if err != nil {
		return ProjectTemplateData{}, nil, err
	}
	connectorsExampleJSON, err := BuildConnectorsExampleJSON(spec)
	if err != nil {
		return ProjectTemplateData{}, nil, err
	}
	projectData := ProjectTemplateData{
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
	}
	return projectData, nodeDataByID, nil
}

// failureNotifyTarget is where the generated workflow reports a failed run: the spec's on_error.notify, else the
// intent's failure_policy.notify, else "" (S53 decision F; S44 looks for this notice in the ledger).
func failureNotifyTarget(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) string {
	if spec.OnError != nil && strings.TrimSpace(spec.OnError.Notify) != "" {
		return strings.TrimSpace(spec.OnError.Notify)
	}
	if intent != nil {
		return strings.TrimSpace(intent.FailurePolicy.Notify)
	}
	return ""
}

// buildEveryNodeTemplateData builds the template data of every node, in spec order.
func buildEveryNodeTemplateData(spec *designmodels.WorkflowSpec, orderedNodes []designmodels.SpecNode) (map[string]NodeTemplateData, error) {
	runPositions := map[string]int{}
	for position, node := range orderedNodes {
		runPositions[node.ID] = position
	}
	nodeDataByID := map[string]NodeTemplateData{}
	for _, node := range spec.Nodes {
		definitionJSON, err := buildNodeDefinition(spec, node, runPositions)
		if err != nil {
			return nil, err
		}
		nodeDataByID[node.ID] = NodeTemplateData{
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
func nodeDataInRunOrder(orderedNodes []designmodels.SpecNode, nodeDataByID map[string]NodeTemplateData) []NodeTemplateData {
	orderedData := []NodeTemplateData{}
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
