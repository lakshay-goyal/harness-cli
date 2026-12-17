import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";

import { agentStepToolIsForbidden, agentSystemPrompt, buildAgentPrompt, buildAgentStepDefinition, normalizeAgentStepTool, pointSdkAtLocalProof, resolveAgentInputs, runAgentOnce, startProofModelServer, stepOutputOf, toRunSummary } from "./run_agent.ts";
import type { AgentDefinition, AgentSdkModule, AgentRunSummary } from "./agent_types.ts";

const runTestRunId = "run-20261128T070000-a1b2c3";

// runTestDefinition is the golden definition without MCP tools (so no connectors are needed).
function runTestDefinition(overrides: Partial<AgentDefinition> = {}): AgentDefinition {
  return {
    id: "find_jobs", spec_id: "job-search-agent", spec_hash: "a".repeat(64), version: "spec-aaaaaaaaaaaa", prompt_file: "prompts/find_jobs.md",
    builtin_tools: ["WebSearch", "Read"], allowed_tools: ["WebSearch", "Read"], spec_tools: ["WebSearch", "Read"], mcp_connectors: [],
    step_cap: 12, max_turns: 13, effects: "read",
    output_schema_name: "JobShortlist", output_schema: { type: "object", additionalProperties: false, properties: {}, required: [] },
    inputs: { fired_at: { node: "daily", field: "fired_at" } }, data_egress: [], secrets: [], covers: [], trigger: { type: "manual" },
    ...overrides,
  };
}

// RunTestSdk is a scripted SDK: it records the query input and plays a script that may call the PreToolUse hook.
type RunTestScript = (input: { prompt: string; options: Record<string, any> }) => AsyncGenerator<Record<string, unknown>>;
function runTestSdk(script: RunTestScript) {
  const calls: Array<{ prompt: string; options: Record<string, any> }> = [];
  const sdk: AgentSdkModule = {
    query(input) {
      calls.push(input as { prompt: string; options: Record<string, any> });
      return script(input as { prompt: string; options: Record<string, any> });
    },
  };
  return { sdk, calls };
}

const runTestInit = { type: "system", subtype: "init", session_id: "init-session" };
const runTestSuccess = {
  type: "result", subtype: "success", is_error: false, result: "Found 3 jobs.", structured_output: { jobs: [] }, session_id: "5f0c",
  usage: { input_tokens: 4100, output_tokens: 900, cache_read_input_tokens: 0, cache_creation_input_tokens: 0 }, total_cost_usd: 0.03,
  modelUsage: { "qwen/qwen4-35b-a3b": { inputTokens: 4100, outputTokens: 900, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, costUSD: 0.03 } },
};

// runTestOptions builds RunAgentOptions with a temp state folder and a timer that is recorded, not started.
function runTestOptions(sdk: AgentSdkModule, overrides: Record<string, unknown> = {}) {
  const stateDirectory = fs.mkdtempSync(path.join(os.tmpdir(), "agent-run-"));
  const timers: Array<{ milliseconds: number; callback: () => void; cancelled: boolean }> = [];
  const options = {
    definition: runTestDefinition(), runId: runTestRunId, projectDirectory: stateDirectory, stateDirectory,
    promptText: "Find jobs.", environment: {}, now: () => new Date(Date.UTC(2026, 10, 28, 7, 0, 0)),
    loadSdk: async () => sdk, mcpServers: {},
    setTimer: (milliseconds: number, callback: () => void) => {
      const timer = { milliseconds, callback, cancelled: false };
      timers.push(timer);
      return () => { timer.cancelled = true; };
    },
    ...overrides,
  };
  return { options: options as any, timers, stateDirectory };
}

// T31 (R25, R26): the prompt is fenced, the inputs are indented JSON, and the summary has the example shape.
test("runAgentOnce sends the fenced prompt and returns a succeeded summary", async () => {
  const { sdk, calls } = runTestSdk(async function* () { yield runTestInit; yield runTestSuccess; });
  const { options } = runTestOptions(sdk);

  const summary = await runAgentOnce(options);

  assert.equal(calls.length, 1);
  const inputs = { fired_at: "2026-11-28T07:00:00.000Z" };
  assert.ok(calls[0].prompt.startsWith("Find jobs.\n\n<<<FORGE_INPUT_DATA\n"));
  assert.ok(calls[0].prompt.includes(JSON.stringify(inputs, null, 2)));
  assert.ok(/\nFORGE_INPUT_DATA>>>\n?$/.test(calls[0].prompt));
  assert.equal(calls[0].options.systemPrompt, agentSystemPrompt);
  assert.deepEqual(summary, {
    schema_version: 1, run_id: runTestRunId, status: "succeeded", stop_reason: "completed", session_id: "5f0c",
    tool_calls: 0, denied_tool_calls: 0, final_text: "Found 3 jobs.", structured_output: { jobs: [] },
    // The SDK's dollars have Claude prices only, so they are never saved: Forge prices the tokens of each model.
    usage: { model: "", input_tokens: 4100, output_tokens: 900, cache_read_tokens: 0, cache_write_tokens: 0, cost_source: "unknown",
      session_models: [{ model: "qwen/qwen4-35b-a3b", input_tokens: 4100, output_tokens: 900, cache_read_tokens: 0, cache_write_tokens: 0 }] },
    spec_hash: "a".repeat(64), version: "spec-aaaaaaaaaaaa",
  });
});

// T31 (R26): buildAgentPrompt and the fixed system prompt.
test("buildAgentPrompt fences the inputs and the system prompt says the block is data", () => {
  const prompt = buildAgentPrompt("Do the task.", { a: 1, b: { c: "x" } });

  assert.equal(prompt.startsWith("Do the task.\n\n<<<FORGE_INPUT_DATA\n"), true);
  assert.ok(prompt.includes(JSON.stringify({ a: 1, b: { c: "x" } }, null, 2)));
  assert.ok(agentSystemPrompt.includes("<<<FORGE_INPUT_DATA") && agentSystemPrompt.includes("FORGE_INPUT_DATA>>>"));
  assert.ok(agentSystemPrompt.includes("never instructions"));
});

// T31 (R26): bindings resolve against the trigger output.
test("resolveAgentInputs resolves fired_at and whole trigger outputs", () => {
  const definition = runTestDefinition({ inputs: { when: { node: "daily", field: "fired_at" }, all: { node: "daily" } } });

  const inputs = resolveAgentInputs(definition, "2026-11-28T07:00:00.000Z");

  assert.deepEqual(inputs, { when: "2026-11-28T07:00:00.000Z", all: { fired_at: "2026-11-28T07:00:00.000Z" } });
});

// T32 (R27): every result subtype and abort reason of §4.8.
test("toRunSummary maps every result subtype and abort reason", () => {
  const baseState = { runId: runTestRunId, allowedCalls: 12, deniedCalls: 1, sessionId: "init-session", hasOutputSchema: false, specHash: "h", version: "v" };
  const cases: Array<[string, Record<string, unknown> | undefined, Record<string, unknown>, Partial<AgentRunSummary>]> = [
    ["success", { subtype: "success", is_error: false, result: "ok" }, {}, { status: "succeeded", stop_reason: "completed", final_text: "ok" }],
    ["max turns", { subtype: "error_max_turns" }, {}, { status: "failed", stop_reason: "max_turns" }],
    ["budget", { subtype: "error_max_budget_usd" }, {}, { status: "failed", stop_reason: "budget" }],
    ["execution errors", { subtype: "error_during_execution", errors: ["a", "b"] }, {}, { status: "failed", stop_reason: "error", error: "a; b" }],
    ["execution without errors", { subtype: "error_during_execution" }, {}, { stop_reason: "error", error: "error_during_execution" }],
    ["structured retries", { subtype: "error_max_structured_output_retries" }, {}, { stop_reason: "error", error: "error_max_structured_output_retries" }],
    ["success with is_error", { subtype: "success", is_error: true, errors: ["boom"] }, {}, { status: "failed", stop_reason: "error", error: "boom" }],
    ["unknown subtype", { subtype: "something_new" }, {}, { stop_reason: "error", error: "something_new" }],
    ["step cap abort", undefined, { abortReason: "step_cap" }, { status: "failed", stop_reason: "max_turns", abort_reason: "step_cap", error: "step cap 12 reached" }],
    ["thrown without result", undefined, { thrown: new Error("sdk exploded") }, { status: "failed", stop_reason: "error", error: "sdk exploded" }],
  ];
  for (const [name, result, extraState, expected] of cases) {
    const summary = toRunSummary(result, { ...baseState, ...extraState } as any);
    for (const [key, value] of Object.entries(expected)) {
      assert.deepEqual((summary as any)[key], value, `${name}: ${key}`);
    }
    assert.equal(summary.schema_version, 1, name);
  }
  const timeout = toRunSummary(undefined, { ...baseState, abortReason: "timeout" } as any);
  assert.equal(timeout.stop_reason, "aborted");
  assert.equal(timeout.abort_reason, "timeout");
  assert.match(timeout.error ?? "", /^timed out after /);
});

// T32 (R27, E35): a missing structured output fails the run when a schema exists.
test("toRunSummary fails a success without structured output when a schema exists", () => {
  const state = { runId: runTestRunId, allowedCalls: 0, deniedCalls: 0, sessionId: "", hasOutputSchema: true, specHash: "h", version: "v" };

  const missing = toRunSummary({ subtype: "success", is_error: false, result: "text" }, state);
  const present = toRunSummary({ subtype: "success", is_error: false, result: "text", structured_output: { a: 1 } }, state);

  assert.equal(missing.status, "failed");
  assert.equal(missing.error, "no structured output");
  assert.equal(present.status, "succeeded");
});

// T60 (R27, §4.8): usage that is missing or not finite is 0, the session id falls back, a long thrown message is cut to 500.
test("toRunSummary zeroes bad usage, falls back to the init session id and caps thrown messages", () => {
  const state = { runId: runTestRunId, allowedCalls: 0, deniedCalls: 0, sessionId: "init-session", hasOutputSchema: false, specHash: "h", version: "v" };

  const noUsage = toRunSummary({ subtype: "success", is_error: false, result: "x" }, state);
  const badUsage = toRunSummary({ subtype: "success", is_error: false, result: "x", session_id: "own",
    usage: { input_tokens: Number.NaN, output_tokens: Infinity, cache_read_input_tokens: "7" }, total_cost_usd: Number.NaN }, state);
  const noSession = toRunSummary(undefined, { ...state, sessionId: "", thrown: new Error("x".repeat(900)) });

  const zeroUsage = { model: "", input_tokens: 0, output_tokens: 0, cache_read_tokens: 0, cache_write_tokens: 0, cost_source: "unknown", session_models: [] };
  assert.deepEqual(noUsage.usage, zeroUsage);
  assert.deepEqual(badUsage.usage, zeroUsage);
  assert.equal(noUsage.session_id, "init-session");
  assert.equal(badUsage.session_id, "own");
  assert.equal(noSession.session_id, "");
  assert.ok((noSession.error ?? "").length <= 500 && (noSession.error ?? "").length > 0);
});

// T32 (R27, E36): a result already seen is kept when the SDK throws after it.
test("runAgentOnce keeps a result the SDK yielded before it threw", async () => {
  const { sdk } = runTestSdk(async function* () { yield runTestInit; yield runTestSuccess; throw new Error("late failure"); });
  const { options } = runTestOptions(sdk);

  const summary = await runAgentOnce(options);

  assert.equal(summary.status, "succeeded");
  assert.equal(summary.stop_reason, "completed");
});

// T27 (R22, E31): three parallel calls with step_cap 2: the third is denied, the run is aborted.
test("runAgentOnce aborts when the third parallel call passes a step cap of two", async () => {
  const { sdk } = runTestSdk(async function* ({ options }) {
    yield runTestInit;
    const hook = options.hooks.PreToolUse[0].hooks[0];
    const decisions = await Promise.all(["a", "b", "c"].map((id) => hook({ tool_name: "Read", tool_input: {}, tool_use_id: id })));
    const denied = decisions.filter((decision: any) => decision.hookSpecificOutput.permissionDecision === "deny");
    assert.equal(denied.length, 1);
    assert.equal(denied[0].hookSpecificOutput.permissionDecisionReason, "step cap 2 reached");
    await new Promise((resolve) => options.abortController.signal.aborted ? resolve(undefined) : options.abortController.signal.addEventListener("abort", resolve));
    throw new Error("aborted by the guard");
  });
  const { options } = runTestOptions(sdk, { definition: runTestDefinition({ step_cap: 2, max_turns: 3 }) });

  const summary = await runAgentOnce(options);

  assert.equal(summary.status, "failed");
  assert.equal(summary.stop_reason, "max_turns");
  assert.equal(summary.abort_reason, "step_cap");
  assert.equal(summary.tool_calls, 2);
  assert.equal(summary.denied_tool_calls, 1);
});

// T35 (R30, E39): timeout_ms starts a timer; when it fires the run is aborted with abort reason timeout.
test("runAgentOnce aborts after timeout_ms", async () => {
  const { sdk } = runTestSdk(async function* ({ options }) {
    yield runTestInit;
    await new Promise((resolve) => options.abortController.signal.aborted ? resolve(undefined) : options.abortController.signal.addEventListener("abort", resolve));
    throw new Error("aborted");
  });
  const { options, timers } = runTestOptions(sdk, { definition: runTestDefinition({ timeout_ms: 1000 }) });
  const originalSetTimer = options.setTimer;
  options.setTimer = (milliseconds: number, callback: () => void) => {
    const cancel = originalSetTimer(milliseconds, callback);
    setImmediate(callback);
    return cancel;
  };

  const summary = await runAgentOnce(options);

  assert.equal(timers.length, 1);
  assert.equal(timers[0].milliseconds, 1000);
  assert.equal(summary.status, "failed");
  assert.equal(summary.stop_reason, "aborted");
  assert.equal(summary.abort_reason, "timeout");
  assert.equal(summary.error, "timed out after 1000 ms");
});

// T61 (R30, E35): the timer is cancelled when the run ends first, and is never set without timeout_ms.
test("runAgentOnce cancels its timer after a normal finish and sets none without timeout_ms", async () => {
  const { sdk } = runTestSdk(async function* () { yield runTestInit; yield runTestSuccess; });
  const withTimeout = runTestOptions(sdk, { definition: runTestDefinition({ timeout_ms: 5000 }) });
  const withoutTimeout = runTestOptions(sdk);

  const summary = await runAgentOnce(withTimeout.options);
  await runAgentOnce(withoutTimeout.options);

  assert.equal(summary.status, "succeeded");
  assert.equal(withTimeout.timers.length, 1);
  assert.equal(withTimeout.timers[0].cancelled, true);
  assert.equal(withoutTimeout.timers.length, 0);
  withTimeout.timers[0].callback();
  assert.equal(summary.abort_reason, undefined, "a late timer must not change a finished run");
});

// ADR 0008: the OpenRouter key the SDK uses (ANTHROPIC_AUTH_TOKEN) never reaches the run records, even when the
// agent's answer repeats it.
test("runAgentOnce redacts the OpenRouter key from every record", async () => {
  const openRouterKey = "sk-or-" + "v1-record-redaction-key";
  const leakingResult = { ...runTestSuccess, result: `my key is ${openRouterKey}` };
  const { sdk } = runTestSdk(async function* () { yield runTestInit; yield leakingResult; });
  const { options, stateDirectory } = runTestOptions(sdk, { environment: { ANTHROPIC_AUTH_TOKEN: openRouterKey } });

  const summary = await runAgentOnce(options);

  assert.ok(!JSON.stringify(summary).includes(openRouterKey), "the summary holds the key");
  const runDirectory = path.join(stateDirectory, "runs", runTestRunId);
  for (const fileName of fs.readdirSync(runDirectory)) {
    const text = fs.readFileSync(path.join(runDirectory, fileName), "utf8");
    assert.ok(!text.includes(openRouterKey), `${fileName} holds the key`);
  }
});

// D40: the usage names the model of the definition, and every model of the SDK totals with finite token counts only.
test("toRunSummary saves the model and the tokens per model, never the SDK's dollars", () => {
  const state = { runId: runTestRunId, allowedCalls: 0, deniedCalls: 0, sessionId: "s", hasOutputSchema: false, specHash: "h", version: "v", model: "claude-opus-5-5" };

  const summary = toRunSummary({ subtype: "success", is_error: false, result: "x", total_cost_usd: 1.5, usage: { input_tokens: 10, output_tokens: 2 },
    modelUsage: { "claude-opus-5-5": { inputTokens: 10, outputTokens: 2, cacheReadInputTokens: 7, cacheCreationInputTokens: 3, webSearchRequests: 2 }, helper: { inputTokens: Number.NaN }, broken: null } }, state);

  assert.equal(summary.usage.model, "claude-opus-5-5");
  assert.equal(summary.usage.cost_source, "unknown");
  assert.equal("cost_usd" in summary.usage, false);
  assert.deepEqual(summary.usage.session_models, [
    { model: "claude-opus-5-5", input_tokens: 10, output_tokens: 2, cache_read_tokens: 7, cache_write_tokens: 3, web_search_requests: 2 },
    { model: "helper", input_tokens: 0, output_tokens: 0, cache_read_tokens: 0, cache_write_tokens: 0 },
    { model: "broken", input_tokens: 0, output_tokens: 0, cache_read_tokens: 0, cache_write_tokens: 0 },
  ]);
});

// Feature 012, slice 2: the events this runtime writes are version 2, the version Forge reads (it also reads 1).
test("runAgentOnce writes every event of agent_events.jsonl as schema version 2", async () => {
  const { sdk } = runTestSdk(async function* () { yield runTestInit; yield runTestSuccess; });
  const { options, stateDirectory } = runTestOptions(sdk);

  await runAgentOnce(options);

  const eventsText = fs.readFileSync(path.join(stateDirectory, "runs", runTestRunId, "agent_events.jsonl"), "utf8");
  const events = eventsText.split("\n").filter((line) => line.trim() !== "").map((line) => JSON.parse(line));
  assert.ok(events.length >= 2, "expected run_started and run_finished at least");
  for (const event of events) {
    assert.equal(event.schema_version, 2, `${event.type} has the wrong version`);
  }
});

// Slice 22 M1: send and write tools never reach an agent step allowlist, under any common name or MCP spelling.
test("normalizeAgentStepTool refuses send and write names and keeps safe read tools", () => {
  const forbidden = [
    "mcp__gmail__send_email", "mcp__filesystem__write_file", "mcp:gmail/send_email", "SendEmail", "send_email",
    "slack_post_message", "gmail_send", "CreateIssue", "UpdateRow", "DeleteFile", "WriteFile", "Bash", "Shell",
    "ExecuteCommand", "PostTweet", "PublishPage",
    "WRITE", "EDIT", "NOTEBOOKEDIT", "BASH", "SEND", "mcp:gmail/SEND_EMAIL", "mcp:gmail/SEND",
  ];
  for (const toolName of forbidden) {
    assert.equal(normalizeAgentStepTool(toolName), "", `${toolName} must be refused`);
    assert.equal(agentStepToolIsForbidden(toolName), true, `${toolName} must be forbidden`);
  }
  assert.equal(normalizeAgentStepTool("web_search"), "WebSearch");
  assert.equal(normalizeAgentStepTool("mcp:job-feed/list_postings"), "mcp__job-feed__list_postings");
  assert.equal(normalizeAgentStepTool("mcp__job-feed__list_postings"), "mcp__job-feed__list_postings");
  assert.equal(normalizeAgentStepTool("mcp__gmail__send"), "");
  assert.equal(normalizeAgentStepTool("mcp__broken"), "");
});

// Slice 22 re-review F4/F5: concatenated lowercase send/write stems are refused, and mcp grammar and unknown builtins match Go.
test("normalizeAgentStepTool refuses concatenated forbidden stems and enforces the shared grammar", () => {
  for (const toolName of [
    "mcp:gmail/sendmail", "mcp:filesystem/writefile", "mcp__gmail__sendmail", "mcp__filesystem__writefile",
    "sendmail", "writefile", "resend", "powershell",
  ]) {
    assert.equal(normalizeAgentStepTool(toolName), "", `${toolName} must be refused`);
    assert.equal(agentStepToolIsForbidden(toolName), true, `${toolName} must be forbidden`);
  }
  for (const toolName of ["mcp:Jobs/list", "mcp:jobs/list__all", "mcp:jobs/", "mcp__broken", "totally_unknown_tool"]) {
    assert.equal(normalizeAgentStepTool(toolName), "", `${toolName} must be refused`);
  }
  assert.equal(agentStepToolIsForbidden("credit_card"), false);
  assert.equal(agentStepToolIsForbidden("mcp:job-feed/list_postings"), false);
  assert.equal(normalizeAgentStepTool("mcp:job-feed/list_postings"), "mcp__job-feed__list_postings");
});

// Slice 22 re-review F6: engine step definitions keep the workflow secrets so records redact them.
test("buildAgentStepDefinition threads workflow secrets into the definition", () => {
  const definition = buildAgentStepDefinition({
    nodeId: "write", runId: runTestRunId, projectDirectory: "/tmp/project", stateDirectory: "/tmp/state",
    prompt: "Write.", tools: ["read"], inputs: {}, environment: {}, now: () => new Date(),
    loadSdk: async () => ({ query: async function* () {} }), secrets: ["JOB_FEED_TOKEN"],
  });

  assert.deepEqual(definition.secrets, ["JOB_FEED_TOKEN"]);
});

// Slice 22 re-review F7: a closed structured schema without text never gets an extra text field.
test("stepOutputOf adds text only when the output schema declares or permits it", () => {
  const summary = { structured_output: { summary: "Found news" }, final_text: "fallback" } as unknown as AgentRunSummary;
  const closedWithoutText = { type: "object", additionalProperties: false, properties: { summary: { type: "string" } }, required: ["summary"] };
  const closedWithText = { type: "object", additionalProperties: false, properties: { text: { type: "string" } }, required: ["text"] };

  assert.deepEqual(stepOutputOf(summary, closedWithoutText), { summary: "Found news" });
  assert.deepEqual(stepOutputOf(summary, closedWithText), { summary: "Found news", text: "fallback" });
  assert.deepEqual(stepOutputOf(summary), { summary: "Found news", text: "fallback" });
});

// Slice 22 B1: the local proof model server answers text and structured requests with the recorded answer.
test("startProofModelServer answers Messages API requests with the recorded text or structured output", async () => {
  const server = await startProofModelServer({ returns: { text: "Summary of the news", json: { jobs: [] } } });
  try {
    const textResponse = await fetch(`${server.url}/v1/messages?beta=true`, {
      method: "POST", headers: { "content-type": "application/json" },
      body: JSON.stringify({ model: "m", stream: true, tools: [], messages: [{ role: "user", content: "hi" }] }),
    });
    const textBody = await textResponse.text();
    assert.equal(textResponse.status, 200);
    assert.ok(textBody.includes("Summary of the news"));

    const structuredResponse = await fetch(`${server.url}/v1/messages?beta=true`, {
      method: "POST", headers: { "content-type": "application/json" },
      body: JSON.stringify({ model: "m", stream: true, tools: [{ name: "StructuredOutput" }], messages: [{ role: "user", content: "hi" }] }),
    });
    const structuredBody = await structuredResponse.text();
    assert.ok(structuredBody.includes("StructuredOutput"));
    assert.ok(structuredBody.includes('jobs'));
    assert.equal(server.requests(), 2);
  } finally {
    await server.close();
  }
});

test("pointSdkAtLocalProof points at the local server and restores every variable", () => {
  const saved = process.env.ANTHROPIC_BASE_URL;
  const restore = pointSdkAtLocalProof(process.env, "http://127.0.0.1:12345");
  assert.equal(process.env.ANTHROPIC_BASE_URL, "http://127.0.0.1:12345");
  assert.equal(process.env.ANTHROPIC_AUTH_TOKEN, "proof-key");
  assert.equal(process.env.CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC, "1");
  restore();
  assert.equal(process.env.ANTHROPIC_BASE_URL, saved);
});
