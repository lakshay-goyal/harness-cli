import { test } from "node:test";
import assert from "node:assert/strict";

import { toForgeEvents } from "../src/event_mapper.ts";
import { fixedClock } from "./fakes/fake_clock.ts";

// T7 (behaviour 6, feature 012 slice 2): thinking text is in no event. Only the text and tool blocks around it are.
test("toForgeEvents never puts the text of a thinking block into any event", () => {
  const thinkingText = "PRIVATE-THOUGHT my password is hunter2";
  const message = {
    type: "assistant", parent_tool_use_id: null,
    message: { id: "msg_1", content: [
      { type: "thinking", thinking: thinkingText, signature: "sig" },
      { type: "text", text: "Done." },
      { type: "redacted_thinking", data: "ENCRYPTED-THOUGHT" },
    ], usage: { input_tokens: 1, output_tokens: 1 } },
  };

  const events = toForgeEvents(message as never, "run-20261128T090000-a1b2c3", fixedClock());

  const saved = JSON.stringify(events);
  assert.ok(!saved.includes("PRIVATE-THOUGHT") && !saved.includes("hunter2") && !saved.includes("ENCRYPTED-THOUGHT"), saved);
  assert.deepEqual(events.map((event) => event.type), ["assistant_text"]);
});
