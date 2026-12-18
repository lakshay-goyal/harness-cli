package definitions

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/repositories/sharedrepositories"
)

// Template folder and file names.
const (
	templatesFolder        = "templates"
	templateSpecFile       = "spec.yaml"
	templateTagsFile       = "tags.yaml"
	templateSampleFile     = "sample.json"
	templateExpectedFolder = "expected"
	templateExpectedSuffix = ".json"
	templateWrittenByForge = "forge"
)

// TemplateTags is tags.yaml: the words and tags Go uses to match a request to a template (S04 step 1).
type TemplateTags struct {
	SchemaVersion int      `yaml:"schema_version" json:"schema_version"`
	Title         string   `yaml:"title" json:"title"`
	Description   string   `yaml:"description" json:"description"`
	WrittenBy     string   `yaml:"written_by" json:"written_by"`
	Keywords      []string `yaml:"keywords" json:"keywords"`
	Trigger       []string `yaml:"trigger" json:"trigger"`
	Source        []string `yaml:"source" json:"source"`
	Output        []string `yaml:"output" json:"output"`
	Processing    []string `yaml:"processing" json:"processing"`
	Framework     string   `yaml:"framework" json:"framework"`
	Version       string   `yaml:"version" json:"version"`
	BestPractice  []string `yaml:"best_practice,omitempty" json:"best_practice,omitempty"`
	FailureModes  []string `yaml:"failure_modes,omitempty" json:"failure_modes,omitempty"`
}

// TemplateExpectedStep is one step of an expected product.
type TemplateExpectedStep struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Block string `json:"block"`
}

// TemplateExpected is expected/<framework>.json: the one expected product of a template and a framework.
type TemplateExpected struct {
	Framework    string                 `json:"framework"`
	Folder       string                 `json:"folder"`
	StartCommand string                 `json:"start_command"`
	EntryFile    string                 `json:"entry_file"`
	SwitchOn     string                 `json:"switch_on"`
	Accounts     []string               `json:"accounts"`
	Steps        []TemplateExpectedStep `json:"steps"`
}

// WorkflowTemplate is one embedded template folder.
type WorkflowTemplate struct {
	Name      string
	Spec      *designmodels.WorkflowSpec
	Tags      TemplateTags
	Sample    map[string]any
	Expected  map[string]TemplateExpected
	Supported []string
	RawFiles  map[string][]byte
}

// TemplateCatalogue is every embedded template, in name order.
type TemplateCatalogue struct {
	byName map[string]WorkflowTemplate
}

// DefaultTemplateCatalogue loads the embedded Forge templates.
func DefaultTemplateCatalogue() (TemplateCatalogue, error) {
	return LoadTemplateCatalogue(assets.TemplateFiles)
}

// LoadTemplateCatalogue reads templates/<name>/ from files and validates every template.
func LoadTemplateCatalogue(files fs.FS) (TemplateCatalogue, error) {
	catalogue := TemplateCatalogue{byName: map[string]WorkflowTemplate{}}
	entries, err := fs.ReadDir(files, templatesFolder)
	if err != nil {
		return TemplateCatalogue{}, builderrors.NewErrTemplateInvalid("", "cannot read the template folder: "+err.Error())
	}
	blockCatalogue, err := blockCatalogueForTemplates(files)
	if err != nil {
		return TemplateCatalogue{}, err
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		template, err := readWorkflowTemplate(files, name, blockCatalogue)
		if err != nil {
			return TemplateCatalogue{}, err
		}
		catalogue.byName[name] = template
	}
	if len(catalogue.byName) == 0 {
		return TemplateCatalogue{}, builderrors.NewErrTemplateInvalid("", "the template catalogue is empty")
	}
	return catalogue, nil
}

// Names returns every template name in byte order.
func (catalogue TemplateCatalogue) Names() []string {
	names := make([]string, 0, len(catalogue.byName))
	for name := range catalogue.byName {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Template returns one template and whether it exists.
func (catalogue TemplateCatalogue) Template(name string) (WorkflowTemplate, bool) {
	template, found := catalogue.byName[name]
	return template, found
}

// blockCatalogueForTemplates loads blocks from the same test files when they are present, else the embedded blocks.
func blockCatalogueForTemplates(files fs.FS) (BlockCatalogue, error) {
	if _, err := fs.Stat(files, "blocks"); err == nil {
		return LoadBlockCatalogue(files)
	}
	return DefaultBlockCatalogue()
}

// readWorkflowTemplate loads and checks one template folder.
func readWorkflowTemplate(files fs.FS, name string, blockCatalogue BlockCatalogue) (WorkflowTemplate, error) {
	rawFiles := map[string][]byte{}
	read := func(fileName string) ([]byte, error) {
		content, err := fs.ReadFile(files, path.Join(templatesFolder, name, fileName))
		if err != nil {
			return nil, builderrors.NewErrTemplateInvalid(name, fileName+" is missing")
		}
		rawFiles[fileName] = content
		return content, nil
	}
	specContent, tagsContent, sampleContent, err := readTemplateFiles(read)
	if err != nil {
		return WorkflowTemplate{}, err
	}
	spec, err := decodeTemplateSpec(name, specContent, blockCatalogue)
	if err != nil {
		return WorkflowTemplate{}, err
	}
	tags, err := decodeTemplateTags(name, tagsContent)
	if err != nil {
		return WorkflowTemplate{}, err
	}
	sample, err := decodeTemplateSample(name, sampleContent)
	if err != nil {
		return WorkflowTemplate{}, err
	}
	supported := supportedFrameworksOfTemplate(spec, blockCatalogue)
	expected, err := readTemplateExpected(files, name, spec, supported)
	if err != nil {
		return WorkflowTemplate{}, err
	}
	if err := checkTemplateProducts(name, spec, supported, blockCatalogue); err != nil {
		return WorkflowTemplate{}, err
	}
	return WorkflowTemplate{Name: name, Spec: spec, Tags: tags, Sample: sample, Expected: expected, Supported: supported, RawFiles: rawFiles}, nil
}

func readTemplateFiles(read func(fileName string) ([]byte, error)) ([]byte, []byte, []byte, error) {
	specContent, err := read(templateSpecFile)
	if err != nil {
		return nil, nil, nil, err
	}
	tagsContent, err := read(templateTagsFile)
	if err != nil {
		return nil, nil, nil, err
	}
	sampleContent, err := read(templateSampleFile)
	if err != nil {
		return nil, nil, nil, err
	}
	return specContent, tagsContent, sampleContent, nil
}

func decodeTemplateSpec(name string, content []byte, blockCatalogue BlockCatalogue) (*designmodels.WorkflowSpec, error) {
	spec := &designmodels.WorkflowSpec{}
	if err := sharedrepositories.DecodeYAMLStrict(content, spec); err != nil {
		return nil, builderrors.NewErrTemplateInvalid(name, "spec.yaml is not valid YAML: "+err.Error())
	}
	if err := validateTemplateSpec(name, spec, blockCatalogue); err != nil {
		return nil, err
	}
	return spec, nil
}

func decodeTemplateTags(name string, content []byte) (TemplateTags, error) {
	var tags TemplateTags
	if err := sharedrepositories.DecodeYAMLStrict(content, &tags); err != nil {
		return tags, builderrors.NewErrTemplateInvalid(name, "tags.yaml is not valid YAML: "+err.Error())
	}
	if err := validateTemplateTags(name, tags); err != nil {
		return tags, err
	}
	return tags, nil
}

func decodeTemplateSample(name string, content []byte) (map[string]any, error) {
	sample := map[string]any{}
	if err := json.Unmarshal(content, &sample); err != nil || len(sample) == 0 {
		return nil, builderrors.NewErrTemplateInvalid(name, "sample.json must be a non-empty JSON object")
	}
	return sample, nil
}

func checkTemplateProducts(name string, spec *designmodels.WorkflowSpec, supported []string, blockCatalogue BlockCatalogue) error {
	for _, framework := range supported {
		problems := BlockProblemsWithCatalogue(spec, framework, blockCatalogue, nil)
		if len(problems) > 0 {
			return builderrors.NewErrTemplateInvalid(name, "the "+framework+" product has a problem: "+problems[0].Refusal.Error())
		}
	}
	return nil
}

// validateTemplateSpec checks that a template spec is blocks only and names a real block on every node.
func validateTemplateSpec(name string, spec *designmodels.WorkflowSpec, blockCatalogue BlockCatalogue) error {
	if err := validateTemplateSpecHeader(name, spec); err != nil {
		return err
	}
	for _, node := range spec.Nodes {
		if err := validateTemplateNode(name, node, blockCatalogue); err != nil {
			return err
		}
	}
	return nil
}

func validateTemplateSpecHeader(name string, spec *designmodels.WorkflowSpec) error {
	if spec == nil || len(spec.Nodes) == 0 {
		return builderrors.NewErrTemplateInvalid(name, "spec.yaml has no nodes")
	}
	if spec.ID != name {
		return builderrors.NewErrTemplateInvalid(name, "spec.yaml id is "+spec.ID+", not the template name")
	}
	if spec.Target != nil {
		return builderrors.NewErrTemplateInvalid(name, "spec.yaml must not name a framework target; one template serves every framework")
	}
	if strings.TrimSpace(spec.Trigger.Type) == "" {
		return builderrors.NewErrTemplateInvalid(name, "spec.yaml has no trigger")
	}
	return nil
}

func validateTemplateNode(name string, node designmodels.SpecNode, blockCatalogue BlockCatalogue) error {
	if strings.TrimSpace(node.Block) == "" {
		return builderrors.NewErrTemplateInvalid(name, "node "+node.ID+" has no block; templates are blocks only")
	}
	definition, found := blockCatalogue.Definition(node.Block)
	if !found {
		return builderrors.NewErrTemplateInvalid(name, "node "+node.ID+" names unknown block "+node.Block)
	}
	if err := validateTemplateNodeAgainstBlock(name, node, definition); err != nil {
		return err
	}
	if len(node.Settings) == 0 {
		return builderrors.NewErrTemplateInvalid(name, "node "+node.ID+" has empty settings")
	}
	if carriesFrameworkOrBodyParts(node) {
		return builderrors.NewErrTemplateInvalid(name, "node "+node.ID+" carries framework or body parts; templates are blocks only")
	}
	if settingPath := templatePlaceholderSetting(node.Settings, ""); settingPath != "" {
		return builderrors.NewErrTemplateInvalid(name, "node "+node.ID+" setting "+settingPath+" is a placeholder")
	}
	return nil
}

func validateTemplateNodeAgainstBlock(name string, node designmodels.SpecNode, definition BlockDefinition) error {
	if node.Kind != definition.Kind {
		return builderrors.NewErrTemplateInvalid(name, "node "+node.ID+" kind "+node.Kind+" does not match block "+node.Block)
	}
	if node.Effects != "" && node.Effects != definition.Effects {
		return builderrors.NewErrTemplateInvalid(name, "node "+node.ID+" effects "+node.Effects+" do not match block "+node.Block)
	}
	return nil
}

func carriesFrameworkOrBodyParts(node designmodels.SpecNode) bool {
	return node.Uses != "" || node.Prompt != "" || node.Human != nil || node.Role != "" || node.Goal != "" || node.Backstory != "" || node.Verify.Evals != ""
}

// templatePlaceholderSetting returns the first settings path whose text is a placeholder, or "".
func templatePlaceholderSetting(value any, settingPath string) string {
	switch typed := value.(type) {
	case string:
		return placeholderPathOfString(typed, settingPath)
	case map[string]any:
		return placeholderPathInMap(typed, settingPath)
	case []any:
		return placeholderPathInList(typed, settingPath)
	}
	return ""
}

func placeholderPathOfString(value string, settingPath string) string {
	if !IsPlaceholderText(value) {
		return ""
	}
	if settingPath == "" {
		return "settings"
	}
	return settingPath
}

func placeholderPathInMap(values map[string]any, settingPath string) string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if found := templatePlaceholderSetting(values[key], joinSettingPath(settingPath, key)); found != "" {
			return found
		}
	}
	return ""
}

func placeholderPathInList(values []any, settingPath string) string {
	for index, item := range values {
		childPath := fmt.Sprintf("%s[%d]", settingPath, index)
		if found := templatePlaceholderSetting(item, childPath); found != "" {
			return found
		}
	}
	return ""
}

// validateTemplateTags checks tags.yaml.
func validateTemplateTags(name string, tags TemplateTags) error {
	if tags.SchemaVersion != 1 {
		return builderrors.NewErrTemplateInvalid(name, "tags.yaml schema_version must be 1")
	}
	if strings.TrimSpace(tags.Title) == "" || strings.TrimSpace(tags.Description) == "" {
		return builderrors.NewErrTemplateInvalid(name, "tags.yaml needs a title and description")
	}
	if tags.WrittenBy != templateWrittenByForge {
		return builderrors.NewErrTemplateInvalid(name, "tags.yaml must say written_by: forge")
	}
	if len(tags.Keywords) == 0 || strings.TrimSpace(tags.Framework) == "" || strings.TrimSpace(tags.Version) == "" {
		return builderrors.NewErrTemplateInvalid(name, "tags.yaml needs keywords, framework and version")
	}
	return nil
}

// supportedFrameworksOfTemplate returns frameworks whose writers support every block of the template, in FrameworkOptions order.
func supportedFrameworksOfTemplate(spec *designmodels.WorkflowSpec, blockCatalogue BlockCatalogue) []string {
	supported := []string{}
	for _, framework := range intakemodels.FrameworkOptions() {
		allSupported := true
		for _, node := range spec.Nodes {
			if !blockCatalogue.FrameworkSupports(framework, node.Block) {
				allSupported = false
				break
			}
		}
		if allSupported {
			supported = append(supported, framework)
		}
	}
	return supported
}

// readTemplateExpected reads and validates expected/<framework>.json, one per supported framework.
func readTemplateExpected(files fs.FS, name string, spec *designmodels.WorkflowSpec, supported []string) (map[string]TemplateExpected, error) {
	expectedFolder := path.Join(templatesFolder, name, templateExpectedFolder)
	entries, err := fs.ReadDir(files, expectedFolder)
	if err != nil {
		return nil, builderrors.NewErrTemplateInvalid(name, "expected product folder is missing")
	}
	supportedSet := map[string]bool{}
	for _, framework := range supported {
		supportedSet[framework] = true
	}
	expected := map[string]TemplateExpected{}
	for _, entry := range entries {
		framework, isProduct := expectedFrameworkOfEntry(entry)
		if !isProduct {
			continue
		}
		if !supportedSet[framework] {
			return nil, builderrors.NewErrTemplateInvalid(name, "expected product names unsupported framework "+framework)
		}
		if _, duplicate := expected[framework]; duplicate {
			return nil, builderrors.NewErrTemplateInvalid(name, "expected product for "+framework+" is listed twice")
		}
		product, err := readExpectedProduct(files, expectedFolder, name, framework, spec)
		if err != nil {
			return nil, err
		}
		expected[framework] = product
	}
	if err := requireExpectedProducts(name, expected, supported); err != nil {
		return nil, err
	}
	return expected, nil
}

func expectedFrameworkOfEntry(entry fs.DirEntry) (string, bool) {
	if entry.IsDir() || !strings.HasSuffix(entry.Name(), templateExpectedSuffix) {
		return "", false
	}
	return strings.TrimSuffix(entry.Name(), templateExpectedSuffix), true
}

func readExpectedProduct(files fs.FS, expectedFolder string, name string, framework string, spec *designmodels.WorkflowSpec) (TemplateExpected, error) {
	content, err := fs.ReadFile(files, path.Join(expectedFolder, framework+templateExpectedSuffix))
	if err != nil {
		return TemplateExpected{}, builderrors.NewErrTemplateInvalid(name, "cannot read expected product for "+framework)
	}
	product := TemplateExpected{}
	if err := json.Unmarshal(content, &product); err != nil {
		return TemplateExpected{}, builderrors.NewErrTemplateInvalid(name, "expected product for "+framework+" is not valid JSON: "+err.Error())
	}
	if err := validateTemplateExpected(name, framework, product, spec); err != nil {
		return TemplateExpected{}, err
	}
	return product, nil
}

func requireExpectedProducts(name string, expected map[string]TemplateExpected, supported []string) error {
	for _, framework := range supported {
		if _, found := expected[framework]; !found {
			return builderrors.NewErrTemplateInvalid(name, "expected product for "+framework+" is missing")
		}
	}
	return nil
}

// validateTemplateExpected checks one expected product file against the spec.
func validateTemplateExpected(name string, framework string, product TemplateExpected, spec *designmodels.WorkflowSpec) error {
	if product.Framework != framework {
		return builderrors.NewErrTemplateInvalid(name, "expected product names framework "+product.Framework+", not "+framework)
	}
	if strings.TrimSpace(product.Folder) == "" || strings.TrimSpace(product.StartCommand) == "" || strings.TrimSpace(product.EntryFile) == "" || strings.TrimSpace(product.SwitchOn) == "" {
		return builderrors.NewErrTemplateInvalid(name, "expected product for "+framework+" misses a folder, start command, entry file or switch-on step")
	}
	if err := validateExpectedSteps(name, framework, product.Steps, spec.Nodes); err != nil {
		return err
	}
	return validateExpectedAccounts(name, framework, product.Accounts)
}

func validateExpectedSteps(name string, framework string, steps []TemplateExpectedStep, nodes []designmodels.SpecNode) error {
	if len(steps) != len(nodes) {
		return builderrors.NewErrTemplateInvalid(name, "expected product for "+framework+" lists a different number of steps")
	}
	for index, step := range steps {
		node := nodes[index]
		if step.ID != node.ID || step.Kind != node.Kind || step.Block != node.Block {
			return builderrors.NewErrTemplateInvalid(name, "expected product for "+framework+" step "+step.ID+" does not match the spec")
		}
	}
	return nil
}

func validateExpectedAccounts(name string, framework string, accounts []string) error {
	for _, account := range accounts {
		if IsSecretValue(account) {
			return builderrors.NewErrTemplateInvalid(name, "expected product for "+framework+" holds a secret value")
		}
	}
	return nil
}
