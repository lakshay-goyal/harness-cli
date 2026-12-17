package simulate

import (
	"context"
	"encoding/json"
	"path"
	"strings"

	compiletarget "harness_cli/compile-target"
	n8ntarget "harness_cli/compile-target/n8n"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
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
	// SharedBlockCases says whether the shared block cases ran in the optional n8n check; writer-only today.
	SharedBlockCases string
}

// Passed reports whether every check level passed.
func (report N8nCheckReport) Passed() bool {
	for _, level := range report.Levels {
		if level.Status != N8nCheckPassed {
			return false
		}
	}
	return len(report.Levels) == 3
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
	labelSpecHash string
}

// readN8nProduct reads workflow.json, workflow.mock.json, compile-report.json and forge_workflow.json from folder.
func readN8nProduct(store types.FileStore, folder string) (n8nProduct, error) {
	read := func(name string) ([]byte, error) {
		content, err := store.ReadFile(path.Join(folder, name))
		if err != nil {
			return nil, builderrors.NewErrN8nImportFailed("cannot read " + name + ": " + err.Error())
		}
		return content, nil
	}
	workflowJSON, err := read("workflow.json")
	if err != nil {
		return n8nProduct{}, err
	}
	mockJSON, err := read("workflow.mock.json")
	if err != nil {
		return n8nProduct{}, err
	}
	reportJSON, err := read("compile-report.json")
	if err != nil {
		return n8nProduct{}, err
	}
	labelJSON, err := read("forge_workflow.json")
	if err != nil {
		return n8nProduct{}, err
	}
	product := n8nProduct{workflowJSON: workflowJSON}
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
	if label.Framework != "n8n" {
		return n8nProduct{}, builderrors.NewErrN8nImportFailed("forge_workflow.json names the framework " + label.Framework)
	}
	if strings.TrimSpace(label.SpecHash) == "" {
		return n8nProduct{}, builderrors.NewErrN8nImportFailed("forge_workflow.json has no spec hash")
	}
	product.labelSpecHash = label.SpecHash
	return product, nil
}

// checkN8nRulesLevel runs level 1: the same rules as other products, the framework detector, and no needs_setup step.
func checkN8nRulesLevel(store types.FileStore, folder string, product n8nProduct) N8nCheckLevel {
	level := N8nCheckLevel{Level: 1, Name: N8nCheckLevelRulesName}
	problems := []string{}
	if len(product.workflow.Nodes) == 0 {
		problems = append(problems, "workflow.json has no nodes")
	}
	if len(product.workflow.Connections) == 0 {
		problems = append(problems, "workflow.json has no connections")
	}
	problems = append(problems, n8ntarget.FindEmptySettings(product.workflow)...)
	problems = append(problems, n8ntarget.FindPlaceholders(product.workflow)...)
	for _, nodeID := range n8ntarget.FindNeedsSetup(product.report) {
		problems = append(problems, "node "+nodeID+" is needs_setup; a finished n8n product has no needs_setup step")
	}
	detection := compiletarget.DetectFramework(store, folder, product.labelSpecHash)
	if detection.Framework != "n8n" {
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

// CheckN8nProduct runs the three levels of the n8n product check. A missing docker or pinned image makes level 2
// and level 3 "not checked: <reason>", never passed. A real failure returns ErrN8nImportFailed.
func CheckN8nProduct(ctx context.Context, store types.FileStore, folder string, container types.N8nContainerRunner) (N8nCheckReport, error) {
	report := N8nCheckReport{Levels: []N8nCheckLevel{}, RemoveDuplicatesMemory: N8nCheckNotCheckedStart + "the run check did not run", SharedBlockCases: N8nCheckNotCheckedStart + "the shared block cases are checked by the writer only; the optional n8n container check runs the product test copy"}
	if store == nil {
		report.Levels = append(report.Levels, N8nCheckLevel{Level: 1, Name: N8nCheckLevelRulesName, Status: N8nCheckNotChecked, Detail: N8nCheckNotCheckedStart + "no project file store is available"})
		return report, nil
	}
	product, err := readN8nProduct(store, folder)
	if err != nil {
		report.Levels = append(report.Levels, N8nCheckLevel{Level: 1, Name: N8nCheckLevelRulesName, Status: N8nCheckFailed, Detail: err.Error()})
		return report, err
	}
	rulesLevel := checkN8nRulesLevel(store, folder, product)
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
		report.Levels = append(report.Levels, N8nCheckLevel{Level: 3, Name: N8nCheckLevelRunName, Status: N8nCheckNotChecked, Detail: importLevel.Detail})
		return report, nil
	}
	if importLevel.Status != N8nCheckPassed {
		report.RemoveDuplicatesMemory = N8nCheckNotCheckedStart + "import check failed"
		report.Levels = append(report.Levels, N8nCheckLevel{Level: 3, Name: N8nCheckLevelRunName, Status: N8nCheckNotChecked, Detail: N8nCheckNotCheckedStart + "level 2 failed"})
		return report, builderrors.NewErrN8nImportFailed(importLevel.Detail)
	}
	runLevel, memory := checkN8nRunLevel(ctx, product, container)
	report.RemoveDuplicatesMemory = memory
	report.Levels = append(report.Levels, runLevel)
	if runLevel.Status == N8nCheckFailed {
		return report, builderrors.NewErrN8nImportFailed(runLevel.Detail)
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
			reason = "the pinned n8n container is not available"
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
		level.Status = N8nCheckNotChecked
		level.Detail = N8nCheckNotCheckedStart + "no n8n container runner is available"
		return level, level.Detail
	}
	testCopy, err := buildN8nTestCopy(product.mock, n8ntarget.N8nTestCopyOptions{})
	if err != nil {
		level.Status = N8nCheckFailed
		level.Detail = err.Error()
		return level, N8nCheckNotCheckedStart + "test copy could not be made"
	}
	encoded, err := json.Marshal(testCopy)
	if err != nil {
		level.Status = N8nCheckFailed
		level.Detail = err.Error()
		return level, N8nCheckNotCheckedStart + "test copy could not be encoded"
	}
	run, err := container.ExecuteWorkflow(ctx, encoded, 2)
	if err != nil {
		level.Status = N8nCheckNotChecked
		level.Detail = N8nCheckNotCheckedStart + "the n8n container did not start: " + err.Error()
		return level, level.Detail
	}
	if !run.Available {
		reason := strings.TrimSpace(run.UnavailableReason)
		if reason == "" {
			reason = "the pinned n8n container is not available"
		}
		level.Status = N8nCheckNotChecked
		level.Detail = N8nCheckNotCheckedStart + reason
		return level, level.Detail
	}
	for _, exitCode := range run.RunExitCodes {
		if exitCode != 0 {
			level.Status = N8nCheckFailed
			level.Detail = "the test copy run failed: " + strings.TrimSpace(string(run.Stderr)+string(run.Stdout))
			return level, N8nCheckNotCheckedStart + "the run check failed"
		}
	}
	level.Status = N8nCheckPassed
	level.Detail = "the test copy ran twice with sample data"
	if !workflowUsesRemoveDuplicates(product.workflow) {
		return level, "the workflow has no removeDuplicates node"
	}
	return level, removeDuplicatesMemoryFinding(run)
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

// workflowUsesRemoveDuplicates reports whether the workflow has a removeDuplicates node.
func workflowUsesRemoveDuplicates(workflow buildmodels.N8nWorkflow) bool {
	for _, node := range workflow.Nodes {
		if strings.HasSuffix(node.Type, ".removeDuplicates") {
			return true
		}
	}
	return false
}
