import { test } from "node:test";
import assert from "node:assert/strict";

import { HostHarness, agentRunParams, gateAnswer } from "./fakes/host_harness.ts";
import { FakeAgentSdk, initMessage, assistantTextMessage, assistantToolUseMessage, toolResultMessage, successResultMessage } from "./fakes/fake_sdk.ts";
import type { FakeSdkStep } from "./fakes/fake_sdk.ts";

// hostRunsHarness builds a host with a fake SDK and answers hello.
async function hostRunsHarness(sdk: FakeAgentSdk, gateTimeoutMilliseconds?: number): Promise<HostHarness> {
  const harness = new HostHarness({ sdkLoad: { sdk: sdk as never }, gateTimeoutMilliseconds });
  await harness.hello();
  return harness;
}

// hostRunsCompletes is a script that finishes at once.
function hostRunsCompletes(sessionId: string): FakeSdkStep[] {
  return [{ kind: "message", message: initMessage(sessionId, "claude-opus-5-5") }, { kind: "message", message: successResultMessage(sessionId, "Done", 1, 1, 0) }];
}

// hostRunsIndexOfAnswer returns the position of the answer to an id among all frames.
function hostRunsIndexOfAnswer(harness: HostHarness, id: number): number {
  return harness.frames().findIndex((frame) => frame.method === undefined && frame.id === id);
}

// hostRunsDroppedAnswerLogged tells whether the host logged at debug that it dropped the answer to this id.
function hostRunsDroppedAnswerLogged(harness: HostHarness, id: unknown): boolean {
  return harness.logLines.some((line) => line === `level=debug msg="answer dropped: unknown id" id=${String(id)}`);
}

// T19 · R11, R20 (E19, E20, E34, E35)
test("host aborts a running run and refuses a duplicate run id", { timeout: 5000 }, async (t) => {
  await t.test("duplicate, abort, second abort, unknown, blank and reuse after finish", async () => {
    const sdk = new FakeAgentSdk([[{ kind: "wait_for_abort" }], hostRunsCompletes("sess-2")]);
    const harness = await hostRunsHarness(sdk);

    harness.request(2, "agent.run", agentRunParams("run-1"));
    harness.request(3, "agent.run", agentRunParams("run-1"));
    const duplicate = await harness.answerTo(3);
    await harness.waitUntil(() => sdk.waitingRuns === 1, "the first run to wait");
    harness.request(4, "agent.abort", { run_id: "run-1" });
    const abortAnswer = await harness.answerTo(4);
    const runAnswer = await harness.answerTo(2);
    harness.request(5, "agent.abort", { run_id: "run-1" });
    harness.request(6, "agent.abort", { run_id: "run-unknown" });
    harness.request(7, "agent.abort", { run_id: "  " });
    harness.request(8, "agent.abort", {});
    harness.request(9, "agent.run", agentRunParams("run-1"));
    const reuse = await harness.answerTo(9);

    assert.deepEqual(duplicate, { jsonrpc: "2.0", id: 3, error: { code: -32602, message: "invalid params: run_id is already running", data: { field: "run_id" } } }, "E19");
    assert.equal(sdk.queryCalls.length, 2, "the duplicate did not start a run; the reuse did");
    assert.deepEqual(abortAnswer.result, { aborted: true });
    assert.ok(hostRunsIndexOfAnswer(harness, 4) < hostRunsIndexOfAnswer(harness, 2), "abort is answered before the run's -32002");
    const runError = runAnswer.error as Record<string, unknown>;
    assert.equal(runError.code, -32002);
    assert.equal(runError.message, "run aborted");
    assert.equal((runError.data as Record<string, unknown>).stop_reason, "aborted");
    assert.deepEqual((await harness.answerTo(5)).result, { aborted: false }, "E35 second abort");
    assert.deepEqual((await harness.answerTo(6)).result, { aborted: false }, "E35 unknown run");
    assert.equal(((await harness.answerTo(7)).error as Record<string, unknown>).code, -32602, "blank run_id");
    assert.equal(((await harness.answerTo(8)).error as Record<string, unknown>).code, -32602, "missing run_id");
    assert.equal((reuse.result as Record<string, unknown>).stop_reason, "completed", "E20 the id may be used again after it finished");
  });

  await t.test("E34 abort while a gate ask is pending", async () => {
    const sdk = new FakeAgentSdk([[
      { kind: "message", message: initMessage("sess-3", "claude-opus-5-5") },
      { kind: "tool", toolName: "Write", input: { file_path: "src/a.ts", content: "x" }, toolUseId: "toolu_01", via: "hook" },
      { kind: "wait_for_abort" },
    ]]);
    const harness = await hostRunsHarness(sdk, 60000);

    harness.request(2, "agent.run", agentRunParams("run-1"));
    await harness.waitUntil(() => harness.gateRequests().length === 1, "the gate request");
    harness.request(3, "agent.abort", { run_id: "run-1" });
    const abortAnswer = await harness.answerTo(3);
    const runAnswer = await harness.answerTo(2);

    assert.deepEqual(abortAnswer.result, { aborted: true });
    assert.equal((runAnswer.error as Record<string, unknown>).code, -32002);
    assert.deepEqual(sdk.toolOutcomes, [{ toolUseId: "toolu_01", toolName: "Write", allowed: false, reason: "run aborted" }]);
    const gateEvents = harness.events("run-1").filter((event) => event.type === "gate_decision");
    assert.equal(gateEvents.length, 1);
    assert.deepEqual(gateEvents[0].data, { tool_name: "Write", decision: "deny", reason: "run aborted" });
  });
});

// T20 · R21 (E36)
test("host forks a session through the SDK", { timeout: 5000 }, async (t) => {
  await t.test("fork with a working directory", async () => {
    const sdk = new FakeAgentSdk([]);
    sdk.forkAnswer = { sessionId: "sess-2" };
    const harness = await hostRunsHarness(sdk);

    harness.request(2, "agent.fork", { session_id: "sess-1", working_directory: "/w" });
    const answer = await harness.answerTo(2);

    assert.deepEqual(sdk.forkCalls, [{ sessionId: "sess-1", options: { dir: "/w" } }]);
    assert.deepEqual(answer, { jsonrpc: "2.0", id: 2, result: { session_id: "sess-2" } });
  });

  await t.test("fork without a working directory passes no dir", async () => {
    const sdk = new FakeAgentSdk([]);
    const harness = await hostRunsHarness(sdk);

    harness.request(2, "agent.fork", { session_id: "sess-1" });
    await harness.answerTo(2);

    assert.equal(sdk.forkCalls[0].options.dir, undefined);
  });

  await t.test("blank session id is -32602", async () => {
    const sdk = new FakeAgentSdk([]);
    const harness = await hostRunsHarness(sdk);

    harness.request(2, "agent.fork", { session_id: " " });
    const answer = await harness.answerTo(2);

    assert.equal((answer.error as Record<string, unknown>).code, -32602);
    assert.equal(sdk.forkCalls.length, 0);
  });

  await t.test("E36 an SDK rejection is -32003 with the SDK message", async () => {
    const sdk = new FakeAgentSdk([]);
    sdk.forkAnswer = new Error("session sess-404 not found");
    const harness = await hostRunsHarness(sdk);

    harness.request(2, "agent.fork", { session_id: "sess-404" });
    const answer = await harness.answerTo(2);

    const error = answer.error as Record<string, unknown>;
    assert.equal(error.code, -32003);
    assert.match(String(error.message), /^upstream SDK error: .*session sess-404 not found/);
  });

  await t.test("forkSession that resolves without a session id is -32003", async () => {
    const sdk = new FakeAgentSdk([]);
    sdk.forkAnswer = {} as never;
    const harness = await hostRunsHarness(sdk);

    harness.request(2, "agent.fork", { session_id: "sess-1" });
    const answer = await harness.answerTo(2);

    assert.deepEqual(answer, { jsonrpc: "2.0", id: 2, error: { code: -32003, message: "upstream SDK error: forkSession returned no session id" } });
  });
});

// T23 · R28 (E44; E29 late answer)
test("host drops answers to requests it never sent", { timeout: 5000 }, async (t) => {
  await t.test("E44 unknown id", async () => {
    const harness = await hostRunsHarness(new FakeAgentSdk([]));
    const framesBefore = harness.frames().length;

    harness.send({ jsonrpc: "2.0", id: 99, result: {} });
    harness.send({ jsonrpc: "2.0", id: "abc", error: { code: -32603, message: "x" } });
    await harness.settle();

    assert.equal(harness.frames().length, framesBefore, "nothing is written");
    assert.ok(harness.logLines.some((line) => line.startsWith("level=debug") && line.includes("99")), "the drop is logged at debug with the id");
  });

  await t.test("a gate answer that arrives after the timeout is dropped and the run goes on", async () => {
    const sdk = new FakeAgentSdk([[
      { kind: "message", message: initMessage("sess-4", "claude-opus-5-5") },
      { kind: "tool", toolName: "Write", input: { file_path: "src/a.ts", content: "x" }, toolUseId: "toolu_01", via: "hook" },
      { kind: "message", message: successResultMessage("sess-4", "Done", 1, 1, 0) },
    ]]);
    const harness = await hostRunsHarness(sdk, 20);

    harness.request(2, "agent.run", agentRunParams("run-1"));
    const runAnswer = await harness.answerTo(2);
    const gateRequest = harness.gateRequests()[0];
    harness.send(gateAnswer(gateRequest.id, true, "write_allowed", "too late"));
    await harness.settle();

    assert.equal((runAnswer.result as Record<string, unknown>).stop_reason, "completed");
    assert.equal(sdk.toolOutcomes[0].allowed, false);
    assert.match(sdk.toolOutcomes[0].reason, /^gate timeout after /);
    assert.equal(harness.events("run-1").filter((event) => event.type === "gate_decision").length, 1, "the late answer makes no second decision");
    assert.ok(hostRunsDroppedAnswerLogged(harness, gateRequest.id), "the late answer is dropped with a debug log naming its id");
  });

  await t.test("a gate answer that arrives after the timeout while the run still goes on is dropped", async () => {
    const sdk = new FakeAgentSdk([[
      { kind: "message", message: initMessage("sess-5", "claude-opus-5-5") },
      { kind: "tool", toolName: "Write", input: { file_path: "src/a.ts", content: "x" }, toolUseId: "toolu_01", via: "hook" },
      { kind: "wait_for_abort" },
    ]]);
    const harness = await hostRunsHarness(sdk, 20);

    harness.request(2, "agent.run", agentRunParams("run-1"));
    await harness.waitUntil(() => sdk.waitingRuns === 1, "the run to wait after the gate timed out");
    const gateRequest = harness.gateRequests()[0];
    harness.send(gateAnswer(gateRequest.id, true, "write_allowed", "too late"));
    await harness.settle();
    harness.request(3, "agent.abort", { run_id: "run-1" });
    await harness.answerTo(2);

    assert.match(sdk.toolOutcomes[0].reason, /^gate timeout after /);
    assert.ok(hostRunsDroppedAnswerLogged(harness, gateRequest.id), "the timed-out ask was forgotten before its run finished");
  });

  await t.test("a gate answer that arrives after its run was aborted is dropped", async () => {
    const sdk = new FakeAgentSdk([[
      { kind: "message", message: initMessage("sess-6", "claude-opus-5-5") },
      { kind: "tool", toolName: "Write", input: { file_path: "src/a.ts", content: "x" }, toolUseId: "toolu_01", via: "hook" },
      { kind: "wait_for_abort" },
    ]]);
    const harness = await hostRunsHarness(sdk, 60000);

    harness.request(2, "agent.run", agentRunParams("run-1"));
    await harness.waitUntil(() => harness.gateRequests().length === 1, "the gate request");
    harness.request(3, "agent.abort", { run_id: "run-1" });
    await harness.answerTo(2);
    const gateRequest = harness.gateRequests()[0];
    harness.send(gateAnswer(gateRequest.id, true, "write_allowed", "too late"));
    await harness.settle();

    assert.equal(sdk.toolOutcomes[0].reason, "run aborted");
    assert.ok(hostRunsDroppedAnswerLogged(harness, gateRequest.id), "the finished run's ask was forgotten");
  });
});

// T35 · R10, R11 · edge cases EC31, EC73 (decisions: a run whose params fail validation is never registered;
// an aborted run stays registered until its answer is written, so a re-run in the same tick is refused, and it is
// forgotten just before that answer, so a re-run sent the moment Forge reads the answer is accepted)
test("host registers only valid runs and keeps an aborting run until it is answered", { timeout: 5000 }, async (t) => {
  await t.test("a run id refused by validation can be used at once", async () => {
    const sdk = new FakeAgentSdk([hostRunsCompletes("sess-5")]);
    const harness = await hostRunsHarness(sdk);

    harness.request(2, "agent.run", agentRunParams("run-1", { max_turns: 0 }));
    harness.request(3, "agent.run", agentRunParams("run-1"));
    const refused = await harness.answerTo(2);
    const accepted = await harness.answerTo(3);

    assert.equal((refused.error as Record<string, unknown>).code, -32602);
    assert.equal((accepted.result as Record<string, unknown>).stop_reason, "completed");
  });

  await t.test("abort then re-run with the same id in the same tick is refused", async () => {
    const sdk = new FakeAgentSdk([[{ kind: "wait_for_abort" }]]);
    const harness = await hostRunsHarness(sdk);
    harness.request(2, "agent.run", agentRunParams("run-1"));
    await harness.waitUntil(() => sdk.waitingRuns === 1, "the run to wait");

    harness.request(3, "agent.abort", { run_id: "run-1" });
    harness.request(4, "agent.run", agentRunParams("run-1"));
    const rerun = await harness.answerTo(4);

    assert.deepEqual(rerun.error, { code: -32602, message: "invalid params: run_id is already running", data: { field: "run_id" } });
    assert.equal(sdk.queryCalls.length, 1);
  });

  await t.test("a run id is free again by the time its answer is written", async () => {
    const sdk = new FakeAgentSdk([[{ kind: "wait_for_abort" }], hostRunsCompletes("sess-7")]);
    const harness = await hostRunsHarness(sdk);
    harness.request(2, "agent.run", agentRunParams("run-1"));
    await harness.waitUntil(() => sdk.waitingRuns === 1, "the run to wait");
    harness.stdout.afterWrite = (text: string) => {
      const frame = JSON.parse(text) as Record<string, unknown>;
      if (frame.method === undefined && frame.id === 2) {
        harness.stdout.afterWrite = null;
        harness.request(4, "agent.run", agentRunParams("run-1"));
      }
    };

    harness.request(3, "agent.abort", { run_id: "run-1" });
    const firstAnswer = await harness.answerTo(2);
    const rerun = await harness.answerTo(4);

    assert.equal((firstAnswer.error as Record<string, unknown>).code, -32002);
    assert.equal((rerun.result as Record<string, unknown>).stop_reason, "completed", "a run started the moment the answer is read is accepted");
    assert.equal(sdk.queryCalls.length, 2);
  });
});

// T41 · R14, R20 · edge case EC46 (decision: once abort answered {aborted:true} the run answers -32002, even when
// the SDK had already sent its result; the abort reason overrides, §4.7)
test("host answers an aborted run with -32002 even when its result was already built", { timeout: 5000 }, async () => {
  const sdk = new FakeAgentSdk([[
    { kind: "message", message: initMessage("sess-6", "claude-opus-5-5") },
    { kind: "message", message: successResultMessage("sess-6", "Done", 1, 1, 0) },
    { kind: "wait_for_abort" },
  ]]);
  const harness = await hostRunsHarness(sdk);
  harness.request(2, "agent.run", agentRunParams("run-1"));
  await harness.waitUntil(() => sdk.waitingRuns === 1, "the result to be built");

  harness.request(3, "agent.abort", { run_id: "run-1" });
  const abortAnswer = await harness.answerTo(3);
  const runAnswer = await harness.answerTo(2);

  assert.deepEqual(abortAnswer.result, { aborted: true });
  const runError = runAnswer.error as Record<string, unknown>;
  assert.equal(runError.code, -32002);
  assert.equal((runError.data as Record<string, unknown>).stop_reason, "aborted");
  assert.equal((runError.data as Record<string, unknown>).session_id, "sess-6");
});

// T42 · R21 · edge case EC47 (decision: agent.fork checks session_id with the resume_session_id pattern and
// working_directory with the agent.run path rule)
test("host refuses fork params that look like paths", { timeout: 5000 }, async (t) => {
  const badForks = [
    { name: "session id ../x", params: { session_id: "../x" }, field: "session_id" },
    { name: "session id not a string", params: { session_id: 5 }, field: "session_id" },
    { name: "relative working directory", params: { session_id: "sess-1", working_directory: "relative/dir" }, field: "working_directory" },
  ];

  for (const badFork of badForks) {
    await t.test(badFork.name, async () => {
      const sdk = new FakeAgentSdk([]);
      const harness = await hostRunsHarness(sdk);

      harness.request(2, "agent.fork", badFork.params);
      const answer = await harness.answerTo(2);

      const error = answer.error as Record<string, unknown>;
      assert.equal(error.code, -32602);
      assert.deepEqual(error.data, { field: badFork.field });
      assert.equal(sdk.forkCalls.length, 0);
    });
  }
});

// T44 · R26 · edge case EC55 (decision: the stderr log never carries the prompt, system prompt, tool input,
// tool output or the SDK's error text; the SDK error text only goes to Forge on stdout)
test("host logs never contain prompts, tool data or SDK error text", { timeout: 5000 }, async () => {
  const secrets = ["PROMPT-SECRET-1", "SYSTEM-SECRET-2", "INPUT-SECRET-3", "OUTPUT-SECRET-4", "SDK-SECRET-5"];
  const sdk = new FakeAgentSdk([[
    { kind: "message", message: initMessage("sess-7", "claude-opus-5-5") },
    { kind: "message", message: assistantToolUseMessage("msg_1", "toolu_01", "Write", { file_path: "src/a.ts", content: "INPUT-SECRET-3" }) },
    { kind: "tool", toolName: "Write", input: { file_path: "src/a.ts", content: "INPUT-SECRET-3" }, toolUseId: "toolu_01", via: "hook" },
    { kind: "message", message: toolResultMessage("toolu_01", "OUTPUT-SECRET-4", false) },
    { kind: "throw", message: "SDK-SECRET-5" },
  ]]);
  const harness = await hostRunsHarness(sdk, 60000);

  harness.request(2, "agent.run", agentRunParams("run-1", { prompt: "PROMPT-SECRET-1", system_prompt: "SYSTEM-SECRET-2" }));
  await harness.waitUntil(() => harness.gateRequests().length === 1, "the gate request");
  harness.send(gateAnswer(harness.gateRequests()[0].id, true, "write_allowed", "ok"));
  const runAnswer = await harness.answerTo(2);

  assert.equal((runAnswer.error as Record<string, unknown>).code, -32003);
  assert.ok(harness.logLines.length > 0, "the host logged something at debug");
  const allLogText = harness.logLines.join("\n");
  for (const secret of secrets) {
    assert.ok(!allLogText.includes(secret), `the log must not contain ${secret}`);
  }
});

// T49 · R03, R13 · edge case EC72 (two runs at once share one writer: every frame stays one line and each run's
// events keep their order)
test("host runs two runs at once without mixing their frames", { timeout: 5000 }, async () => {
  const sdk = new FakeAgentSdk([
    [{ kind: "message", message: assistantTextMessage("a1", "first-1", 1, 1) }, { kind: "message", message: assistantTextMessage("a2", "first-2", 1, 1) }, { kind: "message", message: successResultMessage("sess-a", "A", 1, 1, 0) }],
    [{ kind: "message", message: assistantTextMessage("b1", "second-1", 1, 1) }, { kind: "message", message: assistantTextMessage("b2", "second-2", 1, 1) }, { kind: "message", message: successResultMessage("sess-b", "B", 1, 1, 0) }],
  ]);
  const harness = await hostRunsHarness(sdk);

  harness.request(2, "agent.run", agentRunParams("run-a", { prompt: "first" }));
  harness.request(3, "agent.run", agentRunParams("run-b", { prompt: "second" }));
  const firstAnswer = await harness.answerTo(2);
  const secondAnswer = await harness.answerTo(3);

  assert.equal((firstAnswer.result as Record<string, unknown>).session_id, "sess-a");
  assert.equal((secondAnswer.result as Record<string, unknown>).session_id, "sess-b");
  assert.deepEqual(harness.events("run-a").map((event) => (event.data as Record<string, unknown>).text), ["first-1", "first-2"]);
  assert.deepEqual(harness.events("run-b").map((event) => (event.data as Record<string, unknown>).text), ["second-1", "second-2"]);
  for (const line of harness.stdout.lines()) {
    assert.doesNotThrow(() => JSON.parse(line), `every stdout line is one frame: ${line.slice(0, 80)}`);
  }
  assert.ok(hostRunsIndexOfAnswer(harness, 2) > harness.frames().findIndex((frame) => frame.method === "agent.event" && (frame.params as Record<string, unknown>).run_id === "run-a"), "run-a's events come before its answer");
});

// T50 · R01, R02, R13 (E13; edge cases EC08, EC75: emoji, U+2028 and a Unicode run id keep every frame on one line)
test("host passes an emoji and U+2028 prompt unchanged and keeps every frame on one line", { timeout: 5000 }, async () => {
  const prompt = "Write a greeting \u{1F600} then stop here";
  const runId = "run-ü-①";
  const sdk = new FakeAgentSdk([[
    { kind: "message", message: assistantTextMessage("m1", "line one\nline two line three \u{1F680}", 1, 1) },
    { kind: "message", message: successResultMessage("sess-8", "done \u{1F600}", 1, 1, 0) },
  ]]);
  const harness = await hostRunsHarness(sdk);

  harness.request(2, "agent.run", agentRunParams(runId, { prompt }));
  const runAnswer = await harness.answerTo(2);

  assert.equal(sdk.queryCalls[0].prompt, prompt);
  assert.equal((runAnswer.result as Record<string, unknown>).final_text, "done \u{1F600}");
  const events = harness.events(runId);
  assert.equal((events[0].data as Record<string, unknown>).text, "line one\nline two line three \u{1F680}");
  const lines = harness.stdout.text.split("\n");
  assert.equal(lines[lines.length - 1], "", "the output ends with a newline");
  assert.equal(lines.length - 1, harness.frames().length, "one line per frame");
});
