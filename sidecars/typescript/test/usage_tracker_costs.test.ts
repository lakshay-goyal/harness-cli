import { test } from "node:test";
import assert from "node:assert/strict";

import { runAgent } from "../src/agent_runner.ts";
import { createLogger } from "../src/logger.ts";
import { UsageTracker } from "../src/usage_tracker.ts";
import { FakeAgentSdk, assistantTextMessage, initMessage, modelCallMessages, successResultMessage } from "./fakes/fake_sdk.ts";
import type { FakeModelCall, FakeSdkStep } from "./fakes/fake_sdk.ts";
import { fixedClock } from "./fakes/fake_clock.ts";

// countedCalls feeds the stream events of every call to a fresh tracker.
function countedCalls(calls: FakeModelCall[], tokenBudget?: number): UsageTracker {
  const tracker = new UsageTracker(tokenBudget);
  for (const call of calls) {
    for (const message of modelCallMessages(call)) {
      tracker.addStreamEvent(message);
    }
  }
  return tracker;
}

const noCost = { model: "m/one", input_tokens: 0, output_tokens: 0, cache_read_tokens: 0, cache_write_tokens: 0, cost_usd: 0 };

// runWithScript runs one agent.run against the script and returns its outcome and the options the SDK got.
async function runWithScript(script: FakeSdkStep[], tokenBudget?: number) {
  const sdk = new FakeAgentSdk([script]);
  const outcome = await runAgent(
    { run_id: "run-1", phase: "build", profile_name: "builder", prompt: "Go", model: "m/one", token_budget: tokenBudget },
    { sdk: sdk as never, clock: fixedClock(), logger: createLogger("error", () => {}), askForge: async () => ({}), emit: () => {}, abortController: new AbortController(), usageTracker: new UsageTracker(tokenBudget) },
  );
  return { outcome, options: sdk.queryCalls[0].options };
}

// stepsOf turns messages into script steps.
function stepsOf(messages: Record<string, unknown>[]): FakeSdkStep[] {
  return messages.map((message) => ({ kind: "message", message }));
}

test("UsageTracker takes the final tokens and the cost of a call from its last stream event", () => {
  const tracker = countedCalls([
    { id: "msg_1", inputTokens: 1, outputTokens: 44, cacheReadTokens: 696, costUsd: 0.25 },
    { id: "msg_2", inputTokens: 841, outputTokens: 38, costUsd: 0.5 },
  ]);
  tracker.addAssistantMessage(assistantTextMessage("msg_2", "same call", 841, 1) as never);

  assert.equal(tracker.usedTokens(), 924, "the partial figures of the assistant message are not added");
  assert.deepEqual(tracker.usage("m/one"), {
    model: "m/one", input_tokens: 842, output_tokens: 82, cache_read_tokens: 696, cache_write_tokens: 0, cost_usd: 0,
    reported_cost: { model: "m/one", input_tokens: 842, output_tokens: 82, cache_read_tokens: 696, cache_write_tokens: 0, cost_usd: 0.75 },
  });
});

test("UsageTracker replaces the partial tokens of an assistant message by the final ones", () => {
  const tracker = new UsageTracker(undefined);
  const [start, delta] = modelCallMessages({ id: "msg_1", inputTokens: 700, outputTokens: 60 });

  tracker.addStreamEvent(start);
  tracker.addAssistantMessage(assistantTextMessage("msg_1", "text", 0, 0) as never);
  tracker.addStreamEvent(delta);

  assert.equal(tracker.usedTokens(), 760);
  assert.equal(tracker.isOverBudget(), false, "a run without a budget is never over it");
});

test("UsageTracker reports only costs it can trust", () => {
  const byok = modelCallMessages({ id: "msg_2", inputTokens: 10, outputTokens: 10, costUsd: 0.000001 });
  ((byok[1].event as Record<string, unknown>).usage as Record<string, unknown>).is_byok = true;
  const tracker = countedCalls([{ id: "msg_1", inputTokens: 5, outputTokens: 5, costUsd: -1 }, { id: "msg_3", inputTokens: 5, outputTokens: 5 }]);
  for (const message of [...byok, { type: "stream_event" }, { type: "stream_event", event: { type: "message_delta", usage: "odd" } }]) {
    tracker.addStreamEvent(message);
  }

  assert.deepEqual(tracker.usage("m/one"), { ...noCost, input_tokens: 20, output_tokens: 20 }, "a negative, missing or own-key cost is not a cost");
});

test("runAgent sends the tokens counted so far on every early end", async (t) => {
  const calls = [...modelCallMessages({ id: "msg_1", inputTokens: 100000, outputTokens: 5000, costUsd: 0.5 }), ...modelCallMessages({ id: "msg_2", inputTokens: 50000, outputTokens: 10000, costUsd: 0.25 })];
  const expected = {
    model: "m/one", input_tokens: 150000, output_tokens: 15000, cache_read_tokens: 0, cache_write_tokens: 0, cost_usd: 0,
    reported_cost: { model: "m/one", input_tokens: 150000, output_tokens: 15000, cache_read_tokens: 0, cache_write_tokens: 0, cost_usd: 0.75 },
  };
  const start: FakeSdkStep[] = [{ kind: "message", message: initMessage("sess-1", "m/one") }, ...stepsOf(calls)];

  await t.test("over the token budget", async () => {
    const { outcome } = await runWithScript([...start, { kind: "wait_for_abort" }], 160000);
    assert.equal(outcome.error?.code, -32004);
    assert.equal(outcome.error?.message, "token budget exceeded: 165000 > 160000");
    assert.deepEqual(outcome.result.usage, expected);
  });

  await t.test("the SDK fails", async () => {
    const { outcome } = await runWithScript([...start, { kind: "throw", message: "boom" }]);
    assert.equal(outcome.result.stop_reason, "error");
    assert.deepEqual(outcome.result.usage, expected);
  });
});

test("runAgent asks for stream events and adds the reported cost to a normal result", async () => {
  const { outcome, options } = await runWithScript([
    ...stepsOf(modelCallMessages({ id: "msg_1", inputTokens: 10, outputTokens: 5, costUsd: 0.125 })),
    { kind: "message", message: successResultMessage("sess-1", "Done", 10, 5, 9) },
  ]);

  assert.equal(options.includePartialMessages, true);
  assert.equal(outcome.result.usage.cost_usd, 9, "the SDK's figure stays as it is");
  assert.deepEqual(outcome.result.usage.reported_cost, { model: "m/one", input_tokens: 10, output_tokens: 5, cache_read_tokens: 0, cache_write_tokens: 0, cost_usd: 0.125 });
});
