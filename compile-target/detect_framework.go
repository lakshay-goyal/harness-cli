package compiletarget

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"strings"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/types"
)

// ForgeWorkflowFile is the file of an export that names its framework and the hash of the spec it was built from.
const ForgeWorkflowFile = "forge_workflow.json"

// The other files a detector reads, relative to the product folder.
const (
	packageFile            = "package.json"
	typeScriptMainFile     = "src/main.ts"
	agentSDKStepFile       = "src/agent.ts"
	agentSDKMainFile       = "src/main.ts"
	agentSDKLoaderFile     = "src/forge/sdk_loader.ts"
	agentSDKEngineStepFile = "src/forge/run_agent.ts"
	agentSDKEngineBlocks   = "src/forge/blocks.ts"
	pythonOrchestrator     = "orchestrator.py"
	pythonRequirements     = "requirements.txt"
	n8nWorkflowFile        = "workflow.json"
	n8nFolder              = "n8n" // the n8n target writes into a folder of this name inside the product folder
	sourceFolder           = "src"
	agentSDKDependency     = "@anthropic-ai/claude-agent-sdk"
	projectRootFolder      = "."
	requirementsComment    = "#"
	otherFrameworkReason   = "%s says %q, not %q"
)

// The two patterns read one line of a Python file without running it.
var (
	orchestratorFrameworkPattern = regexp.MustCompile(`(?m)^FRAMEWORK\s*=\s*["']([^"']*)["']`)
	requirementNamePattern       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*`)
	blockCommentPattern          = regexp.MustCompile(`(?s)/\*.*?\*/`)
	agentDefinitionPattern       = regexp.MustCompile(`(?m)^\s*export\s+const\s+definition\s*:\s*AgentDefinition\s*=`)
)

// FrameworkDetection is what DetectFramework found in one product folder.
type FrameworkDetection struct {
	// Framework is the framework whose detector passed in full; "" when none did.
	Framework string
	// LabelledFramework is the framework the product's own label names; "" without a label. It is no proof.
	LabelledFramework string
	// Reasons names every condition that failed, one text each.
	Reasons []string
	// EvidenceMissing is true when the only failed conditions are a missing label or a missing spec hash: an older
	// product (D104).
	EvidenceMissing bool
}

// failedCondition is one condition of a detector that does not hold.
type failedCondition struct {
	reason    string
	isMissing bool // the label or the hash is not there at all, as in a product of an older Forge
}

// productFolder is one product, read from its folder. A file that is missing or broken stays empty and is reported by
// the condition that needs it.
type productFolder struct {
	store            types.FileStore
	folder           string
	expectedSpecHash string
	packageDocument  packageDocument
	packageIsJSON    bool
	workflowDocument forgeWorkflowDocument
	workflowIsJSON   bool
}

// productLabel is the label and the spec hash in one file of the product.
type productLabel struct {
	file       string
	fieldName  string
	framework  string
	specHash   string
	isReadable bool
}

// packageDocument is the part of package.json that the detectors read.
type packageDocument struct {
	Forge struct {
		Target   string `json:"target"`
		SpecHash string `json:"spec_hash"`
	} `json:"forge"`
	Dependencies map[string]any `json:"dependencies"`
}

// forgeWorkflowDocument is the part of forge_workflow.json that the detectors read.
type forgeWorkflowDocument struct {
	Framework string           `json:"framework"`
	SpecHash  string           `json:"spec_hash"`
	Edges     *json.RawMessage `json:"edges"` // nil: the file has no edges
	Nodes     []struct {
		Kind string `json:"kind"`
	} `json:"nodes"`
}

// DetectFramework runs the detector of every framework on the folder of the product (relative to the store root;
// "." for the TypeScript project) and says which one the product is. expectedSpecHash is the current spec hash. It
// reads what the product is made of, not only its label, because a label can be wrong together with the product.
func DetectFramework(store types.FileStore, folder string, expectedSpecHash string) FrameworkDetection {
	product := readProductFolder(store, folder, expectedSpecHash)
	for _, framework := range intakemodels.FrameworkOptions() {
		if len(product.failedConditions(framework)) == 0 {
			return FrameworkDetection{Framework: framework, LabelledFramework: framework}
		}
	}
	detection := FrameworkDetection{LabelledFramework: product.label(), EvidenceMissing: true}
	for _, condition := range product.failedConditions(product.likelyFramework()) {
		detection.Reasons = append(detection.Reasons, condition.reason)
		detection.EvidenceMissing = detection.EvidenceMissing && condition.isMissing
	}
	return detection
}

// readProductFolder reads the two files that carry a label.
func readProductFolder(store types.FileStore, folder string, expectedSpecHash string) productFolder {
	product := productFolder{store: store, folder: folder, expectedSpecHash: expectedSpecHash}
	product.packageIsJSON = product.readJSON(packageFile, &product.packageDocument)
	product.workflowIsJSON = product.readJSON(product.forgeWorkflowPath(), &product.workflowDocument)
	return product
}

// failedConditions runs the detector of one framework. No failed condition means: the product is of this framework.
func (product productFolder) failedConditions(framework string) []failedCondition {
	switch framework {
	case intakemodels.FrameworkTypeScript:
		return product.failedTypeScriptConditions()
	case intakemodels.FrameworkAgentSDK:
		return product.failedAgentSDKConditions()
	case intakemodels.FrameworkN8n:
		return product.failedN8nConditions()
	}
	return product.failedPythonConditions(framework)
}

// failedTypeScriptConditions: the label in package.json, the entry file, and no Agent SDK dependency.
func (product productFolder) failedTypeScriptConditions() []failedCondition {
	failed := product.failedLabelConditions(product.packageLabel(), intakemodels.FrameworkTypeScript)
	if !product.hasFile(typeScriptMainFile) {
		failed = append(failed, failedCondition{reason: typeScriptMainFile + " is missing"})
	}
	if _, hasAgentSDK := product.packageDocument.Dependencies[agentSDKDependency]; hasAgentSDK {
		failed = append(failed, failedCondition{reason: packageFile + " has the Agent SDK dependency " + agentSDKDependency})
	}
	return failed
}

// failedAgentSDKConditions: the label in package.json, the SDK dependency, and a step file that holds code.
// The old single-agent project has src/agent.ts and a single main; the Node engine product has the step runner
// src/forge/run_agent.ts called by src/forge/blocks.ts.
func (product productFolder) failedAgentSDKConditions() []failedCondition {
	failed := product.failedLabelConditions(product.packageLabel(), intakemodels.FrameworkAgentSDK)
	if _, hasAgentSDK := product.packageDocument.Dependencies[agentSDKDependency]; !hasAgentSDK {
		failed = append(failed, failedCondition{reason: packageFile + " has no dependency " + agentSDKDependency})
	}
	if product.hasFile(agentSDKStepFile) || !product.hasFile("src/workflow.ts") {
		return append(failed, product.failedSimpleAgentSDKStepConditions()...)
	}
	return append(failed, product.failedEngineAgentSDKStepConditions()...)
}

// failedSimpleAgentSDKStepConditions are the step conditions of the old single-agent project.
func (product productFolder) failedSimpleAgentSDKStepConditions() []failedCondition {
	failed := []failedCondition{}
	switch {
	case !product.hasFile(agentSDKStepFile):
		failed = append(failed, failedCondition{reason: "no step uses the Agent SDK: " + agentSDKStepFile + " is missing"})
	case !hasCodeLine(product.readText(agentSDKStepFile)):
		failed = append(failed, failedCondition{reason: "no step uses the Agent SDK: " + agentSDKStepFile + " has no step code"})
	case !agentDefinitionPattern.MatchString(blockCommentPattern.ReplaceAllString(product.readText(agentSDKStepFile), "")):
		failed = append(failed, failedCondition{reason: "no step uses the Agent SDK: " + agentSDKStepFile + " has no agent definition"})
	}
	if !strings.Contains(product.readText(agentSDKMainFile), "runAgentOnce(options)") {
		failed = append(failed, failedCondition{reason: "no step uses the Agent SDK: " + agentSDKMainFile + " does not run the agent"})
	}
	if !strings.Contains(product.readText(agentSDKLoaderFile), agentSDKDependency) {
		failed = append(failed, failedCondition{reason: "no step uses the Agent SDK: " + agentSDKLoaderFile + " does not load " + agentSDKDependency})
	}
	return failed
}

// failedEngineAgentSDKStepConditions are the step conditions of the Node engine Agent SDK product.
func (product productFolder) failedEngineAgentSDKStepConditions() []failedCondition {
	failed := []failedCondition{}
	switch {
	case !product.hasFile(agentSDKEngineStepFile):
		failed = append(failed, failedCondition{reason: "no step uses the Agent SDK: " + agentSDKEngineStepFile + " is missing"})
	case !hasCodeLine(product.readText(agentSDKEngineStepFile)):
		failed = append(failed, failedCondition{reason: "no step uses the Agent SDK: " + agentSDKEngineStepFile + " has no step code"})
	case !strings.Contains(product.readText(agentSDKEngineStepFile), "sdk.query("):
		failed = append(failed, failedCondition{reason: "no step uses the Agent SDK: " + agentSDKEngineStepFile + " does not call the SDK"})
	}
	switch {
	case !product.hasFile(agentSDKEngineBlocks):
		failed = append(failed, failedCondition{reason: "no step uses the Agent SDK: " + agentSDKEngineBlocks + " is missing"})
	case !strings.Contains(product.readText(agentSDKEngineBlocks), "runAgentStep("):
		failed = append(failed, failedCondition{reason: "no step uses the Agent SDK: " + agentSDKEngineBlocks + " does not call the step runner"})
	}
	if !strings.Contains(product.readText(agentSDKLoaderFile), agentSDKDependency) {
		failed = append(failed, failedCondition{reason: "no step uses the Agent SDK: " + agentSDKLoaderFile + " does not load " + agentSDKDependency})
	}
	return failed
}

// failedPythonConditions: both labels, what the requirements install, and what the framework itself needs.
func (product productFolder) failedPythonConditions(framework string) []failedCondition {
	workflow := product.workflowDocument
	failed := product.failedLabelConditions(product.workflowLabel(), framework)
	if named := product.orchestratorFramework(); named != framework {
		failed = append(failed, failedCondition{reason: fmt.Sprintf(otherFrameworkReason, pythonOrchestrator+" FRAMEWORK", named, framework)})
	}
	failed = append(failed, product.failedRequirementConditions(framework)...)
	if framework == intakemodels.FrameworkCrewAI && !workflow.hasAIStep() {
		failed = append(failed, failedCondition{reason: ForgeWorkflowFile + " has no AI step for CrewAI"})
	}
	if framework == intakemodels.FrameworkLangGraph {
		if !workflow.hasEdges() {
			failed = append(failed, failedCondition{reason: ForgeWorkflowFile + " has no edges for the graph"})
		}
		if !product.orchestratorBuildsGraphFromEdges() {
			failed = append(failed, failedCondition{reason: pythonOrchestrator + " does not build the graph from the workflow edges"})
		}
	}
	return failed
}

// orchestratorBuildsGraphFromEdges reports whether orchestrator.py reads workflow.edges and adds conditional
// edges in executable code, so its graph comes from the design's edges rather than a straight-line run order.
func (product productFolder) orchestratorBuildsGraphFromEdges() bool {
	text := stripPythonCommentsAndStrings(product.readText(pythonOrchestrator))
	return strings.Contains(text, "workflow.edges") && strings.Contains(text, "add_conditional_edges")
}

// stripPythonCommentsAndStrings removes comments, string literals and docstrings so a condition cannot pass on a
// token that only appears in documentation or a comment. It is a small Python lexer, not a full parser.
func stripPythonCommentsAndStrings(text string) string {
	runes := []rune(text)
	stripped := make([]rune, 0, len(runes))
	for index := 0; index < len(runes); {
		switch runes[index] {
		case '#':
			stripped, index = stripPythonComment(runes, index, stripped)
		case '"', '\'':
			stripped, index = stripPythonString(runes, index, stripped)
		default:
			stripped = append(stripped, runes[index])
			index++
		}
	}
	return string(stripped)
}

func stripPythonComment(runes []rune, index int, stripped []rune) ([]rune, int) {
	for index < len(runes) && runes[index] != '\n' {
		stripped = append(stripped, ' ')
		index++
	}
	return stripped, index
}

func stripPythonString(runes []rune, index int, stripped []rune) ([]rune, int) {
	quote := runes[index]
	triple := pythonTripleQuoteAt(runes, index, quote)
	width := 1
	if triple {
		width = 3
	}
	for range width {
		stripped = append(stripped, ' ')
	}
	index += width
	for index < len(runes) {
		if runes[index] == '\\' && index+1 < len(runes) {
			stripped = append(stripped, ' ', ' ')
			index += 2
			continue
		}
		if triple {
			if pythonTripleQuoteAt(runes, index, quote) {
				return append(stripped, ' ', ' ', ' '), index + 3
			}
		} else {
			switch runes[index] {
			case quote:
				return append(stripped, ' '), index + 1
			case '\n':
				return append(stripped, '\n'), index + 1
			}
		}
		stripped = append(stripped, ' ')
		index++
	}
	return stripped, index
}

func pythonTripleQuoteAt(runes []rune, index int, quote rune) bool {
	return index+2 < len(runes) && runes[index] == quote && runes[index+1] == quote && runes[index+2] == quote
}

// failedRequirementConditions: plain Python installs neither framework and may need no packages; CrewAI and
// LangGraph install their own.
func (product productFolder) failedRequirementConditions(framework string) []failedCondition {
	if !product.hasFile(pythonRequirements) {
		return []failedCondition{{reason: pythonRequirements + " is missing"}}
	}
	required := namesInRequirements(product.readText(pythonRequirements))
	if framework != intakemodels.FrameworkPython {
		if required[framework] {
			return nil
		}
		return []failedCondition{{reason: pythonRequirements + " does not install " + framework}}
	}
	failed := []failedCondition{}
	for _, other := range []string{intakemodels.FrameworkCrewAI, intakemodels.FrameworkLangGraph} {
		if required[other] {
			failed = append(failed, failedCondition{reason: pythonRequirements + " installs " + other})
		}
	}
	return failed
}

// failedN8nConditions: the workflow n8n imports, only known node types, no source code, and the side file that carries
// the label and the hash (workflow.json itself has neither).
func (product productFolder) failedN8nConditions() []failedCondition {
	var workflow struct {
		Nodes []struct {
			Type string `json:"type"`
		} `json:"nodes"`
		Connections map[string]any `json:"connections"`
	}
	_ = product.readJSON(product.n8nPath(n8nWorkflowFile), &workflow) // a broken file has no nodes: the next check says so
	failed := []failedCondition{}
	if len(workflow.Nodes) == 0 {
		failed = append(failed, failedCondition{reason: n8nWorkflowFile + " has no nodes"})
	}
	if len(workflow.Connections) == 0 {
		failed = append(failed, failedCondition{reason: n8nWorkflowFile + " has no connections"})
	}
	knownTypes := n8nCatalogTypes()
	for _, node := range workflow.Nodes {
		if !knownTypes[node.Type] {
			failed = append(failed, failedCondition{reason: fmt.Sprintf("the node type %q is not in Forge's n8n catalog", node.Type)})
		}
	}
	if product.hasFile(sourceFolder) || len(product.filesIn(sourceFolder)) > 0 {
		failed = append(failed, failedCondition{reason: "the folder has a " + sourceFolder + "/ folder, so it is not only an n8n workflow"})
	}
	label := product.workflowLabel()
	label.isReadable = label.isReadable || !product.hasFile(product.forgeWorkflowPath()) // an older Forge wrote no side file
	return append(failed, product.failedLabelConditions(label, intakemodels.FrameworkN8n)...)
}

// packageLabel is the label in package.json, of a TypeScript or an Agent SDK product.
func (product productFolder) packageLabel() productLabel {
	forge := product.packageDocument.Forge
	return productLabel{file: packageFile, fieldName: "forge.target", framework: forge.Target, specHash: forge.SpecHash, isReadable: product.packageIsJSON}
}

// workflowLabel is the label in forge_workflow.json, of every other product.
func (product productFolder) workflowLabel() productLabel {
	workflow := product.workflowDocument
	return productLabel{file: ForgeWorkflowFile, fieldName: "framework", framework: workflow.Framework, specHash: workflow.SpecHash, isReadable: product.workflowIsJSON}
}

// failedLabelConditions checks the two facts every product carries: its framework and the hash of the spec it was
// built from. The hash catches an old folder from an earlier build.
func (product productFolder) failedLabelConditions(label productLabel, framework string) []failedCondition {
	if !label.isReadable {
		return []failedCondition{{reason: label.file + " is missing or is not valid JSON"}}
	}
	failed := []failedCondition{}
	if label.framework == "" {
		failed = append(failed, failedCondition{reason: label.file + " has no " + label.fieldName, isMissing: true})
	} else if label.framework != framework {
		failed = append(failed, failedCondition{reason: fmt.Sprintf(otherFrameworkReason, label.file+" "+label.fieldName, label.framework, framework)})
	}
	if label.specHash == "" {
		return append(failed, failedCondition{reason: label.file + " has no spec hash", isMissing: true})
	}
	if product.expectedSpecHash == "" {
		return append(failed, failedCondition{reason: "there is no spec hash to compare " + label.file + " with", isMissing: true})
	}
	if label.specHash != product.expectedSpecHash {
		failed = append(failed, failedCondition{reason: label.file + " has the spec hash of another build"})
	}
	return failed
}

// label is the framework the product says it is for, "" when it says nothing.
func (product productFolder) label() string {
	if product.packageDocument.Forge.Target != "" {
		return product.packageDocument.Forge.Target
	}
	if product.workflowDocument.Framework != "" {
		return product.workflowDocument.Framework
	}
	return product.orchestratorFramework()
}

// likelyFramework chooses whose conditions explain a product that no detector accepts: the framework the folder is
// for, else the one the label names.
func (product productFolder) likelyFramework() string {
	if folderFramework := path.Base(product.folder); intake.IsKnownFramework(folderFramework) {
		return folderFramework
	}
	if label := product.label(); product.folder != projectRootFolder && intake.IsKnownFramework(label) {
		return label
	}
	return intakemodels.FrameworkTypeScript
}

// hasEdges reports whether forge_workflow.json holds at least one graph edge.
func (document forgeWorkflowDocument) hasEdges() bool {
	if document.Edges == nil {
		return false
	}
	var edges []json.RawMessage
	if err := json.Unmarshal(*document.Edges, &edges); err != nil {
		return false
	}
	return len(edges) > 0
}

// hasCodeLine reports whether a source file has at least one line that is not blank or a comment.
func hasCodeLine(text string) bool {
	withoutBlocks := blockCommentPattern.ReplaceAllString(text, "")
	for _, line := range strings.Split(withoutBlocks, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "#") {
			continue
		}
		return true
	}
	return false
}

// hasAIStep reports whether a step of the workflow calls a model.
func (document forgeWorkflowDocument) hasAIStep() bool {
	for _, node := range document.Nodes {
		if node.Kind == designmodels.NodeKindLLM || node.Kind == designmodels.NodeKindAgent {
			return true
		}
	}
	return false
}

// orchestratorFramework is the value of FRAMEWORK in orchestrator.py, "" when it has none.
func (product productFolder) orchestratorFramework() string {
	match := orchestratorFrameworkPattern.FindStringSubmatch(product.readText(pythonOrchestrator))
	if match == nil {
		return ""
	}
	return match[1]
}

// namesInRequirements returns the package names of a requirements.txt. A comment does not count.
func namesInRequirements(text string) map[string]bool {
	names := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		requirement, _, _ := strings.Cut(line, requirementsComment)
		name := requirementNamePattern.FindString(strings.TrimSpace(requirement))
		if name != "" {
			names[strings.ToLower(name)] = true
		}
	}
	return names
}

// n8nCatalogTypes returns every n8n node type Forge knows. A broken catalogue knows none, so nothing passes.
func n8nCatalogTypes() map[string]bool {
	var catalog buildmodels.N8nNodeTypeCatalog
	if err := json.Unmarshal(assets.N8nNodeTypesJSON, &catalog); err != nil {
		return map[string]bool{}
	}
	knownTypes := map[string]bool{}
	for _, node := range catalog.Nodes {
		knownTypes[node.Type] = true
	}
	for _, connector := range catalog.Connectors {
		knownTypes[connector.Type] = true
	}
	return knownTypes
}

// forgeWorkflowPath is where this product keeps forge_workflow.json: next to workflow.json for n8n, else at the top.
func (product productFolder) forgeWorkflowPath() string {
	if product.hasFile(ForgeWorkflowFile) {
		return ForgeWorkflowFile
	}
	return path.Join(n8nFolder, ForgeWorkflowFile)
}

// n8nPath is the place of an n8n file: today one folder deeper than the product folder.
func (product productFolder) n8nPath(file string) string {
	if deeper := path.Join(n8nFolder, file); product.hasFile(deeper) {
		return deeper
	}
	return file
}

// readJSON decodes a file into the document and reports whether the file is there and valid.
func (product productFolder) readJSON(file string, document any) bool {
	return json.Unmarshal([]byte(product.readText(file)), document) == nil
}

// readText returns a file of the product, or "" when it cannot be read: the condition that needs it then fails.
func (product productFolder) readText(file string) string {
	content, err := product.store.ReadFile(path.Join(product.folder, file))
	if err != nil {
		return ""
	}
	return string(content)
}

// hasFile reports whether the product has this file. An error counts as no.
func (product productFolder) hasFile(file string) bool {
	isFound, err := product.store.FileExists(path.Join(product.folder, file))
	return err == nil && isFound
}

// filesIn lists the files directly inside a folder of the product; an error counts as none.
func (product productFolder) filesIn(folder string) []string {
	files, err := product.store.ListFiles(path.Join(product.folder, folder))
	if err != nil {
		return nil
	}
	return files
}
