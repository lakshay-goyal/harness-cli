package agentsdk

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"strings"
	"text/template"

	compiletarget "harness_cli/compile-target"
	"harness_cli/compile-target/definitions"

	"harness_cli/compile-target/typescript"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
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

// NewTarget builds the agent-sdk target. It parses every .tmpl file under
// assets.AgentSDKProjectTemplateDirectory once; a parse error is ErrRenderingTemplate.
func NewTarget(templateFiles fs.FS, hashSpec func(*designmodels.WorkflowSpec) (string, error)) (types.CompileTarget, error) {
	target, err := NewTargetValue(templateFiles, hashSpec)
	if err != nil {
		return nil, err
	}
	return target, nil
}

// NewTargetValue builds the target as its concrete type, so the eval runner can share the parsed templates.
func NewTargetValue(templateFiles fs.FS, hashSpec func(*designmodels.WorkflowSpec) (string, error)) (*AgentSDKTarget, error) {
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

// CheckSpec lists every part of the spec this target cannot build, in a fixed order.
func (target *AgentSDKTarget) CheckSpec(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) []designmodels.SpecValidationProblem {
	if usesSimpleAgentProject(spec, intent) {
		return definitions.ProblemsOf(simpleAgentUnsupportedParts(spec, intent))
	}
	return definitions.ProblemsOf(findNodeEngineUnsupportedParts(spec, intent))
}

// usesSimpleAgentProject reports whether a spec keeps the old single-agent simple case (no blocks, no on_fail route
// and a shape the small project supports). Every other design runs on the shared Node engine.
func usesSimpleAgentProject(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) bool {
	if hasBlockNodes(spec) || hasRouteOnFail(spec) {
		return false
	}
	return definitions.FirstRefusal(findUnsupportedParts(spec, intent)) == nil
}

// hasRouteOnFail reports whether any node routes its failure to another node with on_fail route(<id>). The simple
// project has one step and ignores routes, so such a spec must use the shared Node engine.
func hasRouteOnFail(spec *designmodels.WorkflowSpec) bool {
	if spec == nil {
		return false
	}
	for _, node := range spec.Nodes {
		if isRouteOnFail(node.OnFail) {
			return true
		}
	}
	return false
}

// findNodeEngineUnsupportedParts lists every part of a Node engine design this target refuses: the shared spec
// checks, block support per framework, and the Agent SDK rule that no agent gets a write, send or shell tool.
func findNodeEngineUnsupportedParts(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) []types.UnsupportedSpecPart {
	parts := definitions.FindUnsupportedParts(spec, intent)
	parts = append(parts, definitions.BlockProblems(spec, AgentSDKTargetName)...)
	if spec == nil {
		return parts
	}
	for nodeIndex, node := range spec.Nodes {
		nodePath := definitions.NodePath(nodeIndex)
		if node.Block == "agent.task" {
			parts = replaceAgentTaskToolParts(parts, node, nodePath)
		}
		parts = append(parts, findUnsupportedToolParts(node, nodePath)...)
	}
	return parts
}

// replaceAgentTaskToolParts adds the Agent SDK tool rule for every listed agent.task tool, replacing the generic
// read-only block rule at the same path.
func replaceAgentTaskToolParts(parts []types.UnsupportedSpecPart, node designmodels.SpecNode, nodePath string) []types.UnsupportedSpecPart {
	seenTools := map[string]bool{}
	for toolIndex, toolName := range agentTaskToolNames(node.Settings["tools"]) {
		reason := agentStepToolProblem(toolName)
		if reason == "" && seenTools[toolName] {
			reason = fmt.Sprintf(agentUnsupportedToolTwiceReason, toolName)
		}
		seenTools[toolName] = true
		if reason == "" {
			continue
		}
		refusal := builderrors.NewErrBlockSettingsInvalid("agent.task", fmt.Sprintf("tools[%d]", toolIndex), reason)
		part := types.UnsupportedSpecPart{Path: nodePath + fmt.Sprintf(".settings.tools[%d]", toolIndex), Refusal: refusal}
		parts = replaceOrAppendUnsupportedPart(parts, part)
	}
	return parts
}

// replaceOrAppendUnsupportedPart keeps one refusal per path: the Agent SDK tool rule replaces the generic
// read-only block rule at the same tool entry with its more specific message.
func replaceOrAppendUnsupportedPart(parts []types.UnsupportedSpecPart, part types.UnsupportedSpecPart) []types.UnsupportedSpecPart {
	for index := range parts {
		if parts[index].Path == part.Path {
			parts[index] = part
			return parts
		}
	}
	return append(parts, part)
}

// agentTaskToolNames reads the tools setting of one agent.task block, in its original order.
func agentTaskToolNames(raw any) []string {
	names := []string{}
	switch typed := raw.(type) {
	case []any:
		for _, entry := range typed {
			if text, isText := entry.(string); isText {
				names = append(names, text)
			}
		}
	case []string:
		names = append(names, typed...)
	}
	return names
}

// agentForbiddenToolWords names what an agent step may never do itself: file writes, shell commands and sending
// messages bypass the engine's checks, approvals and send-once rule.
var agentForbiddenToolWords = map[string]bool{
	"write": true, "edit": true, "notebookedit": true, "bash": true, "shell": true, "agent": true,
	"send": true, "post": true, "create": true, "update": true, "delete": true, "publish": true,
	"submit": true, "execute": true, "exec": true, "upload": true, "append": true, "remove": true,
	"save": true, "insert": true, "modify": true, "replace": true, "comment": true, "tweet": true, "notify": true,
}

// agentToolWords splits a tool name on camel case and punctuation into lower-case words.
func agentToolWords(toolName string) []string {
	var words strings.Builder
	var previous rune
	for _, original := range strings.TrimSpace(toolName) {
		if agentToolStartsWord(previous, original) {
			words.WriteByte(' ')
		}
		if character, isWord := agentToolWordRune(original); isWord {
			words.WriteRune(character)
		} else {
			words.WriteByte(' ')
		}
		previous = original
	}
	return strings.Fields(words.String())
}

func agentIsASCIIUpper(character rune) bool {
	return character >= 'A' && character <= 'Z'
}

func agentIsASCIILower(character rune) bool {
	return character >= 'a' && character <= 'z'
}

func agentIsASCIIDigit(character rune) bool {
	return character >= '0' && character <= '9'
}

func agentToolStartsWord(previous rune, current rune) bool {
	return agentIsASCIIUpper(current) && (agentIsASCIILower(previous) || agentIsASCIIDigit(previous))
}

func agentToolWordRune(character rune) (rune, bool) {
	switch {
	case agentIsASCIIUpper(character):
		return character - 'A' + 'a', true
	case agentIsASCIILower(character) || agentIsASCIIDigit(character):
		return character, true
	}
	return 0, false
}

// agentToolIsForbidden reports whether a tool name is a file write, send or shell tool an agent step may not use.
// It checks whole words split on case and punctuation and the start or end of a concatenated lowercase operation
// token, so sendmail and writefile are refused while list_postings stays allowed.
func agentToolIsForbidden(toolName string) bool {
	for _, word := range agentToolWords(toolName) {
		if agentForbiddenToolWords[word] {
			return true
		}
	}
	for _, word := range agentToolWords(agentToolOperationText(toolName)) {
		if agentForbiddenCompoundAllowTokens[word] {
			continue
		}
		for forbidden := range agentForbiddenToolWords {
			if len(word) > len(forbidden) && (strings.HasPrefix(word, forbidden) || strings.HasSuffix(word, forbidden)) {
				return true
			}
		}
	}
	return false
}

// agentToolOperationText returns the operation part of an mcp tool name, or the whole name for other tools.
func agentToolOperationText(toolName string) string {
	trimmed := strings.TrimSpace(toolName)
	if strings.HasPrefix(trimmed, agentMCPToolPrefix) {
		if slash := strings.Index(trimmed, "/"); slash >= 0 {
			return trimmed[slash+1:]
		}
		return ""
	}
	if strings.HasPrefix(trimmed, agentMCPSDKToolPrefix) {
		body := strings.TrimPrefix(trimmed, agentMCPSDKToolPrefix)
		if separator := strings.LastIndex(body, agentMCPSDKToolSeparator); separator >= 0 {
			return body[separator+len(agentMCPSDKToolSeparator):]
		}
		return ""
	}
	return trimmed
}

// hasBlockNodes reports whether the spec uses at least one block; block designs run on the shared Node engine.
func hasBlockNodes(spec *designmodels.WorkflowSpec) bool {
	if spec == nil {
		return false
	}
	for _, node := range spec.Nodes {
		if node.Block != "" {
			return true
		}
	}
	return false
}

// Compile writes the Agent SDK project of a spec into out and says what it wrote.
func (target *AgentSDKTarget) Compile(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, out types.FileStore) (buildmodels.CompileResult, error) {
	if !usesSimpleAgentProject(spec, intent) {
		return target.compileNodeEngine(spec, intent, out)
	}
	// 1. Refuse what CheckSpec reports, before any write.
	if err := definitions.FirstRefusal(simpleAgentUnsupportedParts(spec, intent)); err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 2. The spec's work is one agent node.
	agentNode, _, err := findAgentRoot(spec)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 3. Hash the spec: the hash goes into agent.ts, package.json and the result.
	specHash, err := target.hashSpec(spec)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 4. Turn the spec into the agent definition.
	definition, err := BuildAgentDefinition(spec, intent, specHash)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 5. Render every output in memory.
	templateData := BuildAgentSDKTemplateData(agentNode, definition)
	renderedFiles, err := target.RenderProject(templateData, agentNode.ID)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	setupGuide, err := definitions.SetupGuideFor(spec, target.Name())
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	renderedFiles = append(renderedFiles, types.RenderedFile{Path: definitions.SetupGuideFile, Content: []byte(setupGuide), Source: "generated:" + definitions.SetupGuideFile})
	// 6. Two sources for one output path is an error.
	if err := compiletarget.GuardOneSourcePerOutputPath(renderedFiles); err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 7. Write the outputs in byte order; an existing LLM-owned prompt is kept.
	keptPaths, err := writeAgentSDKOutputs(renderedFiles, out)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 8. Say what was written.
	return compiletarget.BuildCompileResult(AgentSDKTargetName, spec, specHash, renderedFiles, keptPaths, out.RootDirectory()), nil
}

// BuildAgentDefinition checks the whole spec and builds the agent definition (R02 to R11).
// It finds the agent root again on purpose: the §4.1 signature carries only the spec, so it must not trust its caller.
func BuildAgentDefinition(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, specHash string) (types.AgentDefinition, error) {
	agentNode, triggerNodeIdentifier, err := findAgentRoot(spec)
	if err != nil {
		return types.AgentDefinition{}, err
	}
	definition, err := BuildAgentNodeDefinition(spec, agentNode, specHash)
	if err != nil {
		return types.AgentDefinition{}, err
	}
	definition.Inputs, err = MapAgentInputs(agentNode, triggerNodeIdentifier)
	if err != nil {
		return types.AgentDefinition{}, err
	}
	definition.Trigger, err = AgentTrigger(spec, intent)
	if err != nil {
		return types.AgentDefinition{}, err
	}
	return definition, nil
}

// BuildAgentNodeDefinition builds the parts of the definition that belong to the agent node alone (R05 to R08, R10).
// The eval runner uses it too, because an eval runs the node outside its workflow.
func BuildAgentNodeDefinition(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, specHash string) (types.AgentDefinition, error) {
	node, err := definitions.NodeWithModelIDs(node)
	if err != nil {
		return types.AgentDefinition{}, err
	}
	toolSet, err := MapAgentTools(node)
	if err != nil {
		return types.AgentDefinition{}, err
	}
	outputSchema, err := AgentOutputSchema(spec, node)
	if err != nil {
		return types.AgentDefinition{}, err
	}
	timeoutMilliseconds, err := AgentTimeoutMilliseconds(node)
	if err != nil {
		return types.AgentDefinition{}, err
	}
	return types.AgentDefinition{
		ID:               node.ID,
		SpecID:           spec.ID,
		SpecHash:         specHash,
		Version:          definitions.SpecVersionFor(specHash),
		Model:            node.Model,
		PromptFile:       definitions.PromptFilePath(node.ID),
		BuiltinTools:     toolSet.BuiltinTools,
		AllowedTools:     toolSet.AllowedTools,
		SpecTools:        toolSet.SpecTools,
		MCPConnectors:    toolSet.MCPConnectors,
		StepCap:          node.StepCap,
		MaxTurns:         node.StepCap + agentSDKStepsPerTurnMargin,
		TimeoutMS:        timeoutMilliseconds,
		Effects:          definitions.TextOrDefault(node.Effects, designmodels.NodeEffectNone),
		OutputSchemaName: strings.TrimSpace(node.Out.Schema),
		OutputSchema:     outputSchema,
		Inputs:           map[string]types.AgentInputBinding{},
		DataEgress:       agentSDKLowerCaseList(node.DataEgress),
		Secrets:          agentSDKTextListOrEmpty(spec.Secrets),
		Covers:           agentSDKTextListOrEmpty(node.Covers),
		Trigger:          types.AgentTriggerDefinition{Type: designmodels.SpecTriggerManual},
	}, nil
}

// AgentOutputSchema returns the node's output schema as strict JSON Schema, or nil when the node has none (R08).
func AgentOutputSchema(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) (map[string]any, error) {
	schemaName := strings.TrimSpace(node.Out.Schema)
	if schemaName == "" {
		return nil, nil
	}
	schema, exists := spec.Schemas[schemaName]
	if !exists || schema.Type != shared.SchemaTypeObject {
		return nil, builderrors.NewErrCompileSpecUnsupported(node.ID, "out.schema", "agent output schema \""+schemaName+"\" must exist and be an object")
	}
	// Go sorts map keys when it writes JSON, so the schema comes out the same every time.
	encoded, err := json.Marshal(definitions.SchemaToJSONSchema(schema))
	if err != nil {
		return nil, builderrors.NewErrRenderingTemplate("src/agent.ts", err)
	}
	decoded := map[string]any{}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		return nil, builderrors.NewErrRenderingTemplate("src/agent.ts", err)
	}
	return decoded, nil
}

// AgentTrigger returns the spec trigger with its time zone (R11).
func AgentTrigger(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) (types.AgentTriggerDefinition, error) {
	timeZone, err := definitions.TriggerTimeZone(spec.Trigger, intent)
	if err != nil {
		return types.AgentTriggerDefinition{}, err
	}
	return types.AgentTriggerDefinition{Type: spec.Trigger.Type, Cron: spec.Trigger.Cron, Every: spec.Trigger.Every, TimeZone: timeZone}, nil
}

// BuildAgentSDKTemplateData turns the definition into the JSON texts and stub text the templates use (R18).
func BuildAgentSDKTemplateData(agentNode designmodels.SpecNode, definition types.AgentDefinition) types.AgentSDKTemplateData {
	return types.AgentSDKTemplateData{
		SpecIDJSON:            shared.JSONText(definition.SpecID),
		SpecHashJSON:          shared.JSONText(definition.SpecHash),
		VersionJSON:           shared.JSONText(definition.Version),
		DefinitionJSON:        shared.JSONText(definition),
		PromptStub:            definitions.PromptStubText(agentNode),
		ConnectorsExampleJSON: definitions.BuildConnectorsExampleJSONForConnectors(definition.MCPConnectors),
	}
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
		if entry.IsDir() || strings.HasSuffix(entry.Name(), compiletarget.RuntimeTestFileSuffix) {
			return nil
		}
		target.templatePaths = append(target.templatePaths, templatePath)
		if !strings.HasSuffix(templatePath, compiletarget.TemplateFileSuffix) {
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
	parsed, err := template.New(templatePath).Delims(compiletarget.TemplateLeftDelimiter, compiletarget.TemplateRightDelimiter).Option(compiletarget.TemplateMissingKeyOption).Parse(string(content))
	if err != nil {
		return builderrors.NewErrRenderingTemplate(templatePath, err)
	}
	target.templates[templatePath] = parsed
	return nil
}

// RenderProject renders every template and copies every other file, in memory (R12, R14).
func (target *AgentSDKTarget) RenderProject(data types.AgentSDKTemplateData, agentIdentifier string) ([]types.RenderedFile, error) {
	renderedFiles := []types.RenderedFile{}
	for _, templatePath := range target.templatePaths {
		content, err := target.renderOneFile(templatePath, data)
		if err != nil {
			return nil, err
		}
		outputPath, llmOwned := compiletarget.OutputPathFor(templatePath, assets.AgentSDKProjectTemplateDirectory, agentIdentifier)
		renderedFiles = append(renderedFiles, types.RenderedFile{Path: outputPath, Content: content, LLMOwned: llmOwned, Source: templatePath})
	}
	return renderedFiles, nil
}

// renderOneFile executes a .tmpl file, or returns any other file byte for byte.
func (target *AgentSDKTarget) renderOneFile(templatePath string, data types.AgentSDKTemplateData) ([]byte, error) {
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
func writeAgentSDKOutputs(renderedFiles []types.RenderedFile, out types.FileStore) (map[string]bool, error) {
	keptPaths, err := compiletarget.FindKeptFiles(renderedFiles, out)
	if err != nil {
		return nil, err
	}
	if err := compiletarget.WriteRenderedFiles(renderedFiles, keptPaths, out); err != nil {
		return nil, err
	}
	return keptPaths, nil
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

// compileNodeEngine compiles every non-simple design into the shared Node engine with the Agent SDK step runner.
func (target *AgentSDKTarget) compileNodeEngine(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, out types.FileStore) (buildmodels.CompileResult, error) {
	if err := definitions.FirstRefusal(findNodeEngineUnsupportedParts(spec, intent)); err != nil {
		return buildmodels.CompileResult{}, err
	}
	extraFiles, err := agentSDKEngineExtraFiles()
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	engineTarget, err := typescript.NewTargetForFrameworkWithOverlay(AgentSDKTargetName, assets.TypeScriptTemplateFiles,
		assets.TypeScriptRuntimeFiles, target.hashSpec, assets.AgentSDKEngineTemplateFiles, assets.AgentSDKEngineProjectDirectory, extraFiles)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	return engineTarget.Compile(spec, intent, out)
}

// agentSDKEngineExtraFiles returns the old single-agent helper modules copied into the Node engine project, so the
// Agent SDK step runner keeps its tool guard, options, records and loader in one place.
func agentSDKEngineExtraFiles() ([]types.RenderedFile, error) {
	fileNames := []string{"agent_types.ts", "agent_options.ts", "agent_records.ts", "tool_guard.ts", "sdk_loader.ts", "run_agent.ts"}
	extraFiles := []types.RenderedFile{}
	for _, fileName := range fileNames {
		sourcePath := assets.AgentSDKProjectTemplateDirectory + "/src/forge/" + fileName
		content, err := fs.ReadFile(assets.AgentSDKTemplateFiles, sourcePath)
		if err != nil {
			return nil, builderrors.NewErrRenderingTemplate(sourcePath, err)
		}
		extraFiles = append(extraFiles, types.RenderedFile{Path: "src/forge/" + fileName, Content: content, Source: sourcePath})
	}
	return extraFiles, nil
}

// simpleAgentUnsupportedParts joins the shared engine checks with the old single-agent checks, keeping each path
// once, so the simple case reports the same problem one time.
func simpleAgentUnsupportedParts(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) []types.UnsupportedSpecPart {
	parts := definitions.FindUnsupportedParts(spec, intent)
	seenPaths := map[string]bool{}
	for _, part := range parts {
		seenPaths[part.Path] = true
	}
	for _, part := range findUnsupportedParts(spec, intent) {
		if seenPaths[part.Path] {
			continue
		}
		seenPaths[part.Path] = true
		parts = append(parts, part)
	}
	return parts
}
