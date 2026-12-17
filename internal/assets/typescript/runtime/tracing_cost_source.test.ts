import { test } from "node:test";
import assert from "node:assert/strict";

import { finishSpan, startSpan, TraceError } from "./tracing.ts";

// T8: a span says where its cost came from, in the same words as the Python runtime
// (openrouter_list_price, claude_list_price, unknown). A span without a model call has no cost_source.
const costSourceStart = "2026-12-01T18:00:00.000Z";

function costSourceOpenSpan() {
  return startSpan({ run_id: "run-20261201T180000-a1b2c3", node_id: "draft", version: "v1", inputs: { topic: "week 49" } }, () => new Date(costSourceStart));
}

function costSourceNow(): Date {
  return new Date(costSourceStart);
}

test("a span without a model call has no cost_source", () => {
  const span = finishSpan(costSourceOpenSpan(), { status: "ok", output: { text: "x" }, cost_usd: 0 }, costSourceNow);

  assert.equal("cost_source" in span, false);
});

test("a span carries the cost_source it is given", async (t) => {
  for (const costSource of ["openrouter_list_price", "claude_list_price", "unknown"] as const) {
    await t.test(costSource, () => {
      const span = finishSpan(costSourceOpenSpan(), { status: "ok", output: { text: "x" }, cost_usd: 0, cost_source: costSource }, costSourceNow);

      assert.equal((span as unknown as Record<string, unknown>).cost_source, costSource);
    });
  }
});

test("a span refuses a cost_source that is not in the list", async (t) => {
  for (const badSource of ["", "free", "legacy_sdk", 7]) {
    await t.test(JSON.stringify(badSource), () => {
      assert.throws(
        () => finishSpan(costSourceOpenSpan(), { status: "ok", output: null, cost_usd: 0, cost_source: badSource as never }, costSourceNow),
        (error: unknown) => error instanceof TraceError && error.field === "cost_source",
      );
    });
  }
});

// D40: the span names each model and its tokens, because Forge prices them; a span without a cost source has no list.
test("a span carries the model calls it is given", () => {
  const modelCalls = [{ model: "qwen/qwen4-35b-a3b", input_tokens: 100, output_tokens: 20 }];

  const span = finishSpan(costSourceOpenSpan(), { status: "ok", output: null, cost_usd: 0, cost_source: "unknown", tokens: 120, model_calls: modelCalls }, costSourceNow);
  const spanWithoutModel = finishSpan(costSourceOpenSpan(), { status: "ok", output: null, cost_usd: 0 }, costSourceNow);

  assert.deepEqual(span.model_calls, modelCalls);
  assert.equal("model_calls" in spanWithoutModel, false);
});
