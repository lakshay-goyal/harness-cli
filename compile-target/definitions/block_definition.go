package definitions

import (
	"strings"
	"time"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/shared"
)

// BuildBlockNodeDefinition builds the canonical JSON definition of a node that names a block. It carries the block
// name and its runtime-form settings, so both runtimes dispatch the block instead of a body.
func BuildBlockNodeDefinition(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) (string, error) {
	return BuildBlockNodeDefinitionForRuntime(spec, node, BlockRuntimePython)
}

// BuildBlockNodeDefinitionForRuntime builds the node definition with settings in the runtime's form.
func BuildBlockNodeDefinitionForRuntime(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, runtime string) (string, error) {
	if err := checkBlockNodeIdentity(spec, node); err != nil {
		return "", err
	}
	catalogue, err := DefaultBlockCatalogue()
	if err != nil {
		return "", err
	}
	block, found := catalogue.Definition(node.Block)
	if !found {
		return "", builderrors.NewErrBlockUnknown(node.Block, catalogue.Names())
	}
	definition := baseBlockDefinition(node, block, runtime)
	if err := addBlockNodeBindings(definition, node, spec); err != nil {
		return "", err
	}
	addBlockNodeOptionalFields(definition, node)
	if err := addBlockNodeTimeout(definition, node); err != nil {
		return "", err
	}
	if err := addBlockNodeKindFields(definition, node, block); err != nil {
		return "", err
	}
	return shared.JSONText(definition), nil
}

// checkBlockNodeIdentity checks the node id's shape and, for a new spec, its length.
func checkBlockNodeIdentity(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) error {
	if err := checkNodeIDShape(node); err != nil {
		return err
	}
	if err := checkNodeIDLength(node); err != nil && !IsOlderSpec(spec) {
		return err
	}
	return nil
}

// baseBlockDefinition holds the fields every block node definition starts with.
func baseBlockDefinition(node designmodels.SpecNode, block BlockDefinition, runtime string) map[string]any {
	return map[string]any{
		"id":       node.ID,
		"kind":     block.Kind,
		"effects":  block.Effects,
		"block":    node.Block,
		"replay":   TextOrDefault(node.Replay, designmodels.NodeReplayUnsafe),
		"inputs":   map[string]any{},
		"settings": ConvertSettingsForRuntime(node.Settings, runtime),
	}
}

// addBlockNodeBindings adds the retry policy and input bindings.
func addBlockNodeBindings(definition map[string]any, node designmodels.SpecNode, spec *designmodels.WorkflowSpec) error {
	retryPolicy, err := mapRetryPolicy(node)
	if err != nil {
		return err
	}
	inputs, err := blockInputs(node, spec)
	if err != nil {
		return err
	}
	definition["retry"] = retryPolicy
	definition["inputs"] = inputs
	return nil
}

// addBlockNodeOptionalFields adds the fields that are only present when the node sets them.
func addBlockNodeOptionalFields(definition map[string]any, node designmodels.SpecNode) {
	addBlockNodeTextFields(definition, node)
	addBlockNodeListFields(definition, node)
}

func addBlockNodeTextFields(definition map[string]any, node designmodels.SpecNode) {
	if node.Model != "" {
		definition["model"] = node.Model
	}
	if node.Out.Schema != "" {
		definition["output_schema"] = node.Out.Schema
	}
	if strings.TrimSpace(node.Role) != "" {
		definition["role"] = node.Role
	}
	if strings.TrimSpace(node.Goal) != "" {
		definition["goal"] = node.Goal
	}
	if strings.TrimSpace(node.Backstory) != "" {
		definition["backstory"] = node.Backstory
	}
	if node.OnFail != "" {
		definition["on_fail"] = node.OnFail
	}
}

func addBlockNodeListFields(definition map[string]any, node designmodels.SpecNode) {
	if len(node.Rules) > 0 {
		definition["rules"] = node.Rules
	}
	if len(node.Covers) > 0 {
		definition["covers"] = node.Covers
	}
	if node.StepCap > 0 {
		definition["step_cap"] = node.StepCap
	}
	if len(node.Tools) > 0 {
		definition["tools"] = node.Tools
	}
	if len(node.DataEgress) > 0 {
		definition["data_egress"] = node.DataEgress
	}
}

// addBlockNodeTimeout adds the timeout in milliseconds when the node sets one.
func addBlockNodeTimeout(definition map[string]any, node designmodels.SpecNode) error {
	if node.Timeout == "" {
		return nil
	}
	timeoutMilliseconds, err := durationMilliseconds(node.ID, "timeout", node.Timeout, 0)
	if err != nil {
		return err
	}
	definition["timeout_ms"] = timeoutMilliseconds
	return nil
}

// addBlockNodeKindFields adds the connector fields for email.send and the gate for human nodes.
func addBlockNodeKindFields(definition map[string]any, node designmodels.SpecNode, block BlockDefinition) error {
	if node.Block == "email.send" {
		definition["connector"] = "gmail"
		definition["operation"] = "send"
		definition["idempotency_key"] = []any{
			map[string]any{"run_id": true},
			map[string]any{"literal": node.ID},
		}
	}
	if block.Kind != designmodels.NodeKindHuman {
		return nil
	}
	human, err := blockHumanGate(node)
	if err != nil {
		return err
	}
	definition["human"] = human
	return nil
}

// blockInputs maps declared input bindings; a block may have none.
func blockInputs(node designmodels.SpecNode, spec *designmodels.WorkflowSpec) (map[string]any, error) {
	inputs := map[string]any{}
	if len(node.In) == 0 {
		return inputs, nil
	}
	var runPositions map[string]int
	if ordered, orderErr := OrderNodes(spec); orderErr == nil {
		runPositions = runPositionsOf(ordered)
	}
	for _, inputName := range SortedInputNames(node) {
		binding, err := parseInputBinding(node, node.In[inputName], runPositions)
		if err != nil {
			return nil, err
		}
		inputs[inputName] = binding
	}
	return inputs, nil
}

// blockHumanGate maps approval.ask settings to the human gate the runtime reads.
func blockHumanGate(node designmodels.SpecNode) (map[string]any, error) {
	channel, _ := node.Settings["channel"].(string)
	timeoutMilliseconds := defaultHumanTimeout.Milliseconds()
	if timeoutText, hasTimeout := node.Settings["timeout"].(string); hasTimeout && strings.TrimSpace(timeoutText) != "" {
		duration, err := time.ParseDuration(strings.TrimSpace(timeoutText))
		if err != nil || duration <= 0 {
			return nil, builderrors.NewErrBlockSettingsInvalid(node.Block, "timeout", "must be a duration such as 30m or 24h")
		}
		timeoutMilliseconds = duration.Milliseconds()
	}
	message, _ := node.Settings["message"].(string)
	return map[string]any{"channel": channel, "timeout_ms": timeoutMilliseconds, "when": "before the next step", "message": message}, nil
}
