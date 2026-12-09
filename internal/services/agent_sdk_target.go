package services

import (
	"encoding/json"
	"io/fs"
	"sort"
	"strings"
	"text/template"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models"
	"harness_cli/internal/storage"
)

// AgentSDKTargetName is the name of the Claude Agent SDK compile target.
const AgentSDKTargetName = "agent-sdk"

// agentSDKStepsPerTurnMargin is the one extra turn the SDK needs for the final text-only answer (D07).
const agentSDKStepsPerTurnMargin = 1

// agentSDKTarget turns a spec whose work is one agent node into a small Claude Agent SDK project.
type agentSDKTarget struct {
	templateFiles fs.FS
	templates     map[string]*template.Template // template path → parsed template
	templatePaths []string                      // every file to render or copy, in walk (byte) order
	hashSpec      func(*models.WorkflowSpec) (string, error)
}

// agentSDKTemplateData is what every agent-sdk template may use.
type agentSDKTemplateData struct {
	SpecIDJSON            string
	SpecHashJSON          string
	VersionJSON           string
	DefinitionJSON        string
	PromptStub            string // the spec prompt, or "Write the prompt for <id> here."
	ConnectorsExampleJSON string
}

// agentDefinition is written as canonical JSON into src/agent.ts; the field order is the JSON key order.
type agentDefinition struct {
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
func NewAgentSDKTarget(templateFiles fs.FS, hashSpec func(*models.WorkflowSpec) (string, error)) (CompileTarget, error) {
	target, err := newAgentSDKTargetValue(templateFiles, hashSpec)
	if err != nil {
		return nil, err
	}
	return target, nil
}

// newAgentSDKTargetValue builds the target as its concrete type, so the eval runner can share the parsed templates.
func newAgentSDKTargetValue(templateFiles fs.FS, hashSpec func(*models.WorkflowSpec) (string, error)) (*agentSDKTarget, error) {
	target := &agentSDKTarget{templateFiles: templateFiles, templates: map[string]*template.Template{}, templatePaths: []string{}, hashSpec: hashSpec}
	if err := target.discoverTemplates(); err != nil {
		return nil, err
	}
	return target, nil
}

// Name returns "agent-sdk".
func (target *agentSDKTarget) Name() string {
	return AgentSDKTargetName
}

// Compile writes the Agent SDK project of a spec into out and says what it wrote.
func (target *agentSDKTarget) Compile(spec *models.WorkflowSpec, intent *models.IntentContract, out storage.FileStore) (models.CompileResult, error) {
	// 1. The spec's work must be one agent node, fed by at most one trigger node.
	agentNode, triggerNodeIdentifier, err := findAgentRoot(spec)
	if err != nil {
		return models.CompileResult{}, err
	}
	// 2. Only the edge [trigger, agent] may exist, and the agent may not use fields the target cannot compile.
	if err := checkAgentEdges(spec, agentNode.ID, triggerNodeIdentifier); err != nil {
		return models.CompileResult{}, err
	}
	if err := checkAgentUnmappableFields(agentNode); err != nil {
		return models.CompileResult{}, err
	}
	// 3. Hash the spec: the hash goes into agent.ts, package.json and the result.
	specHash, err := target.hashSpec(spec)
	if err != nil {
		return models.CompileResult{}, err
	}
	// 4. Turn the spec into the agent definition; anything the target cannot map stops here, before any write.
	definition, err := buildAgentDefinition(spec, intent, specHash)
	if err != nil {
		return models.CompileResult{}, err
	}
	// 5. Render every output in memory.
	templateData := buildAgentSDKTemplateData(agentNode, definition)
	renderedFiles, err := target.renderProject(templateData, agentNode.ID)
	if err != nil {
		return models.CompileResult{}, err
	}
	// 6. Two sources for one output path is an error.
	if err := guardOneSourcePerOutputPath(renderedFiles); err != nil {
		return models.CompileResult{}, err
	}
	// 7. Write the outputs in byte order; an existing LLM-owned prompt is kept.
	keptPaths, err := writeAgentSDKOutputs(renderedFiles, out)
	if err != nil {
		return models.CompileResult{}, err
	}
	// 8. Say what was written.
	return buildAgentSDKCompileResult(spec, specHash, renderedFiles, keptPaths, out.RootDirectory()), nil
}

// buildAgentDefinition checks the whole spec and builds the agent definition (R02 to R11).
// It finds the agent root again on purpose: the §4.1 signature carries only the spec, so it must not trust its caller.
func buildAgentDefinition(spec *models.WorkflowSpec, intent *models.IntentContract, specHash string) (agentDefinition, error) {
	agentNode, triggerNodeIdentifier, err := findAgentRoot(spec)
	if err != nil {
		return agentDefinition{}, err
	}
	definition, err := buildAgentNodeDefinition(spec, agentNode, specHash)
	if err != nil {
		return agentDefinition{}, err
	}
	definition.Inputs, err = mapAgentInputs(agentNode, triggerNodeIdentifier)
	if err != nil {
		return agentDefinition{}, err
	}
	definition.Trigger, err = agentTrigger(spec, intent)
	if err != nil {
		return agentDefinition{}, err
	}
	return definition, nil
}

// buildAgentNodeDefinition builds the parts of the definition that belong to the agent node alone (R05 to R08, R10).
// The eval runner uses it too, because an eval runs the node outside its workflow.
func buildAgentNodeDefinition(spec *models.WorkflowSpec, node models.SpecNode, specHash string) (agentDefinition, error) {
	toolSet, err := mapAgentTools(node)
	if err != nil {
		return agentDefinition{}, err
	}
	outputSchema, err := agentOutputSchema(spec, node)
	if err != nil {
		return agentDefinition{}, err
	}
	timeoutMilliseconds, err := agentTimeoutMilliseconds(node)
	if err != nil {
		return agentDefinition{}, err
	}
	return agentDefinition{
		ID:               node.ID,
		SpecID:           spec.ID,
		SpecHash:         specHash,
		Version:          specVersionFor(specHash),
		Model:            node.Model,
		PromptFile:       llmPromptFolder + node.ID + llmPromptFileSuffix,
		BuiltinTools:     toolSet.BuiltinTools,
		AllowedTools:     toolSet.AllowedTools,
		SpecTools:        toolSet.SpecTools,
		MCPConnectors:    toolSet.MCPConnectors,
		StepCap:          node.StepCap,
		MaxTurns:         node.StepCap + agentSDKStepsPerTurnMargin,
		TimeoutMS:        timeoutMilliseconds,
		Effects:          textOrDefault(node.Effects, models.NodeEffectNone),
		OutputSchemaName: strings.TrimSpace(node.Out.Schema),
		OutputSchema:     outputSchema,
		Inputs:           map[string]agentInputBinding{},
		DataEgress:       agentSDKLowerCaseList(node.DataEgress),
		Secrets:          agentSDKTextListOrEmpty(spec.Secrets),
		Covers:           agentSDKTextListOrEmpty(node.Covers),
		Trigger:          agentTriggerDefinition{Type: models.SpecTriggerManual},
	}, nil
}

// agentOutputSchema returns the node's output schema as strict JSON Schema, or nil when the node has none (R08).
func agentOutputSchema(spec *models.WorkflowSpec, node models.SpecNode) (map[string]any, error) {
	schemaName := strings.TrimSpace(node.Out.Schema)
	if schemaName == "" {
		return nil, nil
	}
	schema, exists := spec.Schemas[schemaName]
	if !exists || schema.Type != schemaTypeObject {
		return nil, apperrors.NewErrCompileSpecUnsupported(node.ID, "out.schema", "agent output schema \""+schemaName+"\" must exist and be an object")
	}
	// Go sorts map keys when it writes JSON, so the schema comes out the same every time.
	encoded, err := json.Marshal(schemaToJSONSchema(schema))
	if err != nil {
		return nil, apperrors.NewErrRenderingTemplate("src/agent.ts", err)
	}
	decoded := map[string]any{}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return nil, apperrors.NewErrRenderingTemplate("src/agent.ts", err)
	}
	return decoded, nil
}

// agentTrigger returns the spec trigger with its time zone (R11).
func agentTrigger(spec *models.WorkflowSpec, intent *models.IntentContract) (agentTriggerDefinition, error) {
	timeZone, err := triggerTimeZone(spec.Trigger, intent)
	if err != nil {
		return agentTriggerDefinition{}, err
	}
	return agentTriggerDefinition{Type: spec.Trigger.Type, Cron: spec.Trigger.Cron, Every: spec.Trigger.Every, TimeZone: timeZone}, nil
}

// buildAgentSDKTemplateData turns the definition into the JSON texts and stub text the templates use (R18).
func buildAgentSDKTemplateData(agentNode models.SpecNode, definition agentDefinition) agentSDKTemplateData {
	return agentSDKTemplateData{
		SpecIDJSON:            jsonText(definition.SpecID),
		SpecHashJSON:          jsonText(definition.SpecHash),
		VersionJSON:           jsonText(definition.Version),
		DefinitionJSON:        jsonText(definition),
		PromptStub:            promptStubText(agentNode),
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
func (target *agentSDKTarget) discoverTemplates() error {
	templateFolder := assets.AgentSDKProjectTemplateDirectory
	if _, err := fs.Stat(target.templateFiles, templateFolder); err != nil {
		// A template set without the project folder must fail closed, not compile to zero files.
		return apperrors.NewErrRenderingTemplate(templateFolder, err)
	}
	return fs.WalkDir(target.templateFiles, templateFolder, func(templatePath string, entry fs.DirEntry, walkError error) error {
		if walkError != nil {
			return apperrors.NewErrRenderingTemplate(templatePath, walkError)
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
func (target *agentSDKTarget) parseTemplate(templatePath string) error {
	content, err := fs.ReadFile(target.templateFiles, templatePath)
	if err != nil {
		return apperrors.NewErrRenderingTemplate(templatePath, err)
	}
	parsed, err := template.New(templatePath).Delims(templateLeftDelimiter, templateRightDelimiter).Option(templateMissingKeyOption).Parse(string(content))
	if err != nil {
		return apperrors.NewErrRenderingTemplate(templatePath, err)
	}
	target.templates[templatePath] = parsed
	return nil
}

// renderProject renders every template and copies every other file, in memory (R12, R14).
func (target *agentSDKTarget) renderProject(data agentSDKTemplateData, agentIdentifier string) ([]renderedFile, error) {
	renderedFiles := []renderedFile{}
	for _, templatePath := range target.templatePaths {
		content, err := target.renderOneFile(templatePath, data)
		if err != nil {
			return nil, err
		}
		outputPath, llmOwned := outputPathFor(templatePath, assets.AgentSDKProjectTemplateDirectory, agentIdentifier)
		renderedFiles = append(renderedFiles, renderedFile{Path: outputPath, Content: content, LLMOwned: llmOwned, Source: templatePath})
	}
	return renderedFiles, nil
}

// renderOneFile executes a .tmpl file, or returns any other file byte for byte.
func (target *agentSDKTarget) renderOneFile(templatePath string, data agentSDKTemplateData) ([]byte, error) {
	parsed, isTemplate := target.templates[templatePath]
	if !isTemplate {
		content, err := fs.ReadFile(target.templateFiles, templatePath)
		if err != nil {
			return nil, apperrors.NewErrRenderingTemplate(templatePath, err)
		}
		return content, nil
	}
	var output strings.Builder
	if err := parsed.Execute(&output, data); err != nil {
		return nil, apperrors.NewErrRenderingTemplate(templatePath, err)
	}
	return []byte(output.String()), nil
}

// writeAgentSDKOutputs writes every output that is not kept, in byte order, and returns the kept LLM-owned paths (R13, R15).
func writeAgentSDKOutputs(renderedFiles []renderedFile, out storage.FileStore) (map[string]bool, error) {
	keptPaths, err := findKeptFiles(renderedFiles, out)
	if err != nil {
		return nil, err
	}
	if err := writeRenderedFiles(renderedFiles, keptPaths, out); err != nil {
		return nil, err
	}
	return keptPaths, nil
}

// buildAgentSDKCompileResult lists every output and counts templated and LLM-owned files (R16).
func buildAgentSDKCompileResult(spec *models.WorkflowSpec, specHash string, renderedFiles []renderedFile, keptPaths map[string]bool, outDirectory string) models.CompileResult {
	result := models.CompileResult{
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
