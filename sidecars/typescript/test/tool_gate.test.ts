import { test } from "node:test";
import assert from "node:assert/strict";

import { ToolGate, readGateDecision, gateTimeoutMilliseconds } from "../src/tool_gate.ts";

const toolGateRun = { runId: "run-20261128T090000-a1b2c3", phase: "build", profileName: "builder" };
const toolGateInput = { file_path: ".forge/judge/x", content: "y" };
const toolGateShortTimeout = 20;

// ToolGateHarness records what a ToolGate asked Forge and which events it emitted.
type ToolGateHarness = {
  gate: ToolGate;
  asks: { method: string; params: object }[];
  events: { type: string; data: Record<string, unknown> }[];
  abortController: AbortController;
};

// newToolGateHarness builds a gate whose Forge answers with the given function.
function newToolGateHarness(answer: (params: object) => Promise<unknown>, timeoutMilliseconds: number = toolGateShortTimeout): ToolGateHarness {
  const asks: { method: string; params: object }[] = [];
  const events: { type: string; data: Record<string, unknown> }[] = [];
  const abortController = new AbortController();
  const askForge = (method: string, params: object): Promise<unknown> => {
    asks.push({ method, params });
    return answer(params);
  };
  const emitEvent = (type: string, data: object): void => {
    events.push({ type, data: data as Record<string, unknown> });
  };
  const gate = new ToolGate(askForge, toolGateRun, emitEvent, abortController.signal, timeoutMilliseconds);
  return { gate, asks, events, abortController };
}

// toolGateHookInput builds the PreToolUseHookInput the SDK passes to the hook.
function toolGateHookInput(toolName: string, input: unknown, toolUseId: string | undefined): never {
  return { hook_event_name: "PreToolUse", session_id: "sess-1", transcript_path: "", cwd: "/w", tool_name: toolName, tool_input: input, tool_use_id: toolUseId } as never;
}

// toolGateRpcError builds the rejection askForge gives for an error response.
function toolGateRpcError(code: number, message: string): Error {
  return Object.assign(new Error(message), { code });
}

function toolGateNeverAnswers(): Promise<unknown> {
  return new Promise(() => {});
}

function toolGateHookDecision(output: unknown): { permissionDecision: string; permissionDecisionReason: string } {
  return (output as { hookSpecificOutput: { permissionDecision: string; permissionDecisionReason: string } }).hookSpecificOutput;
}

// T14 · R17 (E33)
test("ToolGate allows only on a valid allow decision and asks Forge once per tool use", { timeout: 5000 }, async (t) => {
  await t.test("allow answer: hook and canUseTool fire together and Forge is asked once", async () => {
    const harness = newToolGateHarness(async () => ({ allow: true, capture: false, rule: "write_allowed", reason: "inside the allowlist" }));
    const signal = new AbortController().signal;

    const [hookOutput, permission] = await Promise.all([
      harness.gate.preToolUseHook(toolGateHookInput("Write", toolGateInput, "toolu_01"), "toolu_01", { signal }),
      harness.gate.canUseTool("Write", toolGateInput, { signal, toolUseID: "toolu_01" }),
    ]);

    assert.deepEqual(harness.asks, [{
      method: "gate.decide_tool_call",
      params: { run_id: "run-20261128T090000-a1b2c3", phase: "build", profile_name: "builder", tool_name: "Write", input_json: { file_path: ".forge/judge/x", content: "y" } },
    }], "the params equal the §4.8 example, without target_path or effect_class (D08)");
    assert.deepEqual(hookOutput, { hookSpecificOutput: { hookEventName: "PreToolUse", permissionDecision: "allow", permissionDecisionReason: "inside the allowlist" } });
    assert.deepEqual(permission, { behavior: "allow", updatedInput: toolGateInput });
    assert.deepEqual(harness.events, [{ type: "gate_decision", data: { tool_name: "Write", decision: "allow", reason: "inside the allowlist" } }]);
  });

  await t.test("deny answer: hook denies and canUseTool denies with the reason", async () => {
    const harness = newToolGateHarness(async () => ({ allow: false, capture: false, rule: "read_denied", reason: "the builder profile may not touch .forge/judge/" }));
    const signal = new AbortController().signal;

    const hookOutput = await harness.gate.preToolUseHook(toolGateHookInput("Write", toolGateInput, "toolu_01"), "toolu_01", { signal });
    const permission = await harness.gate.canUseTool("Write", toolGateInput, { signal, toolUseID: "toolu_01" });

    assert.equal(harness.asks.length, 1, "the cached decision answers canUseTool");
    assert.deepEqual(hookOutput, { hookSpecificOutput: { hookEventName: "PreToolUse", permissionDecision: "deny", permissionDecisionReason: "the builder profile may not touch .forge/judge/" } });
    assert.deepEqual(permission, { behavior: "deny", message: "the builder profile may not touch .forge/judge/" });
    assert.equal(harness.events.length, 1);
    assert.equal(harness.events[0].data.decision, "deny");
  });

  await t.test("the gate request carries the full tool input, even a large one (D21)", async () => {
    const harness = newToolGateHarness(async () => ({ allow: true, capture: false, rule: "write_allowed", reason: "ok" }));
    const largeInput = { file_path: "src/a.ts", content: "z".repeat(40000) };

    await harness.gate.decide("Write", largeInput, "toolu_09");

    assert.deepEqual((harness.asks[0].params as Record<string, unknown>).input_json, largeInput);
  });
});

// T15 · R18 (E29–E32, E34)
test("ToolGate denies on timeout, error, malformed answer, abort and capture", { timeout: 5000 }, async (t) => {
  assert.equal(gateTimeoutMilliseconds, 5000, "R18 waits 5 s by default");

  const testCases = [
    { name: "E29 no answer in time", answer: toolGateNeverAnswers, abortReason: null, reason: /^gate timeout after / },
    { name: "E30 error answer", answer: () => Promise.reject(toolGateRpcError(-32603, "gate crashed")), abortReason: null, reason: /^gate error -32603: gate crashed$/ },
    { name: "E31 allow is not a boolean", answer: async () => ({ allow: "yes", capture: false, rule: "r", reason: "x" }), abortReason: null, reason: /^gate answer malformed$/ },
    { name: "E31 allow and capture both true", answer: async () => ({ allow: true, capture: true, rule: "r", reason: "x" }), abortReason: null, reason: /^gate answer malformed$/ },
    { name: "capture is not a boolean", answer: async () => ({ allow: true, capture: "no", rule: "r", reason: "x" }), abortReason: null, reason: /^gate answer malformed$/ },
    { name: "E34 run aborted while waiting", answer: toolGateNeverAnswers, abortReason: "aborted", reason: /^run aborted$/ },
    { name: "budget abort while waiting", answer: toolGateNeverAnswers, abortReason: "budget", reason: /^run aborted$/ },
    { name: "shutdown while waiting", answer: toolGateNeverAnswers, abortReason: "shutdown", reason: /^sidecar shutting down$/ },
  ];

  for (const testCase of testCases) {
    await t.test(testCase.name, async () => {
      const harness = newToolGateHarness(testCase.answer, testCase.abortReason === null ? toolGateShortTimeout : 60000);
      const signal = new AbortController().signal;

      const hookPromise = harness.gate.preToolUseHook(toolGateHookInput("Write", toolGateInput, "toolu_01"), "toolu_01", { signal });
      if (testCase.abortReason !== null) {
        setTimeout(() => harness.abortController.abort(testCase.abortReason), 5);
      }
      const hookOutput = await hookPromise;
      const decision = await harness.gate.decide("Write", toolGateInput, "toolu_01");

      assert.equal(toolGateHookDecision(hookOutput).permissionDecision, "deny");
      assert.match(toolGateHookDecision(hookOutput).permissionDecisionReason, testCase.reason);
      assert.equal(decision.allow, false);
      assert.equal(decision.capture, false);
      assert.equal(decision.rule, "sidecar_fail_closed");
      assert.equal(harness.events.length, 1, "exactly one gate_decision event");
      assert.equal(harness.events[0].type, "gate_decision");
      assert.equal(harness.events[0].data.decision, "deny");
      assert.match(String(harness.events[0].data.reason), testCase.reason);
    });
  }

  await t.test("E32 capture denies with the stub message and a capture event", async () => {
    const harness = newToolGateHarness(async () => ({ allow: false, capture: true, rule: "external_write_captured", reason: "deploy only" }));
    const signal = new AbortController().signal;
    const stub = "Forge captured this call instead of running it (deploy only). The effect is recorded for review; continue without it.";

    const hookOutput = await harness.gate.preToolUseHook(toolGateHookInput("Write", toolGateInput, "toolu_01"), "toolu_01", { signal });
    const permission = await harness.gate.canUseTool("Write", toolGateInput, { signal, toolUseID: "toolu_01" });

    assert.deepEqual(hookOutput, { hookSpecificOutput: { hookEventName: "PreToolUse", permissionDecision: "deny", permissionDecisionReason: stub } });
    assert.deepEqual(permission, { behavior: "deny", message: stub });
    assert.deepEqual(harness.events, [{ type: "gate_decision", data: { tool_name: "Write", decision: "capture", reason: "deploy only" } }]);
  });
});

// T40 · R17, R18, D19 · edge cases EC40, EC41, EC42, EC59 (decisions: a missing or non-string rule or reason is
// malformed, extra keys are ignored, an absent capture is false; a tool input that is not an object is denied
// without asking Forge; a call without tool_use_id is never cached; the gate timer is cleared once decided)
test("ToolGate reads answers strictly, never caches calls without an id and leaves no timer behind", { timeout: 5000 }, async (t) => {
  await t.test("readGateDecision", () => {
    assert.equal(readGateDecision({ allow: true, capture: false, reason: "x" }), null, "missing rule");
    assert.equal(readGateDecision({ allow: true, capture: false, rule: "r" }), null, "missing reason");
    assert.equal(readGateDecision({ allow: true, capture: false, rule: 5, reason: "x" }), null, "rule not a string");
    assert.equal(readGateDecision(null), null);
    assert.equal(readGateDecision("allow"), null);
    assert.deepEqual(readGateDecision({ allow: true, rule: "r", reason: "x" }), { allow: true, capture: false, rule: "r", reason: "x" }, "absent capture is false");
    assert.deepEqual(readGateDecision({ allow: false, capture: false, rule: "r", reason: "x", extra: 1 }), { allow: false, capture: false, rule: "r", reason: "x" }, "extra keys are ignored");
  });

  for (const oddInput of [undefined, "x", ["a"]]) {
    await t.test(`tool input ${JSON.stringify(oddInput) ?? "undefined"} is denied without asking Forge`, async () => {
      const harness = newToolGateHarness(async () => ({ allow: true, capture: false, rule: "r", reason: "x" }));

      const decision = await harness.gate.decide("Write", oddInput, "toolu_01");

      assert.equal(harness.asks.length, 0);
      assert.equal(decision.allow, false);
      assert.equal(decision.rule, "sidecar_fail_closed");
      assert.equal(harness.events.length, 1);
    });
  }

  await t.test("askForge throwing synchronously (an input JSON cannot encode) denies instead of throwing", async () => {
    const harness = newToolGateHarness(() => {
      throw new TypeError("Converting circular structure to JSON");
    });
    const circular: Record<string, unknown> = { file_path: "a" };
    circular.self = circular;

    const decision = await harness.gate.decide("Write", circular, "toolu_01");

    assert.equal(decision.allow, false);
    assert.equal(decision.rule, "sidecar_fail_closed");
  });

  await t.test("calls without tool_use_id each ask Forge and get their own decision", async () => {
    const answers = [
      { allow: true, capture: false, rule: "read_allowed", reason: "reads are fine" },
      { allow: false, capture: false, rule: "write_denied", reason: "not in the allowlist" },
    ];
    const harness = newToolGateHarness(async () => answers.shift());
    const signal = new AbortController().signal;

    const readOutput = await harness.gate.preToolUseHook(toolGateHookInput("Read", { file_path: "a" }, undefined), undefined, { signal });
    const writeOutput = await harness.gate.preToolUseHook(toolGateHookInput("Write", toolGateInput, undefined), undefined, { signal });

    assert.equal(harness.asks.length, 2);
    assert.equal(toolGateHookDecision(readOutput).permissionDecision, "allow");
    assert.equal(toolGateHookDecision(writeOutput).permissionDecision, "deny");
  });

  await t.test("the timeout timer is cleared after an answer", async () => {
    const harness = newToolGateHarness(async () => ({ allow: true, capture: false, rule: "r", reason: "x" }), 60000);
    const timersBefore = toolGateCountTimers();

    await harness.gate.decide("Write", toolGateInput, "toolu_01");

    assert.equal(toolGateCountTimers(), timersBefore);
  });
});

// toolGateCountTimers counts the live setTimeout timers of this process.
function toolGateCountTimers(): number {
  return process.getActiveResourcesInfo().filter((resource) => resource === "Timeout").length;
}
