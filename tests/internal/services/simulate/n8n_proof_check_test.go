package simulate_test

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"

	n8ntarget "harness_cli/compile-target/n8n"
	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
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
			runsOutput[index] = map[string]any{}
		}
	}
	return types.N8nContainerRun{Available: true, RunExitCodes: exitCodes, Runs: runsOutput, ExitCode: exitCodes[len(exitCodes)-1]}, nil
}

// demoN8nProofContainer simulates the test copy's local stand-ins so the demo proof sheet can pass without docker.
func demoN8nProofContainer() *fakeN8nContainer {
	return &fakeN8nContainer{available: true, handler: func(workflowJSON []byte, runs int) (types.N8nContainerRun, error) {
		var workflow buildmodels.N8nWorkflow
		if err := json.Unmarshal(workflowJSON, &workflow); err != nil {
			return types.N8nContainerRun{}, err
		}
		sourceFails, emptyInput, refused, rejected, timedOut := false, false, false, false, false
		aiAnswer := "Summary of " + simulate.ProofSampleNewsTitle
		for _, node := range workflow.Nodes {
			if url, _ := node.Parameters["url"].(string); url != "" {
				sourceFails = sourceFails || strings.Contains(url, "#source_fails")
				emptyInput = emptyInput || strings.Contains(url, "#empty_input")
			}
			if code, _ := node.Parameters["jsCode"].(string); code != "" {
				refused = refused || strings.Contains(code, "forge_send_refused: true")
				rejected = rejected || strings.Contains(code, `forge_approval: "rejected"`)
				timedOut = timedOut || strings.Contains(code, `forge_approval: "timed_out"`)
				if match := regexp.MustCompile(`text: "([^"]*)"`).FindStringSubmatch(code); match != nil {
					aiAnswer = match[1]
				}
			}
		}
		runsOutput := []map[string]any{}
		exitCodes := []int{}
		for index := 0; index < runs; index++ {
			outputs := map[string]any{"write_summary": map[string]any{"text": aiAnswer}}
			exitCode := 0
			switch {
			case sourceFails:
				exitCode = 1
				outputs = map[string]any{"nothing_new": map[string]any{"logged": true, "forge_failure_log": true}}
			case emptyInput:
				outputs = map[string]any{"fetch_news": map[string]any{"items": []any{}}}
			case rejected || timedOut:
				state := "rejected"
				if timedOut {
					state = "timed_out"
				}
				outputs = map[string]any{"ask": map[string]any{"approved": false, "forge_approval": state}}
			case refused:
				outputs = map[string]any{
					"send_email":  map[string]any{"sent": false, "forge_send": true, "forge_send_refused": true},
					"nothing_new": map[string]any{"logged": true, "forge_failure_log": true},
				}
			default:
				if index == 0 {
					outputs["send_email"] = map[string]any{"sent": true, "forge_send": true, "forge_send_refused": false}
				}
			}
			runsOutput = append(runsOutput, outputs)
			exitCodes = append(exitCodes, exitCode)
		}
		return types.N8nContainerRun{Available: true, RunExitCodes: exitCodes, Runs: runsOutput, ExitCode: exitCodes[len(exitCodes)-1]}, nil
	}}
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
	report, err := simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", unavailable)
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

	good := &fakeN8nContainer{available: true, executeExitCodes: []int{0, 0}}
	report, err = simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", good)
	if err != nil {
		t.Fatalf("expected all three levels to pass: %v", err)
	}
	if !report.Passed() || len(good.imported) != 1 || len(good.executed) != 1 || good.executeRunCounts[0] != 2 {
		t.Errorf("expected import and two-run test copy check, got report %+v imports %d runs %v", report, len(good.imported), good.executeRunCounts)
	}
	if !strings.Contains(report.RemoveDuplicatesMemory, "removeDuplicates") {
		t.Errorf("expected the removeDuplicates memory finding, got %q", report.RemoveDuplicatesMemory)
	}

	badImport := &fakeN8nContainer{available: true, importExitCode: 1, importStderr: "bad workflow"}
	report, err = simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", badImport)
	var importError *builderrors.ErrN8nImportFailed
	if !errors.As(err, &importError) {
		t.Fatalf("expected ErrN8nImportFailed, got %v", err)
	}
	if report.Levels[1].Status != simulate.N8nCheckFailed || report.Levels[2].Status != simulate.N8nCheckNotChecked {
		t.Errorf("expected level 2 failed and level 3 not checked, got %+v", report.Levels)
	}
}

// T3: level 1 refuses a needs_setup step and empty settings; the test copy replaces only feed, AI answer, approval, send.
func TestN8nRulesLevelRefusesNeedsSetupAndTestCopyReplacesOnlyTheFourControls(t *testing.T) {
	store := compileN8nSlice19Product(t)
	reportText, _ := store.ReadFile("exports/n8n/compile-report.json")
	needsSetup := strings.Replace(string(reportText), `"status": "mapped"`, `"status": "needs_setup"`, 1)
	_ = store.WriteFile("exports/n8n/compile-report.json", []byte(needsSetup))
	var importError *builderrors.ErrN8nImportFailed
	report, err := simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", &fakeN8nContainer{available: true})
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
	testCopy, err := n8ntarget.BuildTestCopy(cleanMock, n8ntarget.N8nTestCopyOptions{FeedURL: "https://example.com/feed.xml#empty_input", AIAnswer: "Summary of test", Approval: n8ntarget.N8nTestCopyRejected, SendRefused: true})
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
	for _, node := range testCopy.Nodes {
		original, found := originalByName[node.Name]
		if !found {
			t.Errorf("test copy invented node %s", node.Name)
			continue
		}
		if original.Type != node.Type || original.TypeVersion != node.TypeVersion || !jsonEqual(original.Parameters, node.Parameters) {
			changed = append(changed, node.Name)
		}
	}
	allowed := map[string]bool{}
	for _, node := range cleanMock.Nodes {
		if strings.Contains(node.Type, "rssFeedRead") || strings.Contains(node.Type, "chainLlm") || strings.HasSuffix(node.Type, ".gmail") {
			allowed[node.Name] = true
		}
	}
	for _, name := range changed {
		if !allowed[name] {
			t.Errorf("test copy changed node %s, only feed, AI answer, approval and send may change", name)
		}
	}
	// Other nodes such as removeDuplicates and dataTable stay exactly unchanged.
	for _, node := range testCopy.Nodes {
		if strings.Contains(node.Type, "removeDuplicates") || strings.Contains(node.Type, "dataTable") {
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
	firstJSON, _ := json.Marshal(first)
	secondJSON, _ := json.Marshal(second)
	return string(firstJSON) == string(secondJSON)
}

// T3: a real pinned n8n container test. When docker or the pinned image is unavailable it reports
// "not checked: <reason>" and skips; it never passes.
func TestN8nPinnedContainerImportCheck(t *testing.T) {
	store := compileN8nSlice19Product(t)
	runner := processadapters.NewN8nContainerRunner(processadapters.NewProcessRunner(), processadapters.DescribeN8nImage("2.50.14"))
	report, err := simulate.CheckN8nProduct(context.Background(), store, "exports/n8n", runner)
	if err != nil {
		t.Fatalf("real n8n check failed unexpectedly: %v", err)
	}
	if report.Levels[1].Status == simulate.N8nCheckNotChecked {
		t.Skip(report.Levels[1].Detail)
	}
	if report.Levels[1].Status != simulate.N8nCheckPassed {
		t.Fatalf("expected the pinned container import to pass when available, got %+v", report)
	}
}
