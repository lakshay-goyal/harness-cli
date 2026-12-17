package simulate_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	agentsdk "harness_cli/compile-target/agent-sdk"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/verifymodels"
	simulate "harness_cli/internal/services/simulate"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// testAgentSDKPackage writes a small scripted @anthropic-ai/claude-agent-sdk into the product's node_modules, so
// the proof test drives the real product wiring without the network. Real package tests skip when it is not installed.
func testAgentSDKPackage(t *testing.T, productDirectory string) {
	t.Helper()
	pkgDir := filepath.Join(productDirectory, "node_modules", "@anthropic-ai", "claude-agent-sdk")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgDir, "package.json"), []byte(`{"name":"@anthropic-ai/claude-agent-sdk","version":"0.3.332","type":"module","main":"index.mjs"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	script := `export async function* query({ options }) {
  const hook = options.hooks?.PreToolUse?.[0]?.hooks?.[0];
  if (typeof hook === "function") {
    await hook({ tool_name: "WebSearch", tool_input: { query: "news" }, tool_use_id: "proof-tool-1" });
  }
  yield { type: "system", subtype: "init", session_id: "proof-session" };
  yield { type: "result", subtype: "success", is_error: false, session_id: "proof-session", result: "sdk summary",
    usage: { input_tokens: 30, output_tokens: 10, cache_read_input_tokens: 0, cache_creation_input_tokens: 0 },
    modelUsage: { "qwen/qwen4-35b-a3b": { inputTokens: 30, outputTokens: 10, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, webSearchRequests: 0 } } };
}`
	if err := os.WriteFile(filepath.Join(pkgDir, "index.mjs"), []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
}

// T5: the demo workflow passes every proof sheet row except the real email on the Agent SDK Node engine, and the
// sheet reports framework_steps and the extra agent tools/limit row.
func TestDemoProofSheetAgentSDKPassesEveryRowExceptRealEmail(t *testing.T) {
	nodeCommand := proofNodeCommandOrSkip(t)
	_ = nodeCommand
	project := t.TempDir()
	intent := proofDemoIntent("agent-sdk")
	hash := func(*designmodels.WorkflowSpec) (string, error) { return strings.Repeat("a", 64), nil }
	target, err := agentsdk.NewTarget(assets.AgentSDKTemplateFiles, hash)
	if err != nil {
		t.Fatal(err)
	}
	productDir := filepath.Join(project, "exports", "agent-sdk")
	if _, err := target.Compile(proofDemoSpec(), intent, storage.NewLocalFileStore(productDir)); err != nil {
		t.Fatalf("compile agent-sdk demo: %v", err)
	}
	testAgentSDKPackage(t, productDir)
	service := simulate.NewProofService(types.ProofDependencies{
		SpecService:   &proofSpecFake{spec: proofDemoSpec()},
		IntentService: &proofIntentFake{intent: intent},
		NodeRunner:    execNodeRunner{nodeCommand: nodeCommand},
	}, types.ProofSettings{ProjectDirectory: project}, testutil.DiscardLogger(), testutil.FixedClock())
	sheet, err := service.RunProof(context.Background())
	if err != nil {
		t.Fatalf("proof service: %v", err)
	}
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
