package definitions

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/intakemodels"
)

// BlockDefinition is one block's block.json: the only block file a model sees.
type BlockDefinition struct {
	Block             string                    `json:"block"`
	Kind              string                    `json:"kind"`
	Effects           string                    `json:"effects"`
	Says              string                    `json:"says"`
	Settings          map[string]any            `json:"settings"`
	Out               map[string]any            `json:"out"`
	ExampleSettings   map[string]any            `json:"example_settings"`
	FrameworkExamples map[string]map[string]any `json:"framework_examples,omitempty"`
	ExampleOut        map[string]any            `json:"example_out"`
	Writers           []string                  `json:"writers"`
}

// BlockCatalogue is every block the embedded assets hold, keyed by block name, plus the fixed writer files.
type BlockCatalogue struct {
	byName map[string]BlockDefinition
	files  fs.FS
}

// BlockSettingProblem is one invalid block setting, with the setting path and the reason.
type BlockSettingProblem struct {
	Setting string
	Reason  string
}

// The runtime names a writer uses.
const (
	BlockRuntimeNode   = "node"
	BlockRuntimePython = "python"
	BlockRuntimeN8n    = "n8n"
)

// blockAgentTask is the block name of an agent task step.
const blockAgentTask = "agent.task"

// The six frameworks, in the order Forge shows them.
var blockFrameworkOrder = []string{
	intakemodels.FrameworkTypeScript, intakemodels.FrameworkPython, intakemodels.FrameworkCrewAI,
	intakemodels.FrameworkLangGraph, intakemodels.FrameworkAgentSDK, intakemodels.FrameworkN8n,
}

// blockFrameworkRuntime maps each framework to the runtime whose writers it shares.
func blockFrameworkRuntime(framework string) (string, bool) {
	switch framework {
	case intakemodels.FrameworkTypeScript, intakemodels.FrameworkAgentSDK:
		return BlockRuntimeNode, true
	case intakemodels.FrameworkPython, intakemodels.FrameworkCrewAI, intakemodels.FrameworkLangGraph:
		return BlockRuntimePython, true
	case intakemodels.FrameworkN8n:
		return BlockRuntimeN8n, true
	}
	return "", false
}

// blockFrameworkOverrides narrows a block to fewer frameworks than its runtime writers would cover.
var blockFrameworkOverrides = map[string][]string{
	blockAgentTask: {intakemodels.FrameworkCrewAI, intakemodels.FrameworkLangGraph, intakemodels.FrameworkAgentSDK},
}

// bindingExpressionPattern matches the only binding a setting may hold.
var bindingExpressionPattern = regexp.MustCompile(`^\{\{\s*([a-z][a-z0-9_]*)\.out(?:\.[A-Za-z_][A-Za-z0-9_]*)*\s*\}\}$`)

// LoadBlockCatalogue reads blocks/<name>/block.json, node.ts, python.py and cases.json from files and validates every
// block. A block without cases.json is refused.
func LoadBlockCatalogue(files fs.FS) (BlockCatalogue, error) {
	catalogue := BlockCatalogue{byName: map[string]BlockDefinition{}, files: files}
	entries, err := fs.ReadDir(files, "blocks")
	if err != nil {
		return BlockCatalogue{}, builderrors.NewErrBlockCatalogueInvalid("", "cannot read the block folder: "+err.Error())
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		definition, err := readBlockDefinition(files, name)
		if err != nil {
			return BlockCatalogue{}, err
		}
		catalogue.byName[name] = definition
	}
	if len(catalogue.byName) == 0 {
		return BlockCatalogue{}, builderrors.NewErrBlockCatalogueInvalid("", "the block catalogue is empty")
	}
	return catalogue, nil
}

// readBlockDefinition decodes and checks one block folder.
func readBlockDefinition(files fs.FS, name string) (BlockDefinition, error) {
	if err := checkBlockRequiredFiles(files, name); err != nil {
		return BlockDefinition{}, err
	}
	definition, err := readBlockDefinitionJSON(files, name)
	if err != nil {
		return BlockDefinition{}, err
	}
	if err := validateBlockExamples(name, definition); err != nil {
		return BlockDefinition{}, err
	}
	if err := validateBlockCasesFile(files, name); err != nil {
		return BlockDefinition{}, err
	}
	return definition, nil
}

// checkBlockRequiredFiles refuses a block folder that misses one of its four files.
func checkBlockRequiredFiles(files fs.FS, name string) error {
	for _, required := range []string{"block.json", "node.ts", "python.py", "cases.json"} {
		if _, err := fs.Stat(files, path.Join("blocks", name, required)); err != nil {
			return builderrors.NewErrBlockCatalogueInvalid(name, required+" is missing")
		}
	}
	return nil
}

// readBlockDefinitionJSON decodes and checks block.json.
func readBlockDefinitionJSON(files fs.FS, name string) (BlockDefinition, error) {
	content, err := fs.ReadFile(files, path.Join("blocks", name, "block.json"))
	if err != nil {
		return BlockDefinition{}, builderrors.NewErrBlockCatalogueInvalid(name, err.Error())
	}
	var definition BlockDefinition
	if err := json.Unmarshal(content, &definition); err != nil {
		return BlockDefinition{}, builderrors.NewErrBlockCatalogueInvalid(name, "block.json is not valid JSON: "+err.Error())
	}
	if err := checkBlockDefinition(name, definition); err != nil {
		return BlockDefinition{}, err
	}
	return definition, nil
}

// validateBlockExamples checks the default and per-framework example settings.
func validateBlockExamples(name string, definition BlockDefinition) error {
	if problem := blockExampleProblem(definition.ExampleSettings, definition); problem != nil {
		return builderrors.NewErrBlockCatalogueInvalid(name, "example_settings."+problem.Setting+" "+problem.Reason)
	}
	for framework, exampleSettings := range definition.FrameworkExamples {
		if !containsString(blockFrameworkOrder, framework) {
			return builderrors.NewErrBlockCatalogueInvalid(name, "framework_examples names unknown framework "+framework)
		}
		if problem := blockExampleProblem(exampleSettings, definition); problem != nil {
			return builderrors.NewErrBlockCatalogueInvalid(name, "framework_examples."+framework+"."+problem.Setting+" "+problem.Reason)
		}
		if name == "code.custom" {
			if err := CodeCustomLanguageProblem(framework, exampleSettings); err != nil {
				return builderrors.NewErrBlockCatalogueInvalid(name, "framework_examples."+framework+": "+err.Error())
			}
		}
	}
	return nil
}

// blockExampleProblem returns the first schema or safety problem of one example settings tree.
func blockExampleProblem(exampleSettings map[string]any, definition BlockDefinition) *BlockSettingProblem {
	for _, problem := range validateBlockValue(exampleSettings, definition.Settings, "") {
		found := problem
		return &found
	}
	for _, problem := range validateSettingSafety(exampleSettings, "") {
		found := problem
		return &found
	}
	return nil
}

// validateBlockCasesFile reads and checks cases.json.
func validateBlockCasesFile(files fs.FS, name string) error {
	casesContent, err := fs.ReadFile(files, path.Join("blocks", name, "cases.json"))
	if err != nil {
		return builderrors.NewErrBlockCatalogueInvalid(name, "cases.json is missing")
	}
	return validateBlockCases(casesContent, name)
}

// checkBlockDefinition checks the fields every block.json must hold.
func checkBlockDefinition(name string, definition BlockDefinition) error {
	if definition.Block != name {
		return builderrors.NewErrBlockCatalogueInvalid(name, "block.json names block "+definition.Block)
	}
	if !containsString(KnownNodeKindsPublic(), definition.Kind) {
		return builderrors.NewErrBlockCatalogueInvalid(name, "block.json has an unknown kind "+definition.Kind)
	}
	if !containsString([]string{"none", "read", "write", "external_write"}, definition.Effects) {
		return builderrors.NewErrBlockCatalogueInvalid(name, "block.json has an unknown effects value "+definition.Effects)
	}
	if strings.TrimSpace(definition.Says) == "" {
		return builderrors.NewErrBlockCatalogueInvalid(name, "block.json has no says text")
	}
	if len(definition.Writers) == 0 {
		return builderrors.NewErrBlockCatalogueInvalid(name, "block.json lists no writers")
	}
	for _, writer := range definition.Writers {
		if writer != BlockRuntimeNode && writer != BlockRuntimePython && writer != BlockRuntimeN8n {
			return builderrors.NewErrBlockCatalogueInvalid(name, "block.json names unknown writer "+writer)
		}
	}
	return nil
}

// DefaultBlockCatalogue loads the embedded block files.
func DefaultBlockCatalogue() (BlockCatalogue, error) {
	return LoadBlockCatalogue(assets.BlockFiles)
}

// Names returns every block name in byte order.
func (catalogue BlockCatalogue) Names() []string {
	names := make([]string, 0, len(catalogue.byName))
	for name := range catalogue.byName {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Definition returns the block definition and whether it exists.
func (catalogue BlockCatalogue) Definition(blockName string) (BlockDefinition, bool) {
	definition, found := catalogue.byName[blockName]
	return definition, found
}

// ExampleSettingsFor returns the example settings for one framework, falling back to example_settings.
func (catalogue BlockCatalogue) ExampleSettingsFor(blockName string, framework string) map[string]any {
	definition, found := catalogue.byName[blockName]
	if !found {
		return map[string]any{}
	}
	source := definition.ExampleSettings
	if example, hasExample := definition.FrameworkExamples[framework]; hasExample {
		source = example
	}
	copied := map[string]any{}
	for key, value := range source {
		copied[key] = value
	}
	return copied
}

// File returns a block's support file (node.ts, python.py or cases.json).
func (catalogue BlockCatalogue) File(blockName string, fileName string) ([]byte, error) {
	return fs.ReadFile(catalogue.files, path.Join("blocks", blockName, fileName))
}

// SupportingFrameworks returns the frameworks whose writers support a block, in Forge's framework order.
func (catalogue BlockCatalogue) SupportingFrameworks(blockName string) []string {
	definition, found := catalogue.byName[blockName]
	if !found {
		return nil
	}
	allowed := map[string]bool{}
	for _, framework := range blockFrameworkOrder {
		allowed[framework] = true
	}
	if override, hasOverride := blockFrameworkOverrides[blockName]; hasOverride {
		allowed = map[string]bool{}
		for _, framework := range override {
			allowed[framework] = true
		}
	}
	supporting := []string{}
	for _, framework := range blockFrameworkOrder {
		runtime, known := blockFrameworkRuntime(framework)
		if !known || !allowed[framework] || !containsString(definition.Writers, runtime) {
			continue
		}
		supporting = append(supporting, framework)
	}
	return supporting
}

// FrameworkSupports reports whether a framework's writer can build a block.
func (catalogue BlockCatalogue) FrameworkSupports(framework string, blockName string) bool {
	return containsString(catalogue.SupportingFrameworks(blockName), framework)
}

// SupportProblem returns the typed refusal when a block is not supported for a framework.
func (catalogue BlockCatalogue) SupportProblem(framework string, blockName string) error {
	if _, found := catalogue.byName[blockName]; !found {
		return builderrors.NewErrBlockUnknown(blockName, catalogue.Names())
	}
	if catalogue.FrameworkSupports(framework, blockName) {
		return nil
	}
	return builderrors.NewErrBlockNotForFramework(blockName, framework, catalogue.SupportingFrameworks(blockName))
}

// BlocksForFramework returns the block.json definitions whose blocks are ready for a framework, sorted by name.
func (catalogue BlockCatalogue) BlocksForFramework(framework string) []BlockDefinition {
	blocks := []BlockDefinition{}
	for _, name := range catalogue.Names() {
		if !catalogue.FrameworkSupports(framework, name) {
			continue
		}
		definition := catalogue.byName[name]
		definition.ExampleSettings = catalogue.ExampleSettingsFor(name, framework)
		definition.FrameworkExamples = nil
		blocks = append(blocks, definition)
	}
	return blocks
}

// ValidateSettings checks a node's settings against its block schema, then refuses unsafe values.
func (catalogue BlockCatalogue) ValidateSettings(blockName string, settings map[string]any) []BlockSettingProblem {
	definition, found := catalogue.byName[blockName]
	if !found {
		return []BlockSettingProblem{{Setting: "", Reason: fmt.Sprintf("unknown block %q", blockName)}}
	}
	problems := validateBlockValue(settings, definition.Settings, "")
	problems = append(problems, validateSettingSafety(settings, "")...)
	if blockName == blockAgentTask {
		problems = append(problems, agentTaskToolProblems(settings)...)
	}
	if blockName == blockFileWrite {
		problems = append(problems, fileWritePathProblems(settings)...)
	}
	return problems
}

// blockFileWrite is the block that writes a local file.
const blockFileWrite = "file.write"

// fileWritePathProblems refuses a file.write path that is not a literal.
func fileWritePathProblems(settings map[string]any) []BlockSettingProblem {
	pathText, isText := settings["path"].(string)
	if !isText {
		return nil
	}
	if reason := FileWritePathProblem(pathText); reason != "" {
		return []BlockSettingProblem{{Setting: "path", Reason: reason}}
	}
	return nil
}

// FileWritePathProblem returns "" when a file.write path is a literal, else the refusal. A {{ }} binding or an n8n
// expression would let data from an earlier step choose which file is written.
func FileWritePathProblem(pathText string) string {
	if strings.Contains(pathText, "{{") || strings.Contains(pathText, "}}") || strings.HasPrefix(strings.TrimSpace(pathText), "=") {
		return "must be a literal file path; a {{ }} binding or expression is not allowed"
	}
	return ""
}

// validateBlockValue checks one value against a JSON Schema subset (the keywords block schemas use).
func validateBlockValue(value any, schema map[string]any, settingPath string) []BlockSettingProblem {
	if expectedType, hasType := schema["type"].(string); hasType && !valueMatchesType(value, expectedType) {
		return []BlockSettingProblem{{Setting: settingPath, Reason: "must be " + articleForType(expectedType)}}
	}
	problems := validateBlockConstraints(value, schema, settingPath)
	problems = append(problems, validateBlockObject(value, schema, settingPath)...)
	problems = append(problems, validateBlockArray(value, schema, settingPath)...)
	problems = append(problems, validateBlockStringLength(value, schema, settingPath)...)
	return problems
}

// validateBlockConstraints checks enum, pattern and uri format keywords.
func validateBlockConstraints(value any, schema map[string]any, settingPath string) []BlockSettingProblem {
	problems := []BlockSettingProblem{}
	if enumValues, hasEnum := schema["enum"].([]any); hasEnum && !containsValue(enumValues, value) {
		problems = append(problems, BlockSettingProblem{Setting: settingPath, Reason: "must be one of the listed values"})
	}
	if patternText, hasPattern := schema["pattern"].(string); hasPattern {
		if text, isText := value.(string); isText && !regexp.MustCompile(patternText).MatchString(text) {
			problems = append(problems, BlockSettingProblem{Setting: settingPath, Reason: "does not match the required pattern"})
		}
	}
	if formatText, hasFormat := schema["format"].(string); hasFormat && formatText == "uri" {
		if text, isText := value.(string); isText && !isSafeHTTPURL(text) {
			problems = append(problems, BlockSettingProblem{Setting: settingPath, Reason: "must be a public http or https URL (local and private addresses are not allowed)"})
		}
	}
	return problems
}

// validateBlockObject checks required fields, closed objects and nested properties.
func validateBlockObject(value any, schema map[string]any, settingPath string) []BlockSettingProblem {
	object, isObject := value.(map[string]any)
	if !isObject {
		return nil
	}
	problems := validateBlockObjectShape(object, schema, settingPath)
	properties, _ := schema["properties"].(map[string]any)
	additionalAllowedRaw := schema["additionalProperties"]
	additionalClosed := additionalObjectClosed(additionalAllowedRaw)
	for name, child := range object {
		problems = append(problems, validateBlockObjectProperty(name, child, properties, additionalAllowedRaw, additionalClosed, settingPath)...)
	}
	return problems
}

func validateBlockObjectShape(object map[string]any, schema map[string]any, settingPath string) []BlockSettingProblem {
	problems := []BlockSettingProblem{}
	if minimum, hasMinimum := schema["minProperties"].(float64); hasMinimum && float64(len(object)) < minimum {
		problems = append(problems, BlockSettingProblem{Setting: settingPath, Reason: fmt.Sprintf("needs at least %d properties", int(minimum))})
	}
	required, _ := schema["required"].([]any)
	for _, requiredName := range required {
		name, _ := requiredName.(string)
		if _, present := object[name]; !present {
			problems = append(problems, BlockSettingProblem{Setting: joinSettingPath(settingPath, name), Reason: "is required"})
		}
	}
	return problems
}

func additionalObjectClosed(additionalAllowedRaw any) bool {
	additionalBool, isBool := additionalAllowedRaw.(bool)
	return isBool && !additionalBool
}

func validateBlockObjectProperty(name string, child any, properties map[string]any, additionalAllowedRaw any, additionalClosed bool, settingPath string) []BlockSettingProblem {
	childPath := joinSettingPath(settingPath, name)
	childSchema, hasSchema := properties[name].(map[string]any)
	if !hasSchema {
		additionalAllowed, _ := additionalAllowedRaw.(map[string]any)
		if additionalAllowed == nil {
			if additionalClosed {
				return []BlockSettingProblem{{Setting: childPath, Reason: "is not a setting of this block"}}
			}
			return nil
		}
		childSchema = additionalAllowed
	}
	return validateBlockValue(child, childSchema, childPath)
}

// validateBlockArray checks list items and the minimum item count.
func validateBlockArray(value any, schema map[string]any, settingPath string) []BlockSettingProblem {
	items, isArray := value.([]any)
	if !isArray {
		return nil
	}
	problems := []BlockSettingProblem{}
	if minimum, hasMinimum := schema["minItems"].(float64); hasMinimum && float64(len(items)) < minimum {
		problems = append(problems, BlockSettingProblem{Setting: settingPath, Reason: "needs at least one item"})
	}
	if itemSchema, hasItemSchema := schema["items"].(map[string]any); hasItemSchema {
		for index, item := range items {
			problems = append(problems, validateBlockValue(item, itemSchema, fmt.Sprintf("%s[%d]", settingPath, index))...)
		}
	}
	return problems
}

// validateBlockStringLength checks minLength and maxLength and numeric limits.
func validateBlockStringLength(value any, schema map[string]any, settingPath string) []BlockSettingProblem {
	problems := []BlockSettingProblem{}
	if text, isText := value.(string); isText {
		if minimum, ok := schema["minLength"].(float64); ok && float64(len([]rune(text))) < minimum {
			problems = append(problems, BlockSettingProblem{Setting: settingPath, Reason: fmt.Sprintf("must be at least %d characters", int(minimum))})
		}
	}
	if number, isNumber := numberValue(value); isNumber {
		if minimum, ok := schema["minimum"].(float64); ok && number < minimum {
			problems = append(problems, BlockSettingProblem{Setting: settingPath, Reason: fmt.Sprintf("must be at least %v", minimum)})
		}
		if maximum, ok := schema["maximum"].(float64); ok && number > maximum {
			problems = append(problems, BlockSettingProblem{Setting: settingPath, Reason: fmt.Sprintf("must be at most %v", maximum)})
		}
	}
	return problems
}

// validateSettingSafety refuses values that could inject code or reach secrets.
func validateSettingSafety(value any, settingPath string) []BlockSettingProblem {
	switch typed := value.(type) {
	case string:
		return settingStringSafetyProblems(typed, settingPath)
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		problems := []BlockSettingProblem{}
		for _, key := range keys {
			problems = append(problems, validateSettingSafety(typed[key], joinSettingPath(settingPath, key))...)
		}
		return problems
	case []any:
		problems := []BlockSettingProblem{}
		for index, item := range typed {
			problems = append(problems, validateSettingSafety(item, fmt.Sprintf("%s[%d]", settingPath, index))...)
		}
		return problems
	}
	return nil
}

// settingStringSafetyProblems checks one string setting for formulas and unsafe bindings.
func settingStringSafetyProblems(typed string, settingPath string) []BlockSettingProblem {
	if strings.HasPrefix(strings.TrimLeft(typed, " \t\r\n"), "=") {
		return []BlockSettingProblem{{Setting: settingPath, Reason: "must not start with ="}}
	}
	if strings.Contains(typed, "{{") || strings.Contains(typed, "}}") {
		if reason := bindingTextProblem(typed); reason != "" {
			return []BlockSettingProblem{{Setting: settingPath, Reason: reason}}
		}
	}
	return nil
}

// bindingTextProblem returns "" when every {{ ... }} in text is a valid binding, else the reason it is refused.
func bindingTextProblem(text string) string {
	remaining := text
	for {
		openIndex := strings.Index(remaining, "{{")
		closeIndex := strings.Index(remaining, "}}")
		if openIndex < 0 {
			if closeIndex >= 0 {
				return "has an unmatched }}"
			}
			return ""
		}
		if closeIndex < 0 || closeIndex < openIndex {
			return "has an unmatched {{"
		}
		endIndex := strings.Index(remaining[openIndex:], "}}")
		if endIndex < 0 {
			return "has an unmatched {{"
		}
		expression := remaining[openIndex : openIndex+endIndex+2]
		if !bindingExpressionPattern.MatchString(expression) {
			return "may only contain a binding like {{ compose.out.subject }}"
		}
		remaining = remaining[openIndex+endIndex+2:]
	}
}

// BindingTexts returns every valid binding expression inside a setting string, trimmed.
func BindingTexts(text string) []string {
	bindings := []string{}
	remaining := text
	for {
		openIndex := strings.Index(remaining, "{{")
		if openIndex < 0 {
			return bindings
		}
		endIndex := strings.Index(remaining[openIndex:], "}}")
		if endIndex < 0 {
			return bindings
		}
		expression := remaining[openIndex+2 : openIndex+endIndex]
		bindings = append(bindings, strings.TrimSpace(expression))
		remaining = remaining[openIndex+endIndex+2:]
	}
}

// CheckBlockNodeBindings returns setting problems whose binding names an unknown node.
func (catalogue BlockCatalogue) CheckBlockNodeBindings(settings map[string]any, knownNodeIDs map[string]bool) []BlockSettingProblem {
	problems := []BlockSettingProblem{}
	walkSettingStrings(settings, "", func(path string, text string) {
		for _, binding := range BindingTexts(text) {
			nodeName := strings.SplitN(binding, ".", 2)[0]
			if !knownNodeIDs[nodeName] {
				problems = append(problems, BlockSettingProblem{Setting: path, Reason: fmt.Sprintf("binding names unknown node %q", nodeName)})
			}
		}
	})
	return problems
}

// walkSettingStrings visits every string setting with its path.
func walkSettingStrings(value any, settingPath string, visit func(path string, text string)) {
	switch typed := value.(type) {
	case string:
		visit(settingPath, typed)
	case map[string]any:
		keys := make([]string, 0, len(typed))
		for key := range typed {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			walkSettingStrings(typed[key], joinSettingPath(settingPath, key), visit)
		}
	case []any:
		for index, item := range typed {
			walkSettingStrings(item, fmt.Sprintf("%s[%d]", settingPath, index), visit)
		}
	}
}

// valueMatchesType checks the JSON Schema types block schemas use.
func valueMatchesType(value any, expectedType string) bool {
	switch expectedType {
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "integer":
		number, numeric := numberValue(value)
		return numeric && number == float64(int64(number))
	case "number":
		_, numeric := numberValue(value)
		return numeric
	case "null":
		return value == nil
	}
	return true
}

func numberValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case float32:
		return float64(typed), true
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	case json.Number:
		number, err := typed.Float64()
		return number, err == nil
	}
	return 0, false
}

func articleForType(expectedType string) string {
	switch expectedType {
	case "object":
		return "an object"
	case "array":
		return "a list"
	case "integer":
		return "a whole number"
	}
	return "a " + expectedType
}

func containsValue(values []any, wanted any) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func containsString(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

func joinSettingPath(parent string, child string) string {
	if parent == "" {
		return child
	}
	return parent + "." + child
}

func isSafeHTTPURL(text string) bool {
	parsed, err := url.Parse(text)
	if err != nil || parsed.Host == "" || parsed.User != nil {
		return false
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return false
	}
	hostname := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if isLocalHostname(hostname) {
		return false
	}
	if ip := net.ParseIP(hostname); ip != nil {
		return isPublicIP(ip)
	}
	return !isNumericHostname(hostname)
}

// isLocalHostname reports localhost and local-only host names.
func isLocalHostname(hostname string) bool {
	if hostname == "" || hostname == "localhost" || hostname == "ip6-localhost" || hostname == "ip6-loopback" {
		return true
	}
	for _, suffix := range []string{".localhost", ".local", ".localdomain"} {
		if strings.HasSuffix(hostname, suffix) {
			return true
		}
	}
	return false
}

func isNumericHostname(hostname string) bool {
	if hostname == "" {
		return false
	}
	if strings.HasPrefix(hostname, "0x") {
		return true
	}
	for _, character := range hostname {
		if (character < '0' || character > '9') && character != '.' {
			return false
		}
	}
	return true
}

func isPublicIP(ip net.IP) bool {
	if ip4 := ip.To4(); ip4 != nil {
		return isPublicIPv4(ip4)
	}
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsPrivate() || ip.IsMulticast() {
		return false
	}
	return true
}

// isPublicIPv4 reports whether an IPv4 address is outside every local, private and reserved range.
func isPublicIPv4(ip4 net.IP) bool {
	if ip4[0] >= 224 {
		return false
	}
	return !isLocalIPv4(ip4)
}

// isLocalIPv4 reports loopback, links and carrier-grade NAT addresses and private ranges.
func isLocalIPv4(ip4 net.IP) bool {
	if ip4[0] == 0 || ip4[0] == 10 || ip4[0] == 127 {
		return true
	}
	if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
		return true
	}
	return isPrivateIPv4(ip4)
}

// isPrivateIPv4 reports link-local and RFC 1918 private IPv4 ranges.
func isPrivateIPv4(ip4 net.IP) bool {
	if ip4[0] == 169 && ip4[1] == 254 {
		return true
	}
	if ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31 {
		return true
	}
	return ip4[0] == 192 && ip4[1] == 168
}

// KnownNodeKindsPublic returns the node kinds from S05, for block.json kind checks.
func KnownNodeKindsPublic() []string {
	return []string{
		"trigger", "action", "llm", "agent", "transform", "check", "branch", "map", "wait", "human", "store",
	}
}

// validateBlockCases is called with the cases file read by readBlockDefinition's caller.
func validateBlockCases(content []byte, name string) error {
	var document struct {
		Block string `json:"block"`
		Cases []any  `json:"cases"`
	}
	if err := json.Unmarshal(content, &document); err != nil {
		return builderrors.NewErrBlockCatalogueInvalid(name, "cases.json is not valid JSON: "+err.Error())
	}
	if document.Block != name {
		return builderrors.NewErrBlockCatalogueInvalid(name, "cases.json names block "+document.Block)
	}
	if len(document.Cases) == 0 {
		return builderrors.NewErrBlockCatalogueInvalid(name, "cases.json has no cases")
	}
	return nil
}
