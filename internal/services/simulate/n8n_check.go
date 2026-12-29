package simulate

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"strings"

	compiletarget "harness_cli/compile-target"
	"harness_cli/compile-target/blocks"
	"harness_cli/compile-target/definitions"
	n8ntarget "harness_cli/compile-target/n8n"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// The three check levels of an n8n product (S02 step 7).
const (
	N8nCheckLevelRulesName  = "level 1 rules"
	N8nCheckLevelImportName = "level 2 import"
	N8nCheckLevelRunName    = "level 3 run"
	N8nCheckPassed          = "passed"
	N8nCheckFailed          = "failed"
	N8nCheckNotChecked      = "not_checked"
	N8nCheckNotCheckedStart = "not checked: "

	frameworkN8nName            = "n8n"
	n8nContainerUnavailableText = "the pinned n8n container is not available"
	n8nImportFailedCode         = "n8n_import_failed"
	pythonProgramName           = "python3"
)

// N8nCheckLevel is the result of one check level. A level that could not run is NotChecked with a reason and is
// never Passed.
type N8nCheckLevel struct {
	Level  int
	Name   string
	Status string
	Detail string
}

// N8nCheckReport is the three check levels of one n8n product and the Remove Duplicates memory finding.
type N8nCheckReport struct {
	Levels                 []N8nCheckLevel
	RemoveDuplicatesMemory string
	// SharedBlockCases says whether the shared block cases ran in the optional n8n check: "passed: <count> ...",
	// "failed: <reason>" or "not checked: <reason>".
	SharedBlockCases string
}

// Passed reports whether every check level passed and the shared block cases ran and passed.
func (report N8nCheckReport) Passed() bool {
	for _, level := range report.Levels {
		if level.Status != N8nCheckPassed {
			return false
		}
	}
	return len(report.Levels) == 3 && strings.HasPrefix(report.SharedBlockCases, N8nCheckPassed+":")
}

// N8nCheckLevelFor returns one level of the report.
func (report N8nCheckReport) N8nCheckLevelFor(level int) N8nCheckLevel {
	for _, result := range report.Levels {
		if result.Level == level {
			return result
		}
	}
	return N8nCheckLevel{Level: level}
}

// n8nProduct is the files of one n8n product read for checks.
type n8nProduct struct {
	workflow      buildmodels.N8nWorkflow
	mock          buildmodels.N8nWorkflow
	report        buildmodels.N8nCompileReport
	workflowJSON  []byte
	mockJSON      []byte
	reportJSON    []byte
	labelJSON     []byte
	labelSpecHash string
}

// readN8nProduct reads workflow.json, workflow.mock.json, compile-report.json and forge_workflow.json from folder.
func readN8nProduct(store types.FileStore, folder string) (n8nProduct, error) {
	contents := make([][]byte, 0, 4)
	for _, name := range []string{"workflow.json", "workflow.mock.json", "compile-report.json", "forge_workflow.json"} {
		content, err := store.ReadFile(path.Join(folder, name))
		if err != nil {
			return n8nProduct{}, builderrors.NewErrN8nImportFailed("cannot read " + name + ": " + err.Error())
		}
		contents = append(contents, content)
	}
	return decodeN8nProduct(contents[0], contents[1], contents[2], contents[3])
}

// decodeN8nProduct decodes the four n8n product files and validates the workflow label.
func decodeN8nProduct(workflowJSON, mockJSON, reportJSON, labelJSON []byte) (n8nProduct, error) {
	product := n8nProduct{workflowJSON: workflowJSON, mockJSON: mockJSON, reportJSON: reportJSON, labelJSON: labelJSON}
	if err := json.Unmarshal(workflowJSON, &product.workflow); err != nil {
		return n8nProduct{}, builderrors.NewErrN8nImportFailed("workflow.json is not valid JSON: " + err.Error())
	}
	if err := json.Unmarshal(mockJSON, &product.mock); err != nil {
		return n8nProduct{}, builderrors.NewErrN8nImportFailed("workflow.mock.json is not valid JSON: " + err.Error())
	}
	if err := json.Unmarshal(reportJSON, &product.report); err != nil {
		return n8nProduct{}, builderrors.NewErrN8nImportFailed("compile-report.json is not valid JSON: " + err.Error())
	}
	var label struct {
		Framework string `json:"framework"`
		SpecHash  string `json:"spec_hash"`
	}
	if err := json.Unmarshal(labelJSON, &label); err != nil {
		return n8nProduct{}, builderrors.NewErrN8nImportFailed("forge_workflow.json is not valid JSON: " + err.Error())
	}
	if label.Framework != frameworkN8nName {
		return n8nProduct{}, builderrors.NewErrN8nImportFailed("forge_workflow.json names the framework " + label.Framework)
	}
	if strings.TrimSpace(label.SpecHash) == "" {
		return n8nProduct{}, builderrors.NewErrN8nImportFailed("forge_workflow.json has no spec hash")
	}
	product.labelSpecHash = label.SpecHash
	return product, nil
}

// checkN8nRulesLevel runs level 1: product rules, block settings/bindings, secret scan, spec hash agreement,
// the framework detector, and no needs_setup step.
func checkN8nRulesLevel(store types.FileStore, folder string, product n8nProduct, currentSpecHash string) N8nCheckLevel {
	level := N8nCheckLevel{Level: 1, Name: N8nCheckLevelRulesName}
	problems := []string{}
	if len(product.workflow.Nodes) == 0 {
		problems = append(problems, "workflow.json has no nodes")
	}
	if len(product.workflow.Connections) == 0 {
		problems = append(problems, "workflow.json has no connections")
	}
	problems = append(problems, findN8nWorkflowProblems("workflow.json", product.workflow)...)
	problems = append(problems, findN8nWorkflowProblems("workflow.mock.json", product.mock)...)
	problems = append(problems, findN8nSecretProblems(product)...)
	reportSpecHash := strings.TrimSpace(product.report.SpecHash)
	expectedSpecHash := strings.TrimSpace(currentSpecHash)
	if reportSpecHash == "" {
		problems = append(problems, "compile-report.json has no spec hash")
	} else if product.labelSpecHash != reportSpecHash {
		problems = append(problems, fmt.Sprintf("forge_workflow.json spec hash %s does not match compile-report.json spec hash %s", product.labelSpecHash, reportSpecHash))
	}
	if expectedSpecHash == "" {
		problems = append(problems, "there is no current spec hash to compare the product with")
	} else if product.labelSpecHash != expectedSpecHash {
		problems = append(problems, "forge_workflow.json has the spec hash of another build")
	}
	for _, nodeID := range n8ntarget.FindNeedsSetup(product.report) {
		problems = append(problems, "node "+nodeID+" is needs_setup; a finished n8n product has no needs_setup step")
	}
	detection := compiletarget.DetectFramework(store, folder, expectedSpecHash)
	if detection.Framework != frameworkN8nName {
		problems = append(problems, "framework detector: "+strings.Join(detection.Reasons, "; "))
	}
	if len(problems) > 0 {
		level.Status = N8nCheckFailed
		level.Detail = strings.Join(problems, "; ")
		return level
	}
	level.Status = N8nCheckPassed
	level.Detail = "rules passed, framework detector n8n, no needs_setup step"
	return level
}

// findN8nWorkflowProblems lists the empty settings, placeholders and setting problems of one workflow file.
func findN8nWorkflowProblems(fileName string, workflow buildmodels.N8nWorkflow) []string {
	problems := []string{}
	for _, problem := range n8ntarget.FindEmptySettings(workflow) {
		problems = append(problems, fileName+": "+problem)
	}
	for _, problem := range n8ntarget.FindPlaceholders(workflow) {
		problems = append(problems, fileName+": "+problem)
	}
	for _, problem := range n8ntarget.FindSettingProblems(workflow) {
		problems = append(problems, fileName+": "+problem)
	}
	return problems
}

// findN8nSecretProblems scans every product file for literal secret-like values. It reports the first one of each file
// with its rule and line, never the value.
func findN8nSecretProblems(product n8nProduct) []string {
	problems := []string{}
	scanner := shared.NewSecretScanner()
	files := []struct {
		name string
		data []byte
	}{
		{"workflow.json", product.workflowJSON},
		{"workflow.mock.json", product.mockJSON},
		{"compile-report.json", product.reportJSON},
		{"forge_workflow.json", product.labelJSON},
	}
	for _, file := range files {
		if problem := productFileSecretProblem(file.name, string(file.data), scanner); problem != "" {
			problems = append(problems, problem)
		}
	}
	return problems
}

// knownKeyTextRule is the rule name shown for a text that starts like a known key, such as "sk-", and that no scanner
// rule knows.
const knownKeyTextRule = "known_key_text"

// findKnownKeyInJSON returns the position just after the first string value in a JSON text that looks like a known
// credential. Broken JSON is checked line by line.
func findKnownKeyInJSON(text string) (int, bool) {
	if !json.Valid([]byte(text)) {
		return findKnownKeyInLines(text)
	}
	return findKnownKeyInNextValue(json.NewDecoder(strings.NewReader(text)))
}

// findKnownKeyInNextValue reads one JSON value, with everything in it, and stops at the first string that looks like a
// known credential. Object names are not checked.
func findKnownKeyInNextValue(decoder *json.Decoder) (int, bool) {
	token, err := decoder.Token()
	if err != nil {
		return 0, false
	}
	if text, isText := token.(string); isText {
		return int(decoder.InputOffset()), definitions.IsSecretValue(text)
	}
	opening, isOpening := token.(json.Delim)
	if !isOpening {
		return 0, false // a number, true, false or null
	}
	for decoder.More() {
		if opening == '{' {
			if _, err := decoder.Token(); err != nil { // the object name
				return 0, false
			}
		}
		if offset, found := findKnownKeyInNextValue(decoder); found {
			return offset, true
		}
	}
	if _, err := decoder.Token(); err != nil { // the closing bracket
		return 0, false
	}
	return 0, false
}

// findKnownKeyInLines returns the start of the first line of a plain text that looks like a known credential.
func findKnownKeyInLines(text string) (int, bool) {
	lineStart := 0
	for _, line := range strings.SplitAfter(text, "\n") {
		if definitions.IsSecretValue(line) {
			return lineStart, true
		}
		lineStart += len(line)
	}
	return 0, false
}

// CheckN8nProduct runs the three levels of the n8n product check. A missing docker or pinned image makes level 2
// and level 3 "not checked: <reason>", never passed. A real failure returns ErrN8nImportFailed.
func CheckN8nProduct(ctx context.Context, store types.FileStore, folder string, container types.N8nContainerRunner, currentSpecHash string) (N8nCheckReport, error) {
	report := N8nCheckReport{Levels: []N8nCheckLevel{}, RemoveDuplicatesMemory: N8nCheckNotCheckedStart + "the run check did not run", SharedBlockCases: N8nCheckNotCheckedStart + "the product check did not reach the shared block cases"}
	if store == nil {
		report.Levels = append(report.Levels, N8nCheckLevel{Level: 1, Name: N8nCheckLevelRulesName, Status: N8nCheckNotChecked, Detail: N8nCheckNotCheckedStart + "no project file store is available"})
		report.SharedBlockCases = N8nCheckNotCheckedStart + "no project file store is available"
		return report, nil
	}
	product, err := readN8nProduct(store, folder)
	if err != nil {
		report.Levels = append(report.Levels, N8nCheckLevel{Level: 1, Name: N8nCheckLevelRulesName, Status: N8nCheckFailed, Detail: err.Error()})
		return report, err
	}
	rulesLevel := checkN8nRulesLevel(store, folder, product, strings.TrimSpace(currentSpecHash))
	report.Levels = append(report.Levels, rulesLevel)
	if rulesLevel.Status != N8nCheckPassed {
		report.Levels = append(report.Levels,
			N8nCheckLevel{Level: 2, Name: N8nCheckLevelImportName, Status: N8nCheckNotChecked, Detail: N8nCheckNotCheckedStart + "level 1 failed"},
			N8nCheckLevel{Level: 3, Name: N8nCheckLevelRunName, Status: N8nCheckNotChecked, Detail: N8nCheckNotCheckedStart + "level 1 failed"},
		)
		return report, builderrors.NewErrN8nImportFailed(rulesLevel.Detail)
	}
	importLevel := checkN8nImportLevel(ctx, product, container)
	report.Levels = append(report.Levels, importLevel)
	if importLevel.Status == N8nCheckNotChecked {
		report.RemoveDuplicatesMemory = importLevel.Detail
		report.SharedBlockCases = importLevel.Detail
		report.Levels = append(report.Levels, N8nCheckLevel{Level: 3, Name: N8nCheckLevelRunName, Status: N8nCheckNotChecked, Detail: importLevel.Detail})
		return report, nil
	}
	if importLevel.Status != N8nCheckPassed {
		report.RemoveDuplicatesMemory = N8nCheckNotCheckedStart + "import check failed"
		report.SharedBlockCases = N8nCheckNotCheckedStart + "the import check failed"
		report.Levels = append(report.Levels, N8nCheckLevel{Level: 3, Name: N8nCheckLevelRunName, Status: N8nCheckNotChecked, Detail: N8nCheckNotCheckedStart + "level 2 failed"})
		return report, builderrors.NewErrN8nImportFailed(importLevel.Detail)
	}
	runLevel, memory := checkN8nRunLevel(ctx, product, container)
	report.RemoveDuplicatesMemory = memory
	report.Levels = append(report.Levels, runLevel)
	if runLevel.Status == N8nCheckFailed {
		report.SharedBlockCases = N8nCheckNotCheckedStart + "the run check failed"
		return report, builderrors.NewErrN8nImportFailed(runLevel.Detail)
	}
	if runLevel.Status == N8nCheckNotChecked {
		report.SharedBlockCases = runLevel.Detail
		return report, nil
	}
	report.SharedBlockCases = checkN8nSharedBlockCases(ctx, container)
	if strings.HasPrefix(report.SharedBlockCases, N8nCheckFailed+":") {
		return report, builderrors.NewErrN8nImportFailed(report.SharedBlockCases)
	}
	return report, nil
}

// checkN8nImportLevel runs level 2: the pinned temporary container imports workflow.json.
func checkN8nImportLevel(ctx context.Context, product n8nProduct, container types.N8nContainerRunner) N8nCheckLevel {
	level := N8nCheckLevel{Level: 2, Name: N8nCheckLevelImportName}
	if container == nil {
		level.Status = N8nCheckNotChecked
		level.Detail = N8nCheckNotCheckedStart + "no n8n container runner is available"
		return level
	}
	run, err := container.ImportWorkflow(ctx, product.workflowJSON)
	if err != nil {
		level.Status = N8nCheckNotChecked
		level.Detail = N8nCheckNotCheckedStart + "the n8n container did not start: " + err.Error()
		return level
	}
	if !run.Available {
		level.Status = N8nCheckNotChecked
		reason := strings.TrimSpace(run.UnavailableReason)
		if reason == "" {
			reason = n8nContainerUnavailableText
		}
		level.Detail = N8nCheckNotCheckedStart + reason
		return level
	}
	if run.ExitCode != 0 {
		level.Status = N8nCheckFailed
		level.Detail = "n8n import failed: " + strings.TrimSpace(string(run.Stderr)+string(run.Stdout))
		return level
	}
	level.Status = N8nCheckPassed
	level.Detail = "the pinned n8n container imported workflow.json"
	return level
}

// checkN8nRunLevel runs level 3: a test copy from workflow.mock.json runs twice with local stand-ins.
func checkN8nRunLevel(ctx context.Context, product n8nProduct, container types.N8nContainerRunner) (N8nCheckLevel, string) {
	level := N8nCheckLevel{Level: 3, Name: N8nCheckLevelRunName}
	if container == nil {
		return n8nNotCheckedLevel(level, "no n8n container runner is available")
	}
	// The check container has no network: web reads answer with sample data, like the proof's test copy.
	testCopy, err := buildN8nTestCopy(product.mock, n8ntarget.N8nTestCopyOptions{SampleHTTP: true})
	if err != nil {
		return n8nFailedRunLevel(level, err.Error(), "test copy could not be made")
	}
	encoded, err := json.Marshal(testCopy)
	if err != nil {
		return n8nFailedRunLevel(level, err.Error(), "test copy could not be encoded")
	}
	run, err := container.ExecuteWorkflow(ctx, encoded, 2)
	if err != nil {
		return n8nNotCheckedLevel(level, "the n8n container did not start: "+err.Error())
	}
	if !run.Available {
		return n8nNotCheckedLevel(level, n8nUnavailableReason(run))
	}
	if exitCode := firstNonZeroExitCode(run.RunExitCodes); exitCode != 0 {
		return n8nFailedRunLevel(level, "the test copy run failed: "+strings.TrimSpace(string(run.Stderr)+string(run.Stdout)), "the run check failed")
	}
	if len(run.RunExitCodes) < 2 {
		return n8nFailedRunLevel(level, fmt.Sprintf("the test copy ran %d time(s); the check needs two successful runs", len(run.RunExitCodes)), "the run check failed")
	}
	if n8nRunOutputMissing(run, 2) {
		return n8nFailedRunLevel(level, "the test copy produced no readable execution output", "the run check failed")
	}
	level.Status = N8nCheckPassed
	level.Detail = "the test copy ran twice with sample data"
	if !workflowUsesRemoveDuplicates(product.workflow) {
		return level, "the workflow has no removeDuplicates node"
	}
	return level, removeDuplicatesMemoryFinding(run)
}

// n8nNotCheckedLevel marks a level not checked with its reason.
func n8nNotCheckedLevel(level N8nCheckLevel, reason string) (N8nCheckLevel, string) {
	level.Status = N8nCheckNotChecked
	level.Detail = N8nCheckNotCheckedStart + reason
	return level, level.Detail
}

// n8nFailedRunLevel marks a run level failed and reports why the run check gave no memory finding.
func n8nFailedRunLevel(level N8nCheckLevel, detail string, memory string) (N8nCheckLevel, string) {
	level.Status = N8nCheckFailed
	level.Detail = detail
	return level, N8nCheckNotCheckedStart + memory
}

// n8nUnavailableReason returns a container run's unavailable reason, or the pinned-image fallback text.
func n8nUnavailableReason(run types.N8nContainerRun) string {
	reason := strings.TrimSpace(run.UnavailableReason)
	if reason == "" {
		return n8nContainerUnavailableText
	}
	return reason
}

// firstNonZeroExitCode returns the first nonzero exit code, or 0 when every run exited cleanly.
func firstNonZeroExitCode(exitCodes []int) int {
	for _, exitCode := range exitCodes {
		if exitCode != 0 {
			return exitCode
		}
	}
	return 0
}

// n8nSharedCase is one positive shared block case from blocks/<block>/cases.json.
type n8nSharedCase struct {
	Block    string
	Kind     string
	Name     string
	Settings map[string]any
}

// n8nSharedCaseEntry is one case in a block's cases.json.
type n8nSharedCaseEntry struct {
	Name        string         `json:"name"`
	Settings    map[string]any `json:"settings"`
	ExpectError string         `json:"expect_error"`
}

// loadN8nSharedCases reads every shared block case the n8n writer supports. It skips error cases and invalid
// settings the same way the shared n8n writer test does, so the optional check runs the same positive cases.
func loadN8nSharedCases() ([]n8nSharedCase, definitions.BlockCatalogue, error) {
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		return nil, definitions.BlockCatalogue{}, err
	}
	cases := []n8nSharedCase{}
	for _, blockName := range catalogue.Names() {
		if !catalogue.FrameworkSupports(frameworkN8nName, blockName) {
			continue
		}
		blockCases, loadErr := loadN8nBlockCases(catalogue, blockName)
		if loadErr != nil {
			return nil, catalogue, loadErr
		}
		cases = append(cases, blockCases...)
	}
	return cases, catalogue, nil
}

// loadN8nBlockCases reads the valid shared positive cases of one block.
func loadN8nBlockCases(catalogue definitions.BlockCatalogue, blockName string) ([]n8nSharedCase, error) {
	raw, err := catalogue.File(blockName, "cases.json")
	if err != nil {
		return nil, builderrors.NewErrBlockCatalogueInvalid(blockName, "cannot read cases.json: "+err.Error())
	}
	var document struct {
		Cases []n8nSharedCaseEntry `json:"cases"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil, builderrors.NewErrBlockCatalogueInvalid(blockName, "cases.json is not valid JSON: "+err.Error())
	}
	definition, _ := catalogue.Definition(blockName)
	cases := []n8nSharedCase{}
	for _, testCase := range document.Cases {
		if !validN8nSharedCase(catalogue, blockName, testCase) {
			continue
		}
		cases = append(cases, n8nSharedCase{Block: blockName, Kind: definition.Kind, Name: testCase.Name, Settings: testCase.Settings})
	}
	return cases, nil
}

// validN8nSharedCase reports whether a shared block case is a positive case with valid settings.
func validN8nSharedCase(catalogue definitions.BlockCatalogue, blockName string, testCase n8nSharedCaseEntry) bool {
	if testCase.ExpectError != "" || len(testCase.Settings) == 0 {
		return false
	}
	if problems := catalogue.ValidateSettings(blockName, testCase.Settings); len(problems) != 0 {
		return false
	}
	if blockName == "code.custom" && definitions.CodeCustomLanguageProblem(frameworkN8nName, testCase.Settings) != nil {
		return false // the shared source example is Python; the n8n example uses JavaScript
	}
	return true
}

// buildN8nSharedCaseWorkflow maps one shared block case with the n8n writer and makes it a runnable test copy.
func buildN8nSharedCaseWorkflow(testCase n8nSharedCase, catalogue definitions.BlockCatalogue, writer blocks.BlockWriter) (buildmodels.N8nWorkflow, error) {
	node := designmodels.SpecNode{ID: "case", Kind: testCase.Kind, Block: testCase.Block, Settings: testCase.Settings}
	step := blocks.BlockStep{
		Spec:      &designmodels.WorkflowSpec{Version: 1, ID: "shared-block-case", Nodes: []designmodels.SpecNode{node}},
		Node:      node,
		Framework: definitions.BlockRuntimeN8n,
		Catalogue: catalogue,
	}
	output := blocks.NewProductOutput(definitions.BlockRuntimeN8n)
	if err := writer.Write(step, output); err != nil {
		return buildmodels.N8nWorkflow{}, err
	}
	if len(output.N8nNodes) == 0 {
		return buildmodels.N8nWorkflow{}, builderrors.NewErrBlockSettingsInvalid(testCase.Block, "", "the n8n writer produced no node for the shared case")
	}
	produced := output.N8nNodes[0]
	mainNode := produced.Main
	mainNode.Position = [2]int{250, 300}
	nodes := []buildmodels.N8nNode{}
	connections := map[string]buildmodels.N8nNodeConnections{}
	isTrigger := strings.Contains(mainNode.Type, "Trigger") || strings.HasSuffix(mainNode.Type, ".webhook")
	if isTrigger {
		nodes = append(nodes, mainNode)
	} else {
		trigger := buildmodels.N8nNode{ID: "shared-case-trigger", Name: "Trigger", Type: "n8n-nodes-base.manualTrigger", TypeVersion: 1, Position: [2]int{50, 300}, Parameters: map[string]any{}}
		nodes = append(nodes, trigger, mainNode)
		connections[trigger.Name] = buildmodels.N8nNodeConnections{
			buildmodels.N8nConnectionMain: {{{Node: mainNode.Name, Type: buildmodels.N8nConnectionMain, Index: 0}}},
		}
	}
	if produced.Model != nil {
		model := *produced.Model
		model.Position = [2]int{500, 450}
		nodes = append(nodes, model)
		connections[mainNode.Name] = buildmodels.N8nNodeConnections{
			buildmodels.N8nConnectionLanguageModel: {{{Node: model.Name, Type: buildmodels.N8nConnectionLanguageModel, Index: 0}}},
		}
	}
	workflow := buildmodels.N8nWorkflow{
		Name:        "forge shared block case: " + testCase.Block + ": " + testCase.Name,
		Nodes:       nodes,
		Connections: connections,
	}
	return buildN8nTestCopy(workflow, n8ntarget.N8nTestCopyOptions{OfflineHTTP: true})
}

// checkN8nSharedBlockCases runs every shared block case through the n8n container runner and reports passed,
// failed or not checked. It never reports passed for a case that did not execute with a zero exit code.
func checkN8nSharedBlockCases(ctx context.Context, container types.N8nContainerRunner) string {
	if container == nil {
		return N8nCheckNotCheckedStart + "no n8n container runner is available"
	}
	cases, catalogue, err := loadN8nSharedCases()
	if err != nil {
		return N8nCheckFailed + ": " + err.Error()
	}
	if len(cases) == 0 {
		return N8nCheckFailed + ": no shared n8n block cases are available"
	}
	writer, err := blocks.NewWriter(definitions.BlockRuntimeN8n)
	if err != nil {
		return N8nCheckFailed + ": " + err.Error()
	}
	failures := []string{}
	passed := 0
	for _, testCase := range cases {
		failure, unavailable := runN8nSharedCase(ctx, container, catalogue, writer, testCase)
		if unavailable != "" {
			if len(failures) > 0 {
				return n8nSharedCaseFailures(failures)
			}
			return N8nCheckNotCheckedStart + unavailable
		}
		if failure != "" {
			failures = append(failures, failure)
			continue
		}
		passed++
	}
	if len(failures) > 0 {
		return n8nSharedCaseFailures(failures)
	}
	return fmt.Sprintf("%s%d shared block cases ran in the n8n container", N8nCheckPassed+": ", passed)
}

// runN8nSharedCase runs one shared block case and returns its failure detail or why the container is unavailable.
func runN8nSharedCase(ctx context.Context, container types.N8nContainerRunner, catalogue definitions.BlockCatalogue,
	writer blocks.BlockWriter, testCase n8nSharedCase) (failure string, unavailable string) {
	workflow, err := buildN8nSharedCaseWorkflow(testCase, catalogue, writer)
	if err != nil {
		return n8nSharedCaseFailure(testCase, err.Error()), ""
	}
	encoded, err := json.Marshal(workflow)
	if err != nil {
		return n8nSharedCaseFailure(testCase, err.Error()), ""
	}
	run, err := container.ExecuteWorkflow(ctx, encoded, 1)
	if err != nil {
		return "", "the n8n container did not start: " + err.Error()
	}
	if !run.Available {
		return "", n8nUnavailableReason(run)
	}
	if len(run.RunExitCodes) == 0 {
		return n8nSharedCaseFailure(testCase, "the container reported no run exit code"), ""
	}
	if failedExitCode := firstNonZeroExitCode(run.RunExitCodes); failedExitCode != 0 {
		detail := strings.TrimSpace(string(run.Stderr) + string(run.Stdout))
		if detail == "" {
			detail = fmt.Sprintf("exit code %d", failedExitCode)
		}
		return n8nSharedCaseFailure(testCase, detail), ""
	}
	if n8nRunOutputMissing(run, 1) {
		return n8nSharedCaseFailure(testCase, "the container produced no readable execution output"), ""
	}
	return "", ""
}

// n8nSharedCaseFailure formats one shared block case failure with its block and case name.
func n8nSharedCaseFailure(testCase n8nSharedCase, detail string) string {
	return testCase.Block + " " + fmt.Sprintf("%q", testCase.Name) + ": " + detail
}

// n8nSharedCaseFailures joins the shared block case failures into the failed status text.
func n8nSharedCaseFailures(failures []string) string {
	return N8nCheckFailed + ": " + strings.Join(failures, "; ")
}

// removeDuplicatesMemoryFinding says what the two test-copy runs showed about the Remove Duplicates memory.
func removeDuplicatesMemoryFinding(run types.N8nContainerRun) string {
	if len(run.Runs) < 2 {
		return N8nCheckNotCheckedStart + "the run output did not show whether removeDuplicates kept its memory"
	}
	first, second := n8nMarkers{}, n8nMarkers{}
	collectN8nMarkers(run.Runs[0], &first)
	collectN8nMarkers(run.Runs[1], &second)
	if len(first.sends) > 0 && len(second.sends) == 0 {
		return "checked: removeDuplicates kept its memory; the second run sent nothing"
	}
	if len(second.sends) > 0 {
		return "not kept: removeDuplicates sent again in the second run"
	}
	return N8nCheckNotCheckedStart + "removeDuplicates memory was not shown by this run"
}

// n8nRunOutputMissing reports whether the container did not capture readable execution output for expected runs.
// An exit code 0 with no parsed execution output is never a pass.
func n8nRunOutputMissing(run types.N8nContainerRun, expected int) bool {
	if len(run.Runs) < expected {
		return true
	}
	for index := 0; index < expected; index++ {
		if len(run.Runs[index]) == 0 {
			return true
		}
	}
	return false
}

// workflowUsesRemoveDuplicates reports whether the workflow has a removeDuplicates node.
func workflowUsesRemoveDuplicates(workflow buildmodels.N8nWorkflow) bool {
	for _, node := range workflow.Nodes {
		if strings.HasSuffix(node.Type, ".removeDuplicates") {
			return true
		}
	}
	return false
}
