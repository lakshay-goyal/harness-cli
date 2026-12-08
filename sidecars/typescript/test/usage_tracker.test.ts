import { test } from "node:test";
import assert from "node:assert/strict";

import { UsageTracker } from "../src/usage_tracker.ts";

// usageTrackerMessage builds an assistant message; a missing id or usage is left out of the message.
function usageTrackerMessage(messageId: string | undefined, usage: Record<string, unknown> | undefined): never {
  const message: Record<string, unknown> = { content: [] };
  if (messageId !== undefined) {
    message.id = messageId;
  }
  if (usage !== undefined) {
    message.usage = usage;
  }
  return { type: "assistant", parent_tool_use_id: null, message } as never;
}

// T13 · R19 (E27)
test("UsageTracker counts each message id once and reports over budget", () => {
  const tracker = new UsageTracker(100);

  tracker.addAssistantMessage(usageTrackerMessage("msg_1", { input_tokens: 40, output_tokens: 20 }));
  tracker.addAssistantMessage(usageTrackerMessage("msg_1", { input_tokens: 40, output_tokens: 20 }));
  const usedAfterDuplicate = tracker.usedTokens();
  const overAfterDuplicate = tracker.isOverBudget();
  tracker.addAssistantMessage(usageTrackerMessage("msg_2", { input_tokens: 50, output_tokens: 10, cache_read_input_tokens: 999 }));

  assert.equal(usedAfterDuplicate, 60, "E27 the same message.id is counted once");
  assert.equal(overAfterDuplicate, false);
  assert.equal(tracker.usedTokens(), 120, "cache tokens are not counted (Q03)");
  assert.equal(tracker.isOverBudget(), true);
});

// T39 · R19 · edge case EC37 (decisions: equal to the budget is not over; a message without an id is counted
// every time, which fails closed; missing or non-numeric usage adds 0)
test("UsageTracker treats the budget as a strict limit and counts messages without an id each time", async (t) => {
  await t.test("exactly the budget is not over", () => {
    const tracker = new UsageTracker(100);

    tracker.addAssistantMessage(usageTrackerMessage("msg_1", { input_tokens: 70, output_tokens: 30 }));

    assert.equal(tracker.usedTokens(), 100);
    assert.equal(tracker.isOverBudget(), false);
  });

  await t.test("messages without an id are counted every time", () => {
    const tracker = new UsageTracker(100);

    tracker.addAssistantMessage(usageTrackerMessage(undefined, { input_tokens: 30, output_tokens: 20 }));
    tracker.addAssistantMessage(usageTrackerMessage(undefined, { input_tokens: 30, output_tokens: 20 }));
    tracker.addAssistantMessage(usageTrackerMessage(undefined, { input_tokens: 30, output_tokens: 20 }));

    assert.equal(tracker.usedTokens(), 150);
    assert.equal(tracker.isOverBudget(), true);
  });

  await t.test("missing and non-numeric usage add nothing", () => {
    const tracker = new UsageTracker(100);

    tracker.addAssistantMessage(usageTrackerMessage("msg_1", undefined));
    tracker.addAssistantMessage(usageTrackerMessage("msg_2", { input_tokens: "50", output_tokens: null }));

    assert.equal(tracker.usedTokens(), 0);
    assert.equal(tracker.isOverBudget(), false);
  });
});
