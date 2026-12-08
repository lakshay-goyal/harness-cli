import { test } from "node:test";
import assert from "node:assert/strict";

import { defaultShutdownWaitMilliseconds } from "../src/sidecar_host.ts";
import { HostHarness, agentRunParams } from "./fakes/host_harness.ts";
import { FakeAgentSdk, initMessage } from "./fakes/fake_sdk.ts";

// lifecycleHarness builds a host with a fake SDK and answers hello.
async function lifecycleHarness(sdk: FakeAgentSdk, shutdownWaitMilliseconds?: number): Promise<HostHarness> {
  const harness = new HostHarness({ sdkLoad: { sdk: sdk as never }, gateTimeoutMilliseconds: 60000, shutdownWaitMilliseconds });
  await harness.hello();
  return harness;
}

// lifecycleAnswersTo counts the responses with this id.
function lifecycleAnswersTo(harness: HostHarness, id: number): number {
  return harness.frames().filter((frame) => frame.method === undefined && frame.id === id).length;
}

// T21 · R22 (E38)
test("host shuts down after aborting runs", { timeout: 5000 }, async (t) => {
  await t.test("a run that settles on abort is answered before {}", async () => {
    const sdk = new FakeAgentSdk([[{ kind: "wait_for_abort" }]]);
    const harness = await lifecycleHarness(sdk);
    harness.request(2, "agent.run", agentRunParams("run-1"));
    await harness.waitUntil(() => sdk.waitingRuns === 1, "the run to wait");

    harness.request(3, "sidecar.shutdown", {});
    await harness.answerTo(3);
    await harness.waitUntil(() => harness.exitCodes.length > 0, "the exit code");

    const frames = harness.frames();
    assert.equal(((await harness.answerTo(2)).error as Record<string, unknown>).code, -32002, "the run was aborted");
    assert.deepEqual(frames[frames.length - 1], { jsonrpc: "2.0", id: 3, result: {} }, "{} is the last frame");
    assert.equal(harness.stopReadingCalls, 1);
    assert.deepEqual(harness.exitCodes, [0]);
  });

  await t.test("E38 a run that never settles does not hold the answer past the wait", async () => {
    const sdk = new FakeAgentSdk([[{ kind: "never_settle" }]]);
    const harness = await lifecycleHarness(sdk, 50);
    harness.request(2, "agent.run", agentRunParams("run-1"));
    await harness.waitUntil(() => sdk.waitingRuns === 1, "the run to start");
    const startedAt = Date.now();

    harness.request(3, "sidecar.shutdown", {});
    const answer = await harness.answerTo(3);
    await harness.waitUntil(() => harness.exitCodes.length > 0, "the exit code");

    assert.deepEqual(answer, { jsonrpc: "2.0", id: 3, result: {} });
    assert.ok(Date.now() - startedAt < 1000, "answered after the injected 50 ms wait, not later");
    assert.equal(harness.stopReadingCalls, 1);
    assert.deepEqual(harness.exitCodes, [0]);
  });

  await t.test("without an injected wait, shutdown waits the default 1 s", async () => {
    const sdk = new FakeAgentSdk([[{ kind: "never_settle" }]]);
    const harness = await lifecycleHarness(sdk);
    harness.request(2, "agent.run", agentRunParams("run-1"));
    await harness.waitUntil(() => sdk.waitingRuns === 1, "the run to start");
    const startedAt = Date.now();

    harness.request(3, "sidecar.shutdown", {});
    const answer = await harness.answerTo(3);
    const waitedMilliseconds = Date.now() - startedAt;

    assert.equal(defaultShutdownWaitMilliseconds, 1000, "R22 waits at most 1 s by default");
    assert.deepEqual(answer, { jsonrpc: "2.0", id: 3, result: {} });
    assert.ok(waitedMilliseconds >= 950, `waited ${waitedMilliseconds} ms, the default wait is 1 s`);
  });
});

// T22 · R23 (E37)
test("host aborts runs and exits cleanly on stdin end", { timeout: 5000 }, async () => {
  const sdk = new FakeAgentSdk([[
    { kind: "message", message: initMessage("sess-1", "claude-opus-5-5") },
    { kind: "tool", toolName: "Write", input: { file_path: "src/a.ts", content: "x" }, toolUseId: "toolu_01", via: "hook" },
    { kind: "wait_for_abort" },
  ]]);
  const harness = await lifecycleHarness(sdk);
  harness.request(2, "agent.run", agentRunParams("run-1"));
  await harness.waitUntil(() => harness.gateRequests().length === 1, "the gate request");

  await harness.host.handleEnd();

  const runAnswer = harness.findAnswer(2);
  assert.notEqual(runAnswer, undefined, "the run was answered before handleEnd resolved");
  assert.equal((runAnswer?.error as Record<string, unknown>).code, -32002);
  assert.deepEqual(sdk.toolOutcomes, [{ toolUseId: "toolu_01", toolName: "Write", allowed: false, reason: "sidecar shutting down" }]);
  assert.deepEqual(harness.exitCodes, [0]);
});

// T43 · R22, R23 · edge cases EC48, EC50 (decisions: shutdown, EOF and signals may overlap; every one is safe to
// repeat, a run is answered once, and the exit code stays 0)
test("host shutdown and end are safe to repeat", { timeout: 5000 }, async (t) => {
  await t.test("shutdown twice answers {} twice", async () => {
    const harness = await lifecycleHarness(new FakeAgentSdk([]));

    harness.request(2, "sidecar.shutdown", {});
    harness.request(3, "sidecar.shutdown", {});
    const first = await harness.answerTo(2);
    const second = await harness.answerTo(3);
    await harness.settle();

    assert.deepEqual(first.result, {});
    assert.deepEqual(second.result, {});
    assert.ok(harness.exitCodes.every((code) => code === 0));
  });

  await t.test("two handleEnd calls at once answer the run once", async () => {
    const sdk = new FakeAgentSdk([[{ kind: "wait_for_abort" }]]);
    const harness = await lifecycleHarness(sdk);
    harness.request(2, "agent.run", agentRunParams("run-1"));
    await harness.waitUntil(() => sdk.waitingRuns === 1, "the run to wait");

    await Promise.all([harness.host.handleEnd(), harness.host.handleEnd()]);
    await harness.settle();

    assert.equal(lifecycleAnswersTo(harness, 2), 1);
    assert.ok(harness.exitCodes.length >= 1);
    assert.ok(harness.exitCodes.every((code) => code === 0));
  });

  await t.test("handleEnd after shutdown writes nothing more", async () => {
    const harness = await lifecycleHarness(new FakeAgentSdk([]));
    harness.request(2, "sidecar.shutdown", {});
    await harness.answerTo(2);
    await harness.settle();
    const framesAfterShutdown = harness.frames().length;

    await harness.host.handleEnd();
    await harness.settle();

    assert.equal(harness.frames().length, framesAfterShutdown);
    assert.ok(harness.exitCodes.every((code) => code === 0));
  });
});

// T21, T22 · R22, R23 (review F04; decision: once shutdown or stdin end has begun, a new agent.run is answered
// -32002 "run aborted" with an empty aborted result, and the SDK is never started)
test("host refuses new runs once shutdown or stdin end has begun", { timeout: 5000 }, async (t) => {
  const expectedRefusal = {
    jsonrpc: "2.0", id: 4,
    error: {
      code: -32002, message: "run aborted",
      data: { session_id: "", final_text: "", usage: { model: "claude-opus-5-5", input_tokens: 0, output_tokens: 0, cache_read_tokens: 0, cache_write_tokens: 0, cost_usd: 0 }, stop_reason: "aborted" },
    },
  };

  await t.test("a run sent after sidecar.shutdown", async () => {
    const sdk = new FakeAgentSdk([[{ kind: "never_settle" }]]);
    const harness = await lifecycleHarness(sdk, 200);
    harness.request(2, "agent.run", agentRunParams("run-1"));
    await harness.waitUntil(() => sdk.waitingRuns === 1, "the run to start");

    harness.request(3, "sidecar.shutdown", {});
    harness.request(4, "agent.run", agentRunParams("run-2"));
    const refusal = await harness.answerTo(4);
    await harness.answerTo(3);

    assert.deepEqual(refusal, expectedRefusal);
    assert.equal(sdk.queryCalls.length, 1, "the SDK was not started for the late run");
  });

  await t.test("a run sent after stdin ended", async () => {
    const sdk = new FakeAgentSdk([[{ kind: "never_settle" }]]);
    const harness = await lifecycleHarness(sdk, 200);
    harness.request(2, "agent.run", agentRunParams("run-1"));
    await harness.waitUntil(() => sdk.waitingRuns === 1, "the run to start");

    const ended = harness.host.handleEnd();
    harness.request(4, "agent.run", agentRunParams("run-2"));
    const refusal = await harness.answerTo(4);
    await ended;

    assert.deepEqual(refusal, expectedRefusal);
    assert.equal(sdk.queryCalls.length, 1, "the SDK was not started for the late run");
    assert.deepEqual(harness.exitCodes, [0]);
  });
});
