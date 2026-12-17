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

// pythonLiteral writes a deterministic Python literal for a converted settings tree.
func pythonLiteral(value any) string {
	switch typed := value.(type) {
	case nil:
		return "None"
	case bool:
		if typed {
			return "True"
		}
		return "False"
	case string:
		encoded, _ := json.Marshal(typed)
		return string(encoded)
	case float64:
		return strconv.FormatFloat(typed, 'g', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case json.Number:
		return typed.String()
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			parts = append(parts, pythonLiteral(item))
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		parts := make([]string, 0, len(keys))
		for _, key := range keys {
			encodedKey, _ := json.Marshal(key)
			parts = append(parts, fmt.Sprintf("%s: %s", encodedKey, pythonLiteral(typed[key])))
		}
		return "{" + strings.Join(parts, ", ") + "}"
	default:
		return pythonLiteral(fmt.Sprintf("%v", typed))
	}
}
