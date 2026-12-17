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
		if !strings.Contains(typed, "{{") {
			return typed
		}
		bindings := BindingTexts(typed)
		if len(bindings) == 1 && strings.TrimSpace(typed) == "{{"+bindings[0]+"}}" {
			return map[string]any{RuntimeBindingKey(runtime): bindings[0]}
		}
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
		return map[string]any{RuntimeTemplateKey(runtime): parts}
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
		if !strings.Contains(typed, "{{") {
			return typed
		}
		bindings := BindingTexts(typed)
		if len(bindings) == 1 && strings.TrimSpace(typed) == "{{"+bindings[0]+"}}" {
			return n8nBindingExpression(bindings[0])
		}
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
		return "={{ " + expression + " }}"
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
		var invalid *builderrors.ErrBlockCatalogueInvalid
		if !errors.As(catalogueErr, &invalid) {
			catalogueErr = builderrors.NewErrBlockCatalogueInvalid("", catalogueErr.Error())
		}
		return AppendRefusal(nil, "blocks", catalogueErr)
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
		nodePath := NodePath(index)
		if _, found := catalogue.Definition(node.Block); !found {
			parts = AppendRefusal(parts, nodePath+".block", builderrors.NewErrBlockUnknown(node.Block, catalogue.Names()))
			continue
		}
		if err := catalogue.SupportProblem(framework, node.Block); err != nil {
			parts = AppendRefusal(parts, nodePath+".block", err)
			continue
		}
		if node.Block == "code.custom" {
			if languageErr := CodeCustomLanguageProblem(framework, node.Settings); languageErr != nil {
				parts = AppendRefusal(parts, nodePath+".settings.language", languageErr)
				continue
			}
		}
		for _, problem := range catalogue.ValidateSettings(node.Block, node.Settings) {
			settingPath := nodePath + ".settings"
			if problem.Setting != "" {
				settingPath += "." + problem.Setting
			}
			parts = AppendRefusal(parts, settingPath, builderrors.NewErrBlockSettingsInvalid(node.Block, problem.Setting, problem.Reason))
		}
		for _, problem := range catalogue.CheckBlockNodeBindings(node.Settings, knownNodes) {
			settingPath := nodePath + ".settings"
			if problem.Setting != "" {
				settingPath += "." + problem.Setting
			}
			parts = AppendRefusal(parts, settingPath, builderrors.NewErrBlockSettingsInvalid(node.Block, problem.Setting, problem.Reason))
		}
	}
	return parts
}

// CodeCustomLanguageProblem refuses a code.custom language that the framework's runtime cannot execute.
func CodeCustomLanguageProblem(framework string, settings map[string]any) error {
	language, _ := settings["language"].(string)
	switch framework {
	case "typescript", "agent-sdk":
		if language == "" || language == "typescript" || language == "javascript" {
			return nil
		}
		return builderrors.NewErrBlockSettingsInvalid("code.custom", "language", "must be typescript or javascript for the "+framework+" runtime")
	case "python", "crewai", "langgraph":
		if language == "" || language == "python" {
			return nil
		}
		return builderrors.NewErrBlockSettingsInvalid("code.custom", "language", "must be python for the "+framework+" runtime")
	case "n8n":
		if language == "" || language == "javascript" {
			return nil
		}
		return builderrors.NewErrBlockSettingsInvalid("code.custom", "language", "must be javascript for the n8n runtime")
	}
	return builderrors.NewErrBlockSettingsInvalid("code.custom", "language", "is not supported for the "+framework+" runtime")
}
