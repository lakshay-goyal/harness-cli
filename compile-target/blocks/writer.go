// Package blocks turns one checked spec step with a block into files or nodes of one runtime.
package blocks

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
)

// BlockStep is one spec node handed to a writer.
type BlockStep struct {
	Spec         *designmodels.WorkflowSpec
	Node         designmodels.SpecNode
	Intent       *intakemodels.IntentContract
	Framework    string
	Position     int
	RunPositions map[string]int
	Catalogue    definitions.BlockCatalogue
}

// N8nNodeOutput is one n8n node a writer maps, with its optional chat-model sub-node, its optional helper node that
// runs just before it (Before feeds Main; every input of the step goes to Before), its optional helper node that runs
// just after it (Main's normal output feeds After, and After feeds the next steps; Main keeps its failure route) and
// its report entry.
type N8nNodeOutput struct {
	Main   buildmodels.N8nNode
	Model  *buildmodels.N8nNode
	Before *buildmodels.N8nNode
	After  *buildmodels.N8nNode
	Report buildmodels.N8nNodeReport
}

// ProductOutput collects the files or n8n nodes one block writer produces.
type ProductOutput struct {
	Runtime  string
	Files    map[string][]byte
	N8nNodes []N8nNodeOutput
}

// NewProductOutput builds an empty output for one runtime.
func NewProductOutput(runtime string) *ProductOutput {
	return &ProductOutput{Runtime: runtime, Files: map[string][]byte{}}
}

// AddFile stores one file; a second write to the same path is refused.
func (output *ProductOutput) AddFile(filePath string, content []byte) error {
	if _, exists := output.Files[filePath]; exists {
		return builderrors.NewErrBlockSettingsInvalid("", "", "two block writes produced "+filePath)
	}
	output.Files[filePath] = append([]byte{}, content...)
	return nil
}

// FilePaths returns the output file paths in byte order.
func (output *ProductOutput) FilePaths() []string {
	paths := make([]string, 0, len(output.Files))
	for filePath := range output.Files {
		paths = append(paths, filePath)
	}
	sort.Strings(paths)
	return paths
}

// BlockWriter turns one checked spec step into files or nodes of one runtime.
type BlockWriter interface {
	Runtime() string // node | python | n8n
	Write(step BlockStep, output *ProductOutput) error
}

// NewWriter returns the writer for a runtime; an unknown runtime is a typed error.
func NewWriter(runtime string) (BlockWriter, error) {
	switch runtime {
	case definitions.BlockRuntimeNode:
		return nodeWriter{}, nil
	case definitions.BlockRuntimePython:
		return pythonWriter{}, nil
	case definitions.BlockRuntimeN8n:
		return n8nWriter{}, nil
	}
	return nil, builderrors.NewErrBlockWriterMissing(runtime)
}

// guardStep checks the block exists, is supported for the framework and the runtime, and settings are valid.
func guardStep(step BlockStep, runtime string) (definitions.BlockDefinition, definitions.BlockCatalogue, error) {
	catalogue, err := catalogueForStep(step)
	if err != nil {
		return definitions.BlockDefinition{}, definitions.BlockCatalogue{}, err
	}
	definition, found := catalogue.Definition(step.Node.Block)
	if !found {
		return definitions.BlockDefinition{}, definitions.BlockCatalogue{}, builderrors.NewErrBlockUnknown(step.Node.Block, catalogue.Names())
	}
	if err := catalogue.SupportProblem(step.Framework, step.Node.Block); err != nil {
		return definitions.BlockDefinition{}, definitions.BlockCatalogue{}, err
	}
	if !containsText(definition.Writers, runtime) {
		return definitions.BlockDefinition{}, definitions.BlockCatalogue{}, builderrors.NewErrBlockNotForFramework(step.Node.Block, step.Framework, catalogue.SupportingFrameworks(step.Node.Block))
	}
	if err := validateStepSettings(step, catalogue); err != nil {
		return definitions.BlockDefinition{}, definitions.BlockCatalogue{}, err
	}
	return definition, catalogue, nil
}

// catalogueForStep returns the step's catalogue, loading the default blocks when the step carries none.
func catalogueForStep(step BlockStep) (definitions.BlockCatalogue, error) {
	catalogue := step.Catalogue
	if len(catalogue.Names()) > 0 {
		return catalogue, nil
	}
	return definitions.DefaultBlockCatalogue()
}

// validateStepSettings refuses empty, invalid, unsafe or wrong-language settings for the step's block.
func validateStepSettings(step BlockStep, catalogue definitions.BlockCatalogue) error {
	if len(step.Node.Settings) == 0 {
		return builderrors.NewErrBlockSettingsInvalid(step.Node.Block, "", "settings must not be empty")
	}
	for _, problem := range catalogue.ValidateSettings(step.Node.Block, step.Node.Settings) {
		return builderrors.NewErrBlockSettingsInvalid(step.Node.Block, problem.Setting, problem.Reason)
	}
	if setting, reason := findUnsafeWriterSetting(settingsThatMustNotBeBlank(step.Node), ""); reason != "" {
		return builderrors.NewErrBlockSettingsInvalid(step.Node.Block, setting, reason)
	}
	if step.Node.Block == "code.custom" {
		return definitions.CodeCustomLanguageProblem(step.Framework, step.Node.Settings)
	}
	return nil
}

// blankAllowedSettings names, per block, the settings whose value may be only white space: a text.format separator,
// header or footer such as a new line or a blank line is real text, not an empty value.
var blankAllowedSettings = map[string][]string{"text.format": {"separator", "header", "footer"}}

// settingsThatMustNotBeBlank returns the node's settings without the white-space-only values its block allows.
func settingsThatMustNotBeBlank(node designmodels.SpecNode) map[string]any {
	allowed := blankAllowedSettings[node.Block]
	checked := map[string]any{}
	for key, value := range node.Settings {
		text, isText := value.(string)
		if isText && strings.TrimSpace(text) == "" && containsText(allowed, key) {
			continue
		}
		checked[key] = value
	}
	return checked
}

// findUnsafeWriterSetting refuses empty values, placeholders and secret-like values in settings.
func findUnsafeWriterSetting(value any, settingPath string) (string, string) {
	switch typed := value.(type) {
	case string:
		return unsafeStringSetting(typed, settingPath)
	case map[string]any:
		return findUnsafeMapSetting(typed, settingPath)
	case []any:
		return findUnsafeListSetting(typed, settingPath)
	}
	return "", ""
}

// unsafeStringSetting checks one string setting for empty, placeholder and secret-like values.
func unsafeStringSetting(typed string, settingPath string) (string, string) {
	trimmed := strings.TrimSpace(typed)
	if trimmed == "" {
		return settingPath, "must not be empty"
	}
	if isPlaceholderText(trimmed) {
		return settingPath, "must not be a placeholder"
	}
	if isSecretValue(trimmed) {
		return settingPath, "must not hold a secret value; name it in secrets instead"
	}
	return "", ""
}

// findUnsafeMapSetting checks every map entry in sorted key order.
func findUnsafeMapSetting(typed map[string]any, settingPath string) (string, string) {
	keys := make([]string, 0, len(typed))
	for key := range typed {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		childPath := key
		if settingPath != "" {
			childPath = settingPath + "." + key
		}
		if setting, reason := findUnsafeWriterSetting(typed[key], childPath); reason != "" {
			return setting, reason
		}
	}
	return "", ""
}

// findUnsafeListSetting checks every list item in order.
func findUnsafeListSetting(typed []any, settingPath string) (string, string) {
	for index, item := range typed {
		if setting, reason := findUnsafeWriterSetting(item, fmt.Sprintf("%s[%d]", settingPath, index)); reason != "" {
			return setting, reason
		}
	}
	return "", ""
}

// isPlaceholderText reports common placeholder text that a model leaves in a setting.
func isPlaceholderText(text string) bool {
	return definitions.IsPlaceholderText(text)
}

// isSecretValue reports values that look like a credential, key or token.
func isSecretValue(text string) bool {
	return definitions.IsSecretValue(text)
}

// containsText reports whether list holds wanted.
func containsText(list []string, wanted string) bool {
	for _, item := range list {
		if item == wanted {
			return true
		}
	}
	return false
}

// canonicalJSON writes deterministic JSON: sorted keys, no HTML escaping, no trailing newline.
func canonicalJSON(value any) ([]byte, error) {
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(encoded))
	decoder.UseNumber()
	var generic any
	if err := decoder.Decode(&generic); err != nil {
		return nil, err
	}
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(generic); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}

// deterministicNodeID returns a stable node UUID-shaped id from an n8n node name.
func deterministicN8nID(specID string, nodeName string) string {
	sum := sha256.Sum256([]byte("forge-n8n:" + specID + ":" + nodeName))
	digits := hex.EncodeToString(sum[:])
	return digits[0:8] + "-" + digits[8:12] + "-" + digits[12:16] + "-" + digits[16:20] + "-" + digits[20:32]
}

// RuntimeForFramework returns node, python or n8n for a framework.
func RuntimeForFramework(framework string) string {
	switch framework {
	case "typescript", "agent-sdk":
		return definitions.BlockRuntimeNode
	case "python", "crewai", "langgraph":
		return definitions.BlockRuntimePython
	case "n8n":
		return definitions.BlockRuntimeN8n
	}
	return ""
}
