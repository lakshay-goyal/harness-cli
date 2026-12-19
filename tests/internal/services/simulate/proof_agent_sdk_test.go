package simulate_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	agentsdk "harness_cli/compile-target/agent-sdk"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/verifymodels"
	simulate "harness_cli/internal/services/simulate"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// scriptedAgentSDKScript is the scripted @anthropic-ai/claude-agent-sdk used by the no-network product wiring test.
// It answers a normal agent step with a result and runs the guard probe's two PreToolUse reads so the second hits
// the step cap, just as the real SDK calls the hook.
const scriptedAgentSDKScript = `export async function* query({ options }) {
  const probe = Array.isArray(options.allowedTools) && options.allowedTools.length === 1 &&
    options.allowedTools[0] === "Read" && Array.isArray(options.tools) && options.tools.includes("Read");
  yield { type: "system", subtype: "init", session_id: "proof-session" };
  if (probe) {
    const hook = options.hooks?.PreToolUse?.[0]?.hooks?.[0];
    if (typeof hook === "function") {
      await hook({ tool_name: "Read", tool_input: { file_path: "package.json" }, tool_use_id: "probe-1" });
      await hook({ tool_name: "Read", tool_input: { file_path: "package.json" }, tool_use_id: "probe-2" });
    }
    if (options.abortController?.signal.aborted) throw new Error("aborted by guard");
    yield { type: "result", subtype: "error_max_turns", is_error: true, errors: ["max turns"], session_id: "proof-session" };
    return;
  }
  yield { type: "result", subtype: "success", is_error: false, session_id: "proof-session", result: "sdk summary",
    usage: { input_tokens: 30, output_tokens: 10, cache_read_input_tokens: 0, cache_creation_input_tokens: 0 },
    modelUsage: { "qwen/qwen4-35b-a3b": { inputTokens: 30, outputTokens: 10, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, webSearchRequests: 0 } } };
}`

// testAgentSDKPackage writes a small scripted @anthropic-ai/claude-agent-sdk into the product's node_modules, so
// the proof test drives the real product wiring without the network. Real package tests skip when it is not installed.
func testAgentSDKPackage(t *testing.T, productDirectory string) {
	t.Helper()
	testAgentSDKPackageWithScript(t, productDirectory, scriptedAgentSDKScript)
}

// testAgentSDKPackageWithScript writes the scripted @anthropic-ai/claude-agent-sdk package with a given query script.
func testAgentSDKPackageWithScript(t *testing.T, productDirectory string, script string) {
	t.Helper()
	pkgDir := filepath.Join(productDirectory, "node_modules", "@anthropic-ai", "claude-agent-sdk")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "package.json"), []byte(`{"name":"@anthropic-ai/claude-agent-sdk","version":"0.3.332","type":"module","main":"index.mjs"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "index.mjs"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
}

// compileAgentSDKDemoProduct compiles the demo block workflow with the real target templates into project/exports.
func compileAgentSDKDemoProduct(t *testing.T, project string, intent *intakemodels.IntentContract) string {
	t.Helper()
	hash := func(*designmodels.WorkflowSpec) (string, error) { return strings.Repeat("a", 64), nil }
	target, err := agentsdk.NewTarget(assets.AgentSDKTemplateFiles, hash)
	if err != nil {
		t.Fatal(err)
	}
	productDir := filepath.Join(project, "exports", "agent-sdk")
	if _, err := target.Compile(proofDemoSpec(), intent, storage.NewLocalFileStore(productDir)); err != nil {
		t.Fatalf("compile agent-sdk demo: %v", err)
	}
	return productDir
}

func runDemoProofService(t *testing.T, project string, nodeCommand string, intent *intakemodels.IntentContract) *verifymodels.ProofSheet {
	t.Helper()
	service := simulate.NewProofService(types.ProofDependencies{
		SpecService:   &proofSpecFake{spec: proofDemoSpec()},
		IntentService: &proofIntentFake{intent: intent},
		NodeRunner:    execNodeRunner{nodeCommand: nodeCommand},
	}, types.ProofSettings{ProjectDirectory: project}, testutil.DiscardLogger(), testutil.FixedClock())
	sheet, err := service.RunProof(context.Background())
	if err != nil {
		t.Fatalf("proof service: %v", err)
	}
	return sheet
}

func assertDemoProofSheetPassesEveryRowExceptRealEmail(t *testing.T, sheet *verifymodels.ProofSheet) {
	t.Helper()
	if sheet.Framework != "agent-sdk" || sheet.FrameworkSteps == 0 || !strings.Contains(sheet.Header(), "Agent SDK project") {
		t.Fatalf("expected agent-sdk sheet with framework_steps, got %+v", sheet)
	}
	foundExtra := false
	for _, row := range sheet.Rows {
		if row.ID == verifymodels.ProofRowRealEmail {
			if row.Status != verifymodels.ProofStatusNotDone || !strings.Contains(row.Detail, "send one test") {
				t.Errorf("real email row must be not done: %+v", row)
			}
			continue
		}
		if row.ID == verifymodels.ProofRowAgentSDKTools {
			foundExtra = true
		}
		if row.Status != verifymodels.ProofStatusPassed {
			t.Errorf("row %s (%s) should pass: %+v", row.ID, row.Label, row)
		}
	}
	if !foundExtra {
		t.Error("expected the Agent SDK extra tools/limit row")
	}
}

// T5: the demo workflow passes every proof sheet row except the real email on the Agent SDK Node engine, and the
// sheet reports framework_steps and the extra agent tools/limit row. This test uses the scripted package stand-in.
func TestDemoProofSheetAgentSDKPassesEveryRowExceptRealEmail(t *testing.T) {
	nodeCommand := proofNodeCommandOrSkip(t)
	project := t.TempDir()
	intent := proofDemoIntent("agent-sdk")
	productDir := compileAgentSDKDemoProduct(t, project, intent)
	testAgentSDKPackage(t, productDir)
	sheet := runDemoProofService(t, project, nodeCommand, intent)
	assertDemoProofSheetPassesEveryRowExceptRealEmail(t, sheet)
}

// M3: the real @anthropic-ai/claude-agent-sdk package runs the demo proof end to end against the local proof model
// server. It skips honestly unless FORGE_REAL_AGENT_SDK_NODE_MODULES names an installed node_modules with the pinned
// package and its native CLI binary; it never overwrites that package with the scripted stand-in.
func TestDemoProofSheetAgentSDKWithRealPackagePassesEveryRowExceptRealEmail(t *testing.T) {
	nodeCommand := proofNodeCommandOrSkip(t)
	realModules := realAgentSDKNodeModulesOrSkip(t)
	project := t.TempDir()
	intent := proofDemoIntent("agent-sdk")
	productDir := compileAgentSDKDemoProduct(t, project, intent)
	if err := os.Symlink(realModules, filepath.Join(productDir, "node_modules")); err != nil {
		t.Fatalf("could not link the real package node_modules into the product: %v", err)
	}
	sheet := runDemoProofService(t, project, nodeCommand, intent)
	assertDemoProofSheetPassesEveryRowExceptRealEmail(t, sheet)
}

// realAgentSDKNodeModulesOrSkip returns a node_modules folder with the real pinned Agent SDK and its native CLI
// binary, or skips with a clear reason when no scratch package is provided.
func realAgentSDKNodeModulesOrSkip(t *testing.T) string {
	t.Helper()
	modules := strings.TrimSpace(os.Getenv("FORGE_REAL_AGENT_SDK_NODE_MODULES"))
	if modules == "" {
		t.Skip("not checked: FORGE_REAL_AGENT_SDK_NODE_MODULES is not set; real @anthropic-ai/claude-agent-sdk package is not installed")
	}
	content, err := os.ReadFile(filepath.Join(modules, "@anthropic-ai", "claude-agent-sdk", "package.json"))
	if err != nil {
		t.Skipf("not checked: real package is missing in %s: %v", modules, err)
	}
	var manifest struct {
		Name    string `json:"name"`
		Version string `json:"version"`
		Main    string `json:"main"`
	}
	if err := json.Unmarshal(content, &manifest); err != nil || manifest.Name != "@anthropic-ai/claude-agent-sdk" || manifest.Main != "sdk.mjs" {
		t.Skipf("not checked: %s holds a scripted stand-in, not the real @anthropic-ai/claude-agent-sdk package", modules)
	}
	if manifest.Version != "0.3.332" {
		t.Skipf("not checked: %s holds Agent SDK %s, not the pinned 0.3.332", modules, manifest.Version)
	}
	arch := runtime.GOARCH
	if arch == "amd64" {
		arch = "x64"
	}
	nativeDir := filepath.Join(modules, "@anthropic-ai", "claude-agent-sdk-"+runtime.GOOS+"-"+arch)
	binaryName := "claude"
	if runtime.GOOS == "windows" {
		binaryName = "claude.exe"
	}
	if _, err := os.Stat(filepath.Join(nativeDir, binaryName)); err != nil {
		t.Skipf("not checked: native CLI binary package %s is missing in %s: %v", filepath.Base(nativeDir), modules, err)
	}
	return modules
}

// simpleAgentSDKSpec is the old single-agent shape: one agent node and no blocks.
func simpleAgentSDKSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "notes-agent", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Nodes: []designmodels.SpecNode{
			{ID: "read_notes", Kind: designmodels.NodeKindAgent, Prompt: "prompts/read_notes.md", Effects: designmodels.NodeEffectRead,
				Tools: []string{}, StepCap: 1},
		},
	}
}

// simpleAgentSDKJobSearchSpec is the golden job_search_agent shape (trigger node daily feeding agent find_jobs)
// that still compiles as the simple single-agent project.
func simpleAgentSDKJobSearchSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "job-search-agent", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 7 * * 1-5", Timezone: "Europe/London"},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"JobShortlist": {Type: "object", Required: []string{"jobs"}, Properties: map[string]designmodels.JSONSchemaSubset{
				"jobs": {Type: "array", Items: &designmodels.JSONSchemaSubset{Type: "object", Required: []string{"title", "url"}, Properties: map[string]designmodels.JSONSchemaSubset{
					"title": {Type: "string"},
					"url":   {Type: "string", Format: "uri"},
				}}},
			}},
		},
		Secrets: []string{"JOB_FEED_TOKEN"},
		Nodes: []designmodels.SpecNode{
			{ID: "daily", Kind: designmodels.NodeKindTrigger},
			{
				ID: "find_jobs", Kind: designmodels.NodeKindAgent, Model: "claude-sonnet-5-5",
				Prompt: "Find remote jobs today.", Effects: designmodels.NodeEffectRead,
				Tools:   []string{"WebSearch", "WebFetch", "mcp:job-feed/list_postings"},
				StepCap: 12, Timeout: "10m", In: map[string]string{"fired_at": "daily.out.fired_at"},
				Out: designmodels.NodeOutput{Schema: "JobShortlist"}, DataEgress: []string{"boards.greenhouse.io", "jobs.lever.co"},
				Covers: []string{"SC1"},
			},
		},
		Edges: [][2]string{{"daily", "find_jobs"}},
	}
}

// agentSDKGoldenSimpleProofScript answers the golden trigger+agent project's schema and its guard probe.
const agentSDKGoldenSimpleProofScript = `export async function* query({ options }) {
  const probe = Array.isArray(options.allowedTools) && options.allowedTools.length === 1 &&
    options.allowedTools[0] === "Read" && Array.isArray(options.tools) && options.tools.includes("Read");
  yield { type: "system", subtype: "init", session_id: "golden-session" };
  if (probe) {
    const hook = options.hooks?.PreToolUse?.[0]?.hooks?.[0];
    if (typeof hook === "function") {
      await hook({ tool_name: "Read", tool_input: { file_path: "package.json" }, tool_use_id: "probe-1" });
      await hook({ tool_name: "Read", tool_input: { file_path: "package.json" }, tool_use_id: "probe-2" });
    }
    if (options.abortController?.signal.aborted) throw new Error("aborted by guard");
    yield { type: "result", subtype: "error_max_turns", is_error: true, errors: ["max turns"], session_id: "golden-session" };
    return;
  }
  yield { type: "result", subtype: "success", is_error: false, session_id: "golden-session", result: "SDK summary",
    structured_output: { jobs: [{ title: "Proof News: AI agents ship", url: "https://example.com/news/1" }] },
    usage: { input_tokens: 30, output_tokens: 10, cache_read_input_tokens: 0, cache_creation_input_tokens: 0 },
    modelUsage: { "anthropic/claude-sonnet-5.5": { inputTokens: 30, outputTokens: 10, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, webSearchRequests: 0 } } };
}`

// Slice 22 re-validation: a simple product with a trigger node and an agent node reports the agent ran and the
// trigger was accounted for, and the full-run row passes instead of failing "1 of 2 steps ran".
func TestSimpleAgentSDKTriggerAndAgentProofFullRunPasses(t *testing.T) {
	nodeCommand := proofNodeCommandOrSkip(t)
	project := t.TempDir()
	intent := proofDemoIntent("agent-sdk")
	productDir := filepath.Join(project, "exports", "agent-sdk")
	hash := func(*designmodels.WorkflowSpec) (string, error) { return strings.Repeat("a", 64), nil }
	target, err := agentsdk.NewTarget(assets.AgentSDKTemplateFiles, hash)
	if err != nil {
		t.Fatal(err)
	}
	spec := simpleAgentSDKJobSearchSpec()
	if _, err := target.Compile(spec, intent, storage.NewLocalFileStore(productDir)); err != nil {
		t.Fatalf("compile simple trigger+agent agent-sdk project: %v", err)
	}
	testAgentSDKPackageWithScript(t, productDir, agentSDKGoldenSimpleProofScript)
	service := simulate.NewProofService(types.ProofDependencies{
		SpecService:   &proofSpecFake{spec: spec},
		IntentService: &proofIntentFake{intent: intent},
		NodeRunner:    execNodeRunner{nodeCommand: nodeCommand},
	}, types.ProofSettings{ProjectDirectory: project}, testutil.DiscardLogger(), testutil.FixedClock())

	sheet, err := service.RunProof(context.Background())
	if err != nil {
		t.Fatalf("proof service: %v", err)
	}

	for _, row := range sheet.Rows {
		if row.ID != verifymodels.ProofRowFullRun {
			continue
		}
		if row.Status != verifymodels.ProofStatusPassed {
			t.Fatalf("simple trigger+agent full run row should pass, got %+v", row)
		}
		return
	}
	t.Fatal("expected a full run row")
}

// Slice 22 m2: the simple single-agent product answers the full run honestly and marks every other proof scenario
// not done, never passing rows it did not run.
func TestSimpleAgentSDKProofSheetMarksNonFullRunRowsNotDone(t *testing.T) {
	nodeCommand := proofNodeCommandOrSkip(t)
	project := t.TempDir()
	intent := proofDemoIntent("agent-sdk")
	productDir := filepath.Join(project, "exports", "agent-sdk")
	hash := func(*designmodels.WorkflowSpec) (string, error) { return strings.Repeat("a", 64), nil }
	target, err := agentsdk.NewTarget(assets.AgentSDKTemplateFiles, hash)
	if err != nil {
		t.Fatal(err)
	}
	spec := simpleAgentSDKSpec()
	if _, err := target.Compile(spec, intent, storage.NewLocalFileStore(productDir)); err != nil {
		t.Fatalf("compile simple agent-sdk project: %v", err)
	}
	testAgentSDKPackage(t, productDir)
	service := simulate.NewProofService(types.ProofDependencies{
		SpecService:   &proofSpecFake{spec: spec},
		IntentService: &proofIntentFake{intent: intent},
		NodeRunner:    execNodeRunner{nodeCommand: nodeCommand},
	}, types.ProofSettings{ProjectDirectory: project}, testutil.DiscardLogger(), testutil.FixedClock())

	sheet, err := service.RunProof(context.Background())
	if err != nil {
		t.Fatalf("proof service: %v", err)
	}

	if sheet.Framework != "agent-sdk" || sheet.FrameworkSteps == 0 {
		t.Fatalf("expected agent-sdk sheet with framework steps, got %+v", sheet)
	}
	rowsByID := map[string]verifymodels.ProofRow{}
	for _, row := range sheet.Rows {
		rowsByID[row.ID] = row
	}
	if full := rowsByID[verifymodels.ProofRowFullRun]; full.Status != verifymodels.ProofStatusPassed {
		t.Errorf("full run row should pass, got %+v", full)
	}
	if tools := rowsByID[verifymodels.ProofRowAgentSDKTools]; tools.Status != verifymodels.ProofStatusPassed {
		t.Errorf("agent sdk tools row should pass, got %+v", tools)
	}
	for _, rowID := range []string{
		verifymodels.ProofRowRepeatRun, verifymodels.ProofRowEmptyInput, verifymodels.ProofRowSourceFails,
		verifymodels.ProofRowOutputRefused, verifymodels.ProofRowApproval, verifymodels.ProofRowHours24,
	} {
		row := rowsByID[rowID]
		if row.Status != verifymodels.ProofStatusNotDone || !strings.Contains(row.Detail, "not done") || !strings.Contains(row.Detail, "simple single-agent") {
			t.Errorf("row %s should be not done with the unsupported reason, got %+v", rowID, row)
		}
	}
	if sheet.Failed() || !sheet.HasUnrun() {
		t.Errorf("expected an unrun sheet that did not fail, got status %q failed=%v unrun=%v", sheet.Status(), sheet.Failed(), sheet.HasUnrun())
	}
}
