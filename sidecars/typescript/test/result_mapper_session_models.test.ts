import { test } from "node:test";
import assert from "node:assert/strict";

import { toAgentRunResult } from "../src/result_mapper.ts";

// T4: usage.session_models comes from the SDK's modelUsage (per model, session totals, camelCase keys).
const runState = { initSessionId: "sess-init", initModel: "claude-opus-5-5", requestModel: "claude-sonnet-5", resumeSessionId: "", abortReason: "" };

function messageWith(modelUsage: unknown): Record<string, unknown> {
  return {
    type: "result", subtype: "success", is_error: false, session_id: "sess-1", num_turns: 3, result: "Done", total_cost_usd: 0.25,
    usage: { input_tokens: 100, output_tokens: 50, cache_read_input_tokens: 20, cache_creation_input_tokens: 10 },
    modelUsage,
  };
}

function usageOf(modelUsage: unknown): Record<string, unknown> {
  const result = toAgentRunResult(messageWith(modelUsage) as never, runState as never) as unknown as Record<string, unknown>;
  return JSON.parse(JSON.stringify(result)).usage;
}

test("toAgentRunResult maps modelUsage to usage.session_models", async (t) => {
  await t.test("every model, with thinking tokens and the cache fields renamed", () => {
    const usage = usageOf({
      "claude-opus-5-5": { inputTokens: 122014, outputTokens: 29965, thinkingTokens: 1000, cacheReadInputTokens: 62208, cacheCreationInputTokens: 7, costUSD: 1.1 },
      "claude-haiku-5-5": { inputTokens: 900, outputTokens: 40, cacheReadInputTokens: 0, cacheCreationInputTokens: 0, costUSD: 0.01 },
    });

    assert.deepEqual(usage.session_models, [
      { model: "claude-opus-5-5", input_tokens: 122014, output_tokens: 29965, thinking_tokens: 1000, thinking_tokens_known: true, cache_read_tokens: 62208, cache_write_tokens: 7 },
      { model: "claude-haiku-5-5", input_tokens: 900, output_tokens: 40, thinking_tokens: 0, thinking_tokens_known: false, cache_read_tokens: 0, cache_write_tokens: 0 },
    ]);
    assert.equal(usage.input_tokens, 100, "the main loop usage is kept as it is");
  });

  await t.test("absent, empty or not an object: no session_models key", () => {
    for (const modelUsage of [undefined, null, {}, [], "text", 7]) {
      assert.equal("session_models" in usageOf(modelUsage), false, JSON.stringify(modelUsage));
    }
  });

  await t.test("odd numbers are 0 and odd entries are skipped", () => {
    const usage = usageOf({
      "model-a": { inputTokens: "10", outputTokens: -5, thinkingTokens: Number.NaN, cacheReadInputTokens: null, cacheCreationInputTokens: {} },
      "model-b": "not an object",
      "model-c": null,
      "": { inputTokens: 1 },
    });

    assert.deepEqual(usage.session_models, [
      { model: "model-a", input_tokens: 0, output_tokens: 0, thinking_tokens: 0, thinking_tokens_known: false, cache_read_tokens: 0, cache_write_tokens: 0 },
    ]);
  });
});

// V01: the number of web searches goes to Forge, because OpenRouter charges a fee for each one.
test("toAgentRunResult passes on the web searches of a model", () => {
  const tokens = { inputTokens: 5, outputTokens: 1 };
  const usage = usageOf({ "model-a": { ...tokens, webSearchRequests: 2 }, "model-b": { ...tokens, webSearchRequests: 0 }, "model-c": tokens, "model-d": { ...tokens, webSearchRequests: "3" } });

  const searches = (usage.session_models as Record<string, unknown>[]).map((sessionModel) => sessionModel.web_search_requests);
  assert.deepEqual(searches, [2, undefined, undefined, undefined], "a count that is missing, 0 or odd is left out");
});

test("reported zero thinking tokens is known while missing thinkingTokens is unknown", () => {
  const usage = usageOf({
    "model-zero": { inputTokens: 1, outputTokens: 2, thinkingTokens: 0 },
    "model-missing": { inputTokens: 1, outputTokens: 2 },
  });
  assert.deepEqual((usage.session_models as Record<string, unknown>[]).map((row) => [row.model, row.thinking_tokens, row.thinking_tokens_known]), [
    ["model-zero", 0, true],
    ["model-missing", 0, false],
  ]);
});
