package simulate_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	n8ntarget "harness_cli/compile-target/n8n"
	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	simulate "harness_cli/internal/services/simulate"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// n8nSlice19TestHash is the fixed spec hash of the n8n proof/check test product.
const n8nSlice19TestHash = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// compileN8nSlice19Product compiles the demo news spec for n8n and places the four files directly in exports/n8n.
func compileN8nSlice19Product(t *testing.T) *storage.MemoryFileStore {
	t.Helper()
	store := storage.NewMemoryFileStore()
	target, err := n8ntarget.NewTarget(assets.N8nNodeTypesJSON, func(*designmodels.WorkflowSpec) (string, error) {
		return n8nSlice19TestHash, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := target.Compile(proofDemoSpec(), proofDemoIntent("n8n"), store); err != nil {
		t.Fatalf("n8n compile: %v", err)
	}
	for _, name := range []string{"workflow.json", "workflow.mock.json", "compile-report.json", "forge_workflow.json"} {
		content, err := store.ReadFile("n8n/" + name)
		if err != nil {
			t.Fatalf("read n8n/%s: %v", name, err)
		}
		if err := store.WriteFile("exports/n8n/"+name, content); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

// compileN8nHTTPReadProduct compiles a small n8n product with a real http.read node into exports/n8n.
func compileN8nHTTPReadProduct(t *testing.T) *storage.MemoryFileStore {
	t.Helper()
	store := storage.NewMemoryFileStore()
	target, err := n8ntarget.NewTarget(assets.N8nNodeTypesJSON, func(*designmodels.WorkflowSpec) (string, error) {
		return n8nSlice19TestHash, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	spec := &designmodels.WorkflowSpec{
		Version: 1, ID: "http-news", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 * * * *", Timezone: "UTC"},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger, Block: "trigger.schedule", Settings: map[string]any{"cron": "0 * * * *", "tz": "UTC"}},
			{ID: "read", Kind: designmodels.NodeKindAction, Block: "http.read", Settings: map[string]any{"url": "https://example.com/News"}},
		},
		Edges: [][2]string{{"start", "read"}},
	}
	if _, err := target.Compile(spec, proofDemoIntent("n8n"), store); err != nil {
		t.Fatalf("n8n http product compile: %v", err)
	}
	for _, name := range []string{"workflow.json", "workflow.mock.json", "compile-report.json", "forge_workflow.json"} {
		content, err := store.ReadFile("n8n/" + name)
		if err != nil {
			t.Fatalf("read n8n/%s: %v", name, err)
		}
		if err := store.WriteFile("exports/n8n/"+name, content); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

// fakeN8nContainer is a scripted temporary n8n container used by the proof and check tests.
type fakeN8nContainer struct {
	available         bool
	unavailableReason string
	importExitCode    int
	importStderr      string
	executeExitCodes  []int
	executionRuns     []map[string]any
	handler           func(workflowJSON []byte, runs int) (types.N8nContainerRun, error)
	imported          [][]byte
	executed          [][]byte
	executeRunCounts  []int
	ranByExecute      [][][]string
}

func (container *fakeN8nContainer) ImportWorkflow(_ context.Context, workflowJSON []byte) (types.N8nContainerRun, error) {
	container.imported = append(container.imported, append([]byte{}, workflowJSON...))
	if !container.available {
		return types.N8nContainerRun{Available: false, UnavailableReason: container.unavailableReason}, nil
	}
	return types.N8nContainerRun{Available: true, ExitCode: container.importExitCode, Stderr: []byte(container.importStderr)}, nil
}

func (container *fakeN8nContainer) ExecuteWorkflow(_ context.Context, workflowJSON []byte, runs int) (types.N8nContainerRun, error) {
	container.executed = append(container.executed, append([]byte{}, workflowJSON...))
	container.executeRunCounts = append(container.executeRunCounts, runs)
	if container.handler != nil {
		return container.handler(workflowJSON, runs)
	}
	if !container.available {
		return types.N8nContainerRun{Available: false, UnavailableReason: container.unavailableReason}, nil
	}
	exitCodes := container.executeExitCodes
	if len(exitCodes) == 0 {
		exitCodes = make([]int, runs)
	}
	runsOutput := container.executionRuns
	if len(runsOutput) == 0 {
		runsOutput = make([]map[string]any, runs)
		for index := range runsOutput {
			runsOutput[index] = map[string]any{"ok": true}
		}
	}
	return types.N8nContainerRun{Available: true, RunExitCodes: exitCodes, Runs: runsOutput, ExitCode: exitCodes[len(exitCodes)-1]}, nil
}

// demoN8nProofContainer runs the test copy graph through a tiny deterministic stand-in for n8n: it follows the
// workflow's real connections, runs each Code stand-in's actual semantics and records which nodes ran. A failure
// log marker only appears when the failure-log node itself executes.
func demoN8nProofContainer() *fakeN8nContainer {
	container := &fakeN8nContainer{available: true}
	container.handler = func(workflowJSON []byte, runs int) (types.N8nContainerRun, error) {
		var workflow buildmodels.N8nWorkflow
		if err := json.Unmarshal(workflowJSON, &workflow); err != nil {
			return types.N8nContainerRun{}, err
		}
		result, ran := executeFakeN8nWorkflow(workflow, runs)
		container.ranByExecute = append(container.ranByExecute, ran)
		return result, nil
	}
	return container
}

// executeFakeN8nWorkflow runs the workflow graph runs times and returns the outputs of every node that ran.
func executeFakeN8nWorkflow(workflow buildmodels.N8nWorkflow, runs int) (types.N8nContainerRun, [][]string) {
	nodesByName := map[string]buildmodels.N8nNode{}
	incoming := map[string]bool{}
	for _, node := range workflow.Nodes {
		nodesByName[node.Name] = node
	}
	for _, connection := range workflow.Connections {
		for _, outputs := range connection["main"] {
			for _, target := range outputs {
				incoming[target.Node] = true
			}
		}
	}
	seen := map[string]bool{}
	outputsByRun := []map[string]any{}
	ranByRun := [][]string{}
	exitCodes := []int{}
	for runIndex := 0; runIndex < runs; runIndex++ {
		outputs := map[string]any{}
		ran := []string{}
		executed := map[string]bool{}
		type pendingNode struct {
			name  string
			items []map[string]any
		}
		queue := []pendingNode{}
		for _, node := range workflow.Nodes {
			if strings.Contains(node.Type, "Trigger") || strings.Contains(node.Type, ".scheduleTrigger") || strings.Contains(node.Type, ".manualTrigger") || strings.Contains(node.Type, ".webhook") {
				queue = append(queue, pendingNode{name: node.Name, items: []map[string]any{{}}})
			}
		}
		if len(queue) == 0 {
			for _, node := range workflow.Nodes {
				if !incoming[node.Name] {
					queue = append(queue, pendingNode{name: node.Name, items: []map[string]any{{}}})
				}
			}
		}
		exitCode := 0
		for len(queue) > 0 && exitCode == 0 {
			current := queue[0]
			queue = queue[1:]
			if executed[current.name] {
				continue
			}
			node, found := nodesByName[current.name]
			if !found {
				continue
			}
			executed[current.name] = true
			ran = append(ran, current.name)
			outputItems, outputSlot, nodeFailed := fakeRunN8nNode(node, current.items, seen)
			if len(outputItems) > 0 {
				outputs[current.name] = outputItems[0]
			}
			if nodeFailed && node.OnError != "continueErrorOutput" {
				exitCode = 1
				break
			}
			if len(outputItems) == 0 {
				continue
			}
			mainOutputs := workflow.Connections[current.name]["main"]
			if outputSlot < len(mainOutputs) {
				for _, target := range mainOutputs[outputSlot] {
					queue = append(queue, pendingNode{name: target.Node, items: outputItems})
				}
			}
		}
		outputsByRun = append(outputsByRun, outputs)
		ranByRun = append(ranByRun, ran)
		exitCodes = append(exitCodes, exitCode)
	}
	return types.N8nContainerRun{Available: true, RunExitCodes: exitCodes, Runs: outputsByRun, ExitCode: exitCodes[len(exitCodes)-1]}, ranByRun
}

// fakeRunN8nNode returns the output items, main output slot and whether the node failed.
func fakeRunN8nNode(node buildmodels.N8nNode, input []map[string]any, seen map[string]bool) ([]map[string]any, int, bool) {
	first := map[string]any{}
	if len(input) > 0 {
		first = input[0]
	}
	if node.Type == "n8n-nodes-base.removeDuplicates" {
		key := "link"
		if text, _ := node.Parameters["dedupeValue"].(string); strings.Contains(text, `["link"]`) {
			key = "link"
		}
		value, _ := first[key].(string)
		if value != "" {
			if seen[value] {
				return nil, 0, false
			}
			seen[value] = true
		}
		return input, 0, false
	}
	if node.Type == "n8n-nodes-base.if" {
		return input, 0, false
	}
	if node.Type != "n8n-nodes-base.code" {
		return input, 0, false
	}
	code, _ := node.Parameters["jsCode"].(string)
	if strings.Contains(code, `throw new Error("forge_source_failed`) {
		return []map[string]any{{"error": "forge_source_failed"}}, 1, true
	}
	if strings.Contains(code, "return [];") {
		return nil, 0, false
	}
	if strings.Contains(code, "forge_source_failed: true") {
		return []map[string]any{{"logged": true, "forge_failure_log": true, "forge_source_failed": true}}, 0, false
	}
	if strings.Contains(code, "forge_failure_log: true") {
		return []map[string]any{{"logged": true, "forge_failure_log": true}}, 0, false
	}
	if strings.Contains(code, "forge_approval:") {
		state := "approved"
		if match := regexp.MustCompile(`forge_approval: "([^"]*)"`).FindStringSubmatch(code); match != nil {
			state = match[1]
		}
		return []map[string]any{{"approved": state == "approved", "forge_approval": state}}, 0, false
	}
	if strings.Contains(code, "forge_send: true") {
		if state, _ := first["forge_approval"].(string); state == "rejected" || state == "timed_out" {
			return []map[string]any{{"sent": false, "approval_blocked": true}}, 0, false
		}
		if strings.Contains(code, "forge_send_refused: true") {
			return []map[string]any{{"sent": false, "forge_send": true, "forge_send_refused": true, "message": "test failure"}}, 0, false
		}
		return []map[string]any{{"sent": true, "forge_send": true, "forge_send_refused": false}}, 0, false
	}
	if match := regexp.MustCompile(`title: "([^"]*)", link: "([^"]*)"`).FindStringSubmatch(code); match != nil {
		return []map[string]any{{"title": match[1], "link": match[2]}}, 0, false
	}
	if match := regexp.MustCompile(`text: "([^"]*)"`).FindStringSubmatch(code); match != nil {
		return []map[string]any{{"text": match[1]}}, 0, false
	}
	return input, 0, false
}

// n8nFakeExecuteOutput builds a realistic n8n 2.50.14 execute --rawOutput envelope for a workflow, with one
// output item per node.
func n8nFakeExecuteOutput(workflow buildmodels.N8nWorkflow) []byte {
	runData := map[string]any{}
	for _, node := range workflow.Nodes {
		runData[node.Name] = []any{map[string]any{
			"data": map[string]any{"main": []any{[]any{map[string]any{"json": map[string]any{"ok": true}}}}},
		}}
	}
	payload := map[string]any{
		"status": "success", "finished": true,
		"data": map[string]any{"resultData": map[string]any{"runData": runData}},
	}
	encoded, _ := json.Marshal(payload) //nolint:errchkjson // marshalling a plain test fixture cannot fail, and this helper has no *testing.T
	return encoded
}

// runN8nDemoProof runs the proof service for the n8n demo product with the given container dependency.
func runN8nDemoProof(t *testing.T, container types.N8nContainerRunner) *verifymodels.ProofSheet {
	t.Helper()
	store := compileN8nSlice19Product(t)
	service := simulate.NewProofService(types.ProofDependencies{
		SpecService:      &proofSpecFake{spec: proofDemoSpec()},
		IntentService:    &proofIntentFake{intent: proofDemoIntent("n8n")},
		ProjectFileStore: store,
		N8nContainer:     container,
	}, types.ProofSettings{ProjectDirectory: "/project"}, testutil.DiscardLogger(), testutil.FixedClock())
	sheet, err := service.RunProof(context.Background())
	if err != nil {
		t.Fatalf("n8n proof service: %v", err)
	}
	return sheet
}

// n8nRanNodesText joins the nodes that ran in every run of one execute call.
func n8nRanNodesText(runs [][]string) string {
	parts := []string{}
	for _, ran := range runs {
		parts = append(parts, ran...)
	}
	return strings.Join(parts, ",")
}

// decodeN8nTestCopy decodes one executed test copy.
func decodeN8nTestCopy(t *testing.T, workflowText string) buildmodels.N8nWorkflow {
	t.Helper()
	var workflow buildmodels.N8nWorkflow
	if err := json.Unmarshal([]byte(workflowText), &workflow); err != nil {
		t.Fatal(err)
	}
	return workflow
}

// n8nTestNodeCode returns the jsCode of one test copy Code node.
func n8nTestNodeCode(workflow buildmodels.N8nWorkflow, name string) string {
	for _, node := range workflow.Nodes {
		if node.Name == name {
			code, _ := node.Parameters["jsCode"].(string)
			return code
		}
	}
	return ""
}

// T4: the n8n demo proof has all rows passing except the real email, shows framework_steps, includes the 24h note
// saying it checks the schedule with internal/cron and runs twice, and runs the shared scenarios through the test copy.
func TestN8nDemoProofSheetPassesEveryRowExceptRealEmail(t *testing.T) {
	container := demoN8nProofContainer()
	sheet := runN8nDemoProof(t, container)

	if sheet.Framework != "n8n" || sheet.FrameworkSteps == 0 || !strings.Contains(sheet.Header(), "framework: n8n") || !strings.Contains(sheet.Header(), "framework_steps:") {
		t.Errorf("expected n8n header with framework_steps, got %q (steps %d)", sheet.Header(), sheet.FrameworkSteps)
	}
	if len(container.imported) < len(simulate.ProofScenarios()) {
		t.Errorf("expected every scenario to run the import check, got %d imports", len(container.imported))
	}
	if len(container.executed) == 0 || !strings.Contains(string(container.executed[0]), "forge_send") {
		t.Errorf("expected scenarios to execute a test copy from workflow.mock.json, got %d executions", len(container.executed))
	}
	// The scenarios' test copies must differ in their real node code, never only by a URL fragment.
	scenarioExecutions := map[string]string{}
	scenarios := simulate.ProofScenarios()
	if len(container.executed) != len(scenarios) {
		t.Fatalf("expected %d executed test copies, got %d", len(scenarios), len(container.executed))
	}
	for index, scenario := range scenarios {
		scenarioExecutions[scenario.ID] = string(container.executed[index])
		if strings.Contains(scenarioExecutions[scenario.ID], "#empty_input") || strings.Contains(scenarioExecutions[scenario.ID], "#source_fails") {
			t.Errorf("scenario %s must not rely on a URL fragment: %s", scenario.ID, scenarioExecutions[scenario.ID])
		}
	}
	if !strings.Contains(scenarioExecutions["empty_input"], "return [];") || strings.Contains(scenarioExecutions["empty_input"], "items:") {
		t.Errorf("empty_input must execute a feed stand-in returning real rssFeedRead shape (no items wrapper), got %s", scenarioExecutions["empty_input"])
	}
	if !strings.Contains(scenarioExecutions["source_fails"], "forge_source_failed: the news source failed") {
		t.Errorf("source_fails must execute a feed stand-in that fails the way a real feed failure does, got %s", scenarioExecutions["source_fails"])
	}
	if scenarioExecutions["source_fails"] == scenarioExecutions["empty_input"] {
		t.Errorf("source_fails and empty_input must run different test-copy workflows")
	}
	outputRefusedCopy := decodeN8nTestCopy(t, scenarioExecutions["output_refused"])
	if sendCode := n8nTestNodeCode(outputRefusedCopy, "send_email"); !strings.Contains(sendCode, "forge_send_refused: true") || strings.Contains(sendCode, "forge_failure_log: true") {
		t.Errorf("output_refused send stand-in must record only the refused send, not the failure log, got %q", sendCode)
	}
	if logCode := n8nTestNodeCode(outputRefusedCopy, "nothing_new"); !strings.Contains(logCode, "forge_failure_log: true") {
		t.Errorf("output_refused must keep a separate failure-log stand-in node, got %q", logCode)
	}
	if ran := n8nRanNodesText(container.ranByExecute[4]); !strings.Contains(ran, "nothing_new") {
		t.Errorf("output_refused must run the failure-log node, ran %v", container.ranByExecute[4])
	}
	if ran := n8nRanNodesText(container.ranByExecute[3]); !strings.Contains(ran, "nothing_new") {
		t.Errorf("source_fails must route the feed failure to the failure-log node, ran %v", container.ranByExecute[3])
	}
	if !strings.Contains(scenarioExecutions["full_run"], "forge_failure_log: true") || !strings.Contains(scenarioExecutions["full_run"], "n8n-nodes-base.code") {
		t.Errorf("full_run test copy must replace the dataTable failure log with a Code stand-in, got %s", scenarioExecutions["full_run"])
	}
	notes := strings.Join(sheet.Notes, " | ")
	if !strings.Contains(notes, "internal/cron") || !strings.Contains(notes, "twice") || !strings.Contains(notes, "not 24 times") {
		t.Errorf("expected the n8n 24-hour note, got %q", notes)
	}
	for _, row := range sheet.Rows {
		if row.ID == verifymodels.ProofRowRealEmail {
			if row.Status != verifymodels.ProofStatusNotDone || !strings.Contains(row.Detail, "send one test") {
				t.Errorf("real email row must stay not done, got %+v", row)
			}
			continue
		}
		if row.Status != verifymodels.ProofStatusPassed {
			t.Errorf("row %s (%s) should pass, got %+v", row.ID, row.Label, row)
		}
		if row.ID == verifymodels.ProofRowHours24 && !strings.Contains(row.Detail, "ran twice") && !strings.Contains(row.Detail, "twice") {
			t.Errorf("24h row detail should say the workflow ran twice, got %q", row.Detail)
		}
	}
	// The 24-hour scenario runs the workflow twice, not 24 times.
	twoRunScenarios := 0
	for index, count := range container.executeRunCounts {
		if count == 2 {
			twoRunScenarios++
		}
		if count > 2 {
			t.Errorf("execution %d ran %d times, n8n must run at most twice", index, count)
		}
	}
	if twoRunScenarios < 2 {
		t.Errorf("expected repeat and 24h scenarios to run twice, got %v", container.executeRunCounts)
	}
}

// Slice 19 n8n fixes: empty or unreadable execution output is not checked, never passed on any row.
func TestN8nProofEmptyExecutionOutputIsNotCheckedNeverPassed(t *testing.T) {
	cases := []struct {
		name string
		run  types.N8nContainerRun
	}{
		{name: "no parsed runs", run: types.N8nContainerRun{Available: true, RunExitCodes: []int{0}, ExitCode: 0}},
		{name: "empty output map", run: types.N8nContainerRun{Available: true, RunExitCodes: []int{0}, Runs: []map[string]any{{}}, ExitCode: 0}},
		{name: "nonzero execute exit", run: types.N8nContainerRun{Available: true, RunExitCodes: []int{1}, Runs: []map[string]any{{"trigger": map[string]any{"ok": true}}}, ExitCode: 1, Stderr: []byte("execute failed")}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			container := &fakeN8nContainer{available: true}
			container.handler = func([]byte, int) (types.N8nContainerRun, error) { return testCase.run, nil }
			sheet := runN8nDemoProof(t, container)
			for _, row := range sheet.Rows {
				if row.ID == verifymodels.ProofRowRealEmail {
					continue
				}
				if row.Status == verifymodels.ProofStatusPassed {
					t.Errorf("row %s passed with empty/failed execution output: %+v", row.ID, row)
				}
				if row.Status != verifymodels.ProofStatusNotDone || !strings.Contains(row.Detail, "not checked: ") {
					t.Errorf("row %s should be not done with not checked reason, got %+v", row.ID, row)
				}
			}
		})
	}
}

// T4: when the n8n container is unavailable the proof rows say not done: not checked with the reason, never passed.
func TestN8nProofUnavailableIsNotCheckedNeverPassed(t *testing.T) {
	container := &fakeN8nContainer{available: false, unavailableReason: "docker is not installed"}
	sheet := runN8nDemoProof(t, container)
	for _, row := range sheet.Rows {
		if row.ID == verifymodels.ProofRowRealEmail {
			continue
		}
		if row.Status == verifymodels.ProofStatusPassed {
			t.Errorf("row %s passed although the n8n container was unavailable: %+v", row.ID, row)
		}
		if row.Status != verifymodels.ProofStatusNotDone || !strings.Contains(row.Detail, "not checked: docker is not installed") {
			t.Errorf("row %s should say not done: not checked with the reason, got %+v", row.ID, row)
		}
	}
}

// T4: the proof runner proves the file imports and has no empty setting; a broken file fails the rows.
func TestN8nProofFailsWhenFileHasAnEmptySettingOrDoesNotImport(t *testing.T) {
	base := compileN8nSlice19Product(t)
	workflowText, _ := base.ReadFile("exports/n8n/workflow.json")
	broken := strings.Replace(string(workflowText), `"https://example.com/feed.xml"`, `""`, 1)
	if broken == string(workflowText) {
		t.Fatal("the demo workflow has no feed URL to empty")
	}
	store := storage.NewMemoryFileStore()
	for _, name := range []string{"workflow.mock.json", "compile-report.json", "forge_workflow.json"} {
		content, _ := base.ReadFile("exports/n8n/" + name)
		_ = store.WriteFile("exports/n8n/"+name, content)
	}
	_ = store.WriteFile("exports/n8n/workflow.json", []byte(broken))
	service := simulate.NewProofService(types.ProofDependencies{
		SpecService: &proofSpecFake{spec: proofDemoSpec()}, IntentService: &proofIntentFake{intent: proofDemoIntent("n8n")},
		ProjectFileStore: store, N8nContainer: demoN8nProofContainer(),
	}, types.ProofSettings{ProjectDirectory: "/project"}, testutil.DiscardLogger(), testutil.FixedClock())
	sheet, err := service.RunProof(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !sheet.Failed() {
		t.Fatalf("expected a failed proof sheet for an empty setting, got %+v", sheet)
	}
	for _, row := range sheet.Rows {
		if row.ID != verifymodels.ProofRowRealEmail && row.Status != verifymodels.ProofStatusFailed {
			t.Errorf("row %s should fail when a node has an empty setting, got %+v", row.ID, row)
		}
	}

	// Import failure is a failed row too, not not-done.
	failingImport := demoN8nProofContainer()
	failingImport.importExitCode = 1
	failingImport.importStderr = "invalid workflow"
	importSheet := runN8nDemoProof(t, failingImport)
	if !importSheet.Failed() {
		t.Fatalf("expected a failed proof sheet when import fails, got %+v", importSheet)
	}
}

// T3: the three check levels: rules pass with no needs_setup, unavailable container levels are "not checked: reason"
// never passed, and a real failure is ErrN8nImportFailed.
func TestN8nProductCheckThreeLevelsAndNotChecked(t *testing.T) {
	store := compileN8nSlice19Product(t)

	unavailable := &fakeN8nContainer{available: false, unavailableReason: "the pinned n8n image n8nio/n8n:2.50.14 is not available locally"}
	report, err := simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", unavailable, n8nSlice19TestHash)
	if err != nil {
		t.Fatalf("unavailable container is not checked, not an error: %v", err)
	}
	if report.Levels[0].Status != simulate.N8nCheckPassed {
		t.Errorf("level 1 rules should pass, got %+v", report.Levels[0])
	}
	for _, level := range report.Levels[1:] {
		if level.Status != simulate.N8nCheckNotChecked || !strings.HasPrefix(level.Detail, "not checked: ") {
			t.Errorf("level %d should be not checked with a reason, got %+v", level.Level, level)
		}
	}
	if report.Passed() {
		t.Error("a report with not checked levels must never report passed")
	}
	if !strings.HasPrefix(report.RemoveDuplicatesMemory, "not checked: ") {
		t.Errorf("removeDuplicates memory should be not checked, got %q", report.RemoveDuplicatesMemory)
	}
	if !strings.HasPrefix(report.SharedBlockCases, "not checked: ") {
		t.Errorf("shared block cases must say not checked with a reason, got %q", report.SharedBlockCases)
	}

	good := &fakeN8nContainer{available: true, executeExitCodes: []int{0, 0}}
	report, err = simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", good, n8nSlice19TestHash)
	if err != nil {
		t.Fatalf("expected all three levels to pass: %v", err)
	}
	if !report.Passed() || len(good.imported) != 1 || len(good.executed) < 2 || good.executeRunCounts[0] != 2 {
		t.Errorf("expected import and two-run test copy check, got report %+v imports %d runs %v", report, len(good.imported), good.executeRunCounts)
	}
	if !strings.HasPrefix(report.SharedBlockCases, "passed: ") {
		t.Errorf("shared block cases should report passed when the container is available, got %q", report.SharedBlockCases)
	}
	if !strings.Contains(report.RemoveDuplicatesMemory, "removeDuplicates") {
		t.Errorf("expected the removeDuplicates memory finding, got %q", report.RemoveDuplicatesMemory)
	}

	badImport := &fakeN8nContainer{available: true, importExitCode: 1, importStderr: "bad workflow"}
	report, err = simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", badImport, n8nSlice19TestHash)
	var importError *builderrors.ErrN8nImportFailed
	if !errors.As(err, &importError) {
		t.Fatalf("expected ErrN8nImportFailed, got %v", err)
	}
	if report.Levels[1].Status != simulate.N8nCheckFailed || report.Levels[2].Status != simulate.N8nCheckNotChecked {
		t.Errorf("expected level 2 failed and level 3 not checked, got %+v", report.Levels)
	}
}

// S02-037: the optional n8n check executes the shared block cases through the container runner and reports
// passed, failed or not checked honestly; the writer maps each shared case, never a hardcoded status.
func TestN8nProductCheckExecutesSharedBlockCases(t *testing.T) {
	store := compileN8nSlice19Product(t)
	sharedExecutions := 0
	blockTypes := map[string]bool{}
	container := &fakeN8nContainer{available: true}
	container.handler = func(workflowJSON []byte, runs int) (types.N8nContainerRun, error) {
		if runs == 2 {
			return types.N8nContainerRun{Available: true, RunExitCodes: []int{0, 0}, Runs: []map[string]any{{"ok": true}, {"ok": true}}, ExitCode: 0}, nil
		}
		if runs != 1 {
			t.Errorf("shared block case should run once, got %d", runs)
		}
		var workflow buildmodels.N8nWorkflow
		if err := json.Unmarshal(workflowJSON, &workflow); err != nil {
			return types.N8nContainerRun{}, err
		}
		if !strings.HasPrefix(workflow.Name, "forge shared block case: ") {
			t.Errorf("unexpected shared case workflow name %q", workflow.Name)
		}
		if len(workflow.Nodes) == 0 {
			t.Errorf("shared case workflow %q has no nodes", workflow.Name)
		}
		for _, node := range workflow.Nodes {
			blockTypes[node.Type] = true
		}
		sharedExecutions++
		return types.N8nContainerRun{Available: true, RunExitCodes: []int{0}, Runs: []map[string]any{{"ok": true}}, ExitCode: 0}, nil
	}
	report, err := simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", container, n8nSlice19TestHash)
	if err != nil {
		t.Fatalf("shared block cases should pass with container available: %v", err)
	}
	if sharedExecutions < 10 {
		t.Errorf("expected at least 10 shared block cases executed, got %d", sharedExecutions)
	}
	if !strings.HasPrefix(report.SharedBlockCases, "passed: ") || !strings.Contains(report.SharedBlockCases, fmt.Sprint(sharedExecutions)) {
		t.Errorf("shared block cases should report passed with the case count, got %q", report.SharedBlockCases)
	}
	if !report.Passed() {
		t.Errorf("all levels and shared block cases passed, want report.Passed true: %+v", report)
	}
	for _, nodeType := range []string{"n8n-nodes-base.limit", "n8n-nodes-base.filter", "n8n-nodes-base.if", "n8n-nodes-base.set"} {
		if !blockTypes[nodeType] {
			t.Errorf("expected shared block case workflow with node type %s, got types %v", nodeType, blockTypes)
		}
	}
	if len(container.executed) != 1+sharedExecutions {
		t.Errorf("expected 1 product test copy plus %d shared cases, got %d executions", sharedExecutions, len(container.executed))
	}

	// A failing shared case is reported failed, not passed, and fails the check.
	failing := &fakeN8nContainer{available: true}
	failingExecutions := 0
	failing.handler = func(workflowJSON []byte, runs int) (types.N8nContainerRun, error) {
		if runs == 2 {
			return types.N8nContainerRun{Available: true, RunExitCodes: []int{0, 0}, Runs: []map[string]any{{"ok": true}, {"ok": true}}, ExitCode: 0}, nil
		}
		failingExecutions++
		if strings.Contains(string(workflowJSON), "n8n-nodes-base.limit") {
			return types.N8nContainerRun{Available: true, RunExitCodes: []int{1}, ExitCode: 1, Stderr: []byte("limit case failed")}, nil
		}
		return types.N8nContainerRun{Available: true, RunExitCodes: []int{0}, Runs: []map[string]any{{"ok": true}}, ExitCode: 0}, nil
	}
	failureReport, failureErr := simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", failing, n8nSlice19TestHash)
	var importError *builderrors.ErrN8nImportFailed
	if failureErr == nil || !errors.As(failureErr, &importError) {
		t.Fatalf("expected ErrN8nImportFailed when a shared block case fails, got %v", failureErr)
	}
	if !strings.HasPrefix(failureReport.SharedBlockCases, "failed: ") || !strings.Contains(failureReport.SharedBlockCases, "list.limit") {
		t.Errorf("expected failed shared block case report naming list.limit, got %q", failureReport.SharedBlockCases)
	}
	if failureReport.Passed() {
		t.Errorf("a report with a failed shared block case must not pass: %+v", failureReport)
	}
	if failingExecutions < 10 {
		t.Errorf("expected the shared cases to run before failure is reported, got %d", failingExecutions)
	}

	// A shared case with no exit code is failed, never passed.
	emptyRuns := &fakeN8nContainer{available: true}
	emptyRuns.handler = func(workflowJSON []byte, runs int) (types.N8nContainerRun, error) {
		if runs == 2 {
			return types.N8nContainerRun{Available: true, RunExitCodes: []int{0, 0}, Runs: []map[string]any{{"ok": true}, {"ok": true}}, ExitCode: 0}, nil
		}
		return types.N8nContainerRun{Available: true, RunExitCodes: []int{}, ExitCode: 0}, nil
	}
	emptyReport, emptyErr := simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", emptyRuns, n8nSlice19TestHash)
	if emptyErr == nil || !errors.As(emptyErr, &importError) {
		t.Fatalf("expected ErrN8nImportFailed when a shared case reports no exit code, got %v", emptyErr)
	}
	if !strings.HasPrefix(emptyReport.SharedBlockCases, "failed: ") {
		t.Errorf("expected failed shared block case report for no exit code, got %q", emptyReport.SharedBlockCases)
	}
}

// Re-validation: shared block cases and product test copies both run in a --network none container, so neither
// keeps a real httpRequest: shared cases get the offline stand-in, a product gets sample data (a real request can
// never succeed there; the trial run's verify failed with getaddrinfo EAI_AGAIN).
func TestN8nSharedBlockCasesUseOfflineHTTPStandInOnlyInTestCopy(t *testing.T) {
	store := compileN8nHTTPReadProduct(t)
	sawProductHTTP := false
	sawOfflineHTTP := false
	container := &fakeN8nContainer{available: true}
	container.handler = func(workflowJSON []byte, runs int) (types.N8nContainerRun, error) {
		var workflow buildmodels.N8nWorkflow
		if err := json.Unmarshal(workflowJSON, &workflow); err != nil {
			return types.N8nContainerRun{}, err
		}
		hasHTTPRequest := false
		hasOfflineHTTP := false
		for _, node := range workflow.Nodes {
			if node.Type == "n8n-nodes-base.httpRequest" {
				hasHTTPRequest = true
			}
			if code, _ := node.Parameters["jsCode"].(string); strings.Contains(code, "forge_offline_http") {
				hasOfflineHTTP = true
			}
		}
		if runs == 2 {
			if !strings.HasPrefix(workflow.Name, "forge shared block case: ") {
				if hasHTTPRequest || hasOfflineHTTP || !strings.Contains(string(workflowJSON), "[1,2,3,4,5]") {
					t.Errorf("normal product test copy must answer its web read with sample data, got %+v", workflow.Nodes)
				}
				sawProductHTTP = true
			}
			return types.N8nContainerRun{Available: true, RunExitCodes: []int{0, 0}, Runs: []map[string]any{{"ok": true}, {"ok": true}}, ExitCode: 0}, nil
		}
		if hasHTTPRequest {
			t.Errorf("shared block case %q must not keep a real httpRequest in the offline container", workflow.Name)
		}
		if hasOfflineHTTP {
			sawOfflineHTTP = true
		}
		return types.N8nContainerRun{Available: true, RunExitCodes: []int{0}, Runs: []map[string]any{{"ok": true}}, ExitCode: 0}, nil
	}
	report, err := simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", container, n8nSlice19TestHash)
	if err != nil {
		t.Fatalf("http.read product check: %v", err)
	}
	if !report.Passed() {
		t.Errorf("expected the http.read product and offline shared cases to pass, got %+v", report)
	}
	if !sawProductHTTP {
		t.Error("expected the product test copy to keep the real httpRequest")
	}
	if !sawOfflineHTTP {
		t.Error("expected the http.read shared case test copy to have the offline Code stand-in")
	}
}

// Re-validation: a failed shared block case must not be discarded when a later container call errors or says
// unavailable; the earlier failure returns ErrN8nImportFailed first.
func TestN8nSharedBlockCaseFailuresWinOverLaterContainerErrorOrUnavailable(t *testing.T) {
	store := compileN8nSlice19Product(t)
	cases := []struct {
		name  string
		later func() (types.N8nContainerRun, error)
	}{
		{name: "container error", later: func() (types.N8nContainerRun, error) {
			return types.N8nContainerRun{}, errors.New("docker daemon stopped")
		}},
		{name: "container unavailable", later: func() (types.N8nContainerRun, error) {
			return types.N8nContainerRun{Available: false, UnavailableReason: "the pinned image vanished"}, nil
		}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			sharedCalls := 0
			container := &fakeN8nContainer{available: true}
			container.handler = func(workflowJSON []byte, runs int) (types.N8nContainerRun, error) {
				if runs == 2 {
					return types.N8nContainerRun{Available: true, RunExitCodes: []int{0, 0}, Runs: []map[string]any{{"ok": true}, {"ok": true}}, ExitCode: 0}, nil
				}
				sharedCalls++
				if sharedCalls == 1 {
					return types.N8nContainerRun{Available: true, RunExitCodes: []int{1}, ExitCode: 1, Stderr: []byte("first shared case failed")}, nil
				}
				return testCase.later()
			}
			report, err := simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", container, n8nSlice19TestHash)
			var importError *builderrors.ErrN8nImportFailed
			if err == nil || !errors.As(err, &importError) {
				t.Fatalf("expected the earlier failed shared case to return ErrN8nImportFailed, got %v (report %q)", err, report.SharedBlockCases)
			}
			if !strings.HasPrefix(report.SharedBlockCases, "failed: ") || !strings.Contains(report.SharedBlockCases, "first shared case failed") {
				t.Errorf("expected a failed report keeping the earlier failure, got %q", report.SharedBlockCases)
			}
			if report.Passed() {
				t.Errorf("a failed shared block case report must not pass: %+v", report)
			}
			if sharedCalls != 2 {
				t.Errorf("expected the later shared case to run, got %d calls", sharedCalls)
			}
		})
	}
}

// Re-validation: when every check level passed but the shared block cases are not checked, the simulate note
// reports the shared block case reason instead of losing it as "did not pass".
func TestN8nSimulateReportsSharedBlockCasesNotCheckedReasonWhenLevelsPass(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "n8n", Hosting: sharedmodels.HostingN8nSelfHosted}
	source := compileN8nSlice19Product(t)
	for _, name := range []string{"workflow.json", "workflow.mock.json", "compile-report.json", "forge_workflow.json"} {
		content, err := source.ReadFile("exports/n8n/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := fixture.projectStore.WriteFile("exports/n8n/"+name, content); err != nil {
			t.Fatal(err)
		}
	}
	container := &fakeN8nContainer{available: true}
	container.handler = func(workflowJSON []byte, runs int) (types.N8nContainerRun, error) {
		if runs == 2 {
			return types.N8nContainerRun{Available: true, RunExitCodes: []int{0, 0}, Runs: []map[string]any{{"ok": true}, {"ok": true}}, ExitCode: 0}, nil
		}
		return types.N8nContainerRun{Available: false, UnavailableReason: "docker disappeared after the runs"}, nil
	}
	fixture.n8nContainer = container

	layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())
	if err != nil {
		t.Fatalf("n8n simulate with unreadable shared cases: %v", err)
	}
	if layer.Status != sharedmodels.CheckStatusUnknown {
		t.Errorf("expected unknown layer when shared block cases are not checked, got %s notes %v", layer.Status, layer.Notes)
	}
	notes := strings.Join(layer.Notes, " | ")
	if !strings.Contains(notes, "docker disappeared after the runs") {
		t.Errorf("expected the shared block case reason in the notes, got %v", layer.Notes)
	}
	if strings.Contains(notes, "n8n product check did not pass") {
		t.Errorf("expected the shared block case reason instead of the generic did not pass text, got %v", layer.Notes)
	}
	run := fixture.savedRun(t, runID)
	assertion := simulationFindAssertion(t, run, "n8n_check")
	if assertion.Status != sharedmodels.CheckStatusUnknown || !strings.Contains(assertion.Message, "docker disappeared after the runs") {
		t.Errorf("expected the n8n_check assertion to carry the shared block case reason, got %+v", assertion)
	}
}

// Re-validation: BuildTestCopy keeps a normal product's real httpRequest unless OfflineHTTP asks for the shared-case
// offline Code stand-in.
func TestN8nBuildTestCopyKeepsHTTPRequestUnlessOfflineHTTPIsSet(t *testing.T) {
	mock := buildmodels.N8nWorkflow{Name: "http-read", Nodes: []buildmodels.N8nNode{{
		Name: "Read page", Type: "n8n-nodes-base.httpRequest", TypeVersion: 4.2,
		Parameters: map[string]any{"method": "GET", "url": "https://example.com/News"},
	}}}
	normal, err := n8ntarget.BuildTestCopy(mock, n8ntarget.N8nTestCopyOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if normal.Nodes[0].Type != "n8n-nodes-base.httpRequest" || normal.Nodes[0].Parameters["url"] != "https://example.com/News" {
		t.Errorf("normal test copy must keep the real httpRequest, got %+v", normal.Nodes[0])
	}
	offline, err := n8ntarget.BuildTestCopy(mock, n8ntarget.N8nTestCopyOptions{OfflineHTTP: true})
	if err != nil {
		t.Fatal(err)
	}
	if offline.Nodes[0].Type != "n8n-nodes-base.code" {
		t.Errorf("offline test copy must replace httpRequest with a Code node, got %+v", offline.Nodes[0])
	}
	code, _ := offline.Nodes[0].Parameters["jsCode"].(string)
	if !strings.Contains(code, "forge_offline_http: true") || strings.Contains(code, "httpRequest") {
		t.Errorf("offline HTTP stand-in code = %q", code)
	}
	if problems := n8ntarget.FindEmptySettings(offline); len(problems) != 0 {
		t.Errorf("offline HTTP test copy has empty settings: %v", problems)
	}
}

// Re-validation: the real container runner runs shared block cases in a --network none container; a fake docker
// process stands in for the unavailable pinned image and fails any workflow that still has a real httpRequest.
func TestN8nSharedBlockCasesRunOfflineThroughContainerRunner(t *testing.T) {
	store := compileN8nSlice19Product(t)
	process := testutil.NewFakeProcessRunner()
	process.Paths["docker"] = "/usr/local/bin/docker"
	sawOfflineHTTP := false
	process.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		joined := strings.Join(request.Command, " ")
		if strings.Contains(joined, "image inspect") {
			return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0}}
		}
		if strings.Contains(joined, " execute ") {
			content, err := os.ReadFile(filepath.Join(request.WorkingDirectory, "workflow.json"))
			if err != nil {
				return &testutil.FakeAnswer{Err: err}
			}
			var workflow buildmodels.N8nWorkflow
			if err := json.Unmarshal(content, &workflow); err != nil {
				return &testutil.FakeAnswer{Err: err}
			}
			for _, node := range workflow.Nodes {
				if node.Type == "n8n-nodes-base.httpRequest" {
					return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 1, Stderr: []byte("offline container refused network access")}}
				}
				if code, _ := node.Parameters["jsCode"].(string); strings.Contains(code, "forge_offline_http") {
					sawOfflineHTTP = true
				}
			}
			return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0, Stdout: n8nFakeExecuteOutput(workflow)}}
		}
		return &testutil.FakeAnswer{Result: types.ProcessResult{ExitCode: 0}}
	}
	runner := processadapters.NewN8nContainerRunner(process, processadapters.DescribeN8nImage("2.50.14"))
	report, err := simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", runner, n8nSlice19TestHash)
	if err != nil {
		t.Fatalf("shared cases through the container runner: %v", err)
	}
	if !report.Passed() || !strings.HasPrefix(report.SharedBlockCases, "passed: ") {
		t.Errorf("expected shared block cases to pass offline through the container runner, got %+v", report)
	}
	if !sawOfflineHTTP {
		t.Error("expected the http.read shared case to execute the offline Code stand-in")
	}
	for _, line := range process.CommandLines() {
		if (strings.Contains(line, " execute ") || strings.Contains(line, " import:workflow")) && !strings.Contains(line, "--network none") {
			t.Errorf("container run must use --network none, got %q", line)
		}
	}
}

// Slice 19 n8n fixes: exit code 0 with empty or absent execution output fails level 3 and shared block cases.
func TestN8nRunLevelFailsOnEmptyExecutionOutputEvenWithZeroExitCodes(t *testing.T) {
	store := compileN8nSlice19Product(t)
	cases := []struct {
		name string
		runs []map[string]any
	}{
		{name: "no runs", runs: nil},
		{name: "nil run output", runs: []map[string]any{nil, nil}},
		{name: "empty run output maps", runs: []map[string]any{{}, {}}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			container := &fakeN8nContainer{available: true}
			container.handler = func(workflowJSON []byte, runs int) (types.N8nContainerRun, error) {
				if runs == 2 {
					return types.N8nContainerRun{Available: true, RunExitCodes: []int{0, 0}, Runs: testCase.runs, ExitCode: 0}, nil
				}
				return types.N8nContainerRun{Available: true, RunExitCodes: []int{0}, Runs: []map[string]any{{"ok": true}}, ExitCode: 0}, nil
			}
			report, err := simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", container, n8nSlice19TestHash)
			var importError *builderrors.ErrN8nImportFailed
			if err == nil || !errors.As(err, &importError) {
				t.Fatalf("expected ErrN8nImportFailed for empty execution output, got %v", err)
			}
			if report.Levels[2].Status != simulate.N8nCheckFailed || !strings.Contains(report.Levels[2].Detail, "no readable execution output") {
				t.Errorf("expected level 3 failed naming missing output, got %+v", report.Levels[2])
			}
			if report.Passed() {
				t.Errorf("report must not pass with empty execution output: %+v", report)
			}
		})
	}
}

func TestN8nSharedBlockCaseFailsOnEmptyExecutionOutput(t *testing.T) {
	store := compileN8nSlice19Product(t)
	container := &fakeN8nContainer{available: true}
	container.handler = func(workflowJSON []byte, runs int) (types.N8nContainerRun, error) {
		if runs == 2 {
			return types.N8nContainerRun{Available: true, RunExitCodes: []int{0, 0}, Runs: []map[string]any{{"ok": true}, {"ok": true}}, ExitCode: 0}, nil
		}
		return types.N8nContainerRun{Available: true, RunExitCodes: []int{0}, Runs: []map[string]any{{}}, ExitCode: 0}, nil
	}
	report, err := simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", container, n8nSlice19TestHash)
	var importError *builderrors.ErrN8nImportFailed
	if err == nil || !errors.As(err, &importError) {
		t.Fatalf("expected ErrN8nImportFailed for a shared case with empty output, got %v", err)
	}
	if !strings.HasPrefix(report.SharedBlockCases, "failed: ") || !strings.Contains(report.SharedBlockCases, "no readable execution output") {
		t.Errorf("expected shared block case failure naming missing output, got %q", report.SharedBlockCases)
	}
	if report.Passed() {
		t.Errorf("report must not pass with a shared case empty output: %+v", report)
	}
}

// S02-073/F3: level 3 needs two successful test-copy runs; zero or one exit code is never a pass.
func TestN8nRunLevelRequiresTwoSuccessfulExitCodes(t *testing.T) {
	store := compileN8nSlice19Product(t)
	cases := []struct {
		name      string
		exitCodes []int
	}{
		{name: "zero exit codes", exitCodes: []int{}},
		{name: "one exit code", exitCodes: []int{0}},
		{name: "nonzero exit code", exitCodes: []int{0, 1}},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			container := &fakeN8nContainer{available: true}
			container.handler = func(workflowJSON []byte, runs int) (types.N8nContainerRun, error) {
				return types.N8nContainerRun{Available: true, RunExitCodes: testCase.exitCodes, ExitCode: 0, Stderr: []byte("run failed")}, nil
			}
			report, err := simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", container, n8nSlice19TestHash)
			var importError *builderrors.ErrN8nImportFailed
			if err == nil || !errors.As(err, &importError) {
				t.Fatalf("expected ErrN8nImportFailed for %v exit codes, got %v", testCase.exitCodes, err)
			}
			if report.Levels[2].Status != simulate.N8nCheckFailed {
				t.Errorf("level 3 should fail for %v exit codes, got %+v", testCase.exitCodes, report.Levels[2])
			}
			if report.Passed() {
				t.Errorf("report must not pass for %v exit codes: %+v", testCase.exitCodes, report)
			}
		})
	}
}

// T3: level 1 refuses a needs_setup step and empty settings; the test copy replaces only feed, AI answer, approval, send.
func TestN8nRulesLevelRefusesNeedsSetupAndTestCopyReplacesOnlyTheFourControls(t *testing.T) {
	store := compileN8nSlice19Product(t)
	reportText, _ := store.ReadFile("exports/n8n/compile-report.json")
	needsSetup := strings.Replace(string(reportText), `"status": "mapped"`, `"status": "needs_setup"`, 1)
	_ = store.WriteFile("exports/n8n/compile-report.json", []byte(needsSetup))
	var importError *builderrors.ErrN8nImportFailed
	report, err := simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", &fakeN8nContainer{available: true}, n8nSlice19TestHash)
	if err == nil || !errors.As(err, &importError) {
		t.Fatalf("expected ErrN8nImportFailed for needs_setup, got %v", err)
	}
	if report.Levels[0].Status != simulate.N8nCheckFailed || !strings.Contains(report.Levels[0].Detail, "needs_setup") {
		t.Errorf("expected level 1 failed naming needs_setup, got %+v", report.Levels[0])
	}

	cleanStore := compileN8nSlice19Product(t)
	cleanMockText, _ := cleanStore.ReadFile("exports/n8n/workflow.mock.json")
	var cleanMock buildmodels.N8nWorkflow
	if err := json.Unmarshal(cleanMockText, &cleanMock); err != nil {
		t.Fatal(err)
	}
	testCopy, err := n8ntarget.BuildTestCopy(cleanMock, n8ntarget.N8nTestCopyOptions{FeedEmpty: true, AIAnswer: "Summary of test", Approval: n8ntarget.N8nTestCopyRejected, SendRefused: true})
	if err != nil {
		t.Fatal(err)
	}
	if problems := n8ntarget.FindEmptySettings(testCopy); len(problems) != 0 {
		t.Errorf("test copy has empty settings: %v", problems)
	}
	originalByName := map[string]buildmodels.N8nNode{}
	for _, node := range cleanMock.Nodes {
		originalByName[node.Name] = node
	}
	changed := []string{}
	addedTriggers := []buildmodels.N8nNode{}
	for _, node := range testCopy.Nodes {
		original, found := originalByName[node.Name]
		if !found {
			if node.Name == "Forge Test Copy Trigger" && node.Type == "n8n-nodes-base.executeWorkflowTrigger" {
				addedTriggers = append(addedTriggers, node)
				continue
			}
			t.Errorf("test copy invented node %s (%s)", node.Name, node.Type)
			continue
		}
		if original.Type != node.Type || original.TypeVersion != node.TypeVersion || !jsonEqual(original.Parameters, node.Parameters) {
			changed = append(changed, node.Name)
		}
	}
	if len(addedTriggers) != 1 {
		t.Fatalf("expected one documented test-copy Execute Workflow Trigger stand-in, got %+v", addedTriggers)
	}
	if !jsonEqual(testCopy.Connections["Forge Test Copy Trigger"], cleanMock.Connections["start"]) {
		t.Errorf("test-copy trigger must route like the product trigger, got %+v want %+v", testCopy.Connections["Forge Test Copy Trigger"], cleanMock.Connections["start"])
	}
	allowed := map[string]bool{}
	for _, node := range cleanMock.Nodes {
		if strings.Contains(node.Type, "rssFeedRead") || strings.Contains(node.Type, "chainLlm") || strings.HasSuffix(node.Type, ".gmail") || node.Type == "n8n-nodes-base.dataTable" {
			allowed[node.Name] = true
		}
	}
	for _, name := range changed {
		if !allowed[name] {
			t.Errorf("test copy changed node %s, only feed, AI answer, approval, send and the failure-log stand-in may change", name)
		}
	}
	// Other local nodes such as removeDuplicates stay exactly unchanged.
	for _, node := range testCopy.Nodes {
		if strings.Contains(node.Type, "removeDuplicates") {
			if original, found := originalByName[node.Name]; found && (!jsonEqual(original.Parameters, node.Parameters) || original.Type != node.Type) {
				t.Errorf("test copy changed local node %s", node.Name)
			}
		}
	}
	// The model sub-node is removed when chainLlm is replaced by the AI-answer stand-in.
	for _, node := range testCopy.Nodes {
		if strings.Contains(node.Type, "lmChatOpenRouter") {
			t.Errorf("test copy must replace the AI answer and remove the model sub-node, got %+v", node)
		}
	}
}

func jsonEqual(first any, second any) bool {
	firstJSON, _ := json.Marshal(first)   //nolint:errchkjson // marshalling a plain test fixture cannot fail, and this helper has no *testing.T
	secondJSON, _ := json.Marshal(second) //nolint:errchkjson // marshalling a plain test fixture cannot fail, and this helper has no *testing.T
	return bytes.Equal(firstJSON, secondJSON)
}

// T3/S02-037: the scenario test copies are genuinely different workflows, not one workflow with URL fragments.
func TestN8nTestCopyScenariosChangeRealNodeSettings(t *testing.T) {
	store := compileN8nSlice19Product(t)
	mockText, _ := store.ReadFile("exports/n8n/workflow.mock.json")
	var mock buildmodels.N8nWorkflow
	if err := json.Unmarshal(mockText, &mock); err != nil {
		t.Fatal(err)
	}
	cases := map[string]n8ntarget.N8nTestCopyOptions{
		"full_run":        {SampleTitle: simulate.ProofSampleNewsTitle, SampleLink: simulate.ProofSampleNewsLink, AIAnswer: "Summary of " + simulate.ProofSampleNewsTitle},
		"empty_input":     {FeedEmpty: true},
		"source_fails":    {SourceFails: true},
		"output_refused":  {SendRefused: true},
		"approval_reject": {Approval: n8ntarget.N8nTestCopyRejected},
	}
	encoded := map[string]string{}
	for name, options := range cases {
		copied, err := n8ntarget.BuildTestCopy(mock, options)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if problems := n8ntarget.FindEmptySettings(copied); len(problems) != 0 {
			t.Errorf("%s test copy has empty settings: %v", name, problems)
		}
		var feedCode string
		for _, node := range copied.Nodes {
			if node.Name == "fetch_news" {
				feedCode, _ = node.Parameters["jsCode"].(string)
			}
		}
		if !strings.Contains(feedCode, "return [{json:") && !strings.Contains(feedCode, "return [];") && !strings.Contains(feedCode, `throw new Error("forge_source_failed`) {
			t.Errorf("%s feed stand-in has no executable code: %q", name, feedCode)
		}
		raw, err := json.Marshal(copied)
		if err != nil {
			t.Fatalf("%s: could not marshal test copy: %v", name, err)
		}
		encoded[name] = string(raw)
	}
	if encoded["full_run"] == encoded["empty_input"] || encoded["empty_input"] == encoded["source_fails"] || encoded["source_fails"] == encoded["output_refused"] {
		t.Errorf("scenario test copies must differ in their workflow JSON")
	}
	if strings.Contains(encoded["empty_input"], "#empty_input") || strings.Contains(encoded["source_fails"], "#source_fails") {
		t.Errorf("test copies must carry real stand-in code, not URL fragments")
	}
	if !strings.Contains(encoded["source_fails"], "forge_source_failed: the news source failed") || !strings.Contains(encoded["empty_input"], "return [];") {
		t.Errorf("test copies must carry distinct failure/empty stand-ins")
	}
}

// T3: a real pinned n8n container test. When docker or the pinned image is unavailable it reports
// "not checked: <reason>" and skips; it never passes.
func TestN8nPinnedContainerImportCheck(t *testing.T) {
	t.Parallel()
	store := compileN8nSlice19Product(t)
	runner := processadapters.NewN8nContainerRunner(processadapters.NewProcessRunner(), processadapters.DescribeN8nImage("2.50.14"))
	report, err := simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", runner, n8nSlice19TestHash)
	if err != nil {
		t.Fatalf("real n8n check failed unexpectedly: %v", err)
	}
	if report.Levels[1].Status == simulate.N8nCheckNotChecked {
		if !strings.Contains(report.Levels[1].Detail, "not checked: ") {
			t.Errorf("a skipped real container check must say not checked with its reason, got %+v", report.Levels[1])
		}
		t.Skip(report.Levels[1].Detail)
	}
	if report.Levels[1].Status != simulate.N8nCheckPassed {
		t.Fatalf("expected the pinned container import to pass when available, got %+v", report)
	}
	switch report.Levels[2].Status {
	case simulate.N8nCheckPassed:
		t.Logf("real container run check: %+v", report.Levels[2])
	case simulate.N8nCheckNotChecked:
		t.Skip(report.Levels[2].Detail)
	default:
		t.Fatalf("expected the pinned container run check result, got %+v", report.Levels[2])
	}
}

// S06-074: the real proof runner uses the pinned container test copy; when docker or the image is unavailable it
// skips with "not checked: <reason>" and never reports a passing sheet.
func TestN8nPinnedContainerProofSheetIsNotCheckedWhenUnavailable(t *testing.T) {
	t.Parallel()
	store := compileN8nSlice19Product(t)
	runner := processadapters.NewN8nContainerRunner(processadapters.NewProcessRunner(), processadapters.DescribeN8nImage("2.50.14"))
	service := simulate.NewProofService(types.ProofDependencies{
		SpecService: &proofSpecFake{spec: proofDemoSpec()}, IntentService: &proofIntentFake{intent: proofDemoIntent("n8n")},
		ProjectFileStore: store, N8nContainer: runner,
	}, types.ProofSettings{ProjectDirectory: "/project"}, testutil.DiscardLogger(), testutil.FixedClock())
	sheet, err := service.RunProof(context.Background())
	if err != nil {
		t.Fatalf("real n8n proof: %v", err)
	}
	for _, row := range sheet.Rows {
		if row.ID == verifymodels.ProofRowRealEmail {
			continue
		}
		if row.Status == verifymodels.ProofStatusNotDone {
			if !strings.Contains(row.Detail, "not checked: ") {
				t.Errorf("not-done row must say not checked with its reason, got %+v", row)
			}
			t.Skip(row.Detail)
		}
		if row.Status != verifymodels.ProofStatusPassed {
			t.Errorf("row %s failed in the real pinned container: %+v", row.ID, row)
		}
	}
}

// BLOCKER: n8n simulate uses the S02 container import/test-copy check and never runs node on workflow.json.
func TestN8nSimulateUsesTheContainerCheckNotNode(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "n8n", Hosting: sharedmodels.HostingN8nSelfHosted}
	source := compileN8nSlice19Product(t)
	for _, name := range []string{"workflow.json", "workflow.mock.json", "compile-report.json", "forge_workflow.json"} {
		content, err := source.ReadFile("exports/n8n/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if err := fixture.projectStore.WriteFile("exports/n8n/"+name, content); err != nil {
			t.Fatal(err)
		}
	}
	container := demoN8nProofContainer()
	fixture.n8nContainer = container

	layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())
	if err != nil {
		t.Fatalf("n8n simulate: %v", err)
	}
	if len(fixture.nodeRunner.runRequests) != 0 || fixture.nodeRunner.versionCalls != 0 {
		t.Errorf("n8n simulate must not run node or check node version, got %d runs and %d version checks", len(fixture.nodeRunner.runRequests), fixture.nodeRunner.versionCalls)
	}
	if len(container.imported) == 0 || !strings.Contains(string(container.imported[0]), `"nodes"`) {
		t.Errorf("expected the S02 import check with workflow.json, got %d imports", len(container.imported))
	}
	if len(container.executed) == 0 || !strings.Contains(string(container.executed[0]), "forge_send") {
		t.Errorf("expected the S02 test copy run in the container, got %d executions", len(container.executed))
	}
	if layer.Status != sharedmodels.CheckStatusPass {
		t.Errorf("expected a passing n8n container check layer, got %s notes %v", layer.Status, layer.Notes)
	}
	if !strings.Contains(strings.Join(layer.Notes, " | "), "n8n product check passed") {
		t.Errorf("expected the n8n check note, got %v", layer.Notes)
	}
	run := fixture.savedRun(t, runID)
	if run.TestedFolder != "exports/n8n" || run.TestStatus != "tested" || run.HarnessExitCode != 0 {
		t.Errorf("unexpected saved n8n run %+v", run)
	}
	if !strings.Contains(strings.Join(run.Layer.Notes, " | "), "tested folder: exports/n8n (tested)") {
		t.Errorf("expected the tested folder note for a passing check, got %v", run.Layer.Notes)
	}
}

// BLOCKER: an unavailable n8n container is not checked (unknown), never passed, and still never runs node.
func TestN8nSimulateUnavailableContainerIsUnknownNotPassed(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "n8n", Hosting: sharedmodels.HostingN8nSelfHosted}
	source := compileN8nSlice19Product(t)
	for _, name := range []string{"workflow.json", "workflow.mock.json", "compile-report.json", "forge_workflow.json"} {
		content, _ := source.ReadFile("exports/n8n/" + name)
		if err := fixture.projectStore.WriteFile("exports/n8n/"+name, content); err != nil {
			t.Fatal(err)
		}
	}
	fixture.n8nContainer = &fakeN8nContainer{available: false, unavailableReason: "docker is not installed"}

	layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())
	if err != nil {
		t.Fatalf("unavailable container should be unknown, not an error: %v", err)
	}
	if layer.Status == sharedmodels.CheckStatusPass || layer.Status != sharedmodels.CheckStatusUnknown {
		t.Errorf("expected unknown layer for unavailable container, got %s notes %v", layer.Status, layer.Notes)
	}
	if !strings.Contains(strings.Join(layer.Notes, " | "), "not checked: docker is not installed") {
		t.Errorf("expected not checked reason in notes, got %v", layer.Notes)
	}
	if len(fixture.nodeRunner.runRequests) != 0 || fixture.nodeRunner.versionCalls != 0 {
		t.Errorf("n8n simulate must not fall back to node, got %d runs", len(fixture.nodeRunner.runRequests))
	}
	run := fixture.savedRun(t, runID)
	if run.TestedFolder != "" || run.TestStatus != "" {
		t.Errorf("an unavailable check must not claim a tested folder or status, got %q %q", run.TestedFolder, run.TestStatus)
	}
	if notes := strings.Join(run.Layer.Notes, " | "); strings.Contains(notes, "tested folder:") || strings.Contains(notes, "(tested)") {
		t.Errorf("an unavailable check must not add a tested folder note, got %v", run.Layer.Notes)
	}
}

// BLOCKER: a failed n8n import is a failed layer, never a node fallback.
func TestN8nSimulateFailedImportFailsTheLayer(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "n8n", Hosting: sharedmodels.HostingN8nSelfHosted}
	source := compileN8nSlice19Product(t)
	for _, name := range []string{"workflow.json", "workflow.mock.json", "compile-report.json", "forge_workflow.json"} {
		content, _ := source.ReadFile("exports/n8n/" + name)
		if err := fixture.projectStore.WriteFile("exports/n8n/"+name, content); err != nil {
			t.Fatal(err)
		}
	}
	fixture.n8nContainer = &fakeN8nContainer{available: true, importExitCode: 1, importStderr: "bad workflow"}

	layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())
	if err != nil {
		t.Fatalf("failed check should be a failed layer, not an error: %v", err)
	}
	if layer.Status != sharedmodels.CheckStatusFail || len(layer.Failures) == 0 {
		t.Errorf("expected failed layer with failure, got %s failures %v notes %v", layer.Status, layer.Failures, layer.Notes)
	}
	if len(fixture.nodeRunner.runRequests) != 0 {
		t.Errorf("n8n simulate must not run node, got %d runs", len(fixture.nodeRunner.runRequests))
	}
	run := fixture.savedRun(t, runID)
	if run.TestedFolder != "" || run.TestStatus != "" {
		t.Errorf("a failed check must not claim a tested folder or status, got %q %q", run.TestedFolder, run.TestStatus)
	}
	if notes := strings.Join(run.Layer.Notes, " | "); strings.Contains(notes, "tested folder:") || strings.Contains(notes, "(tested)") {
		t.Errorf("a failed check must not add a tested folder note, got %v", run.Layer.Notes)
	}
}

// F2 (slice 19 review): level 1 and the proof runner require label hash == compile-report hash == current spec hash.
func TestN8nProductCheckRejectsStaleSpecHashesInLabelAndReport(t *testing.T) {
	// Label edited to another hash: label and compile-report disagree.
	labelMismatch := compileN8nSlice19Product(t)
	labelText, _ := labelMismatch.ReadFile("exports/n8n/forge_workflow.json")
	labelText = []byte(strings.Replace(string(labelText), n8nSlice19TestHash, strings.Repeat("b", 64), 1))
	_ = labelMismatch.WriteFile("exports/n8n/forge_workflow.json", labelText)
	var importError *builderrors.ErrN8nImportFailed
	report, err := simulate.CheckN8nProduct(context.Background(), labelMismatch, "exports/n8n", &fakeN8nContainer{available: true}, n8nSlice19TestHash)
	if err == nil || !errors.As(err, &importError) {
		t.Fatalf("expected ErrN8nImportFailed when label and report hashes differ, got %v", err)
	}
	if report.Levels[0].Status != simulate.N8nCheckFailed || !strings.Contains(report.Levels[0].Detail, "spec hash") {
		t.Errorf("expected level 1 to name the spec hash mismatch, got %+v", report.Levels[0])
	}

	// Old product: label and report both hold another build's hash, not the current spec hash.
	stale := compileN8nSlice19Product(t)
	for _, name := range []string{"forge_workflow.json", "compile-report.json"} {
		content, _ := stale.ReadFile("exports/n8n/" + name)
		content = []byte(strings.Replace(string(content), n8nSlice19TestHash, strings.Repeat("b", 64), 1))
		_ = stale.WriteFile("exports/n8n/"+name, content)
	}
	report, err = simulate.CheckN8nProduct(context.Background(), stale, "exports/n8n", &fakeN8nContainer{available: true}, n8nSlice19TestHash)
	if err == nil || !errors.As(err, &importError) {
		t.Fatalf("expected ErrN8nImportFailed for a stale product, got %v", err)
	}
	if report.Levels[0].Status != simulate.N8nCheckFailed || !strings.Contains(strings.ToLower(report.Levels[0].Detail), "spec hash") {
		t.Errorf("expected level 1 to reject the stale spec hash, got %+v", report.Levels[0])
	}

	// The proof runner uses the current spec hash too: a stale folder fails every row before any import.
	container := demoN8nProofContainer()
	service := simulate.NewProofService(types.ProofDependencies{
		SpecService: &proofSpecFake{spec: proofDemoSpec()}, IntentService: &proofIntentFake{intent: proofDemoIntent("n8n")},
		ProjectFileStore: stale, N8nContainer: container,
	}, types.ProofSettings{ProjectDirectory: "/project"}, testutil.DiscardLogger(), testutil.FixedClock())
	sheet, err := service.RunProof(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !sheet.Failed() {
		t.Fatalf("expected a stale n8n product to fail the proof sheet, got %+v", sheet)
	}
	for _, row := range sheet.Rows {
		if row.ID != verifymodels.ProofRowRealEmail && row.Status != verifymodels.ProofStatusFailed {
			t.Errorf("row %s should fail for a stale product, got %+v", row.ID, row)
		}
	}
	if len(container.imported) != 0 {
		t.Errorf("a stale product must fail rules before import, got %d imports", len(container.imported))
	}
}

// F9 (slice 19 review): level 1 validates block settings/bindings and refuses secret-like values in product files.
func TestN8nRulesLevelRefusesInvalidBlockSettingsAndSecretValues(t *testing.T) {
	base := compileN8nSlice19Product(t)
	workflowText, _ := base.ReadFile("exports/n8n/workflow.json")
	cases := []struct {
		name        string
		from        string
		to          string
		wantContain string
	}{
		{name: "invalid block setting", from: `"operation": "removeItemsSeenInPreviousExecutions"`, to: `"operation": "wrongOperation"`, wantContain: "operation"},
		{name: "secret-like value", from: `"subject": "Daily news"`, to: `"subject": "sk-live-secret-value"`, wantContain: "secret"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if !strings.Contains(string(workflowText), testCase.from) {
				t.Fatalf("demo workflow does not contain %s:\n%s", testCase.from, workflowText)
			}
			store := storage.NewMemoryFileStore()
			for _, name := range []string{"workflow.mock.json", "compile-report.json", "forge_workflow.json"} {
				content, _ := base.ReadFile("exports/n8n/" + name)
				_ = store.WriteFile("exports/n8n/"+name, content)
			}
			_ = store.WriteFile("exports/n8n/workflow.json", []byte(strings.Replace(string(workflowText), testCase.from, testCase.to, 1)))
			report, err := simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", &fakeN8nContainer{available: true}, n8nSlice19TestHash)
			var importError *builderrors.ErrN8nImportFailed
			if err == nil || !errors.As(err, &importError) {
				t.Fatalf("expected level 1 to fail, got %v", err)
			}
			if report.Levels[0].Status != simulate.N8nCheckFailed || !strings.Contains(strings.ToLower(report.Levels[0].Detail), testCase.wantContain) {
				t.Errorf("expected level 1 detail to contain %q, got %+v", testCase.wantContain, report.Levels[0])
			}
		})
	}
}

// F4 (slice 19 review): the feed stand-in returns the real rssFeedRead item shape, not a wrapper object with items.
func TestN8nTestCopyFeedStandInReturnsRealRssFeedItemShape(t *testing.T) {
	mockText, _ := compileN8nSlice19Product(t).ReadFile("exports/n8n/workflow.mock.json")
	var mock buildmodels.N8nWorkflow
	if err := json.Unmarshal(mockText, &mock); err != nil {
		t.Fatal(err)
	}
	feedCode := func(options n8ntarget.N8nTestCopyOptions) string {
		t.Helper()
		copied, err := n8ntarget.BuildTestCopy(mock, options)
		if err != nil {
			t.Fatal(err)
		}
		for _, node := range copied.Nodes {
			if node.Name == "fetch_news" {
				code, _ := node.Parameters["jsCode"].(string)
				return code
			}
		}
		t.Fatal("fetch_news node missing from test copy")
		return ""
	}
	sample := feedCode(n8ntarget.N8nTestCopyOptions{SampleTitle: "Hello", SampleLink: "https://example.com/hello"})
	if strings.Contains(sample, "items:") || !strings.Contains(sample, `title: "Hello"`) || !strings.Contains(sample, `link: "https://example.com/hello"`) {
		t.Errorf("sample feed stand-in must return one top-level rssFeedRead item, got %q", sample)
	}
	empty := feedCode(n8ntarget.N8nTestCopyOptions{FeedEmpty: true})
	if strings.Contains(empty, "items:") || !strings.Contains(empty, "return [];") {
		t.Errorf("empty feed stand-in must return no items like rssFeedRead, got %q", empty)
	}
	failed := feedCode(n8ntarget.N8nTestCopyOptions{SourceFails: true})
	if strings.Contains(failed, "items:") || !strings.Contains(failed, `throw new Error("forge_source_failed`) {
		t.Errorf("source-failure stand-in must fail the node like a real read error, got %q", failed)
	}
}

// R8 (slice 19 review): CheckN8nProduct requires the current spec hash, so the label, report and current hash always agree.
func TestN8nProductCheckRequiresCurrentSpecHash(t *testing.T) {
	store := compileN8nSlice19Product(t)
	report, err := simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", &fakeN8nContainer{available: true}, "")
	var importError *builderrors.ErrN8nImportFailed
	if err == nil || !errors.As(err, &importError) {
		t.Fatalf("expected ErrN8nImportFailed without a current spec hash, got %v", err)
	}
	if report.Levels[0].Status != simulate.N8nCheckFailed || !strings.Contains(report.Levels[0].Detail, "spec hash") {
		t.Errorf("expected level 1 to require the current spec hash, got %+v", report.Levels[0])
	}
}

// R9 (slice 19 review): level 1 validates workflow.mock.json as well as workflow.json.
func TestN8nRulesLevelValidatesWorkflowMock(t *testing.T) {
	base := compileN8nSlice19Product(t)
	mockText, _ := base.ReadFile("exports/n8n/workflow.mock.json")
	brokenMock := strings.Replace(string(mockText), `"https://example.com/feed.xml"`, `""`, 1)
	if brokenMock == string(mockText) {
		t.Fatal("demo mock workflow has no feed URL to empty")
	}
	store := storage.NewMemoryFileStore()
	for _, name := range []string{"workflow.json", "compile-report.json", "forge_workflow.json"} {
		content, _ := base.ReadFile("exports/n8n/" + name)
		_ = store.WriteFile("exports/n8n/"+name, content)
	}
	_ = store.WriteFile("exports/n8n/workflow.mock.json", []byte(brokenMock))
	report, err := simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", &fakeN8nContainer{available: true}, n8nSlice19TestHash)
	var importError *builderrors.ErrN8nImportFailed
	if err == nil || !errors.As(err, &importError) {
		t.Fatalf("expected level 1 to fail for an empty setting in workflow.mock.json, got %v", err)
	}
	if report.Levels[0].Status != simulate.N8nCheckFailed || !strings.Contains(report.Levels[0].Detail, "workflow.mock.json") {
		t.Errorf("expected level 1 to name workflow.mock.json, got %+v", report.Levels[0])
	}
}

// F8 (slice 19 review): TODO inside real prompt or URL text is not a placeholder; a TODO marker is.
func TestN8nFindPlaceholdersAcceptsTodoTextButFlagsPlaceholderMarkers(t *testing.T) {
	workflow := buildmodels.N8nWorkflow{Nodes: []buildmodels.N8nNode{{
		Name: "write", Type: "n8n-nodes-base.code",
		Parameters: map[string]any{"text": "Summarize my TODO list", "url": "https://example.com/todo"},
	}}}
	if problems := n8ntarget.FindPlaceholders(workflow); len(problems) != 0 {
		t.Errorf("valid TODO text/url must not be a placeholder, got %v", problems)
	}
	for _, marker := range []string{"TODO", "TODO: write the prompt", "placeholder text", "Use the Forge prompt prompts/draft.md here."} {
		bad := buildmodels.N8nWorkflow{Nodes: []buildmodels.N8nNode{{Name: "write", Parameters: map[string]any{"text": marker}}}}
		if problems := n8ntarget.FindPlaceholders(bad); len(problems) == 0 {
			t.Errorf("placeholder marker %q must be refused", marker)
		}
	}
}
