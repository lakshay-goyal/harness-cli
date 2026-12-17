package blocks

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
)

// pythonWriter writes nodes/<id>_body.py for the Python runtime (python, crewai and langgraph).
type pythonWriter struct{}

// Runtime returns "python".
func (pythonWriter) Runtime() string { return definitions.BlockRuntimePython }

// Write renders nodes/<id>_body.py from the block's python.py template.
func (pythonWriter) Write(step BlockStep, output *ProductOutput) error {
	_, catalogue, err := guardStep(step, definitions.BlockRuntimePython)
	if err != nil {
		return err
	}
	definitionJSON, err := definitions.BuildBlockNodeDefinitionForRuntime(step.Spec, step.Node, definitions.BlockRuntimePython)
	if err != nil {
		return err
	}
	settingsSource := pythonLiteral(definitions.ConvertSettingsForRuntime(step.Node.Settings, definitions.BlockRuntimePython))
	templateContent, err := catalogue.File(step.Node.Block, "python.py")
	if err != nil {
		return builderrors.NewErrBlockCatalogueInvalid(step.Node.Block, "python.py is missing")
	}
	rendered, err := renderBlockTemplate(step.Node.Block+" python.py", string(templateContent), map[string]any{
		"ID":             step.Node.ID,
		"Block":          step.Node.Block,
		"SettingsSource": settingsSource,
		"DefinitionJSON": definitionJSON,
		"Source":         strings.TrimSpace(sourceSetting(step.Node.Settings)) + "\n",
		"Framework":      step.Framework,
	})
	if err != nil {
		return err
	}
	if err := output.AddFile("nodes/"+step.Node.ID+"_body.py", rendered); err != nil {
		return err
	}
	return nil
}

// jsonStringLiteral encodes one string as a JSON string literal. A string always encodes, so the error cannot happen.
func jsonStringLiteral(text string) string {
	encoded, err := json.Marshal(text)
	if err != nil {
		return strconv.Quote(text)
	}
	return string(encoded)
}

// pythonLiteral writes a deterministic Python literal for a converted settings tree.
func pythonLiteral(value any) string {
	if literal, ok := pythonScalarLiteral(value); ok {
		return literal
	}
	switch typed := value.(type) {
	case []any:
		return pythonListLiteral(typed)
	case map[string]any:
		return pythonMapLiteral(typed)
	default:
		return pythonLiteral(fmt.Sprintf("%v", typed))
	}
}

// pythonScalarLiteral writes nil, bool, string and number values, reporting whether value was one of them.
func pythonScalarLiteral(value any) (string, bool) {
	switch typed := value.(type) {
	case nil:
		return "None", true
	case bool:
		return pythonBoolLiteral(typed), true
	case string:
		return jsonStringLiteral(typed), true
	case float64:
		return strconv.FormatFloat(typed, 'g', -1, 64), true
	case int:
		return strconv.Itoa(typed), true
	case int64:
		return strconv.FormatInt(typed, 10), true
	case json.Number:
		return typed.String(), true
	}
	return "", false
}

func pythonBoolLiteral(value bool) string {
	if value {
		return "True"
	}
	return "False"
}

func pythonListLiteral(values []any) string {
	parts := make([]string, 0, len(values))
	for _, item := range values {
		parts = append(parts, pythonLiteral(item))
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

func pythonMapLiteral(values map[string]any) string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		parts = append(parts, fmt.Sprintf("%s: %s", jsonStringLiteral(key), pythonLiteral(values[key])))
	}
	return "{" + strings.Join(parts, ", ") + "}"
}
