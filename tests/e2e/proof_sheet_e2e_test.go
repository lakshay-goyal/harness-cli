//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/compile-target/typescript"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// proofBlockE2ESpec is the S02 news email workflow built from blocks, with a connector read so the simulator and
// the proof runner can use the same local fixture files.
func proofBlockE2ESpec(withFailureLog bool) *designmodels.WorkflowSpec {
	spec := &designmodels.WorkflowSpec{
		Version: 1, ID: "proof-news", Intent: ".forge/intent.yaml",
		Target:  &sharedmodels.ProductTarget{Framework: intakemodels.FrameworkTypeScript, Hosting: sharedmodels.HostingThisComputer},
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 * * * *", Timezone: "UTC"},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"News": {Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{
				"items": {Type: "array", Items: &designmodels.JSONSchemaSubset{Type: "object", Properties: map[string]designmodels.JSONSchemaSubset{
					"title": {Type: "string"}, "link": {Type: "string"},
				}}},
			}},
		},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "fetch_news", Kind: designmodels.NodeKindAction, Uses: "mcp:news/read", Effects: designmodels.NodeEffectRead, Out: designmodels.NodeOutput{Schema: "News"}},
			{ID: "new_items", Kind: designmodels.NodeKindTransform, Block: "list.new_only", Settings: map[string]any{"key": "link"}, In: map[string]string{"items": "fetch_news.out.items"}},
			{ID: "has_news", Kind: designmodels.NodeKindBranch, Block: "flow.condition", Settings: map[string]any{"field": "items", "not_equals": []any{}, "true_node": "write_summary", "false_node": "nothing_new"}, In: map[string]string{"items": "new_items.out.items"}},
			{ID: "write_summary", Kind: designmodels.NodeKindLLM, Block: "text.write", Settings: map[string]any{"prompt": "Summarise the news items."}, In: map[string]string{"items": "new_items.out.items"}},
			{ID: "ask", Kind: designmodels.NodeKindHuman, Block: "approval.ask", Settings: map[string]any{"channel": "cli", "message": "Send the news email?"}, In: map[string]string{"text": "write_summary.out.text"}},
			{ID: "send_email", Kind: designmodels.NodeKindAction, Block: "email.send", Settings: map[string]any{"to": "owner@example.com", "subject": "Daily news", "body": "{{ write_summary.out.text }}"}},
			{ID: "nothing_new", Kind: designmodels.NodeKindAction, Block: "log.write", Settings: map[string]any{"message": "nothing new", "level": "info"}},
		},
		Edges: [][2]string{
			{"start", "fetch_news"}, {"fetch_news", "new_items"}, {"new_items", "has_news"},
			{"has_news", "write_summary"}, {"has_news", "nothing_new"}, {"write_summary", "ask"}, {"ask", "send_email"},
		},
	}
	if withFailureLog {
		spec.OnError = &designmodels.SpecErrorPolicy{Notify: "log:"}
	}
	return spec
}

// proofBlockE2EProject seeds a project with the block workflow, compiled TypeScript product and passed phases.
func proofBlockE2EProject(t *testing.T, withFailureLog bool) (string, []string) {
	t.Helper()
	waveSixRequireNode(t)
	workingDirectory := t.TempDir()
	environment := forgeEnvironment(workingDirectory, "FORGE_PROJECT_DIR="+workingDirectory)
	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "init", "demo", "--goal", "email the news")
	if exitCode != 0 {
		t.Fatalf("forge init exited %d: %s", exitCode, errorOutput)
	}
	saveE2EOpenRouterKey(t, workingDirectory)
	forgeStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
	intent := testutil.NewXPostingIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: intakemodels.FrameworkTypeScript, Hosting: sharedmodels.HostingThisComputer}
	intake.SetFramework(intent, intakemodels.FrameworkTypeScript)
	intentRepository := intakerepositories.NewIntentRepository(forgeStore)
	contentHash, err := intake.NewIntentService(intentRepository, testutil.DiscardLogger()).IntentHash(intent)
	if err != nil {
		t.Fatalf("could not hash the intent: %v", err)
	}
	intent.Signature = &intakemodels.IntentSignature{SignedBy: "user", SignedAt: time.Now().UTC(), ContentHash: contentHash}
	if err := intentRepository.SaveIntent(intent); err != nil {
		t.Fatalf("could not save the intent: %v", err)
	}
	pythonWriteConfig(t, workingDirectory, `{"schema_version":1,"framework":"typescript","answers":[],"decisions":[]}`)
	spec := proofBlockE2ESpec(withFailureLog)
	specRepository := designrepositories.NewSpecRepository(forgeStore)
	if err := specRepository.SaveSpec(designmodels.DefaultSpecPath, spec); err != nil {
		t.Fatalf("could not save the spec: %v", err)
	}
	specService := design.NewSpecService(specRepository, testutil.DiscardLogger())
	target, err := typescript.NewTarget(assets.TypeScriptTemplateFiles, assets.TypeScriptRuntimeFiles, specService.SpecHash)
	if err != nil {
		t.Fatalf("could not build the TypeScript target: %v", err)
	}
	if _, err := target.Compile(spec, intent, storage.NewLocalFileStore(workingDirectory)); err != nil {
		t.Fatalf("could not compile the TypeScript product: %v", err)
	}
	writeProofBlockFixtures(t, workingDirectory)
	waveSevenPassPhasesUpToVerify(t, forgeStore)
	waveSixSeedVerifyPassed(t, workingDirectory)
	return workingDirectory, environment
}

// writeProofBlockFixtures writes the simulation fixtures the harness and the product share.
func writeProofBlockFixtures(t *testing.T, workingDirectory string) {
	t.Helper()
	fixturesDirectory := filepath.Join(workingDirectory, "tests", "fixtures")
	if err := os.MkdirAll(fixturesDirectory, 0o755); err != nil {
		t.Fatal(err)
	}
	connectorFixture := map[string]any{
		"schema_version": 1, "connector": "news", "calls": []any{
			map[string]any{"operation": "read", "repeat": true, "result": map[string]any{
				"items": []any{map[string]any{"title": "Proof News: AI agents ship", "link": "https://example.com/news/1"}},
			}},
		},
	}
	llmFixture := []any{map[string]any{
		"text": "Summary of Proof News: AI agents ship", "model": "fixture", "stopReason": "end_turn", "inputTokens": 1, "outputTokens": 1,
	}}
	for name, content := range map[string]any{"connector_responses.json": connectorFixture, "llm_responses.json": llmFixture} {
		encoded, err := json.MarshalIndent(content, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fixturesDirectory, name), encoded, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// simulateProofProject runs forge simulate on the project and returns the output and saved run id.
func simulateProofProject(t *testing.T, workingDirectory string, environment []string) (string, string, string, int) {
	t.Helper()
	output, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "simulate", "--window", "1h", "--seed", "42")
	match := waveSixSimulationRunPattern.FindStringSubmatch(output)
	runID := ""
	if match != nil {
		runID = match[1]
	}
	return output, errorOutput, runID, exitCode
}

// readProofRun loads the saved simulation run result.json.
func readProofRun(t *testing.T, workingDirectory string, runID string) verifymodels.SimulationRun {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(workingDirectory, ".forge", "sim", runID, "result.json"))
	if err != nil {
		t.Fatalf("could not read result.json: %v", err)
	}
	var run verifymodels.SimulationRun
	if err := json.Unmarshal(content, &run); err != nil {
		t.Fatalf("result.json is not JSON: %v", err)
	}
	return run
}

// T6/T7: forge simulate on a block workflow prints the proof sheet, saves it, renders it in forge report, and a
// failed proof row exits 6 and blocks the simulate phase.
func TestForgeSimulateRunsTheProofSheetOnABlockWorkflow(t *testing.T) {
	workingDirectory, environment := proofBlockE2EProject(t, true)

	output, errorOutput, runID, exitCode := simulateProofProject(t, workingDirectory, environment)
	if exitCode != 0 {
		t.Fatalf("forge simulate exited %d: %s\nstdout:\n%s", exitCode, errorOutput, output)
	}
	for _, wanted := range []string{
		"Proof sheet:", "Product tested: TypeScript project", "framework_steps: 0",
		"Full run with sample news", "passed", "One real email to you", `not done yet. Say "send one test"`,
		"Forge does not test speed or heavy use.",
	} {
		if !strings.Contains(output, wanted) {
			t.Errorf("expected %q in simulate output:\n%s", wanted, output)
		}
	}
	run := readProofRun(t, workingDirectory, runID)
	if run.Proof == nil || len(run.Proof.Rows) == 0 {
		t.Fatalf("expected the proof sheet saved in result.json, got %+v", run.Proof)
	}
	realEmailFound := false
	for _, row := range run.Proof.Rows {
		if row.ID == verifymodels.ProofRowRealEmail {
			realEmailFound = true
			if row.Status != verifymodels.ProofStatusNotDone {
				t.Errorf("the real-email row must stay not done, got %+v", row)
			}
		}
	}
	if !realEmailFound {
		t.Errorf("expected the real-email row in %+v", run.Proof.Rows)
	}

	// forge report renders the proof sheet from a report containing this saved simulation.
	forgeStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
	report := &verifymodels.VerifyReport{
		SchemaVersion: verifymodels.CurrentVerifyReportSchemaVersion, Workflow: "proof-news", Verdict: verifymodels.VerdictPass,
		Layers: map[string]verifymodels.LayerResult{verifymodels.LayerL3: {
			Status:     sharedmodels.CheckStatusPass,
			Simulation: &verifymodels.SimulationResult{RunID: runID, Window: "1h", Proof: run.Proof},
		}},
		CreatedAt: time.Now().UTC(),
	}
	if _, err := verifyrepositories.NewReportRepository(forgeStore).SaveReport(report); err != nil {
		t.Fatalf("could not save the report: %v", err)
	}
	reportOutput, reportErrors, reportExit := runForgeWithEnvironment(t, workingDirectory, environment, "report", "--out", "proof-report.html")
	if reportExit != 0 {
		t.Fatalf("forge report exited %d: %s\n%s", reportExit, reportErrors, reportOutput)
	}
	page, err := os.ReadFile(filepath.Join(workingDirectory, "proof-report.html"))
	if err != nil {
		// The report service may write under the reports folder when the project store path resolves there.
		page, err = os.ReadFile(filepath.Join(workingDirectory, ".forge", "reports", "proof-report.html"))
	}
	if err != nil {
		t.Fatalf("could not read the rendered proof report: %v\n%s", err, reportOutput)
	}
	for _, wanted := range []string{"Proof sheet", "Product tested: TypeScript project", "Full run with sample news", "One real email to you", "not done"} {
		if !strings.Contains(string(page), wanted) {
			t.Errorf("expected %q in the rendered report", wanted)
		}
	}
}

func TestForgeSimulateFailsThePhaseWhenAProofRowFails(t *testing.T) {
	workingDirectory, environment := proofBlockE2EProject(t, false)

	output, errorOutput, runID, exitCode := simulateProofProject(t, workingDirectory, environment)
	if exitCode != 6 {
		t.Fatalf("expected forge simulate exit 6 for a failed proof row, got %d\nstdout:\n%s\nstderr:\n%s", exitCode, output, errorOutput)
	}
	if !strings.Contains(output, "Proof sheet:") || !strings.Contains(output, "failed:") || !strings.Contains(output, "News site is down") {
		t.Errorf("expected the failed proof sheet in stdout:\n%s", output)
	}
	if !strings.Contains(errorOutput, "proof sheet") {
		t.Errorf("expected the error to name the failed proof sheet, got:\n%s", errorOutput)
	}
	run := readProofRun(t, workingDirectory, runID)
	if run.Proof == nil || !run.Proof.Failed() {
		t.Fatalf("expected the failed proof sheet saved in result.json, got %+v", run.Proof)
	}
	stateContent, err := os.ReadFile(filepath.Join(workingDirectory, ".forge", "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Phases map[string]struct {
			Status string `json:"status"`
		} `json:"phases"`
	}
	if err := json.Unmarshal(stateContent, &state); err != nil {
		t.Fatal(err)
	}
	if state.Phases["simulate"].Status != "blocked" {
		t.Errorf("expected the simulate phase blocked, got %+v", state.Phases["simulate"])
	}
}
