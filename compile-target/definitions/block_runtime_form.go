package definitions

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// RuntimeBindingKey is the object key a node or python settings tree uses for a bound value.
func RuntimeBindingKey(runtime string) string {
	if runtime == BlockRuntimePython {
		return "$python_binding"
	}
	return "$node_binding"
}

// RuntimeTemplateKey is the object key for text with one or more bindings.
func RuntimeTemplateKey(runtime string) string {
	if runtime == BlockRuntimePython {
		return "$python_template"
	}
	return "$node_template"
}

// ConvertSettingValue turns one setting into its runtime form for node or python. A binding such as
// {{ compose.out.subject }} becomes {"$node_binding":"compose.out.subject"} (or the python key); text with
// bindings becomes a template parts list. No raw {{ remains.
func ConvertSettingValue(value any, runtime string) any {
	switch typed := value.(type) {
	case string:
		return convertSettingString(typed, runtime)
	case map[string]any:
		converted := map[string]any{}
		for key, child := range typed {
			converted[key] = ConvertSettingValue(child, runtime)
		}
		return converted
	case []any:
		converted := make([]any, 0, len(typed))
		for _, child := range typed {
			converted = append(converted, ConvertSettingValue(child, runtime))
		}
		return converted
	default:
		return value
	}
}

// convertSettingString turns one string setting into its runtime binding or template form.
func convertSettingString(typed string, runtime string) any {
	if !strings.Contains(typed, "{{") {
		return typed
	}
	bindings := BindingTexts(typed)
	if len(bindings) == 1 && strings.TrimSpace(typed) == "{{"+bindings[0]+"}}" {
		return map[string]any{RuntimeBindingKey(runtime): bindings[0]}
	}
	return map[string]any{RuntimeTemplateKey(runtime): convertTemplateParts(typed, runtime)}
}

// convertTemplateParts splits text with bindings into literal parts and binding objects.
func convertTemplateParts(typed string, runtime string) []any {
	parts := []any{}
	remaining := typed
	for {
		openIndex := strings.Index(remaining, "{{")
		if openIndex < 0 {
			if remaining != "" {
				parts = append(parts, remaining)
			}
			break
		}
		if openIndex > 0 {
			parts = append(parts, remaining[:openIndex])
		}
		closeIndex := strings.Index(remaining[openIndex:], "}}")
		if closeIndex < 0 {
			parts = append(parts, remaining[openIndex:])
			break
		}
		expression := strings.TrimSpace(remaining[openIndex+2 : openIndex+closeIndex])
		parts = append(parts, map[string]any{RuntimeBindingKey(runtime): expression})
		remaining = remaining[openIndex+closeIndex+2:]
	}
	return parts
}

// ConvertSettingsForRuntime converts every setting deterministically.
func ConvertSettingsForRuntime(settings map[string]any, runtime string) map[string]any {
	converted := map[string]any{}
	for key, value := range settings {
		converted[key] = ConvertSettingValue(value, runtime)
	}
	return converted
}

// n8nBindingExpression turns one binding path into an n8n expression.
func n8nBindingExpression(binding string) string {
	parts := strings.SplitN(binding, ".out", 2)
	nodeID := parts[0]
	fieldPath := ""
	if len(parts) == 2 {
		fieldPath = parts[1]
	}
	if fieldPath == "" {
		return "={{ $('" + nodeID + "').item.json }}"
	}
	fieldParts := strings.Split(strings.TrimPrefix(fieldPath, "."), ".")
	expression := "$('" + nodeID + "').item.json"
	for _, field := range fieldParts {
		expression += "." + field
	}
	return "={{ " + expression + " }}"
}

// ConvertSettingsForN8n turns settings into n8n expressions where bindings appear.
func ConvertSettingsForN8n(settings map[string]any) map[string]any {
	converted := map[string]any{}
	for key, value := range settings {
		converted[key] = convertSettingForN8n(value)
	}
	return converted
}

func convertSettingForN8n(value any) any {
	switch typed := value.(type) {
	case string:
		return convertStringSettingForN8n(typed)
	case map[string]any:
		converted := map[string]any{}
		for key, child := range typed {
			converted[key] = convertSettingForN8n(child)
		}
		return converted
	case []any:
		converted := make([]any, 0, len(typed))
		for _, child := range typed {
			converted = append(converted, convertSettingForN8n(child))
		}
		return converted
	default:
		return value
	}
}

// convertStringSettingForN8n turns one setting string with bindings into an n8n expression.
func convertStringSettingForN8n(typed string) any {
	if !strings.Contains(typed, "{{") {
		return typed
	}
	bindings := BindingTexts(typed)
	if len(bindings) == 1 && strings.TrimSpace(typed) == "{{"+bindings[0]+"}}" {
		return n8nBindingExpression(bindings[0])
	}
	return "={{ " + n8nExpressionForText(typed) + " }}"
}

// n8nExpressionForText joins literal text and bindings with + for an n8n expression.
func n8nExpressionForText(typed string) string {
	expression := ""
	remaining := typed
	for {
		openIndex := strings.Index(remaining, "{{")
		if openIndex < 0 {
			if remaining != "" {
				expression += jsonText(remaining)
			}
			break
		}
		if openIndex > 0 {
			expression += jsonText(remaining[:openIndex])
		}
		closeIndex := strings.Index(remaining[openIndex:], "}}")
		if closeIndex < 0 {
			break
		}
		binding := strings.TrimSpace(remaining[openIndex+2 : openIndex+closeIndex])
		if expression != "" {
			expression += " + "
		}
		expression += strings.TrimPrefix(strings.TrimSuffix(n8nBindingExpression(binding), " }}"), "={{ ")
		remaining = remaining[openIndex+closeIndex+2:]
	}
	return expression
}

// jsonText writes a Go value as compact JSON text for an n8n expression string literal.
func jsonText(value any) string {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return `""`
	}
	return strings.TrimSpace(buffer.String())
}

// BlockProblems lists every block problem of a spec for one framework: unknown blocks, blocks not supported by the
// framework, invalid settings and bindings to unknown nodes.
func BlockProblems(spec *designmodels.WorkflowSpec, framework string) []types.UnsupportedSpecPart {
	catalogue, err := DefaultBlockCatalogue()
	return BlockProblemsWithCatalogue(spec, framework, catalogue, err)
}

// BlockProblemsWithCatalogue lists block problems against an already-loaded catalogue. A broken catalogue is a
// refusal, never an empty list.
func BlockProblemsWithCatalogue(spec *designmodels.WorkflowSpec, framework string, catalogue BlockCatalogue, catalogueErr error) []types.UnsupportedSpecPart {
	if spec == nil {
		return nil
	}
	if catalogueErr != nil {
		return catalogueErrorRefusal(catalogueErr)
	}
	knownNodes := map[string]bool{}
	for _, node := range spec.Nodes {
		knownNodes[node.ID] = true
	}
	parts := []types.UnsupportedSpecPart{}
	for index, node := range spec.Nodes {
		if node.Block == "" {
			continue
		}
		parts = appendBlockNodeProblems(parts, spec, index, node, framework, catalogue, knownNodes)
	}
	return parts
}

// catalogueErrorRefusal turns a broken catalogue into the refusal part every block problem list carries.
func catalogueErrorRefusal(catalogueErr error) []types.UnsupportedSpecPart {
	var invalid *builderrors.ErrBlockCatalogueInvalid
	if !errors.As(catalogueErr, &invalid) {
		catalogueErr = builderrors.NewErrBlockCatalogueInvalid("", catalogueErr.Error())
	}
	return AppendRefusal(nil, "blocks", catalogueErr)
}

// appendBlockNodeProblems adds every problem of one block node to parts.
func appendBlockNodeProblems(parts []types.UnsupportedSpecPart, spec *designmodels.WorkflowSpec, index int, node designmodels.SpecNode, framework string,
	catalogue BlockCatalogue, knownNodes map[string]bool) []types.UnsupportedSpecPart {
	nodePath := NodePath(index)
	if _, found := catalogue.Definition(node.Block); !found {
		return AppendRefusal(parts, nodePath+".block", builderrors.NewErrBlockUnknown(node.Block, catalogue.Names()))
	}
	if err := catalogue.SupportProblem(framework, node.Block); err != nil {
		return AppendRefusal(parts, nodePath+".block", err)
	}
	if node.Block == "code.custom" {
		if languageErr := CodeCustomLanguageProblem(framework, node.Settings); languageErr != nil {
			return AppendRefusal(parts, nodePath+".settings.language", languageErr)
		}
	}
	parts = appendBlockOnFailProblems(parts, spec, nodePath, node, knownNodes)
	return appendBlockSettingProblems(parts, nodePath, node, catalogue, knownNodes)
}

// appendBlockOnFailProblems checks a block node's on_fail form and that route(<id>) names an existing direct successor.
func appendBlockOnFailProblems(parts []types.UnsupportedSpecPart, spec *designmodels.WorkflowSpec, nodePath string,
	node designmodels.SpecNode, knownNodes map[string]bool) []types.UnsupportedSpecPart {
	parts = AppendNewRefusal(parts, spec, nodePath+"."+onFailField, CheckOnFailForm(node))
	if routeTarget, isRoute := OnFailRouteTarget(strings.TrimSpace(node.OnFail)); isRoute {
		if !knownNodes[routeTarget] || !isDirectSuccessor(spec, node.ID, routeTarget) {
			refusal := builderrors.NewErrCompileSpecUnsupported(node.ID, onFailField, unsupportedOnFailReason)
			parts = AppendNewRefusal(parts, spec, nodePath+"."+onFailField, refusal)
		}
	}
	return parts
}

// appendBlockSettingProblems adds the schema and binding problems of one node's settings.
func appendBlockSettingProblems(parts []types.UnsupportedSpecPart, nodePath string, node designmodels.SpecNode,
	catalogue BlockCatalogue, knownNodes map[string]bool) []types.UnsupportedSpecPart {
	for _, problem := range catalogue.ValidateSettings(node.Block, node.Settings) {
		parts = AppendRefusal(parts, blockSettingPath(nodePath, problem.Setting), builderrors.NewErrBlockSettingsInvalid(node.Block, problem.Setting, problem.Reason))
	}
	for _, problem := range catalogue.CheckBlockNodeBindings(node.Settings, knownNodes) {
		parts = AppendRefusal(parts, blockSettingPath(nodePath, problem.Setting), builderrors.NewErrBlockSettingsInvalid(node.Block, problem.Setting, problem.Reason))
	}
	return parts
}

// blockSettingPath builds the spec path of one setting under a node.
func blockSettingPath(nodePath string, setting string) string {
	settingPath := nodePath + ".settings"
	if setting != "" {
		settingPath += "." + setting
	}
	return settingPath
}

// CodeCustomLanguageProblem refuses a code.custom language that is missing or not the framework runtime's language.
func CodeCustomLanguageProblem(framework string, settings map[string]any) error {
	language, _ := settings["language"].(string)
	var required string
	switch framework {
	case "typescript", "agent-sdk":
		required = "typescript"
	case "python", "crewai", "langgraph":
		required = "python"
	case "n8n":
		required = "javascript"
	default:
		return builderrors.NewErrBlockSettingsInvalid("code.custom", "language", "is not supported for the "+framework+" runtime")
	}
	if language == "" {
		return builderrors.NewErrBlockSettingsInvalid("code.custom", "language", "is required and must be "+required+" for the "+framework+" runtime")
	}
	if language != required {
		return builderrors.NewErrBlockSettingsInvalid("code.custom", "language", "must be "+required+" for the "+framework+" runtime")
	}
	return nil
}
