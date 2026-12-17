import { test } from "node:test";
import assert from "node:assert/strict";

import { toAgentRunResult } from "../src/result_mapper.ts";

// T6 (feature 012, slice 2): the SDK's num_turns goes to Forge as a non-negative integer.
const numTurnsRunState = { initSessionId: "sess-init", initModel: "claude-opus-5-5", requestModel: "claude-sonnet-5", resumeSessionId: "", abortReason: "" };

function numTurnsMap(overrides: Record<string, unknown>): Record<string, unknown> {
  const message = {
    type: "result", subtype: "success", is_error: false, session_id: "sess-1", result: "Done", total_cost_usd: 0.25,
    usage: { input_tokens: 100, output_tokens: 50, cache_read_input_tokens: 0, cache_creation_input_tokens: 0 },
    ...overrides,
  };
  return JSON.parse(JSON.stringify(toAgentRunResult(message as never, numTurnsRunState as never)));
}

test("toAgentRunResult sends num_turns of every stop reason", async (t) => {
  const subtypes: Array<[string, number]> = [["success", 4], ["error_max_turns", 12], ["error_during_execution", 2]];
  for (const [subtype, turns] of subtypes) {
    await t.test(subtype, () => {
      const mapped = numTurnsMap({ subtype, is_error: subtype !== "success", num_turns: turns });

      assert.equal(mapped.num_turns, turns);
    });
  }
});

test("toAgentRunResult sends 0 turns when the SDK gives no usable number", async (t) => {
  const badValues: Array<[string, unknown]> = [["missing", undefined], ["negative", -3], ["fraction", 2.5], ["text", "4"], ["not a number", Number.NaN], ["null", null]];
  for (const [name, value] of badValues) {
    await t.test(name, () => {
      const mapped = numTurnsMap({ num_turns: value });

      assert.equal(mapped.num_turns, 0);
    });
  }
});
