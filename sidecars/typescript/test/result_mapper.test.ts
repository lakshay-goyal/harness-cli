import { test } from "node:test";
import assert from "node:assert/strict";

import { toAgentRunResult } from "../src/result_mapper.ts";

// The run state toAgentRunResult reads: what the init message said, what the request asked for, and the abort
// reason ("" when not aborted; "aborted", "shutdown" or "budget" as in spec §4.3).
type ResultMapperRunState = { initSessionId: string; initModel: string; requestModel: string; resumeSessionId: string; abortReason: string };

function resultMapperRunState(overrides: Partial<ResultMapperRunState> = {}): ResultMapperRunState {
  return { initSessionId: "sess-init", initModel: "claude-opus-5-5", requestModel: "claude-sonnet-5", resumeSessionId: "", abortReason: "", ...overrides };
}

// resultMapperMessage builds an SDK result message.
function resultMapperMessage(subtype: string, overrides: Record<string, unknown> = {}): Record<string, unknown> {
  return {
    type: "result", subtype, is_error: subtype !== "success", session_id: "sess-1", num_turns: 3, result: "Done",
    total_cost_usd: 0.25, usage: { input_tokens: 100, output_tokens: 50, cache_read_input_tokens: 20, cache_creation_input_tokens: 10 },
    ...overrides,
  };
}

const resultMapperUsage = { model: "claude-opus-5-5", input_tokens: 100, output_tokens: 50, cache_read_tokens: 20, cache_write_tokens: 10, cost_usd: 0.25 };

// resultMapperMap runs the mapper and returns its JSON form plus whether structured_output_json is a key.
function resultMapperMap(message: Record<string, unknown>, runState: ResultMapperRunState): { json: Record<string, unknown>; hasStructuredOutput: boolean } {
  const result = toAgentRunResult(message as never, runState as never) as unknown as Record<string, unknown>;
  return { json: JSON.parse(JSON.stringify(result)), hasStructuredOutput: "structured_output_json" in result };
}

// T12 · R14 (E23, E24, E48, S07 §4.1 table)
test("toAgentRunResult maps every result subtype", async (t) => {
  const testCases = [
    { name: "success", message: resultMapperMessage("success"), runState: resultMapperRunState(), expected: { session_id: "sess-1", final_text: "Done", usage: resultMapperUsage, stop_reason: "completed", num_turns: 3 } },
    { name: "error_max_turns", message: resultMapperMessage("error_max_turns"), runState: resultMapperRunState(), expected: { session_id: "sess-1", final_text: "", usage: resultMapperUsage, stop_reason: "max_turns", num_turns: 3 } },
    { name: "error_max_budget_usd", message: resultMapperMessage("error_max_budget_usd"), runState: resultMapperRunState(), expected: { session_id: "sess-1", final_text: "", usage: resultMapperUsage, stop_reason: "budget", num_turns: 3 } },
    { name: "error_during_execution", message: resultMapperMessage("error_during_execution"), runState: resultMapperRunState(), expected: { session_id: "sess-1", final_text: "", usage: resultMapperUsage, stop_reason: "error", num_turns: 3 } },
    { name: "E24 error_max_structured_output_retries", message: resultMapperMessage("error_max_structured_output_retries"), runState: resultMapperRunState(), expected: { session_id: "sess-1", final_text: "", usage: resultMapperUsage, stop_reason: "error", num_turns: 3, error_reason: "answer_format" } },
    { name: "an abort hides the answer format reason", message: resultMapperMessage("error_max_structured_output_retries"), runState: resultMapperRunState({ abortReason: "aborted" }), expected: { session_id: "sess-1", final_text: "", usage: resultMapperUsage, stop_reason: "aborted", num_turns: 3 } },
    { name: "E23 success with is_error true", message: resultMapperMessage("success", { is_error: true }), runState: resultMapperRunState(), expected: { session_id: "sess-1", final_text: "", usage: resultMapperUsage, stop_reason: "error", num_turns: 3 } },
    { name: "E48 total_cost_usd missing", message: resultMapperMessage("success", { total_cost_usd: undefined }), runState: resultMapperRunState(), expected: { session_id: "sess-1", final_text: "Done", usage: { ...resultMapperUsage, cost_usd: 0 }, stop_reason: "completed", num_turns: 3 } },
    { name: "abort overrides success", message: resultMapperMessage("success"), runState: resultMapperRunState({ abortReason: "aborted" }), expected: { session_id: "sess-1", final_text: "Done", usage: resultMapperUsage, stop_reason: "aborted", num_turns: 3 } },
    { name: "shutdown overrides success as aborted", message: resultMapperMessage("success"), runState: resultMapperRunState({ abortReason: "shutdown" }), expected: { session_id: "sess-1", final_text: "Done", usage: resultMapperUsage, stop_reason: "aborted", num_turns: 3 } },
    { name: "host budget overrides error_during_execution", message: resultMapperMessage("error_during_execution"), runState: resultMapperRunState({ abortReason: "budget" }), expected: { session_id: "sess-1", final_text: "", usage: resultMapperUsage, stop_reason: "budget", num_turns: 3 } },
    { name: "session id falls back to the init message", message: resultMapperMessage("success", { session_id: undefined }), runState: resultMapperRunState(), expected: { session_id: "sess-init", final_text: "Done", usage: resultMapperUsage, stop_reason: "completed", num_turns: 3 } },
    { name: "session id falls back to resume_session_id", message: resultMapperMessage("success", { session_id: undefined }), runState: resultMapperRunState({ initSessionId: "", resumeSessionId: "sess-old" }), expected: { session_id: "sess-old", final_text: "Done", usage: resultMapperUsage, stop_reason: "completed", num_turns: 3 } },
    { name: "session id falls back to empty", message: resultMapperMessage("success", { session_id: undefined }), runState: resultMapperRunState({ initSessionId: "" }), expected: { session_id: "", final_text: "Done", usage: resultMapperUsage, stop_reason: "completed", num_turns: 3 } },
    { name: "model falls back to the request model", message: resultMapperMessage("success"), runState: resultMapperRunState({ initModel: "" }), expected: { session_id: "sess-1", final_text: "Done", usage: { ...resultMapperUsage, model: "claude-sonnet-5" }, stop_reason: "completed", num_turns: 3 } },
  ];

  for (const testCase of testCases) {
    await t.test(testCase.name, () => {
      const mapped = resultMapperMap(testCase.message, testCase.runState);

      assert.deepEqual(mapped.json, testCase.expected);
      assert.equal(mapped.hasStructuredOutput, false, "structured_output_json is omitted when there is none (D10)");
    });
  }

  await t.test("structured output is passed as raw JSON", () => {
    const mapped = resultMapperMap(resultMapperMessage("success", { structured_output: { title: "Hello", tags: ["a"] } }), resultMapperRunState());

    assert.deepEqual(mapped.json.structured_output_json, { title: "Hello", tags: ["a"] });
  });

  // Feature 012 slice 2 reverses the old "no num_turns on the wire (Q01)": the turns now go to Forge.
  await t.test("num_turns is on the wire", () => {
    const mapped = resultMapperMap(resultMapperMessage("success"), resultMapperRunState());

    assert.deepEqual(Object.keys(mapped.json).sort(), ["final_text", "num_turns", "session_id", "stop_reason", "usage"]);
    assert.equal(mapped.json.num_turns, 3);
  });
});

// T37 · R14 · edge cases EC34, EC35 (decisions: an unknown subtype maps to error, fail closed; missing or
// non-numeric usage fields are 0; structured_output null means none, while 0, "" and false are kept)
test("toAgentRunResult fails closed on unknown subtypes and odd usage and keeps falsy structured output", async (t) => {
  await t.test("unknown subtype without error_ prefix is error", () => {
    const mapped = resultMapperMap(resultMapperMessage("brand_new_subtype", { is_error: false }), resultMapperRunState());

    assert.equal(mapped.json.stop_reason, "error");
  });

  await t.test("missing usage gives zeros", () => {
    const mapped = resultMapperMap(resultMapperMessage("success", { usage: undefined, total_cost_usd: undefined }), resultMapperRunState());

    assert.deepEqual(mapped.json.usage, { model: "claude-opus-5-5", input_tokens: 0, output_tokens: 0, cache_read_tokens: 0, cache_write_tokens: 0, cost_usd: 0 });
  });

  await t.test("non-numeric usage fields and a non-finite cost give zeros", () => {
    const oddUsage = { input_tokens: "10", output_tokens: null, cache_read_input_tokens: Number.NaN, cache_creation_input_tokens: {} };

    const mapped = resultMapperMap(resultMapperMessage("success", { usage: oddUsage, total_cost_usd: Number.POSITIVE_INFINITY }), resultMapperRunState());

    assert.deepEqual(mapped.json.usage, { model: "claude-opus-5-5", input_tokens: 0, output_tokens: 0, cache_read_tokens: 0, cache_write_tokens: 0, cost_usd: 0 });
  });

  await t.test("structured_output null is omitted", () => {
    const mapped = resultMapperMap(resultMapperMessage("success", { structured_output: null }), resultMapperRunState());

    assert.equal(mapped.hasStructuredOutput, false);
  });

  for (const falsyValue of [0, "", false]) {
    await t.test(`structured_output ${JSON.stringify(falsyValue)} is kept`, () => {
      const mapped = resultMapperMap(resultMapperMessage("success", { structured_output: falsyValue }), resultMapperRunState());

      assert.equal(mapped.hasStructuredOutput, true);
      assert.equal(mapped.json.structured_output_json, falsyValue);
    });
  }
});

// Feature 012 slice 27 fix: finish_reason length / max tokens maps to the length stop reason.
test("toAgentRunResult maps length stop reasons", () => {
  for (const message of [
    resultMapperMessage("error_max_tokens"),
    resultMapperMessage("length"),
    resultMapperMessage("success", { finish_reason: "length" }),
    resultMapperMessage("success", { stop_reason: "max_tokens" }),
  ]) {
    const mapped = resultMapperMap(message, resultMapperRunState());
    assert.equal(mapped.json.stop_reason, "length");
  }
});
