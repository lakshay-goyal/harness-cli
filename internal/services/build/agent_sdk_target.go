package build

import (
	"encoding/json"
	"io/fs"
	"sort"
	"strings"
	"text/template"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
)

// AgentSDKTargetName is the name of the Claude Agent SDK compile target.
const AgentSDKTargetName = "agent-sdk"

// agentSDKStepsPerTurnMargin is the one extra turn the SDK needs for the final text-only answer (D07).
const agentSDKStepsPerTurnMargin = 1

// AgentSDKTarget turns a spec whose work is one agent node into a small Claude Agent SDK project.
type AgentSDKTarget struct {
	templateFiles fs.FS
	templates     map[string]*template.Template // template path → parsed template
	templatePaths []string                      // every file to render or copy, in walk (byte) order
	hashSpec      func(*designmodels.WorkflowSpec) (string, error)
}

// AgentSDKTemplateData is what every agent-sdk template may use.
type AgentSDKTemplateData struct {
	SpecIDJSON            string
	SpecHashJSON          string
	VersionJSON           string
	DefinitionJSON        string
	PromptStub            string // the spec prompt, or "Write the prompt for <id> here."
	ConnectorsExampleJSON string
}

// AgentDefinition is written as canonical JSON into src/agent.ts; the field order is the JSON key order.
type AgentDefinition struct {
	ID               string                       `json:"id"`
	SpecID           string                       `json:"spec_id"`
	SpecHash         string                       `json:"spec_hash"`
	Version          string                       `json:"version"`
	Model            string                       `json:"model,omitempty"`
	PromptFile       string                       `json:"prompt_file"`
	BuiltinTools     []string                     `json:"builtin_tools"`
	AllowedTools     []string                     `json:"allowed_tools"`
	SpecTools        []string                     `json:"spec_tools"`
	MCPConnectors    []string                     `json:"mcp_connectors"`
	StepCap          int                          `json:"step_cap"`
	MaxTurns         int                          `json:"max_turns"`
	TimeoutMS        int64                        `json:"timeout_ms,omitempty"`
	Effects          string                       `json:"effects"`
	OutputSchemaName string                       `json:"output_schema_name,omitempty"`
	OutputSchema     map[string]any               `json:"output_schema,omitempty"`
	Inputs           map[string]agentInputBinding `json:"inputs"`
	DataEgress       []string                     `json:"data_egress"`
	Secrets          []string                     `json:"secrets"`
	Covers           []string                     `json:"covers"`
	Trigger          agentTriggerDefinition       `json:"trigger"`
}

// agentTriggerDefinition is the trigger the compiled agent documents.
type agentTriggerDefinition struct {
	Type     string `json:"type"`
	Cron     string `json:"cron,omitempty"`
	Every    string `json:"every,omitempty"`
	TimeZone string `json:"time_zone,omitempty"`
}

// NewAgentSDKTarget builds the agent-sdk target. It parses every .tmpl file under
// assets.AgentSDKProjectTemplateDirectory once; a parse error is ErrRenderingTemplate.
func NewAgentSDKTarget(templateFiles fs.FS, hashSpec func(*designmodels.WorkflowSpec) (string, error)) (CompileTarget, error) {
	target, err := NewAgentSDKTargetValue(templateFiles, hashSpec)
	if err != nil {
		return nil, err
	}
	return target, nil
}

// NewAgentSDKTargetValue builds the target as its concrete type, so the eval runner can share the parsed templates.
func NewAgentSDKTargetValue(templateFiles fs.FS, hashSpec func(*designmodels.WorkflowSpec) (string, error)) (*AgentSDKTarget, error) {
	target := &AgentSDKTarget{templateFiles: templateFiles, templates: map[string]*template.Template{}, templatePaths: []string{}, hashSpec: hashSpec}
	if err := target.discoverTemplates(); err != nil {
		return nil, err
	}
	return target, nil
}

// Name returns "agent-sdk".
func (target *AgentSDKTarget) Name() string {
	return AgentSDKTargetName
}

// Compile writes the Agent SDK project of a spec into out and says what it wrote.
func (target *AgentSDKTarget) Compile(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, out storage.FileStore) (buildmodels.CompileResult, error) {
	// 1. The spec's work must be one agent node, fed by at most one trigger node.
	agentNode, triggerNodeIdentifier, err := findAgentRoot(spec)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 2. Only the edge [trigger, agent] may exist, and the agent may not use fields the target cannot compile.
	if err := checkAgentEdges(spec, agentNode.ID, triggerNodeIdentifier); err != nil {
		return buildmodels.CompileResult{}, err
	}
	if err := checkAgentUnmappableFields(agentNode); err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 3. Hash the spec: the hash goes into agent.ts, package.json and the result.
	specHash, err := target.hashSpec(spec)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 4. Turn the spec into the agent definition; anything the target cannot map stops here, before any write.
	definition, err := buildAgentDefinition(spec, intent, specHash)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 5. Render every output in memory.
	templateData := BuildAgentSDKTemplateData(agentNode, definition)
	renderedFiles, err := target.RenderProject(templateData, agentNode.ID)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 6. Two sources for one output path is an error.
	if err := GuardOneSourcePerOutputPath(renderedFiles); err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 7. Write the outputs in byte order; an existing LLM-owned prompt is kept.
	keptPaths, err := writeAgentSDKOutputs(renderedFiles, out)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 8. Say what was written.
	return buildAgentSDKCompileResult(spec, specHash, renderedFiles, keptPaths, out.RootDirectory()), nil
}

// buildAgentDefinition checks the whole spec and builds the agent definition (R02 to R11).
// It finds the agent root again on purpose: the §4.1 signature carries only the spec, so it must not trust its caller.
func buildAgentDefinition(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, specHash string) (AgentDefinition, error) {
	agentNode, triggerNodeIdentifier, err := findAgentRoot(spec)
	if err != nil {
		return AgentDefinition{}, err
	}
	definition, err := BuildAgentNodeDefinition(spec, agentNode, specHash)
	if err != nil {
		return AgentDefinition{}, err
	}
	definition.Inputs, err = mapAgentInputs(agentNode, triggerNodeIdentifier)
	if err != nil {
		return AgentDefinition{}, err
	}
	definition.Trigger, err = agentTrigger(spec, intent)
	if err != nil {
		return AgentDefinition{}, err
	}
	return definition, nil
}

// BuildAgentNodeDefinition builds the parts of the definition that belong to the agent node alone (R05 to R08, R10).
// The eval runner uses it too, because an eval runs the node outside its workflow.
func BuildAgentNodeDefinition(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, specHash string) (AgentDefinition, error) {
	toolSet, err := mapAgentTools(node)
	if err != nil {
		return AgentDefinition{}, err
	}
	outputSchema, err := agentOutputSchema(spec, node)
	if err != nil {
		return AgentDefinition{}, err
	}
	timeoutMilliseconds, err := agentTimeoutMilliseconds(node)
	if err != nil {
		return AgentDefinition{}, err
	}
	return AgentDefinition{
		ID:               node.ID,
		SpecID:           spec.ID,
		SpecHash:         specHash,
		Version:          specVersionFor(specHash),
		Model:            node.Model,
		PromptFile:       llmPromptFolder + node.ID + LLMPromptFileSuffix,
		BuiltinTools:     toolSet.BuiltinTools,
		AllowedTools:     toolSet.AllowedTools,
		SpecTools:        toolSet.SpecTools,
		MCPConnectors:    toolSet.MCPConnectors,
		StepCap:          node.StepCap,
		MaxTurns:         node.StepCap + agentSDKStepsPerTurnMargin,
		TimeoutMS:        timeoutMilliseconds,
		Effects:          textOrDefault(node.Effects, designmodels.NodeEffectNone),
		OutputSchemaName: strings.TrimSpace(node.Out.Schema),
		OutputSchema:     outputSchema,
		Inputs:           map[string]agentInputBinding{},
		DataEgress:       agentSDKLowerCaseList(node.DataEgress),
		Secrets:          agentSDKTextListOrEmpty(spec.Secrets),
		Covers:           agentSDKTextListOrEmpty(node.Covers),
		Trigger:          agentTriggerDefinition{Type: designmodels.SpecTriggerManual},
	}, nil
}

// agentOutputSchema returns the node's output schema as strict JSON Schema, or nil when the node has none (R08).
func agentOutputSchema(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) (map[string]any, error) {
	schemaName := strings.TrimSpace(node.Out.Schema)
	if schemaName == "" {
		return nil, nil
	}
	schema, exists := spec.Schemas[schemaName]
	if !exists || schema.Type != shared.SchemaTypeObject {
		return nil, builderrors.NewErrCompileSpecUnsupported(node.ID, "out.schema", "agent output schema \""+schemaName+"\" must exist and be an object")
	}
	// Go sorts map keys when it writes JSON, so the schema comes out the same every time.
	encoded, err := json.Marshal(schemaToJSONSchema(schema))
	if err != nil {
		return nil, builderrors.NewErrRenderingTemplate("src/agent.ts", err)
	}
	decoded := map[string]any{}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return nil, builderrors.NewErrRenderingTemplate("src/agent.ts", err)
	}
	return decoded, nil
}

// agentTrigger returns the spec trigger with its time zone (R11).
func agentTrigger(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) (agentTriggerDefinition, error) {
	timeZone, err := triggerTimeZone(spec.Trigger, intent)
	if err != nil {
		return agentTriggerDefinition{}, err
	}
	return agentTriggerDefinition{Type: spec.Trigger.Type, Cron: spec.Trigger.Cron, Every: spec.Trigger.Every, TimeZone: timeZone}, nil
}

// BuildAgentSDKTemplateData turns the definition into the JSON texts and stub text the templates use (R18).
func BuildAgentSDKTemplateData(agentNode designmodels.SpecNode, definition AgentDefinition) AgentSDKTemplateData {
	return AgentSDKTemplateData{
		SpecIDJSON:            shared.JSONText(definition.SpecID),
		SpecHashJSON:          shared.JSONText(definition.SpecHash),
		VersionJSON:           shared.JSONText(definition.Version),
		DefinitionJSON:        shared.JSONText(definition),
		PromptStub:            PromptStubText(agentNode),
		ConnectorsExampleJSON: buildAgentConnectorsExampleJSON(definition.MCPConnectors),
	}
}

// buildAgentConnectorsExampleJSON lists every connector the agent uses, each with an empty command.
func buildAgentConnectorsExampleJSON(connectors []string) string {
	example := typeScriptConnectorsExample{SchemaVersion: 1, Connectors: map[string]typeScriptConnectorStartEntry{}}
	for _, connector := range connectors {
		example.Connectors[connector] = typeScriptConnectorStartEntry{Command: "", Args: []string{}}
	}
	// A fixed struct of strings and lists always encodes, so the error cannot happen; the fallback keeps it handled.
	encoded, err := json.MarshalIndent(example, "", "  ")
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

// discoverTemplates walks the template folder, remembers every file except *.test.ts and parses every .tmpl (R12).
func (target *AgentSDKTarget) discoverTemplates() error {
	templateFolder := assets.AgentSDKProjectTemplateDirectory
	if _, err := fs.Stat(target.templateFiles, templateFolder); err != nil {
		// A template set without the project folder must fail closed, not compile to zero files.
		return builderrors.NewErrRenderingTemplate(templateFolder, err)
	}
	return fs.WalkDir(target.templateFiles, templateFolder, func(templatePath string, entry fs.DirEntry, walkError error) error {
		if walkError != nil {
			return builderrors.NewErrRenderingTemplate(templatePath, walkError)
		}
		if entry.IsDir() || strings.HasSuffix(entry.Name(), runtimeTestFileSuffix) {
			return nil
		}
		target.templatePaths = append(target.templatePaths, templatePath)
		if !strings.HasSuffix(templatePath, templateFileSuffix) {
			return nil
		}
		return target.parseTemplate(templatePath)
	})
}

// parseTemplate parses one .tmpl file with <% %> delimiters.
func (target *AgentSDKTarget) parseTemplate(templatePath string) error {
	content, err := fs.ReadFile(target.templateFiles, templatePath)
	if err != nil {
		return builderrors.NewErrRenderingTemplate(templatePath, err)
	}
	parsed, err := template.New(templatePath).Delims(templateLeftDelimiter, templateRightDelimiter).Option(templateMissingKeyOption).Parse(string(content))
	if err != nil {
		return builderrors.NewErrRenderingTemplate(templatePath, err)
	}
	target.templates[templatePath] = parsed
	return nil
}

// RenderProject renders every template and copies every other file, in memory (R12, R14).
func (target *AgentSDKTarget) RenderProject(data AgentSDKTemplateData, agentIdentifier string) ([]RenderedFile, error) {
	renderedFiles := []RenderedFile{}
	for _, templatePath := range target.templatePaths {
		content, err := target.renderOneFile(templatePath, data)
		if err != nil {
			return nil, err
		}
		outputPath, llmOwned := outputPathFor(templatePath, assets.AgentSDKProjectTemplateDirectory, agentIdentifier)
		renderedFiles = append(renderedFiles, RenderedFile{Path: outputPath, Content: content, LLMOwned: llmOwned, Source: templatePath})
	}
	return renderedFiles, nil
}

// renderOneFile executes a .tmpl file, or returns any other file byte for byte.
func (target *AgentSDKTarget) renderOneFile(templatePath string, data AgentSDKTemplateData) ([]byte, error) {
	parsed, isTemplate := target.templates[templatePath]
	if !isTemplate {
		content, err := fs.ReadFile(target.templateFiles, templatePath)
		if err != nil {
			return nil, builderrors.NewErrRenderingTemplate(templatePath, err)
		}
		return content, nil
	}
	var output strings.Builder
	if err := parsed.Execute(&output, data); err != nil {
		return nil, builderrors.NewErrRenderingTemplate(templatePath, err)
	}
	return []byte(output.String()), nil
}

// writeAgentSDKOutputs writes every output that is not kept, in byte order, and returns the kept LLM-owned paths (R13, R15).
func writeAgentSDKOutputs(renderedFiles []RenderedFile, out storage.FileStore) (map[string]bool, error) {
	keptPaths, err := findKeptFiles(renderedFiles, out)
	if err != nil {
		return nil, err
	}
	if err := WriteRenderedFiles(renderedFiles, keptPaths, out); err != nil {
		return nil, err
	}
	return keptPaths, nil
}

// buildAgentSDKCompileResult lists every output and counts templated and LLM-owned files (R16).
func buildAgentSDKCompileResult(spec *designmodels.WorkflowSpec, specHash string, renderedFiles []RenderedFile, keptPaths map[string]bool, outDirectory string) buildmodels.CompileResult {
	result := buildmodels.CompileResult{
		Target:        AgentSDKTargetName,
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

// agentSDKLowerCaseList returns the texts in lower case, in the same order, never nil.
func agentSDKLowerCaseList(texts []string) []string {
	lowered := []string{}
	for _, text := range texts {
		lowered = append(lowered, strings.ToLower(text))
	}
	return lowered
}

// agentSDKTextListOrEmpty returns the texts, or an empty list (never JSON null).
func agentSDKTextListOrEmpty(texts []string) []string {
	if texts == nil {
		return []string{}
	}
	return texts
}
