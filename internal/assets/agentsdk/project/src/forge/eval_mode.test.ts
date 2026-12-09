import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

import { agentEvalRunIdPattern, fixtureMcpServers, readEvalCaseFile } from "./eval_mode.ts";
import { runAgentOnce } from "./run_agent.ts";
import { AgentSetupError } from "./agent_types.ts";
import type { AgentDefinition, AgentSdkModule } from "./agent_types.ts";

const evalTestRunId = "agent-eval-9f2c41aa07be-triage-c1";

// evalTestFolder makes a temp folder.
function evalTestFolder(): string {
  return fs.mkdtempSync(path.join(os.tmpdir(), "agent-eval-mode-"));
}

// evalTestMessage returns the AgentSetupError message of a failing call.
function evalTestMessage(call: () => unknown): string {
  try {
    call();
  } catch (thrown) {
    assert.ok(thrown instanceof AgentSetupError, `expected AgentSetupError, got ${String(thrown)}`);
    return thrown.message;
  }
  assert.fail("expected an AgentSetupError");
}

// T45 (R39): the run id pattern.
test("agentEvalRunIdPattern accepts the S54 form and nothing else", () => {
  assert.ok(agentEvalRunIdPattern.test(evalTestRunId));
  assert.ok(agentEvalRunIdPattern.test("agent-eval-" + "a".repeat(189)));
  for (const bad of ["run-20261128T070000-a1b2c3", "agent-eval-", "agent-eval-" + "a".repeat(190), "agent-eval-x/../y", "agent-eval-a b"]) {
    assert.equal(agentEvalRunIdPattern.test(bad), false, bad);
  }
});

// T45 (R39, E56): the case file must exist and be {"inputs": {...}}.
test("readEvalCaseFile reads inputs and refuses a missing or badly shaped file", () => {
  const folder = evalTestFolder();
  const good = path.join(folder, "good.json");
  const wrongKey = path.join(folder, "wrong.json");
  const notJson = path.join(folder, "bad.json");
  const arrayInputs = path.join(folder, "array.json");
  fs.writeFileSync(good, JSON.stringify({ inputs: { ticket: "printer" } }));
  fs.writeFileSync(wrongKey, JSON.stringify({ input: {} }));
  fs.writeFileSync(notJson, "{ nope");
  fs.writeFileSync(arrayInputs, JSON.stringify({ inputs: [1] }));

  assert.deepEqual(readEvalCaseFile(good), { inputs: { ticket: "printer" } });
  assert.equal(evalTestMessage(() => readEvalCaseFile(path.join(folder, "none.json"))), `eval case file ${path.join(folder, "none.json")} is missing`);
  for (const badFile of [wrongKey, notJson, arrayInputs]) {
    assert.equal(evalTestMessage(() => readEvalCaseFile(badFile)), 'eval case file must be {"inputs": {…}}');
  }
});

// T45 (R39): one fixture server per used connector, from the fixtures folder.
test("fixtureMcpServers starts one fixture server per connector and refuses a missing fixture file", () => {
  const project = evalTestFolder();
  const fixtures = evalTestFolder();
  fs.writeFileSync(path.join(fixtures, "job-feed.json"), JSON.stringify({ schema_version: 1, connector: "job-feed", calls: [] }));

  const servers = fixtureMcpServers(project, fixtures, ["job-feed"]);
  const none = fixtureMcpServers(project, fixtures, []);

  assert.deepEqual(servers, { "job-feed": { type: "stdio", command: process.execPath, args: [path.join(project, "src", "forge", "fixture_mcp_server.ts"), "job-feed", path.join(fixtures, "job-feed.json")] } });
  assert.deepEqual(none, {});
  assert.equal(evalTestMessage(() => fixtureMcpServers(project, fixtures, ["crm"])), `no fixture file for connector "crm" in ${fixtures}`);
});

// T45 (R39, R20): eval mode runs the SDK once with cwd = workspace, fixture servers and the case inputs.
test("an eval run gives the SDK the workspace, the fixture servers and the case inputs", async () => {
  const project = evalTestFolder();
  const workspace = path.join(project, "workspace");
  fs.mkdirSync(workspace);
  const fixtures = evalTestFolder();
  fs.writeFileSync(path.join(fixtures, "job-feed.json"), JSON.stringify({ schema_version: 1, connector: "job-feed", calls: [] }));
  const servers = fixtureMcpServers(project, fixtures, ["job-feed"]);
  const seen: Array<{ prompt: string; options: Record<string, any> }> = [];
  const sdk: AgentSdkModule = {
    async *query(input) {
      seen.push(input as any);
      yield { type: "result", subtype: "success", is_error: false, result: "ok", session_id: "s" };
    },
  } as any;
  const definition: AgentDefinition = {
    id: "triage", spec_id: "s", spec_hash: "a".repeat(64), version: "spec-aaaaaaaaaaaa", prompt_file: "prompts/triage.md",
    builtin_tools: ["Read"], allowed_tools: ["Read", "mcp__job-feed__list_postings"], spec_tools: [], mcp_connectors: ["job-feed"],
    step_cap: 3, max_turns: 4, effects: "read", inputs: {}, data_egress: [], secrets: [], covers: [], trigger: { type: "manual" },
  };

  const summary = await runAgentOnce({
    definition, runId: evalTestRunId, projectDirectory: project, stateDirectory: path.join(project, ".forge"), promptText: "Triage.",
    environment: {}, now: () => new Date(0), loadSdk: async () => sdk, mcpServers: servers, setTimer: () => () => {},
    workspaceDirectory: workspace, evalInputs: { ticket: "printer on fire" },
  } as any);

  assert.equal(summary.status, "succeeded");
  assert.equal(seen.length, 1);
  assert.equal(seen[0].options.cwd, workspace);
  assert.deepEqual(seen[0].options.mcpServers, servers);
  assert.ok(seen[0].prompt.includes('"ticket": "printer on fire"'));
  assert.ok(fs.existsSync(path.join(project, ".forge", "runs", evalTestRunId, "agent_events.jsonl")));
});
