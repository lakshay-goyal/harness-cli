package blocks_test

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	agentsdk "harness_cli/compile-target/agent-sdk"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/storage"
)

// agentEngineSpec returns a design with one agent.task step with a listed tool and a step cap.
func agentEngineSpec(stepCap int) *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "agent-task", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "research", Kind: designmodels.NodeKindAgent, Block: "agent.task", DataEgress: []string{"allowed.example.com"},
				Settings: map[string]any{"prompt": "Find news.", "tools": []any{"web_search"}, "step_cap": stepCap, "model": "tier:fast"}},
		},
		Edges: [][2]string{{"start", "research"}},
	}
}

// agentEngineCompile compiles a spec and installs a scripted @anthropic-ai/claude-agent-sdk package.
func agentEngineCompile(t *testing.T, spec *designmodels.WorkflowSpec, sdkScript string) string {
	t.Helper()
	project := t.TempDir()
	target, err := agentsdk.NewTarget(assets.AgentSDKTemplateFiles, blockTestHashSpec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := target.Compile(spec, intentForFramework("agent-sdk"), storage.NewLocalFileStore(project)); err != nil {
		t.Fatalf("compile: %v", err)
	}
	pkgFolder := filepath.Join(project, "node_modules", "@anthropic-ai", "claude-agent-sdk")
	if err := os.MkdirAll(pkgFolder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgFolder, "package.json"), []byte(`{"name":"@anthropic-ai/claude-agent-sdk","version":"0.3.332","type":"module","main":"index.mjs"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pkgFolder, "index.mjs"), []byte(sdkScript), 0o644); err != nil {
		t.Fatal(err)
	}
	return project
}

// agentEngineRunScript runs the compiled workflow once in simulate mode and prints the trace span JSON.
const agentEngineRunScript = `import { readFileSync } from "node:fs";
import { join } from "node:path";
import { runWorkflowOnce } from "./src/forge/run_workflow.ts";
import { workflow } from "./src/workflow.ts";
import { EffectGate } from "./src/runtime/effect_gate.ts";
import { IdempotencyStore, idempotencyStorePath } from "./src/runtime/idempotency_store.ts";
import { VirtualClock } from "./src/runtime/clock.ts";
import { runTracePath, readTrace } from "./src/runtime/tracing.ts";
import { createFixtureLlmClient } from "./src/runtime/llm_client.ts";
const stateDirectory = join(process.cwd(), "state");
const runId = "run-20270104T090000-000001";
const clock = new VirtualClock(new Date("2027-01-04T09:00:00Z"));
const now = () => clock.now();
const summary = await runWorkflowOnce(workflow, {
  runId, mode: "simulate", clock, stateDirectory, projectDirectory: process.cwd(), version: workflow.version,
  llm: createFixtureLlmClient([]), connectors: { get: async () => { throw new Error("no connector"); } },
  effectGate: new EffectGate({ mode: "simulate", now, ledgerPath: join(stateDirectory, "ledger.jsonl") }),
  idempotencyStore: new IdempotencyStore(idempotencyStorePath(stateDirectory), now),
  seedBase: runId, traceFile: runTracePath(stateDirectory, runId),
});
const trace = readTrace(runTracePath(stateDirectory, runId));
console.log(JSON.stringify({ summary, span: trace.find((s) => s.node_id === "research") }));
`

func runAgentEngineScript(t *testing.T, project string) map[string]any {
	t.Helper()
	node := typeScriptNodeCommandForBlocks(t)
	scriptPath := filepath.Join(project, "engine_run.ts")
	if err := os.WriteFile(scriptPath, []byte(agentEngineRunScript), 0o644); err != nil {
		t.Fatal(err)
	}
	credentials := filepath.Join(project, "state", "credentials.json")
	if err := os.MkdirAll(filepath.Dir(credentials), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(credentials, []byte(`{"schema_version":1,"openrouter_api_key":"sk-test-key"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), node, "engine_run.ts")
	cmd.Dir = project
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("engine run: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	var result map[string]any
	if err := jsonUnmarshalLast(lines, &result); err != nil {
		t.Fatalf("output not JSON: %v\n%s", err, out)
	}
	return result
}

func jsonUnmarshalLast(lines []string, target any) error {
	return json.Unmarshal([]byte(lines[len(lines)-1]), target)
}

func typeScriptNodeCommandForBlocks(t *testing.T) string {
	t.Helper()
	command := os.Getenv("FORGE_NODE_COMMAND")
	if command == "" {
		command = "node"
	}
	if err := exec.CommandContext(t.Context(), command, "--version").Run(); err != nil {
		t.Skip("node >= 22.18 not available")
	}
	return command
}

// T2/T3: the Node engine calls the Agent SDK step runner for agent.task with the listed tools mapped, invokes
// the SDK, and the step span records its model calls with cost_source unknown.
func TestAgentTaskStepRunsTheAgentSdkAndRecordsSpanModelCalls(t *testing.T) {
	const sdk = `import { writeFileSync } from "node:fs";
export async function* query({ options }) {
  writeFileSync("sdk-options.json", JSON.stringify({ tools: options.tools, allowedTools: options.allowedTools, maxTurns: options.maxTurns }));
  yield { type: "system", subtype: "init", session_id: "s1" };
  yield { type: "result", subtype: "success", is_error: false, session_id: "s1", result: "Found news",
    usage: { input_tokens: 20, output_tokens: 5, cache_read_input_tokens: 0, cache_creation_input_tokens: 0 },
    modelUsage: { "qwen/qwen4-35b-a3b": { inputTokens: 20, outputTokens: 5, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, webSearchRequests: 0 } } };
}`
	project := agentEngineCompile(t, agentEngineSpec(1), sdk)
	result := runAgentEngineScript(t, project)
	summary, _ := result["summary"].(map[string]any)
	if summary["status"] != "succeeded" {
		t.Fatalf("expected succeeded, got %v", result)
	}
	rawOptions, err := os.ReadFile(filepath.Join(project, "sdk-options.json"))
	if err != nil {
		t.Fatal(err)
	}
	var options map[string]any
	if err := json.Unmarshal(rawOptions, &options); err != nil {
		t.Fatal(err)
	}
	allowed, _ := options["allowedTools"].([]any)
	if len(allowed) != 1 || allowed[0] != "WebSearch" {
		t.Errorf("expected allowedTools [WebSearch], got %v", options)
	}
	if options["maxTurns"] != float64(2) {
		t.Errorf("expected maxTurns step_cap+1 = 2, got %v", options["maxTurns"])
	}
	span, _ := result["span"].(map[string]any)
	if span["cost_source"] != "unknown" || span["tokens"] != float64(25) {
		t.Errorf("expected cost_source unknown and 25 tokens in span, got %v", span)
	}
	calls, _ := span["model_calls"].([]any)
	if len(calls) == 0 {
		t.Errorf("expected model_calls in the span, got %v", span)
	}
}

// T3: the guard denies a tool outside the allowlist and stops at the step cap through the engine step.
func TestAgentTaskGuardDeniesUnallowedAndStopsAtStepCap(t *testing.T) {
	script := `import { writeFileSync } from "node:fs";
export async function* query({ options }) {
  const hook = options.hooks.PreToolUse[0].hooks[0];
  const first = await hook({ tool_name: "WebSearch", tool_input: {}, tool_use_id: "t1" });
  const outside = await hook({ tool_name: "Write", tool_input: { file_path: "x" }, tool_use_id: "t2" });
  const second = await hook({ tool_name: "WebSearch", tool_input: {}, tool_use_id: "t3" });
  writeFileSync("guard-decisions.json", JSON.stringify({ first, outside, second, aborted: options.abortController.signal.aborted }));
  yield { type: "system", subtype: "init", session_id: "s1" };
  if (options.abortController.signal.aborted) {
    throw new Error("aborted by guard");
  }
  yield { type: "result", subtype: "success", is_error: false, session_id: "s1", result: "ok" };
}`
	project := agentEngineCompile(t, agentEngineSpec(1), script)
	result := runAgentEngineScript(t, project)
	summary, _ := result["summary"].(map[string]any)
	if summary["status"] != "failed" || summary["failed_node"] != "research" {
		t.Fatalf("expected the step to stop at the step cap, got %v", result)
	}
	raw, err := os.ReadFile(filepath.Join(project, "guard-decisions.json"))
	if err != nil {
		t.Fatal(err)
	}
	var decisions map[string]any
	if err := json.Unmarshal(raw, &decisions); err != nil {
		t.Fatal(err)
	}
	first, _ := decisions["first"].(map[string]any)
	outside, _ := decisions["outside"].(map[string]any)
	second, _ := decisions["second"].(map[string]any)
	if stringOf(first["hookSpecificOutput"], "permissionDecision") != "allow" {
		t.Errorf("expected WebSearch allowed, got %v", first)
	}
	if !strings.Contains(stringOf(outside["hookSpecificOutput"], "permissionDecisionReason"), "allowlist") {
		t.Errorf("expected Write denied by allowlist, got %v", outside)
	}
	if !strings.Contains(stringOf(second["hookSpecificOutput"], "permissionDecisionReason"), "step cap 1") {
		t.Errorf("expected second WebSearch denied by step cap, got %v", second)
	}
	if decisions["aborted"] != true {
		t.Errorf("expected the guard to abort the SDK, got %v", decisions)
	}
}

func stringOf(value any, key string) string {
	object, _ := value.(map[string]any)
	text, _ := object[key].(string)
	return text
}

// M3: an agent.task node with an output schema passes that JSON Schema to the SDK as outputFormat.
func TestAgentTaskStepPassesItsOutputSchemaToTheAgentSdk(t *testing.T) {
	const sdk = `import { writeFileSync } from "node:fs";
export async function* query({ options }) {
  writeFileSync("sdk-options.json", JSON.stringify({ outputFormat: options.outputFormat, allowedTools: options.allowedTools }));
  yield { type: "system", subtype: "init", session_id: "s1" };
  yield { type: "result", subtype: "success", is_error: false, session_id: "s1", result: "done",
    structured_output: { text: "Found news" },
    usage: { input_tokens: 20, output_tokens: 5, cache_read_input_tokens: 0, cache_creation_input_tokens: 0 },
    modelUsage: { "qwen/qwen4-35b-a3b": { inputTokens: 20, outputTokens: 5, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, webSearchRequests: 0 } } };
}`
	spec := agentEngineSpec(1)
	spec.Schemas = map[string]designmodels.JSONSchemaSubset{
		"Summary": {Type: "object", Required: []string{"text"}, Properties: map[string]designmodels.JSONSchemaSubset{
			"text": {Type: "string"},
		}},
	}
	spec.Nodes[1].Out = designmodels.NodeOutput{Schema: "Summary"}
	project := agentEngineCompile(t, spec, sdk)
	result := runAgentEngineScript(t, project)
	summary, _ := result["summary"].(map[string]any)
	if summary["status"] != "succeeded" {
		t.Fatalf("expected succeeded with structured output, got %v", result)
	}
	rawOptions, err := os.ReadFile(filepath.Join(project, "sdk-options.json"))
	if err != nil {
		t.Fatal(err)
	}
	var options map[string]any
	if err := json.Unmarshal(rawOptions, &options); err != nil {
		t.Fatal(err)
	}
	outputFormat, _ := options["outputFormat"].(map[string]any)
	if outputFormat["type"] != "json_schema" {
		t.Fatalf("expected outputFormat json_schema, got %v", options)
	}
	schema, _ := outputFormat["schema"].(map[string]any)
	properties, _ := schema["properties"].(map[string]any)
	if schema["type"] != "object" || properties["text"] == nil {
		t.Errorf("expected the Summary schema in outputFormat, got %v", outputFormat)
	}
}

// Slice 22 re-review F6: an engine agent step redacts the workflow's spec secrets from its run records.
func TestAgentTaskStepRedactsWorkflowSecretsInRunRecords(t *testing.T) {
	const secret = "job-feed-secret-012"
	t.Setenv("JOB_FEED_TOKEN", secret)
	const sdk = `export async function* query() {
  yield { type: "system", subtype: "init", session_id: "s1" };
  yield { type: "result", subtype: "success", is_error: false, session_id: "s1", result: "the token is job-feed-secret-012",
    usage: { input_tokens: 20, output_tokens: 5, cache_read_input_tokens: 0, cache_creation_input_tokens: 0 },
    modelUsage: { "qwen/qwen4-35b-a3b": { inputTokens: 20, outputTokens: 5, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, webSearchRequests: 0 } } };
}`
	spec := agentEngineSpec(1)
	spec.Secrets = []string{"JOB_FEED_TOKEN"}
	project := agentEngineCompile(t, spec, sdk)
	result := runAgentEngineScript(t, project)
	summary, _ := result["summary"].(map[string]any)
	if summary["status"] != "succeeded" {
		t.Fatalf("expected succeeded, got %v", result)
	}
	runDirectory := filepath.Join(project, "state", "runs", "run-20270104T090000-000001")
	entries, err := os.ReadDir(runDirectory)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		content, readError := os.ReadFile(filepath.Join(runDirectory, entry.Name()))
		if readError != nil {
			t.Fatal(readError)
		}
		if strings.Contains(string(content), secret) {
			t.Errorf("run record %s leaked the spec secret: %s", entry.Name(), content)
		}
	}
}

// Slice 22 re-review F7: a closed output schema with no text field succeeds and keeps only the structured fields.
func TestAgentTaskStepClosedStructuredSchemaWithoutTextSucceeds(t *testing.T) {
	const sdk = `export async function* query() {
  yield { type: "system", subtype: "init", session_id: "s1" };
  yield { type: "result", subtype: "success", is_error: false, session_id: "s1", result: "done",
    structured_output: { summary: "Found news" },
    usage: { input_tokens: 20, output_tokens: 5, cache_read_input_tokens: 0, cache_creation_input_tokens: 0 },
    modelUsage: { "qwen/qwen4-35b-a3b": { inputTokens: 20, outputTokens: 5, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, webSearchRequests: 0 } } };
}`
	spec := agentEngineSpec(1)
	spec.Schemas = map[string]designmodels.JSONSchemaSubset{
		"Strict": {Type: "object", Required: []string{"summary"}, Properties: map[string]designmodels.JSONSchemaSubset{
			"summary": {Type: "string"},
		}},
	}
	spec.Nodes[1].Out = designmodels.NodeOutput{Schema: "Strict"}
	project := agentEngineCompile(t, spec, sdk)
	result := runAgentEngineScript(t, project)
	summary, _ := result["summary"].(map[string]any)
	if summary["status"] != "succeeded" {
		t.Fatalf("expected succeeded with a closed schema and no text, got %v", result)
	}
	span, _ := result["span"].(map[string]any)
	output, _ := span["output"].(map[string]any)
	if output["summary"] != "Found news" {
		t.Errorf("expected the structured summary in the span output, got %v", span)
	}
	if _, found := output["text"]; found {
		t.Errorf("closed schema without text must not get a text field, got %v", output)
	}
}

// M3: the new Node unit tests of agent_proof.ts and engine blocks.ts pass against a compiled engine project.
func TestAgentSDKEngineNodeUnitTestsPass(t *testing.T) {
	node := typeScriptNodeCommandForBlocks(t)
	project := agentEngineCompile(t, agentEngineSpec(1), "export async function* query() {}\n")
	for _, testName := range []string{"agent_proof.test.ts", "blocks.test.ts"} {
		content, err := fs.ReadFile(assets.AgentSDKEngineTemplateFiles, "agentsdk/engine/project/src/forge/"+testName)
		if err != nil {
			t.Fatalf("could not read %s: %v", testName, err)
		}
		if err := os.WriteFile(filepath.Join(project, "src", "forge", testName), content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), node, "--test", "src/forge/agent_proof.test.ts", "src/forge/blocks.test.ts")
	cmd.Dir = project
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("engine node unit tests failed: %v\n%s", err, out)
	}
}

// runAgentEngineCustomScript writes script into the compiled project and runs it with node, returning its last JSON line.
func runAgentEngineCustomScript(t *testing.T, project string, script string) map[string]any {
	t.Helper()
	node := typeScriptNodeCommandForBlocks(t)
	scriptPath := filepath.Join(project, "engine_custom.ts")
	if err := os.WriteFile(scriptPath, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	credentials := filepath.Join(project, "state", "credentials.json")
	if err := os.MkdirAll(filepath.Dir(credentials), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(credentials, []byte(`{"schema_version":1,"openrouter_api_key":"sk-test-key"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), node, "engine_custom.ts")
	cmd.Dir = project
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("engine custom run: %v\n%s", err, out)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	var result map[string]any
	if err := jsonUnmarshalLast(lines, &result); err != nil {
		t.Fatalf("output not JSON: %v\n%s", err, out)
	}
	return result
}

// engineAgentWorkflowScript runs the workflow once with optional runtime-error rethrow and prints summary + trace.
const engineAgentWorkflowScript = `import { join } from "node:path";
import { runWorkflowOnce } from "./src/forge/run_workflow.ts";
import { workflow } from "./src/workflow.ts";
import { EffectGate } from "./src/runtime/effect_gate.ts";
import { IdempotencyStore, idempotencyStorePath } from "./src/runtime/idempotency_store.ts";
import { VirtualClock } from "./src/runtime/clock.ts";
import { runTracePath, readTrace } from "./src/runtime/tracing.ts";
import { createFixtureLlmClient } from "./src/runtime/llm_client.ts";
const stateDirectory = join(process.cwd(), "state");
const runId = "run-20270104T090000-000001";
const clock = new VirtualClock(new Date("2027-01-04T09:00:00Z"));
const now = () => clock.now();
let thrown = "";
let summary = null;
try {
  summary = await runWorkflowOnce(workflow, {
    runId, mode: "simulate", clock, stateDirectory, projectDirectory: process.cwd(), version: workflow.version,
    llm: createFixtureLlmClient([]), connectors: { get: async () => { throw new Error("no connector"); } },
    effectGate: new EffectGate({ mode: "simulate", now, ledgerPath: join(stateDirectory, "ledger.jsonl") }),
    idempotencyStore: new IdempotencyStore(idempotencyStorePath(stateDirectory), now),
    seedBase: runId, traceFile: runTracePath(stateDirectory, runId),
    rethrowRuntimeErrors: true,
  });
} catch (error) {
  thrown = error instanceof Error ? error.name + ": " + error.message : String(error);
}
const trace = readTrace(runTracePath(stateDirectory, runId));
console.log(JSON.stringify({ summary, thrown, trace }));
`

// Slice 22 M7: a failed agent step throws a typed WorkflowError, so failure routing runs its fallback and a
// simulation sees a workflow failure instead of an untyped error escaping.
func TestAgentTaskFailureIsTypedForFailureRoutingAndSimulation(t *testing.T) {
	const failingSdk = `export async function* query() {
  yield { type: "system", subtype: "init", session_id: "s1" };
  yield { type: "result", subtype: "error_during_execution", is_error: true, errors: ["boom"], session_id: "s1" };
}`
	spec := agentEngineSpec(1)
	spec.Nodes = append(spec.Nodes, designmodels.SpecNode{
		ID: "fallback", Kind: designmodels.NodeKindAction, Block: "log.write", Effects: designmodels.NodeEffectWrite,
		Settings:       map[string]any{"message": "fallback ran", "level": "error"},
		IdempotencyKey: "sha256(run_id)",
	})
	spec.Nodes[1].OnFail = "route(fallback)"
	spec.Edges = [][2]string{{"start", "research"}, {"research", "fallback"}}
	project := agentEngineCompile(t, spec, failingSdk)
	result := runAgentEngineCustomScript(t, project, engineAgentWorkflowScript)
	if thrown, _ := result["thrown"].(string); thrown != "" {
		t.Fatalf("a failed agent step escaped as an untyped error: %s", thrown)
	}
	summary, _ := result["summary"].(map[string]any)
	if summary["status"] != "failed" || summary["failed_node"] != "research" || summary["error_code"] != "llm_failed" {
		t.Errorf("expected a failed summary with failed_node research and error_code llm_failed, got %v", summary)
	}
	trace, _ := result["trace"].([]any)
	sawFallback := false
	for _, rawSpan := range trace {
		span, _ := rawSpan.(map[string]any)
		if span["node_id"] == "fallback" && span["status"] == "ok" {
			sawFallback = true
		}
	}
	if !sawFallback {
		t.Errorf("expected the on_fail route fallback to run, got trace %v", trace)
	}

	simulationSpec := agentEngineSpec(1)
	simulationProject := agentEngineCompile(t, simulationSpec, failingSdk)
	simulationResult := runAgentEngineCustomScript(t, simulationProject, engineAgentWorkflowScript)
	if simulationThrown, _ := simulationResult["thrown"].(string); simulationThrown != "" {
		t.Fatalf("a failed agent step escaped in simulation: %s", simulationThrown)
	}
	simulationSummary, _ := simulationResult["summary"].(map[string]any)
	if simulationSummary["status"] != "failed" || simulationSummary["error_code"] != "llm_failed" {
		t.Errorf("expected simulation summary error_code llm_failed, got %v", simulationSummary)
	}
}

// Slice 22 M5: an agent step goes through the node's retry policy, so a timed-out attempt is retried and succeeds.
func TestAgentTaskRetriesAfterTimeout(t *testing.T) {
	const retrySdk = `import { appendFileSync } from "node:fs";
let attempts = 0;
export async function* query({ options }) {
  attempts += 1;
  appendFileSync("sdk-attempts.txt", String(attempts) + "\n");
  if (attempts === 1) {
    await new Promise((resolve) => {
      if (options.abortController.signal.aborted) { resolve(undefined); return; }
      options.abortController.signal.addEventListener("abort", () => resolve(undefined), { once: true });
    });
    throw new Error("aborted by timeout");
  }
  yield { type: "system", subtype: "init", session_id: "s1" };
  yield { type: "result", subtype: "success", is_error: false, session_id: "s1", result: "ok" };
}`
	spec := agentEngineSpec(1)
	spec.Nodes[1].Timeout = "50ms"
	spec.Nodes[1].Retry = &designmodels.RetryPolicy{On: []string{"timeout"}, Max: 1, Backoff: designmodels.RetryBackoffNone}
	project := agentEngineCompile(t, spec, retrySdk)
	result := runAgentEngineScript(t, project)
	summary, _ := result["summary"].(map[string]any)
	if summary["status"] != "succeeded" {
		t.Fatalf("expected the retried agent step to succeed, got %v", result)
	}
	rawAttempts, err := os.ReadFile(filepath.Join(project, "sdk-attempts.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(rawAttempts)) != "1\n2" {
		t.Errorf("expected two SDK attempts, got %q", rawAttempts)
	}
}
