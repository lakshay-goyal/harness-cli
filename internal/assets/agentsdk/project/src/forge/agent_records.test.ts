import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

import {
  agentRunDirectory, appendEvent, capText, maxEventTextCharacters, maxToolInputBytes, newRunId, redactText, redactionMarker,
  runIdPattern, secretValues, writeRunSummary,
} from "./agent_records.ts";
import { runAgentOnce } from "./run_agent.ts";
import type { AgentDefinition, AgentRunSummary, AgentSdkModule, ForgeEvent } from "./agent_types.ts";

const recordsTestRunId = "run-20261128T070000-a1b2c3";
const truncatedMarker = "…[truncated]";

// recordsTestEvent builds one event.
function recordsTestEvent(type: string, data: Record<string, unknown>): ForgeEvent {
  return { at: "2026-11-28T07:00:00.000Z", run_id: recordsTestRunId, type, data, schema_version: 2 };
}

// recordsTestSummary builds a summary.
function recordsTestSummary(overrides: Partial<AgentRunSummary> = {}): AgentRunSummary {
  return {
    schema_version: 1, run_id: recordsTestRunId, status: "succeeded", stop_reason: "completed", session_id: "s", tool_calls: 0,
    denied_tool_calls: 0, usage: { model: "", input_tokens: 0, output_tokens: 0, cache_read_tokens: 0, cache_write_tokens: 0, cost_source: "unknown", session_models: [] },
    spec_hash: "h", version: "v", ...overrides,
  };
}

// recordsTestDefinition is a small agent with a secret.
function recordsTestDefinition(overrides: Partial<AgentDefinition> = {}): AgentDefinition {
  return {
    id: "find_jobs", spec_id: "s", spec_hash: "a".repeat(64), version: "spec-aaaaaaaaaaaa", prompt_file: "prompts/find_jobs.md",
    builtin_tools: ["WebSearch", "Read"], allowed_tools: ["WebSearch", "Read"], spec_tools: [], mcp_connectors: [],
    step_cap: 5, max_turns: 6, effects: "read", inputs: {}, data_egress: [], secrets: ["JOB_FEED_TOKEN"], covers: [], trigger: { type: "manual" },
    ...overrides,
  };
}

// recordsTestRun runs the agent once with a script and returns the state folder and the summary.
async function recordsTestRun(script: (input: { prompt: string; options: Record<string, any> }) => AsyncGenerator<Record<string, unknown>>, stateDirectory?: string, definition = recordsTestDefinition()) {
  const sdk: AgentSdkModule = { query: (input) => script(input as any) };
  const state = stateDirectory ?? fs.mkdtempSync(path.join(os.tmpdir(), "agent-records-"));
  const summary = await runAgentOnce({
    definition, runId: recordsTestRunId, projectDirectory: state, stateDirectory: state, promptText: "go",
    environment: { JOB_FEED_TOKEN: "abcd1234" }, now: () => new Date(Date.UTC(2026, 10, 28, 7, 0, 0)),
    loadSdk: async () => sdk, mcpServers: {}, setTimer: () => () => {},
  } as any);
  return { state, summary };
}

// recordsTestScript plays one tool call (whose input holds the secret), text, and a result.
async function* recordsTestScript({ options }: { options: Record<string, any> }): AsyncGenerator<Record<string, unknown>> {
  yield { type: "system", subtype: "init", session_id: "sess-1" };
  yield { type: "assistant", message: { content: [{ type: "text", text: "Looking up jobs." }, { type: "tool_use", id: "t1", name: "WebSearch", input: { query: "abcd1234 jobs" } }] } };
  await options.hooks.PreToolUse[0].hooks[0]({ tool_name: "WebSearch", tool_input: { query: "abcd1234 jobs" }, tool_use_id: "t1" });
  yield { type: "user", message: { content: [{ type: "tool_result", tool_use_id: "t1", is_error: false, content: "three results" }] } };
  yield { type: "result", subtype: "success", is_error: false, result: "done", session_id: "sess-1", usage: { input_tokens: 5, output_tokens: 6 }, total_cost_usd: 0.01 };
}

// recordsTestReadEvents reads agent_events.jsonl of a run.
function recordsTestReadEvents(state: string): ForgeEvent[] {
  const text = fs.readFileSync(path.join(agentRunDirectory(state, recordsTestRunId), "agent_events.jsonl"), "utf8");
  return text.trim().split("\n").map((line) => JSON.parse(line) as ForgeEvent);
}

// T33 (R28): events have S07 shape and order; agent_run.json is written atomically.
test("runAgentOnce writes S07-shaped events and an atomic run record", async () => {
  const { state, summary } = await recordsTestRun(recordsTestScript);

  const events = recordsTestReadEvents(state);
  const types = events.map((event) => event.type);
  assert.equal(types[0], "run_started");
  assert.equal(types[types.length - 1], "run_finished");
  for (const expectedType of ["assistant_text", "tool_call", "tool_result", "gate_decision", "usage"]) {
    assert.ok(types.includes(expectedType), `expected a ${expectedType} event in ${types.join(",")}`);
  }
  assert.ok(types.indexOf("tool_call") < types.indexOf("tool_result"));
  for (const event of events) {
    assert.equal(event.schema_version, 2);
    assert.equal(event.run_id, recordsTestRunId);
    assert.match(event.at, /^\d{4}-\d{2}-\d{2}T/);
  }
  const byType = (type: string) => events.find((event) => event.type === type)!.data;
  assert.equal(byType("run_started").profile_name, "agent-sdk:find_jobs");
  assert.equal(byType("tool_call").tool_use_id, "t1");
  assert.equal(byType("tool_call").tool_name, "WebSearch");
  assert.deepEqual(Object.keys(byType("tool_result")).sort(), ["is_error", "text", "tool_use_id"]);
  assert.equal(byType("gate_decision").decision, "allow");
  assert.equal(byType("gate_decision").tool_name, "WebSearch");
  assert.equal(byType("run_finished").stop_reason, "completed");
  assert.equal(byType("run_finished").session_id, "sess-1");
  const record = JSON.parse(fs.readFileSync(path.join(agentRunDirectory(state, recordsTestRunId), "agent_run.json"), "utf8"));
  assert.deepEqual(record, JSON.parse(JSON.stringify(summary)));
  assert.deepEqual(fs.readdirSync(agentRunDirectory(state, recordsTestRunId)).filter((name) => name.endsWith(".tmp")), []);
});

// T34 (R29, E37): a secret value in a tool input is written as [REDACTED] in events and the record.
test("secret values never reach the event log or the run record", async () => {
  const { state } = await recordsTestRun(recordsTestScript);

  const directory = agentRunDirectory(state, recordsTestRunId);
  for (const fileName of ["agent_events.jsonl", "agent_run.json"]) {
    const text = fs.readFileSync(path.join(directory, fileName), "utf8");
    assert.equal(text.includes("abcd1234"), false, `${fileName} holds the secret`);
  }
  assert.ok(fs.readFileSync(path.join(directory, "agent_events.jsonl"), "utf8").includes(redactionMarker));
});

// T62 (R29, E36): short, unset and overlapping secrets.
test("secretValues keeps values of four characters or more, longest first, and redactText replaces them", () => {
  const values = secretValues(["SHORT", "UNSET", "SHORT_AND_LONG", "LONG", "EMPTY"], { SHORT: "abc", SHORT_AND_LONG: "abcd1234", LONG: "abcd1234567", EMPTY: "" });

  assert.deepEqual(values, ["abcd1234567", "abcd1234"]);
  assert.equal(redactText("token=abcd1234567 and abcd1234 and abc", values), `token=${redactionMarker} and ${redactionMarker} and abc`);
});

// T34/T62 (R29): caps of 8192 characters and 32 KiB with the truncation mark.
test("capText leaves short text alone and marks cut text", () => {
  assert.equal(maxEventTextCharacters, 8192);
  assert.equal(maxToolInputBytes, 32768);
  const exact = "a".repeat(8192);
  const over = "a".repeat(8193);

  assert.equal(capText(exact, maxEventTextCharacters), exact);
  const cut = capText(over, maxEventTextCharacters);
  assert.ok(cut.endsWith(truncatedMarker));
  assert.ok(cut.startsWith("a".repeat(100)));
  assert.ok(cut.length < over.length + truncatedMarker.length);
});

// T34 (R29): appendEvent caps long event text and redacts before writing one line.
test("appendEvent writes one redacted, capped line per event", () => {
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), "agent-append-"));

  appendEvent(directory, recordsTestEvent("assistant_text", { text: "key abcd1234 " + "x".repeat(10000) }), ["abcd1234"]);
  appendEvent(directory, recordsTestEvent("assistant_text", { text: "second" }), ["abcd1234"]);

  const lines = fs.readFileSync(path.join(directory, "agent_events.jsonl"), "utf8").trim().split("\n");
  assert.equal(lines.length, 2);
  const first = JSON.parse(lines[0]) as ForgeEvent;
  assert.ok((first.data.text as string).includes(redactionMarker));
  assert.ok((first.data.text as string).endsWith(truncatedMarker));
  assert.equal(lines[0].includes("abcd1234"), false);
});

// T33 (R28, E40): a record that cannot be written throws and leaves no temp file.
test("writeRunSummary and appendEvent throw when the folder cannot be written", () => {
  const base = fs.mkdtempSync(path.join(os.tmpdir(), "agent-blocked-"));
  const blocker = path.join(base, "blocker");
  fs.writeFileSync(blocker, "x");
  const impossible = path.join(blocker, "runs", recordsTestRunId);

  assert.throws(() => writeRunSummary(impossible, recordsTestSummary(), []));
  assert.throws(() => appendEvent(impossible, recordsTestEvent("usage", {}), []));
  assert.deepEqual(fs.readdirSync(base), ["blocker"]);
});

// T33 (R28): the summary file is replaced by rename: no .tmp stays and a second write replaces the first.
test("writeRunSummary leaves exactly agent_run.json", () => {
  const directory = fs.mkdtempSync(path.join(os.tmpdir(), "agent-summary-"));

  writeRunSummary(directory, recordsTestSummary({ status: "failed" }), []);
  writeRunSummary(directory, recordsTestSummary(), []);

  assert.deepEqual(fs.readdirSync(directory), ["agent_run.json"]);
  assert.equal(JSON.parse(fs.readFileSync(path.join(directory, "agent_run.json"), "utf8")).status, "succeeded");
});

// T36 (R25, E38): run ids follow the contracts form.
test("newRunId and runIdPattern follow the contracts run id form", () => {
  const runId = newRunId(new Date(Date.UTC(2026, 10, 28, 7, 0, 0)));

  assert.match(runId, /^run-20261128T070000-[0-9a-f]{6}$/);
  assert.ok(runIdPattern.test(runId));
  for (const badId of ["bad", "run-20261128T070000-ABCDEF", "run-20261128T070000-a1b2c", "run-20261128T070000-a1b2c3\n", "x run-20261128T070000-a1b2c3", ""]) {
    assert.equal(runIdPattern.test(badId), false, `${JSON.stringify(badId)} must be refused`);
  }
  assert.equal(agentRunDirectory("/state", runId), path.join("/state", "runs", runId));
});
