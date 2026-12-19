package blocks_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	agentsdk "harness_cli/compile-target/agent-sdk"
	n8n "harness_cli/compile-target/n8n"
	python "harness_cli/compile-target/python"
	typeScript "harness_cli/compile-target/typescript"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

func sendOnlySpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "send-only", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Nodes: []designmodels.SpecNode{
			{ID: "send", Kind: designmodels.NodeKindAction, Block: "email.send", Effects: designmodels.NodeEffectExternalWrite,
				Settings: map[string]any{"to": "news@example.com", "subject": "News", "body": "Hello"},
				Retry:    &designmodels.RetryPolicy{On: []string{"429"}, Max: 1, Backoff: designmodels.RetryBackoffNone}},
		},
	}
}

func approvalSendSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "approval-send", Intent: ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Nodes: []designmodels.SpecNode{
			{ID: "approve", Kind: designmodels.NodeKindHuman, Block: "approval.ask",
				Settings: map[string]any{"channel": "email:news@example.com", "message": "Approve the news email"}},
			{ID: "send", Kind: designmodels.NodeKindAction, Block: "email.send", Effects: designmodels.NodeEffectExternalWrite,
				Settings: map[string]any{"to": "news@example.com", "subject": "Approved subject", "body": "Hello"}},
		},
		Edges: [][2]string{{"approve", "send"}},
	}
}

func compileEngineProject(t *testing.T, framework string, spec *designmodels.WorkflowSpec) string {
	t.Helper()
	dir := t.TempDir()
	store := storage.NewLocalFileStore(dir)
	var target types.CompileTarget
	var err error
	switch framework {
	case "typescript":
		target, err = typeScript.NewTarget(assets.TypeScriptTemplateFiles, assets.TypeScriptRuntimeFiles, blockTestHashSpec)
	case "python":
		target, err = python.NewTarget("python", assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, blockTestHashSpec)
	default:
		t.Fatalf("unsupported framework %s", framework)
	}
	if err != nil {
		t.Fatal(err)
	}
	if _, err := target.Compile(spec, intentForFramework(framework), store); err != nil {
		t.Fatalf("%s compile failed: %v", framework, err)
	}
	return dir
}

const nodeEngineScript = `import { existsSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import { runWorkflowOnce } from "./src/forge/run_workflow.ts";
import { workflow } from "./src/workflow.ts";
import { EffectGate } from "./src/runtime/effect_gate.ts";
import { IdempotencyStore, idempotencyStorePath } from "./src/runtime/idempotency_store.ts";
import { ConnectorCallError } from "./src/runtime/connector_client.ts";
import { approvalPayloadHash } from "./src/runtime/approvals.ts";
import { runTracePath } from "./src/runtime/tracing.ts";

const mode = process.argv[2];
const runId = "run-20261217T070000-abcdef";
const stateDirectory = join(process.cwd(), "state");
class Clock {
  constructor() { this.t = new Date("2026-12-17T07:00:00.000Z"); }
  now() { return new Date(this.t.getTime()); }
  async sleep(ms) { this.t = new Date(this.t.getTime() + ms); }
}
const clock = new Clock();
let calls = 0;
let successes = 0;
let failOnce = mode === "retry";
class Connector {
  constructor() { this.name = "gmail"; }
  async call(operation, input) {
    calls += 1;
    if (failOnce) {
      failOnce = false;
      throw new ConnectorCallError({ connector: "gmail", operation, kind: "status", status: 429 });
    }
    successes += 1;
    return { message_id: "m-1" };
  }
  async close() {}
}
const connector = new Connector();
const connectors = { get: async (name) => { if (name !== "gmail") throw new Error("unexpected connector " + name); return connector; } };
const now = () => clock.now();
const options = {
  runId, mode: "live", clock, stateDirectory, projectDirectory: process.cwd(), version: workflow.version,
  llm: { complete: async () => ({ text: "ok", json: undefined, model: "fake", stopReason: "end_turn", inputTokens: 0, outputTokens: 0 }) },
  connectors, effectGate: new EffectGate({ mode: "live", now, connector }),
  idempotencyStore: new IdempotencyStore(idempotencyStorePath(stateDirectory), now),
  seedBase: runId, traceFile: runTracePath(stateDirectory, runId),
};
const approvalPath = () => join(stateDirectory, "approvals", runId + ".json");
function decide(mutate) {
  const file = JSON.parse(readFileSync(approvalPath(), "utf8"));
  const entry = file.entries.find((candidate) => candidate.node_id === "approve");
  entry.status = "approved";
  entry.decided_by = "person";
  entry.decided_at = "2026-12-17T08:00:00.000Z";
  if (mutate) {
    const key = Object.keys(entry.payload).find((name) => name.endsWith("subject"));
    entry.payload[key] = "Hacked subject";
    entry.payload_sha256 = approvalPayloadHash(entry.payload);
  }
  writeFileSync(approvalPath(), JSON.stringify(file, null, 2));
}
let result = {};
if (mode === "retry") {
  const first = await runWorkflowOnce(workflow, options);
  const outputFile = join(stateDirectory, "runs", runId, "outputs", "send.json");
  rmSync(outputFile, { force: true });
  const second = await runWorkflowOnce(workflow, options);
  result = { firstStatus: first.status, secondStatus: second.status, calls, successes };
} else {
  const first = await runWorkflowOnce(workflow, options);
  decide(mode === "approval_mismatch");
  const second = await runWorkflowOnce(workflow, options);
  result = { firstStatus: first.status, secondStatus: second.status, secondError: second.error_code, calls, successes };
}
console.log(JSON.stringify(result));
`

const pythonEngineScript = `import datetime
import json
import os
import pathlib
import sys

sys.path.insert(0, os.getcwd())
import orchestrator
from forge_runtime.approvals import approval_payload_hash
from forge_runtime.entrypoint import run_once
from forge_runtime.errors import ConnectorCallError

mode = sys.argv[1]
RUN_ID = "run-20261217T070000-abcdef"
state = pathlib.Path(os.getcwd()) / "state"
(pathlib.Path(os.getcwd()) / "connectors.json").write_text(
    json.dumps({"schema_version": 1, "connectors": {"gmail": {"command": "fake-mcp-server", "args": []}}}), encoding="utf-8")

class Clock:
    def __init__(self):
        self.moment = datetime.datetime(2026, 12, 17, 7, 0, tzinfo=datetime.timezone.utc)
    def now(self):
        return self.moment
    def sleep(self, milliseconds):
        self.moment = self.moment + datetime.timedelta(milliseconds=milliseconds)

class FakeLlm:
    def complete(self, request):
        class Response:
            text = "ok"
            json = None
        return Response()

class Connector:
    name = "gmail"
    def __init__(self):
        self.calls = 0
        self.successes = 0
        self.fail_once = mode == "retry"
    def call(self, operation, input, idempotency_key=None):
        self.calls += 1
        if self.fail_once:
            self.fail_once = False
            raise ConnectorCallError("gmail", operation, "status", 429)
        self.successes += 1
        return {"message_id": "m-1"}

connector = Connector()
clock = Clock()

def run():
    return run_once(os.getcwd(), orchestrator, run_id=RUN_ID, environment={"FORGE_DIR": str(state)}, clock=clock,
                    connector_factory=lambda name, command, args: connector, llm_client=FakeLlm())

def decide(mutate):
    path = state / "approvals" / f"{RUN_ID}.json"
    document = json.loads(path.read_text(encoding="utf-8"))
    entry = next(candidate for candidate in document["entries"] if candidate["node_id"] == "approve")
    entry["status"] = "approved"
    entry["decided_by"] = "person"
    entry["decided_at"] = "2026-12-17T08:00:00.000Z"
    if mutate:
        key = next(name for name in entry["payload"] if name.endswith("subject"))
        entry["payload"][key] = "Hacked subject"
        entry["payload_sha256"] = approval_payload_hash(entry["payload"])
    path.write_text(json.dumps(document, indent=2), encoding="utf-8")

if mode == "retry":
    first = run()
    (state / "runs" / RUN_ID / "outputs" / "send.json").unlink()
    second = run()
    result = {"firstStatus": first["status"], "secondStatus": second["status"], "calls": connector.calls, "successes": connector.successes}
else:
    first = run()
    decide(mode == "approval_mismatch")
    second = run()
    result = {"firstStatus": first["status"], "secondStatus": second["status"], "secondError": second.get("error_code"), "calls": connector.calls, "successes": connector.successes}
print(json.dumps(result))
`

func runEngineScript(t *testing.T, framework string, dir string, mode string, spec *designmodels.WorkflowSpec) map[string]any {
	t.Helper()
	var command *exec.Cmd
	if framework == "typescript" {
		nodeCommand := typeScriptNodeCommandForBlocks(t)
		scriptPath := filepath.Join(dir, "engine_test.ts")
		if err := os.WriteFile(scriptPath, []byte(nodeEngineScript), 0o644); err != nil {
			t.Fatal(err)
		}
		command = exec.CommandContext(t.Context(), nodeCommand, scriptPath, mode)
	} else {
		pythonCommand := pythonCommandForBlocks(t)
		scriptPath := filepath.Join(dir, "engine_test.py")
		if err := os.WriteFile(scriptPath, []byte(pythonEngineScript), 0o644); err != nil {
			t.Fatal(err)
		}
		command = exec.CommandContext(t.Context(), pythonCommand, scriptPath, mode)
	}
	command.Dir = dir
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s engine script failed: %v\n%s", framework, mode, err, output)
	}
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	var result map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &result); err != nil {
		t.Fatalf("%s output is not JSON: %v\n%s", framework, err, output)
	}
	return result
}

// B1: block email.send goes through performWrite: retries a 429, sends once, and a rerun does not send again.
func TestBlockEmailSendUsesEngineRetryAndIdempotency(t *testing.T) {
	for _, framework := range []string{"typescript", "python"} {
		t.Run(framework, func(t *testing.T) {
			dir := compileEngineProject(t, framework, sendOnlySpec())
			result := runEngineScript(t, framework, dir, "retry", sendOnlySpec())
			if result["firstStatus"] != "succeeded" || result["secondStatus"] != "succeeded" {
				t.Errorf("statuses = %v", result)
			}
			if result["successes"] != float64(1) {
				t.Errorf("successful sends = %v, want 1 (retry must send only once)", result["successes"])
			}
			if result["calls"] != float64(2) {
				t.Errorf("connector calls = %v, want 1 failed and 1 success across retry and rerun", result["calls"])
			}
		})
	}
}

// B1: block approval.ask and email.send use the approval payload rules: approved sends once, edited payload is refused.
func TestBlockApprovalPayloadCoversEmailSend(t *testing.T) {
	for _, framework := range []string{"typescript", "python"} {
		t.Run(framework+"/approved", func(t *testing.T) {
			dir := compileEngineProject(t, framework, approvalSendSpec())
			result := runEngineScript(t, framework, dir, "approval_approved", approvalSendSpec())
			if result["firstStatus"] != "waiting_approval" || result["secondStatus"] != "succeeded" {
				t.Errorf("statuses = %v", result)
			}
			if result["successes"] != float64(1) || result["calls"] != float64(1) {
				t.Errorf("calls = %v", result)
			}
		})
		t.Run(framework+"/mismatch", func(t *testing.T) {
			dir := compileEngineProject(t, framework, approvalSendSpec())
			result := runEngineScript(t, framework, dir, "approval_mismatch", approvalSendSpec())
			if result["firstStatus"] != "waiting_approval" || result["secondStatus"] != "failed" || result["secondError"] != "approval_mismatch" {
				t.Errorf("mismatch result = %v", result)
			}
			if result["successes"] != float64(0) || result["calls"] != float64(0) {
				t.Errorf("nothing may be sent on approval mismatch: %v", result)
			}
		})
	}
}

func compileNewsCodeCustom(t *testing.T, framework string, spec *designmodels.WorkflowSpec) string {
	t.Helper()
	dir := t.TempDir()
	store := storage.NewLocalFileStore(dir)
	var target types.CompileTarget
	var err error
	switch framework {
	case "typescript":
		target, err = typeScript.NewTarget(assets.TypeScriptTemplateFiles, assets.TypeScriptRuntimeFiles, blockTestHashSpec)
	case "agent-sdk":
		agentsdkTarget, agentsdkErr := agentsdk.NewTarget(assets.AgentSDKTemplateFiles, blockTestHashSpec)
		target, err = agentsdkTarget, agentsdkErr
	case "python", "crewai", "langgraph":
		target, err = python.NewTarget(framework, assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, blockTestHashSpec)
	case "n8n":
		target, err = n8n.NewTarget(assets.N8nNodeTypesJSON, blockTestHashSpec)
	default:
		t.Fatalf("unsupported framework %s", framework)
	}
	if err != nil {
		t.Fatal(err)
	}
	if problems := target.CheckSpec(spec, intentForFramework(framework)); len(problems) > 0 {
		t.Fatalf("%s CheckSpec refused code.custom example: %+v", framework, problems)
	}
	if _, err := target.Compile(spec, intentForFramework(framework), store); err != nil {
		t.Fatalf("%s Compile failed: %v", framework, err)
	}
	return dir
}
