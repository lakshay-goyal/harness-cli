package python

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
	"text/template"

	compiletarget "harness_cli/compile-target"
	"harness_cli/compile-target/blocks"
	"harness_cli/compile-target/definitions"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/types"
)

// Files of a python-family export (python, crewai, langgraph). Python reads forge_workflow.json, so no node
// definition is ever pasted into Python source (JSON true/null are not Python literals).
const (
	WorkflowFile               = "forge_workflow.json"
	pythonWorkflowSchemaVer    = 1
	pythonConnectorsExample    = "connectors.example.json"
	pythonNodeBodyFolder       = "nodes/"
	pythonNodeBodyFileSuffix   = "_body.py"
	pythonBodyStubTemplateName = "python/node_body_stub.py.tmpl"
	pythonWorkflowSource       = "generated:" + WorkflowFile
	pythonConnectorsSource     = "generated:" + pythonConnectorsExample
	pythonRequirementsSource   = "generated:" + compiletarget.PythonRequirementsFile
	pythonGitignoreFile        = ".gitignore"
	pythonGitignoreSource      = "generated:" + pythonGitignoreFile
	// pythonGitignoreContent keeps the product's own environment, CrewAI's storage and Python's cache out of git.
	pythonGitignoreContent = compiletarget.PythonEnvironmentFolder + "/\n" + compiletarget.CrewAIStorageFolder + "/\n__pycache__/\n"
)

// Folders and files of the embedded python project that are never copied: test and cache leftovers, and a
// requirements.txt, which is always generated from the pinned versions.
var pythonSkippedNames = []string{"__pycache__", ".pytest_cache", compiletarget.PythonRequirementsFile}

// pythonReturnContracts says, per body kind, what the Python body must return. The stub and the port prompt show it.
var pythonReturnContracts = map[string]string{
	designmodels.NodeKindLLM:       "def build_prompt(prompt_text: str, inputs: dict) -> str: the full prompt; inputs are data, fenced after the prompt text.",
	designmodels.NodeKindAgent:     "def body(inputs: dict, context) -> object: the agent's answer.",
	designmodels.NodeKindTransform: "def body(inputs: dict, context) -> object: the transformed value.",
	designmodels.NodeKindCheck:     `def body(inputs: dict, context) -> dict: {"passed": bool, "failures": [str]}.`,
	designmodels.NodeKindBranch:    `def body(inputs: dict, context) -> dict: {"take": [ids of direct successors]}.`,
}

// pythonFamilyTarget turns a spec into a Python project for one framework: python (plain sequential runner),
// crewai (llm and agent nodes run as a CrewAI crew) or langgraph (the nodes form a LangGraph graph). Every node
// definition is the TypeScript target's, so both runtimes read the same contract (D1671).
type pythonFamilyTarget struct {
	framework    string
	staticFiles  []types.RenderedFile
	stubTemplate *template.Template
	hashSpec     func(*designmodels.WorkflowSpec) (string, error)
}

// pythonBodyStubData is what the body stub template may use.
type pythonBodyStubData struct {
	ID             string
	Kind           string
	ReturnContract string
}

// pythonWorkflowDocument is forge_workflow.json. Every raw part was built by the TypeScript target's helpers.
type pythonWorkflowDocument struct {
	SchemaVersion int               `json:"schema_version"`
	Framework     string            `json:"framework"`
	SpecID        string            `json:"spec_id"`
	SpecHash      string            `json:"spec_hash"`
	Version       string            `json:"version"`
	Trigger       json.RawMessage   `json:"trigger"`
	Order         json.RawMessage   `json:"order"`
	Edges         json.RawMessage   `json:"edges"`
	Schemas       json.RawMessage   `json:"schemas"`
	NotifyTarget  string            `json:"notify_target"`
	Secrets       json.RawMessage   `json:"secrets"`
	Nodes         []json.RawMessage `json:"nodes"` // in run order
}

// NewTarget builds the target of one python-family framework. It reads the embedded project files and
// parses the body stub once, so a broken asset fails at startup.
func NewTarget(framework string, projectFiles fs.FS, bodyStubTemplate string, hashSpec func(*designmodels.WorkflowSpec) (string, error)) (types.CompileTarget, error) {
	if !intake.IsPythonFamilyFramework(framework) {
		return nil, builderrors.NewErrRenderingTemplate(assets.PythonProjectDirectory, errors.New("framework "+framework+" has no python project"))
	}
	staticFiles, err := copyPythonProjectFiles(projectFiles, framework)
	if err != nil {
		return nil, err
	}
	staticFiles = append(staticFiles, types.RenderedFile{
		Path:    "tests/nodes/support/value_rules.json",
		Content: assets.ValueRulesJSON,
		Source:  assets.ValueRulesAssetPath,
	})
	stubTemplate, err := template.New(pythonBodyStubTemplateName).Delims(compiletarget.TemplateLeftDelimiter, compiletarget.TemplateRightDelimiter).
		Option(compiletarget.TemplateMissingKeyOption).Parse(bodyStubTemplate)
	if err != nil {
		return nil, builderrors.NewErrRenderingTemplate(pythonBodyStubTemplateName, err)
	}
	return &pythonFamilyTarget{framework: framework, staticFiles: staticFiles, stubTemplate: stubTemplate, hashSpec: hashSpec}, nil
}

// Name returns the framework: "python", "crewai" or "langgraph".
func (target *pythonFamilyTarget) Name() string {
	return target.framework
}

// CheckSpec lists every part of the spec this target cannot build, in a fixed order. They are the TypeScript
// target's checks, because both runtimes read the same node definitions.
func (target *pythonFamilyTarget) CheckSpec(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) []designmodels.SpecValidationProblem {
	return definitions.ProblemsOf(target.findUnsupported(spec, intent))
}

// findUnsupported adds the block checks for this framework to the regular spec checks.
func (target *pythonFamilyTarget) findUnsupported(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) []types.UnsupportedSpecPart {
	parts := definitions.FindUnsupportedParts(spec, intent)
	return append(parts, definitions.BlockProblems(spec, target.framework)...)
}

// Compile writes the Python project of a spec into out and says what it wrote.
func (target *pythonFamilyTarget) Compile(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, out types.FileStore) (buildmodels.CompileResult, error) {
	// 1. Refuse what CheckSpec reports, before any write.
	if err := definitions.FirstRefusal(target.findUnsupported(spec, intent)); err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 2. Hash the spec, take the copy of it whose model names are real model ids, and put its nodes in run order,
	//    exactly as the TypeScript target does.
	specHash, err := target.hashSpec(spec)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	spec, err = definitions.SpecForProduct(spec, target.framework)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	orderedNodes, err := definitions.OrderNodes(spec)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 3. Build the node definitions with the TypeScript target's helpers.
	projectData, nodeDataByID, err := definitions.BuildProjectTemplateData(spec, intent, specHash, orderedNodes)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 4. Render forge_workflow.json, the connectors example, requirements.txt, .gitignore, the prompt and body
	//    stubs, then the static files.
	renderedFiles, err := target.renderEveryFile(spec, intent, projectData, nodeDataByID)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	if err := compiletarget.GuardOneSourcePerOutputPath(renderedFiles); err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 5. Keep LLM-owned files that exist (ported bodies, real prompts), write the rest.
	keptPaths, err := compiletarget.FindKeptFiles(renderedFiles, out)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	if err := compiletarget.WriteRenderedFiles(renderedFiles, keptPaths, out); err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 6. Say what was written, under this framework's name.
	return compiletarget.BuildCompileResult(target.framework, spec, specHash, renderedFiles, keptPaths, out.RootDirectory()), nil
}

// renderEveryFile renders the generated files first, then appends the static project files.
func (target *pythonFamilyTarget) renderEveryFile(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, projectData types.ProjectTemplateData, nodeDataByID map[string]types.NodeTemplateData) ([]types.RenderedFile, error) {
	workflowFile, err := target.renderWorkflowFile(projectData)
	if err != nil {
		return nil, err
	}
	pinnedPackages, err := compiletarget.PinnedPythonPackages(target.framework, definitions.UsesConnectors(spec, intent))
	if err != nil {
		return nil, err
	}
	renderedFiles := []types.RenderedFile{
		workflowFile,
		{Path: pythonConnectorsExample, Content: []byte(projectData.ConnectorsExampleJSON + "\n"), Source: pythonConnectorsSource},
		{Path: compiletarget.PythonRequirementsFile, Content: []byte(strings.Join(pinnedPackages, "\n") + "\n"), Source: pythonRequirementsSource},
		{Path: pythonGitignoreFile, Content: []byte(pythonGitignoreContent), Source: pythonGitignoreSource},
	}
	for _, node := range spec.Nodes {
		if node.Block != "" {
			blockFiles, err := renderPythonBlockFiles(spec, intent, node, target.framework)
			if err != nil {
				return nil, err
			}
			renderedFiles = append(renderedFiles, blockFiles...)
			continue
		}
		nodeFiles, err := target.renderNodeFiles(nodeDataByID[node.ID])
		if err != nil {
			return nil, err
		}
		renderedFiles = append(renderedFiles, nodeFiles...)
	}
	setupGuide, err := definitions.SetupGuideFor(spec, target.framework)
	if err != nil {
		return nil, err
	}
	renderedFiles = append(renderedFiles, types.RenderedFile{Path: definitions.SetupGuideFile, Content: []byte(setupGuide), Source: "generated:" + definitions.SetupGuideFile})
	return append(renderedFiles, target.staticFiles...), nil
}

// renderPythonBlockFiles asks the Python block writer for one node's body file.
func renderPythonBlockFiles(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, node designmodels.SpecNode, framework string) ([]types.RenderedFile, error) {
	writer, err := blocks.NewWriter(blocks.RuntimeForFramework(framework))
	if err != nil {
		return nil, err
	}
	output := blocks.NewProductOutput(writer.Runtime())
	step := blocks.BlockStep{Spec: spec, Node: node, Intent: intent, Framework: framework}
	if err := writer.Write(step, output); err != nil {
		return nil, err
	}
	renderedFiles := []types.RenderedFile{}
	for _, filePath := range output.FilePaths() {
		renderedFiles = append(renderedFiles, types.RenderedFile{Path: filePath, Content: output.Files[filePath], Source: "block:" + node.Block})
	}
	return renderedFiles, nil
}

// renderWorkflowFile builds forge_workflow.json from the project data.
func (target *pythonFamilyTarget) renderWorkflowFile(projectData types.ProjectTemplateData) (types.RenderedFile, error) {
	document := pythonWorkflowDocument{
		SchemaVersion: pythonWorkflowSchemaVer,
		Framework:     target.framework,
		SpecID:        projectData.SpecID,
		SpecHash:      projectData.SpecHash,
		Version:       projectData.Version,
		Trigger:       json.RawMessage(projectData.TriggerJSON),
		Order:         json.RawMessage(projectData.OrderJSON),
		Edges:         json.RawMessage(projectData.EdgesJSON),
		Schemas:       json.RawMessage(projectData.SchemasJSON),
		NotifyTarget:  pythonNotifyTarget(projectData.NotifyTargetJSON),
		Secrets:       json.RawMessage(projectData.SecretsJSON),
		Nodes:         []json.RawMessage{},
	}
	for _, node := range projectData.Nodes {
		document.Nodes = append(document.Nodes, json.RawMessage(node.DefinitionJSON))
	}
	encoded, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		return types.RenderedFile{}, builderrors.NewErrRenderingTemplate(WorkflowFile, err)
	}
	return types.RenderedFile{Path: WorkflowFile, Content: append(encoded, '\n'), Source: pythonWorkflowSource}, nil
}

// pythonNotifyTarget decodes the notify target the TypeScript helpers wrote as a JSON string.
func pythonNotifyTarget(notifyTargetJSON string) string {
	var notifyTarget string
	if err := json.Unmarshal([]byte(notifyTargetJSON), &notifyTarget); err != nil {
		return ""
	}
	return notifyTarget
}

// renderNodeFiles renders one node's LLM-owned stubs: prompts/<id>.md for llm nodes, nodes/<id>_body.py for every
// kind with a body. Both are written only when absent, so a recompile keeps what the builder ported.
func (target *pythonFamilyTarget) renderNodeFiles(nodeData types.NodeTemplateData) ([]types.RenderedFile, error) {
	files := []types.RenderedFile{}
	if nodeData.PromptFile != "" {
		files = append(files, types.RenderedFile{Path: nodeData.PromptFile, Content: []byte(nodeData.PromptText + "\n"), LLMOwned: true, Source: pythonBodyStubTemplateName})
	}
	if !nodeData.HasBody {
		return files, nil
	}
	var output bytes.Buffer
	stubData := pythonBodyStubData{ID: nodeData.ID, Kind: nodeData.Kind, ReturnContract: ReturnContract(nodeData.Kind)}
	if err := target.stubTemplate.Execute(&output, stubData); err != nil {
		return nil, builderrors.NewErrRenderingTemplate(pythonBodyStubTemplateName, err)
	}
	return append(files, types.RenderedFile{Path: NodeBodyPath(nodeData.ID), Content: output.Bytes(), LLMOwned: true, Source: pythonBodyStubTemplateName}), nil
}

// NodeBodyPath is "nodes/<id>_body.py", relative to the export folder.
func NodeBodyPath(nodeID string) string {
	return pythonNodeBodyFolder + nodeID + pythonNodeBodyFileSuffix
}

// ReturnContract says what a Python body of that kind must define and return ("" for kinds without a body).
func ReturnContract(kind string) string {
	return pythonReturnContracts[kind]
}

// copyPythonProjectFiles reads the common project files, then the framework's own files, each at its path relative
// to its folder. Cache folders left by a local test run are skipped.
func copyPythonProjectFiles(projectFiles fs.FS, framework string) ([]types.RenderedFile, error) {
	commonFiles, err := readPythonFolder(projectFiles, assets.PythonCommonProjectDirectory)
	if err != nil {
		return nil, err
	}
	frameworkFiles, err := readPythonFolder(projectFiles, assets.PythonProjectDirectory+"/"+framework)
	if err != nil {
		return nil, err
	}
	return append(commonFiles, frameworkFiles...), nil
}

// readPythonFolder returns every file under folder, byte for byte, with paths relative to folder.
func readPythonFolder(projectFiles fs.FS, folder string) ([]types.RenderedFile, error) {
	files := []types.RenderedFile{}
	walkError := fs.WalkDir(projectFiles, folder, func(filePath string, entry fs.DirEntry, err error) error {
		if err != nil {
			return builderrors.NewErrRenderingTemplate(filePath, err)
		}
		if isSkippedPythonEntry(entry) {
			return skipPythonEntry(entry)
		}
		if entry.IsDir() {
			return nil
		}
		content, err := fs.ReadFile(projectFiles, filePath)
		if err != nil {
			return builderrors.NewErrRenderingTemplate(filePath, err)
		}
		files = append(files, types.RenderedFile{Path: strings.TrimPrefix(filePath, folder+"/"), Content: content, Source: filePath})
		return nil
	})
	if walkError != nil {
		return nil, walkError
	}
	return files, nil
}

// isSkippedPythonEntry is true for cache folders, compiled .pyc files and dotfiles (.DS_Store and the like, which
// `//go:embed all:` would pull in from a developer's checkout and make exports differ between machines).
func isSkippedPythonEntry(entry fs.DirEntry) bool {
	if strings.HasPrefix(entry.Name(), ".") {
		return true
	}
	for _, skippedName := range pythonSkippedNames {
		if entry.Name() == skippedName {
			return true
		}
	}
	return strings.HasSuffix(entry.Name(), ".pyc")
}

// skipPythonEntry skips a whole folder, or just the one file.
func skipPythonEntry(entry fs.DirEntry) error {
	if entry.IsDir() {
		return fs.SkipDir
	}
	return nil
}
