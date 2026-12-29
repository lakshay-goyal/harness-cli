package build

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// The stages of a whole-workflow sample run: before the builder writes a body, and after each finished step.
const (
	preflightStage       = "preflight"
	afterStepStagePrefix = "after-"
)

// proofSampleNewsTitle is the sample headline the whole-workflow sample data gives every feed.
const proofSampleNewsTitle = "Proof News: AI agents ship"

// runWholeWorkflowSample runs the whole workflow once with sample data through the product program's test mode.
// stubNodes lists the steps the product stubs with example outputs; every other step runs for real.
func (service *buildService) runWholeWorkflowSample(ctx context.Context, run *buildRun, productFramework string, stage string, stubNodes []string) error {
	program, err := shared.ProductProgramFor(&sharedmodels.ProductTarget{Framework: productFramework})
	if err != nil {
		return err
	}
	runner := service.runnerForProgram(program)
	if runner == nil {
		return nil
	}
	casePath, caseDirectory, err := writeBuildSampleCase(run.spec, stage, stubNodes)
	if caseDirectory != "" {
		defer os.RemoveAll(caseDirectory)
	}
	if err != nil {
		return err
	}
	request := types.NodeRunRequest{
		Directory: program.DirectoryIn(service.settings.ProjectDirectory),
		Arguments: program.TestArguments(casePath),
		Timeout:   pythonBuildRunTimeout,
	}
	if program.Runtime == shared.RuntimePython {
		request.Program = run.productPythonProgram
		request.Environment = service.pythonBuildEnvironment(productFramework)
	}
	return sampleRunResult(ctx, runner, request, run.spec, stage)
}

// writeBuildSampleCase writes the whole-workflow sample case of one stage to a fresh temp folder. The returned
// directory is non-empty whenever it was created, so the caller removes it on error too.
func writeBuildSampleCase(spec *designmodels.WorkflowSpec, stage string, stubNodes []string) (string, string, error) {
	caseDirectory, err := os.MkdirTemp("", "forge-build-sample-")
	if err != nil {
		return "", "", builderrors.NewErrPreparingBuild(err)
	}
	casePath := filepath.Join(caseDirectory, "case-"+stage+".json")
	sampleCase, err := buildSampleCase(spec, stage, stubNodes)
	if err != nil {
		return "", caseDirectory, builderrors.NewErrPreparingBuild(err)
	}
	caseText, err := json.Marshal(sampleCase)
	if err != nil {
		return "", caseDirectory, builderrors.NewErrPreparingBuild(err)
	}
	if err := os.WriteFile(casePath, caseText, 0o600); err != nil {
		return "", caseDirectory, builderrors.NewErrPreparingBuild(err)
	}
	return casePath, caseDirectory, nil
}

// sampleRunResult turns a failed whole-workflow sample run into the stage-named preflight error, which names the
// step the run stopped at.
func sampleRunResult(ctx context.Context, runner types.NodeRunner, request types.NodeRunRequest, spec *designmodels.WorkflowSpec, stage string) error {
	result, runError := runner.Run(ctx, request)
	if runError != nil {
		if ctx.Err() != nil {
			return builderrors.NewErrBuildCancelled(ctx.Err())
		}
		if errors.Is(runError, context.DeadlineExceeded) {
			return workflowTimedOut(stage, request.Timeout)
		}
		return builderrors.NewErrBuildPreflightFailed(stage, "the product did not start: "+runError.Error(), builderrors.FailedWorkflowStep{})
	}
	if result.ExitCode == 0 {
		return nil
	}
	report := readProofReport(string(result.Stdout))
	return builderrors.NewErrBuildPreflightFailed(stage, sampleFailureDetail(report, result), failedWorkflowStep(spec, report, string(result.Stderr)))
}

// workflowTimedOut is the error of a sample run that never ended. The same run passed before the last finished step was
// added, so that step is the one that hangs.
func workflowTimedOut(stage string, timeout time.Duration) error {
	detail := fmt.Sprintf("the workflow did not finish within %.0f minutes", timeout.Minutes())
	newStepID, isAfterStep := strings.CutPrefix(stage, afterStepStagePrefix)
	if !isAfterStep {
		return builderrors.NewErrBuildPreflightFailed(stage, detail, builderrors.FailedWorkflowStep{})
	}
	detail += " after step " + newStepID + " was added"
	return builderrors.NewErrBuildPreflightFailed(stage, detail, builderrors.FailedWorkflowStep{NodeID: newStepID, TimedOut: true})
}

// sampleFailureDetail is the text of a failed sample run: the program's error text, with the step it stopped at.
func sampleFailureDetail(report proofReport, result types.NodeRunResult) string {
	detail := strings.TrimSpace(string(result.Stderr))
	if detail == "" {
		detail = strings.TrimSpace(string(result.Stdout))
	}
	if report.FailedNode != "" && !strings.Contains(detail, report.FailedNode) {
		prefix := "step " + report.FailedNode + ": "
		if report.ErrorCode != "" {
			prefix = "step " + report.FailedNode + " (" + report.ErrorCode + "): "
		}
		detail = prefix + detail
	}
	if detail == "" {
		return "the workflow sample run failed"
	}
	return detail
}

// failedWorkflowStep finds the step a sample run stopped at: the one the proof report names, else the one whose body
// stopped the program before the workflow started.
func failedWorkflowStep(spec *designmodels.WorkflowSpec, report proofReport, stderr string) builderrors.FailedWorkflowStep {
	step := builderrors.FailedWorkflowStep{NodeID: report.FailedNode, ErrorCode: report.ErrorCode, NeedsInstall: isMissingInstallText(stderr)}
	if step.NodeID == "" {
		step.NodeID = nodeOfBrokenBody(spec, stderr)
		step.DoesNotLoad = step.NodeID != ""
		return step
	}
	step.InputJSON = sampleInputOfStep(spec, step.NodeID, report.Outputs)
	return step
}

// nodeOfBrokenBody returns the step whose body the error text names, or "".
func nodeOfBrokenBody(spec *designmodels.WorkflowSpec, stderr string) string {
	for _, node := range spec.Nodes {
		if namesNodeBody(stderr, node.ID) {
			return node.ID
		}
	}
	return ""
}

// sampleInputOfStep is the JSON input one step got in the sample run: the outputs the run printed, and the sample
// output for every step that printed none. It is "" when the input cannot be worked out.
func sampleInputOfStep(spec *designmodels.WorkflowSpec, nodeID string, printedOutputs map[string]any) string {
	node, found := findSpecNode(spec, nodeID)
	if !found {
		return ""
	}
	outputs := map[string]any{}
	catalogue, catalogueErr := definitions.DefaultBlockCatalogue()
	for _, earlierNode := range spec.Nodes {
		outputs[earlierNode.ID] = sampleOutputForNode(spec, earlierNode, catalogue, catalogueErr)
	}
	for printedID, printedOutput := range printedOutputs {
		outputs[printedID] = printedOutput
	}
	inputs, resolved := resolveExampleInputs(node, outputs)
	if !resolved {
		return ""
	}
	encoded, err := json.Marshal(inputs)
	if err != nil {
		return ""
	}
	return string(encoded)
}

// proofReport is what the build reads from the JSON line the proof driver prints.
type proofReport struct {
	FailedNode string         `json:"failed_node"`
	ErrorCode  string         `json:"error_code"`
	Outputs    map[string]any `json:"outputs"`
}

// readProofReport reads the last JSON line the proof driver printed, or an empty report.
func readProofReport(stdout string) proofReport {
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		line := strings.TrimSpace(lines[index])
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var report proofReport
		if json.Unmarshal([]byte(line), &report) == nil {
			return report
		}
	}
	return proofReport{}
}

// runnerForProgram picks the program runner for the product's runtime family.
func (service *buildService) runnerForProgram(program shared.ProductProgram) types.NodeRunner {
	if program.Runtime == shared.RuntimePython {
		return service.pythonRunner
	}
	return service.nodeRunner
}

// buildSampleCase builds the shared proof case JSON of one whole-workflow sample run.
func buildSampleCase(spec *designmodels.WorkflowSpec, stage string, stubNodes []string) (map[string]any, error) {
	connectors := map[string]any{}
	modelAnswers := []any{}
	stubOutputs := map[string]any{}
	stubs := map[string]bool{}
	for _, nodeID := range stubNodes {
		stubs[nodeID] = true
	}
	catalogue, catalogueErr := definitions.DefaultBlockCatalogue()
	for _, node := range spec.Nodes {
		sample := sampleOutputForNode(spec, node, catalogue, catalogueErr)
		stubOutputs[node.ID] = sample
		addConnectorSampleAnswer(connectors, node, sample)
		if nodeUsesModelAnswer(node) {
			text, err := sampleModelText(node, sample)
			if err != nil {
				return nil, err
			}
			modelAnswers = append(modelAnswers, map[string]any{"returns": map[string]any{"text": text, "json": sample}})
		}
	}
	stubList := []string{}
	for _, node := range spec.Nodes {
		if stubs[node.ID] {
			stubList = append(stubList, node.ID)
		}
	}
	feeds, err := sampleFeedAnswers(spec)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"schema_version": 1,
		"id":             "build-sample-" + stage,
		"nodes_total":    len(spec.Nodes),
		"sample_stubs":   len(stubList) == len(spec.Nodes),
		"stub_nodes":     stubList,
		"stub_outputs":   stubOutputs,
		"now":            "2027-01-04T09:00:00Z",
		"answers": map[string]any{
			"connectors": connectors,
			"models":     map[string]any{"*": modelAnswers},
			"feeds":      feeds,
		},
		"expect": map[string]any{statusKey: "succeeded"},
	}, nil
}

// nodeUsesModelAnswer reports whether a node asks the model directly: an llm node or a model block.
func nodeUsesModelAnswer(node designmodels.SpecNode) bool {
	if node.Kind == designmodels.NodeKindLLM {
		return true
	}
	return node.Block == "text.write" || node.Block == "agent.task"
}

// sampleModelText is the text of a sample model answer: a model block takes it as its own text field, and an llm step
// without a block reads it as JSON.
func sampleModelText(node designmodels.SpecNode, sample any) (string, error) {
	if output, isObject := sample.(map[string]any); isObject && node.Block != "" {
		if text, isText := output["text"].(string); isText {
			return text, nil
		}
	}
	encoded, err := json.Marshal(sample)
	return string(encoded), err
}

// addConnectorSampleAnswer records the sample return value for an action node's connector call.
func addConnectorSampleAnswer(connectors map[string]any, node designmodels.SpecNode, sample any) {
	if node.Kind != designmodels.NodeKindAction || node.Uses == "" {
		return
	}
	connector, operation, ok := definitions.SplitUses(node.Uses)
	if !ok {
		return
	}
	connectors[connector+"."+operation] = []any{map[string]any{"returns": sample}}
}

// sampleFeedAnswers gives every URL the sample RSS feed, and each http.read_each step its JSON list and item
// answers, so a real http.read_each step reads JSON in the sample run.
func sampleFeedAnswers(spec *designmodels.WorkflowSpec) (map[string]any, error) {
	feeds, err := definitions.ReadEachSampleFeeds(spec, false)
	if err != nil {
		return nil, err
	}
	feeds["*"] = map[string]any{
		"status": 200, "headers": map[string]any{"content-type": "application/rss+xml"},
		webBodyField: proofSampleFeedXML(),
	}
	return feeds, nil
}

// proofSampleFeedXML is the sample RSS feed a real feed.read step reads in a whole-workflow sample run.
func proofSampleFeedXML() string {
	return `<?xml version="1.0"?><rss version="2.0"><channel><item><title>` + proofSampleNewsTitle +
		`</title><link>https://example.com/news/1</link><pubDate>Mon, 04 Jan 2027 09:00:00 GMT</pubDate></item></channel></rss>`
}

// sampleOutputForNode builds a schema-shaped sample output for one spec node, from a block's example output when the
// step is a known block.
func sampleOutputForNode(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, catalogue definitions.BlockCatalogue, catalogueErr error) any {
	if example, ok := blockExampleOutput(spec, node, catalogue, catalogueErr); ok {
		if node.Kind == designmodels.NodeKindBranch {
			return branchExampleForNode(spec, node, example)
		}
		return example
	}
	switch node.Kind {
	case designmodels.NodeKindCheck:
		return map[string]any{"passed": true, "failures": []any{}}
	case designmodels.NodeKindBranch:
		return map[string]any{"take": directSuccessorsOf(spec, node.ID)}
	case designmodels.NodeKindMap:
		return map[string]any{"items": []any{}}
	case designmodels.NodeKindStore:
		return map[string]any{"key": sampleValueText, "seen": false}
	}
	schema, found := spec.Schemas[node.Out.Schema]
	if node.Out.Schema == "" || !found {
		return map[string]any{"simulated": true}
	}
	return definitions.SampleOfSchema(schema, node.ID)
}

// blockExampleOutput returns a copy of a known block's example output, fitted to the schema the step names.
func blockExampleOutput(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, catalogue definitions.BlockCatalogue, catalogueErr error) (any, bool) {
	if node.Block == "" || catalogueErr != nil {
		return nil, false
	}
	definition, found := catalogue.Definition(node.Block)
	if !found || len(definition.ExampleOut) == 0 {
		return nil, false
	}
	schema, isNamed := spec.Schemas[node.Out.Schema]
	if !isNamed {
		return cloneJSONValue(definition.ExampleOut), true
	}
	return cloneJSONValue(definitions.SampleBlockOutput(definition, schema, node.ID)), true
}

// branchExampleForNode keeps a block's branch example when it names real successors, else takes every successor.
func branchExampleForNode(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, example any) any {
	successors := directSuccessorsOf(spec, node.ID)
	object, isObject := example.(map[string]any)
	if !isObject {
		return map[string]any{"take": successors}
	}
	take, ok := object["take"].([]any)
	if !ok || len(take) == 0 || !branchTakeIsValid(take, successors) {
		return map[string]any{"passed": object["passed"], "take": successors}
	}
	return object
}

// branchTakeIsValid reports whether every branch example successor is a real successor of the node.
func branchTakeIsValid(take []any, successors []string) bool {
	for _, entry := range take {
		if !containsString(successors, fmt.Sprint(entry)) {
			return false
		}
	}
	return true
}

// containsString reports whether list holds wanted.
func containsString(list []string, wanted string) bool {
	for _, entry := range list {
		if entry == wanted {
			return true
		}
	}
	return false
}

// directSuccessorsOf lists the nodes an edge leaves nodeID for, in spec edge order.
func directSuccessorsOf(spec *designmodels.WorkflowSpec, nodeID string) []string {
	successors := []string{}
	for _, edge := range spec.Edges {
		if edge[0] == nodeID {
			successors = append(successors, edge[1])
		}
	}
	return successors
}

// allNodeIDs returns every step id in spec order.
func allNodeIDs(spec *designmodels.WorkflowSpec) []string {
	ids := make([]string, 0, len(spec.Nodes))
	for _, node := range spec.Nodes {
		ids = append(ids, node.ID)
	}
	return ids
}

// stubNodesNotFinished lists the step ids whose real body is not in place yet.
func stubNodesNotFinished(spec *designmodels.WorkflowSpec, finished map[string]bool) []string {
	ids := []string{}
	for _, node := range spec.Nodes {
		if !finished[node.ID] {
			ids = append(ids, node.ID)
		}
	}
	return ids
}
