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
	if err := checkNodeIDShape(node); err != nil {
		return "", err
	}
	if err := checkNodeIDLength(node); err != nil && !IsOlderSpec(spec) {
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
	definition := map[string]any{
		"id":       node.ID,
		"kind":     block.Kind,
		"effects":  block.Effects,
		"block":    node.Block,
		"replay":   TextOrDefault(node.Replay, designmodels.NodeReplayUnsafe),
		"inputs":   map[string]any{},
		"settings": ConvertSettingsForRuntime(node.Settings, runtime),
	}
	retryPolicy, err := mapRetryPolicy(node)
	if err != nil {
		return "", err
	}
	definition["retry"] = retryPolicy
	inputs, err := blockInputs(node, spec)
	if err != nil {
		return "", err
	}
	definition["inputs"] = inputs
	if node.Model != "" {
		definition["model"] = node.Model
	}
	if node.Out.Schema != "" {
		definition["output_schema"] = node.Out.Schema
	}
	if node.OnFail != "" {
		definition["on_fail"] = node.OnFail
	}
	if len(node.Rules) > 0 {
		definition["rules"] = node.Rules
	}
	if len(node.Covers) > 0 {
		definition["covers"] = node.Covers
	}
	if node.Timeout != "" {
		timeoutMilliseconds, timeoutErr := durationMilliseconds(node.ID, "timeout", node.Timeout, 0)
		if timeoutErr != nil {
			return "", timeoutErr
		}
		definition["timeout_ms"] = timeoutMilliseconds
	}
	if node.Block == "email.send" {
		definition["connector"] = "gmail"
		definition["operation"] = "send"
		definition["idempotency_key"] = []any{
			map[string]any{"run_id": true},
			map[string]any{"literal": node.ID},
		}
	}
	if block.Kind == designmodels.NodeKindHuman {
		human, humanErr := blockHumanGate(node)
		if humanErr != nil {
			return "", humanErr
		}
		definition["human"] = human
	}
	return shared.JSONText(definition), nil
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
