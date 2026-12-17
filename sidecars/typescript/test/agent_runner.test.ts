import { test } from "node:test";
import assert from "node:assert/strict";

import { runAgent } from "../src/agent_runner.ts";
import { createLogger } from "../src/logger.ts";
import type { AgentRunParams } from "../src/protocol_types.ts";
import {
  FakeAgentSdk, initMessage, assistantTextMessage, assistantToolUseMessage, toolResultMessage, successResultMessage, errorResultMessage,
} from "./fakes/fake_sdk.ts";
import type { FakeSdkStep } from "./fakes/fake_sdk.ts";
import { fixedClock, fixedTimeText } from "./fakes/fake_clock.ts";

const agentRunnerRunId = "run-20261128T090000-a1b2c3";

// agentRunnerRequest is a validated request with the §4.4 defaults.
function agentRunnerRequest(overrides: Partial<AgentRunParams> = {}): AgentRunParams {
  return {
    run_id: agentRunnerRunId, phase: "build", profile_name: "builder", system_prompt: "", prompt: "Write the body",
    model: "claude-opus-5-5", allowed_tools: ["Read", "Write"], write_allowlist: ["src/**"], ...overrides,
  };
}

// AgentRunnerHarness holds the fake SDK, the events the run emitted and the gate asks it made.
type AgentRunnerHarness = {
  sdk: FakeAgentSdk;
  events: Record<string, unknown>[];
  asks: { method: string; params: object }[];
  logLines: string[];
  abortController: AbortController;
  dependencies: Parameters<typeof runAgent>[1];
};

function newAgentRunnerHarness(script: FakeSdkStep[]): AgentRunnerHarness {
  const sdk = new FakeAgentSdk([script]);
  const events: Record<string, unknown>[] = [];
  const asks: { method: string; params: object }[] = [];
  const logLines: string[] = [];
  const abortController = new AbortController();
  const dependencies = {
    sdk: sdk as never,
    clock: fixedClock(),
    logger: createLogger("debug", (line: string) => {
      logLines.push(line);
    }),
    askForge: async (method: string, params: object): Promise<unknown> => {
      asks.push({ method, params });
      return { allow: true, capture: false, rule: "write_allowed", reason: "inside the allowlist" };
    },
    emit: (event: unknown): void => {
      events.push(JSON.parse(JSON.stringify(event)));
    },
    abortController,
  };
  return { sdk, events, asks, logLines, abortController, dependencies };
}

function agentRunnerEventTypes(events: Record<string, unknown>[]): string[] {
  return events.map((event) => String(event.type));
}

const agentRunnerZeroUsage = { model: "claude-opus-5-5", input_tokens: 0, output_tokens: 0, cache_read_tokens: 0, cache_write_tokens: 0, cost_usd: 0 };

// T16 · R13, R14
test("runAgent streams events then returns the completed result", { timeout: 5000 }, async () => {
  const harness = newAgentRunnerHarness([
    { kind: "message", message: initMessage("sess-1", "claude-opus-5-5") },
    { kind: "message", message: assistantTextMessage("msg_1", "Reading the spec.", 10, 5) },
    { kind: "message", message: assistantToolUseMessage("msg_2", "toolu_01", "Write", { file_path: "src/a.ts", content: "x" }) },
    { kind: "tool", toolName: "Write", input: { file_path: "src/a.ts", content: "x" }, toolUseId: "toolu_01", via: "hook" },
    { kind: "message", message: toolResultMessage("toolu_01", "file written", false) },
    { kind: "message", message: successResultMessage("sess-1", "Done", 10, 5, 0.0001) },
  ]);

  const outcome = await runAgent(agentRunnerRequest(), harness.dependencies);

  assert.equal(outcome.error, null);
  assert.deepEqual(JSON.parse(JSON.stringify(outcome.result)), {
    session_id: "sess-1", final_text: "Done", stop_reason: "completed", num_turns: 1,
    usage: { model: "claude-opus-5-5", input_tokens: 10, output_tokens: 5, cache_read_tokens: 0, cache_write_tokens: 0, cost_usd: 0.0001 },
  });
  assert.deepEqual(agentRunnerEventTypes(harness.events), ["assistant_text", "tool_call", "gate_decision", "tool_result"]);
  for (const event of harness.events) {
    assert.equal(event.at, fixedTimeText);
    assert.equal(event.run_id, agentRunnerRunId);
    assert.equal(event.schema_version, 2);
  }
  assert.equal(harness.asks.length, 1, "the gate was asked before the tool");
  assert.deepEqual(harness.sdk.toolOutcomes.map((outcome) => outcome.allowed), [true]);
  assert.equal(harness.sdk.queryCalls[0].prompt, "Write the body");
});

// T17 · R14, R15, R16 (E21, E22, E24, E25, E26)
test("runAgent maps SDK failures to upstream errors and keeps a result before a trailing throw", { timeout: 5000 }, async (t) => {
  await t.test("E21 SDK throws before any message", async () => {
    const harness = newAgentRunnerHarness([{ kind: "throw", message: "socket hang up" }]);

    const outcome = await runAgent(agentRunnerRequest(), harness.dependencies);

    assert.equal(outcome.error?.code, -32003);
    assert.equal(outcome.error?.message, "upstream SDK error: socket hang up");
    assert.deepEqual(JSON.parse(JSON.stringify(outcome.error?.data)), { session_id: "", final_text: "", usage: agentRunnerZeroUsage, stop_reason: "error" });
    assert.deepEqual(agentRunnerEventTypes(harness.events), ["error"]);
    assert.equal((harness.events[0].data as Record<string, unknown>).code, "upstream_sdk_error");
    assert.match(String((harness.events[0].data as Record<string, unknown>).message), /socket hang up/);
  });

  await t.test("E22 error_during_execution result then a throw: the result is kept, no error event", async () => {
    const harness = newAgentRunnerHarness([
      { kind: "message", message: initMessage("sess-7", "claude-opus-5-5") },
      { kind: "message", message: errorResultMessage("sess-7", "error_during_execution") },
      { kind: "throw", message: "process exited with code 1" },
    ]);

    const outcome = await runAgent(agentRunnerRequest(), harness.dependencies);

    assert.equal(outcome.error?.code, -32003);
    assert.match(outcome.error?.message ?? "", /^upstream SDK error: /);
    const data = outcome.error?.data as Record<string, unknown>;
    assert.equal(data.session_id, "sess-7");
    assert.equal(data.stop_reason, "error");
    assert.deepEqual(data.usage, { model: "claude-opus-5-5", input_tokens: 3, output_tokens: 2, cache_read_tokens: 0, cache_write_tokens: 0, cost_usd: 0.0002 });
    assert.deepEqual(agentRunnerEventTypes(harness.events), [], "the trailing throw is only logged");
  });

  await t.test("E24 error_max_structured_output_retries", async () => {
    const harness = newAgentRunnerHarness([{ kind: "message", message: errorResultMessage("sess-8", "error_max_structured_output_retries") }]);

    const outcome = await runAgent(agentRunnerRequest(), harness.dependencies);

    assert.equal(outcome.error?.code, -32003);
    assert.equal((outcome.error?.data as Record<string, unknown>).stop_reason, "error");
  });

  await t.test("E25 error_max_turns is a result, not an error", async () => {
    const harness = newAgentRunnerHarness([{ kind: "message", message: errorResultMessage("sess-9", "error_max_turns") }]);

    const outcome = await runAgent(agentRunnerRequest(), harness.dependencies);

    assert.equal(outcome.error, null);
    assert.equal(outcome.result.stop_reason, "max_turns");
  });

  await t.test("error_max_budget_usd is -32004 with the SDK cost limit message", async () => {
    const harness = newAgentRunnerHarness([{ kind: "message", message: errorResultMessage("sess-12", "error_max_budget_usd") }]);

    const outcome = await runAgent(agentRunnerRequest(), harness.dependencies);

    assert.equal(outcome.error?.code, -32004);
    assert.equal(outcome.error?.message, "budget exceeded: the SDK cost limit was reached");
    assert.equal((outcome.error?.data as Record<string, unknown>).stop_reason, "budget");
  });

  await t.test("E26 iteration ends without a result", async () => {
    const harness = newAgentRunnerHarness([{ kind: "message", message: initMessage("sess-10", "claude-opus-5-5") }]);

    const outcome = await runAgent(agentRunnerRequest(), harness.dependencies);

    assert.equal(outcome.error?.code, -32003);
    assert.equal(outcome.error?.message, "upstream SDK error: SDK ended without a result");
    assert.equal((outcome.error?.data as Record<string, unknown>).session_id, "sess-10");
    assert.deepEqual(agentRunnerEventTypes(harness.events), ["error"]);
  });

  await t.test("a long SDK message is cut to 2 000 characters", async () => {
    const harness = newAgentRunnerHarness([{ kind: "throw", message: "e".repeat(5000) }]);

    const outcome = await runAgent(agentRunnerRequest(), harness.dependencies);

    assert.match(outcome.error?.message ?? "", /^upstream SDK error: e+$/);
    assert.ok((outcome.error?.message ?? "").length <= "upstream SDK error: ".length + 2000);
  });
});

// T18 · R19 (E28; edge case EC38: the abort's own SDK throw is not an error event)
test("runAgent aborts a run that goes over its token budget", { timeout: 5000 }, async () => {
  const harness = newAgentRunnerHarness([
    { kind: "message", message: initMessage("sess-11", "claude-opus-5-5") },
    { kind: "message", message: assistantTextMessage("msg_1", "part one", 100000, 50000) },
    { kind: "message", message: assistantTextMessage("msg_2", "part two", 100000, 50120) },
    { kind: "wait_for_abort" },
  ]);

  const outcome = await runAgent(agentRunnerRequest({ token_budget: 300000 }), harness.dependencies);

  assert.equal(harness.abortController.signal.aborted, true);
  assert.equal(outcome.error?.code, -32004);
  assert.equal(outcome.error?.message, "token budget exceeded: 300120 > 300000");
  assert.equal((outcome.error?.data as Record<string, unknown>).stop_reason, "budget");
  assert.equal(outcome.result.stop_reason, "budget");
  assert.deepEqual(agentRunnerEventTypes(harness.events), ["assistant_text", "assistant_text"], "no error event for the abort's throw");
});

// T36 · R16 · edge case EC32 (decision: a synchronous throw from query() or a value that is not async-iterable
// is an SDK throw before any result)
test("runAgent treats a synchronous query throw or a non-iterable answer as an upstream error", { timeout: 5000 }, async (t) => {
  await t.test("query throws synchronously", async () => {
    const harness = newAgentRunnerHarness([]);
    harness.sdk.throwOnQuery = new Error("invalid options");

    const outcome = await runAgent(agentRunnerRequest(), harness.dependencies);

    assert.equal(outcome.error?.code, -32003);
    assert.equal(outcome.error?.message, "upstream SDK error: invalid options");
    assert.equal(outcome.result.stop_reason, "error");
    assert.deepEqual(agentRunnerEventTypes(harness.events), ["error"]);
  });

  await t.test("query returns something that is not async-iterable", async () => {
    const harness = newAgentRunnerHarness([]);
    harness.sdk.returnNotIterable = true;

    const outcome = await runAgent(agentRunnerRequest(), harness.dependencies);

    assert.equal(outcome.error?.code, -32003);
    assert.equal(outcome.result.stop_reason, "error");
    assert.deepEqual(agentRunnerEventTypes(harness.events), ["error"]);
  });
});

// T38 · R14, R15 · edge case EC36 (decision: the first result message wins; later ones are logged at debug)
test("runAgent keeps the first result message when the SDK yields two", { timeout: 5000 }, async () => {
  const harness = newAgentRunnerHarness([
    { kind: "message", message: successResultMessage("sess-12", "First", 10, 5, 0.0001) },
    { kind: "message", message: errorResultMessage("sess-12", "error_during_execution") },
  ]);

  const outcome = await runAgent(agentRunnerRequest(), harness.dependencies);

  assert.equal(outcome.error, null);
  assert.equal(outcome.result.final_text, "First");
  assert.equal(outcome.result.stop_reason, "completed");
});
