import { test } from "node:test";
import assert from "node:assert/strict";

import { agentProofFacts, beginAgentProofRun, configureAgentProof, markAgentSdkMissing, nextAgentProofAnswer, recordAgentStep, replaceAgentProofOutput } from "./agent_proof.ts";

function proofSummary(overrides: Record<string, unknown> = {}) {
  return { tool_calls: 0, denied_tool_calls: 0, stop_reason: "completed", ...overrides };
}

test("a completed step with no tool calls is checked but never claims allowed tools or a stop at the limit", () => {
  configureAgentProof({ models: { "*": [{ returns: { text: "hello" } }] } }, true);

  recordAgentStep({ summary: proofSummary() }, [], 8, { succeeded: true });

  const facts = agentProofFacts();
  assert.equal(facts.checked, true);
  assert.equal(facts.toolCalls, 0);
  assert.equal(facts.allowedOnly, false, "zero tool calls must not claim the agent used only allowed tools");
  assert.equal(facts.stoppedAtLimit, false, "an explicit step_cap alone must not claim the agent stopped at its limit");
});

test("a failed step is not counted as a passed guard check", () => {
  configureAgentProof({ models: { "*": [] } }, true);

  recordAgentStep({ summary: proofSummary({ stop_reason: "error", tool_calls: 0 }) }, [], 8, { succeeded: false });

  const facts = agentProofFacts();
  assert.equal(facts.frameworkSteps, 1);
  assert.equal(facts.checked, false);
  assert.equal(facts.allowedOnly, false);
  assert.equal(facts.stoppedAtLimit, false);
});

test("a guard probe that stops at the step cap proves an allowed tool call and the limit", () => {
  configureAgentProof({ models: { "*": [] } }, true);
  beginAgentProofRun();

  recordAgentStep({ summary: proofSummary({ tool_calls: 1, denied_tool_calls: 1, abort_reason: "step_cap", stop_reason: "max_turns" }) }, ["read"], 1, {
    succeeded: true,
    outsideAllowlistDenials: 0,
  });

  const facts = agentProofFacts();
  assert.equal(facts.checked, true);
  assert.equal(facts.toolCalls, 1);
  assert.equal(facts.deniedToolCalls, 1);
  assert.equal(facts.allowedOnly, true);
  assert.equal(facts.stoppedAtLimit, true);
});

test("a tool denied outside the allowlist makes allowedOnly false", () => {
  configureAgentProof({ models: { "*": [] } }, true);

  recordAgentStep({ summary: proofSummary({ tool_calls: 1, denied_tool_calls: 1, stop_reason: "max_turns" }) }, ["read"], 1, {
    succeeded: true,
    outsideAllowlistDenials: 1,
  });

  const facts = agentProofFacts();
  assert.equal(facts.stoppedAtLimit, true);
  assert.equal(facts.allowedOnly, false);
});

test("model answers are used in sorted order and replace the SDK output", () => {
  configureAgentProof({ models: { b: [{ returns: { text: "second" } }], a: [{ returns: { text: "first", json: { answer: 1 } } }] } }, true);

  const first = nextAgentProofAnswer();
  const second = nextAgentProofAnswer();

  assert.equal(first?.returns?.text, "first");
  assert.equal(second?.returns?.text, "second");
  const replaced = replaceAgentProofOutput({ text: "sdk", extra: true }, first);
  assert.deepEqual(replaced, { answer: 1, extra: true, text: "first" });
});

test("a missing SDK is reported and proof mode resets its facts between cases", () => {
  configureAgentProof({ models: { "*": [] } }, true);
  markAgentSdkMissing();
  assert.equal(agentProofFacts().sdkMissing, true);

  configureAgentProof({ models: { "*": [] } }, true);
  const facts = agentProofFacts();
  assert.equal(facts.sdkMissing, false);
  assert.equal(facts.checked, false);
});
