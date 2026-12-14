package build

import (
	"encoding/json"
	"errors"
	"io/fs"
	"sort"
	"strings"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
)

// specVersionPrefix and specVersionHashLength build a workflow version before S56 versions exist: spec-<12 hex>.
const (
	specVersionPrefix     = "spec-"
	specVersionHashLength = 12
)

// typeScriptCompileTarget turns a workflow spec into a TypeScript project that Node runs with type stripping.
type typeScriptCompileTarget struct {
	renderer     *TemplateRenderer
	runtimeFiles []RenderedFile
	hashSpec     func(*designmodels.WorkflowSpec) (string, error)
}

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

// NewTypeScriptTarget parses every template and reads the runtime once, so a broken template fails at startup.
func NewTypeScriptTarget(templateFiles fs.FS, runtimeFiles fs.FS, hashSpec func(*designmodels.WorkflowSpec) (string, error)) (CompileTarget, error) {
	renderer, err := NewTemplateRenderer(templateFiles)
	if err != nil {
		return nil, err
	}
	copiedRuntimeFiles, err := CopyRuntimeFiles(runtimeFiles, assets.TypeScriptRuntimeDirectory)
	if err != nil {
		return nil, err
	}
	return &typeScriptCompileTarget{renderer: renderer, runtimeFiles: copiedRuntimeFiles, hashSpec: hashSpec}, nil
}

// Name returns "typescript".
func (target *typeScriptCompileTarget) Name() string {
	return buildmodels.CompileTargetTypeScript
}

// Compile writes the TypeScript project of a spec into out and says what it wrote.
func (target *typeScriptCompileTarget) Compile(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, out storage.FileStore) (buildmodels.CompileResult, error) {
	// 1. Hash the spec: the hash goes into package.json, workflow.ts and the result.
	specHash, err := target.hashSpec(spec)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 2. Put the nodes in run order (Kahn's method over the edges, ties by spec order).
	orderedNodes, err := orderNodes(spec)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 3. Turn the spec into template data; anything the target cannot map stops here, before any write.
	projectData, nodeDataByID, err := buildProjectTemplateData(spec, intent, specHash, orderedNodes)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 4. Render every output in memory: project templates, each node's templates (spec order), the runtime.
	renderedFiles, err := target.renderEveryFile(spec, projectData, nodeDataByID)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 5. Two sources for one output path is an error.
	if err := GuardOneSourcePerOutputPath(renderedFiles); err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 6. LLM-owned files that already exist are kept, so a recompile never erases what forge build wrote.
	keptPaths, err := findKeptFiles(renderedFiles, out)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 7. Write every other file, in byte order of path.
	if err := WriteRenderedFiles(renderedFiles, keptPaths, out); err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 8. Say what was written.
	return buildCompileResult(spec, specHash, renderedFiles, keptPaths, out.RootDirectory()), nil
}

// buildProjectTemplateData checks every spec part the target maps and builds the project and node template data.
func buildProjectTemplateData(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, specHash string, orderedNodes []designmodels.SpecNode) (ProjectTemplateData, map[string]NodeTemplateData, error) {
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
	connectorsExampleJSON, err := buildConnectorsExampleJSON(spec)
	if err != nil {
		return ProjectTemplateData{}, nil, err
	}
	projectData := ProjectTemplateData{
		SpecID:                spec.ID,
		SpecIDJSON:            shared.JSONText(spec.ID),
		SpecHash:              specHash,
		SpecHashJSON:          shared.JSONText(specHash),
		Version:               specVersionFor(specHash),
		VersionJSON:           shared.JSONText(specVersionFor(specHash)),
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
			HasBody:        nodeKindHasBody(node.Kind),
		}
	}
	return nodeDataByID, nil
}

// renderEveryFile renders the project templates, each node's templates in spec order, then the runtime copies.
func (target *typeScriptCompileTarget) renderEveryFile(spec *designmodels.WorkflowSpec, projectData ProjectTemplateData, nodeDataByID map[string]NodeTemplateData) ([]RenderedFile, error) {
	renderedFiles, err := target.renderer.RenderProject(projectData)
	if err != nil {
		return nil, err
	}
	for _, node := range spec.Nodes {
		nodeFiles, err := target.renderer.RenderNode(node.Kind, nodeDataByID[node.ID])
		if err != nil {
			return nil, err
		}
		renderedFiles = append(renderedFiles, nodeFiles...)
	}
	return append(renderedFiles, target.runtimeFiles...), nil
}

// GuardOneSourcePerOutputPath returns ErrRenderingTemplate naming the second source of any output path.
func GuardOneSourcePerOutputPath(renderedFiles []RenderedFile) error {
	firstSourceByPath := map[string]string{}
	for _, file := range renderedFiles {
		firstSource, alreadyWritten := firstSourceByPath[file.Path]
		if alreadyWritten {
			return builderrors.NewErrRenderingTemplate(file.Source, errors.New("output "+file.Path+" also comes from "+firstSource))
		}
		firstSourceByPath[file.Path] = file.Source
	}
	return nil
}

// findKeptFiles returns the LLM-owned outputs that already exist in the store. When the store cannot say,
// the compile stops: an existing stub is never assumed absent.
func findKeptFiles(renderedFiles []RenderedFile, out storage.FileStore) (map[string]bool, error) {
	keptPaths := map[string]bool{}
	for _, file := range renderedFiles {
		if !file.LLMOwned {
			continue
		}
		exists, err := out.FileExists(file.Path)
		if err != nil {
			return nil, builderrors.NewErrWritingCompiledProject(file.Path, err)
		}
		if exists {
			keptPaths[file.Path] = true
		}
	}
	return keptPaths, nil
}

// WriteRenderedFiles writes every output that is not kept, in byte order of path, each one atomically.
func WriteRenderedFiles(renderedFiles []RenderedFile, keptPaths map[string]bool, out storage.FileStore) error {
	sortedFiles := append([]RenderedFile{}, renderedFiles...)
	sort.Slice(sortedFiles, func(left int, right int) bool { return sortedFiles[left].Path < sortedFiles[right].Path })
	for _, file := range sortedFiles {
		if keptPaths[file.Path] {
			continue
		}
		if err := out.WriteFile(file.Path, file.Content); err != nil {
			return builderrors.NewErrWritingCompiledProject(file.Path, err)
		}
	}
	return nil
}

// buildCompileResult lists every output and counts templated and LLM-owned files.
func buildCompileResult(spec *designmodels.WorkflowSpec, specHash string, renderedFiles []RenderedFile, keptPaths map[string]bool, outDirectory string) buildmodels.CompileResult {
	result := buildmodels.CompileResult{
		Target:        buildmodels.CompileTargetTypeScript,
		OutDirectory:  outDirectory,
		Files:         []string{},
		LLMOwnedFiles: []string{},
		KeptFiles:     []string{},
		SpecHash:      specHash,
		SpecID:        spec.ID,
		NodeCount:     len(spec.Nodes),
	}
	for _, file := range renderedFiles {
		result.Files = append(result.Files, file.Path)
		if !file.LLMOwned {
			result.TemplatedFiles++
			continue
		}
		result.LLMFiles++
		result.LLMOwnedFiles = append(result.LLMOwnedFiles, file.Path)
		if keptPaths[file.Path] {
			result.KeptFiles = append(result.KeptFiles, file.Path)
		}
	}
	sort.Strings(result.Files)
	sort.Strings(result.LLMOwnedFiles)
	sort.Strings(result.KeptFiles)
	return result
}

// specVersionFor returns "spec-" plus the first 12 characters of the spec hash.
func specVersionFor(specHash string) string {
	if len(specHash) < specVersionHashLength {
		return specVersionPrefix + specHash
	}
	return specVersionPrefix + specHash[:specVersionHashLength]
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

// typeScriptConnectorsExample is connectors.example.json.
type typeScriptConnectorsExample struct {
	SchemaVersion int                                      `json:"schema_version"`
	Connectors    map[string]typeScriptConnectorStartEntry `json:"connectors"`
}

// typeScriptConnectorStartEntry says how to start one MCP server; the example leaves both fields empty.
type typeScriptConnectorStartEntry struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

// buildConnectorsExampleJSON lists every connector the spec uses, each with an empty command, as indented JSON.
func buildConnectorsExampleJSON(spec *designmodels.WorkflowSpec) (string, error) {
	example := typeScriptConnectorsExample{SchemaVersion: 1, Connectors: map[string]typeScriptConnectorStartEntry{}}
	for _, node := range spec.Nodes {
		if strings.TrimSpace(node.Uses) == "" {
			continue
		}
		// buildEveryNodeTemplateData has already refused a bad uses; the check stays so no error is ignored.
		connector, _, err := parseUses(node)
		if err != nil {
			return "", err
		}
		example.Connectors[connector] = typeScriptConnectorStartEntry{Command: "", Args: []string{}}
	}
	encoded, err := json.MarshalIndent(example, "", "  ")
	if err != nil {
		return "", builderrors.NewErrRenderingTemplate("connectors.example.json", err)
	}
	return string(encoded), nil
}
