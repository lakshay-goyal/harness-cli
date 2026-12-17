import { test } from "node:test";
import assert from "node:assert/strict";

import { maxFullTextBytes, toForgeEvents } from "../src/event_mapper.ts";
import { fixedClock, fixedTimeText } from "./fakes/fake_clock.ts";

const eventMapperRunId = "run-20261128T090000-a1b2c3";
const eventMapperTruncationSuffix = "…[truncated]";

// eventMapperEvent builds the ForgeEvent the mapper should produce.
function eventMapperEvent(type: string, data: Record<string, unknown>): Record<string, unknown> {
  return { at: fixedTimeText, run_id: eventMapperRunId, type, data, schema_version: 2 };
}

// eventMapperAssistant builds an assistant message with the given content blocks.
function eventMapperAssistant(content: unknown[]): Record<string, unknown> {
  return { type: "assistant", parent_tool_use_id: null, message: { id: "msg_1", content, usage: { input_tokens: 1, output_tokens: 1 } } };
}

// eventMapperToolResult builds a user message with one tool_result block.
function eventMapperToolResult(block: Record<string, unknown>): Record<string, unknown> {
  return { type: "user", parent_tool_use_id: null, message: { role: "user", content: [{ type: "tool_result", tool_use_id: "toolu_01", ...block }] } };
}

// eventMapperMap runs the mapper and drops undefined keys.
function eventMapperMap(message: Record<string, unknown>): unknown {
  return JSON.parse(JSON.stringify(toForgeEvents(message as never, eventMapperRunId, fixedClock())));
}

// T11 · R13 (E41, E42, E43)
test("toForgeEvents maps assistant, user and other messages", async (t) => {
  const largeInputContent = "a".repeat(40000 - '{"content":""}'.length);
  const boundaryInputContent = "b".repeat(32768 - '{"content":""}'.length);
  const testCases = [
    {
      name: "assistant text, tool_use and thinking blocks in order",
      message: eventMapperAssistant([
        { type: "text", text: "Reading the spec." },
        { type: "thinking", thinking: "hidden" },
        { type: "tool_use", id: "toolu_01", name: "Write", input: { file_path: "src/nodes/draft_post/body.ts", content: "export {}" } },
      ]),
      expected: [
        eventMapperEvent("assistant_text", { text: "Reading the spec." }),
        eventMapperEvent("tool_call", { tool_use_id: "toolu_01", tool_name: "Write", input: { file_path: "src/nodes/draft_post/body.ts", content: "export {}" } }),
      ],
    },
    {
      name: "tool_result with string content",
      message: eventMapperToolResult({ content: "file written" }),
      expected: [eventMapperEvent("tool_result", { tool_use_id: "toolu_01", is_error: false, text: "file written" })],
    },
    {
      name: "E41 tool_result parts with an image",
      message: eventMapperToolResult({ is_error: true, content: [{ type: "text", text: "first" }, { type: "image", source: { type: "base64", data: "AAAA" } }, { type: "text", text: "last" }] }),
      expected: [eventMapperEvent("tool_result", { tool_use_id: "toolu_01", is_error: true, text: "first\n[image]\nlast" })],
    },
    { name: "system init gives no event", message: { type: "system", subtype: "init", session_id: "sess-1", model: "claude-opus-5-5" }, expected: [] },
    { name: "result gives no event", message: { type: "result", subtype: "success", is_error: false, result: "done" }, expected: [] },
    { name: "unknown message type gives no event", message: { type: "stream_event", event: {} }, expected: [] },
    {
      name: "E42 assistant text of 20 000 characters is cut to 8 192 plus the suffix and carries the full text once",
      message: eventMapperAssistant([{ type: "text", text: "x".repeat(20000) }]),
      expected: [eventMapperEvent("assistant_text", { text: "x".repeat(8192) + eventMapperTruncationSuffix, full_text: "x".repeat(20000) })],
    },
    {
      name: "E43 tool input JSON of 40 000 bytes is replaced by its size",
      message: eventMapperAssistant([{ type: "tool_use", id: "toolu_02", name: "Write", input: { content: largeInputContent } }]),
      expected: [eventMapperEvent("tool_call", { tool_use_id: "toolu_02", tool_name: "Write", input: { truncated: true, bytes: 40000 } })],
    },
    {
      name: "tool input JSON of exactly 32 768 bytes is kept",
      message: eventMapperAssistant([{ type: "tool_use", id: "toolu_03", name: "Write", input: { content: boundaryInputContent } }]),
      expected: [eventMapperEvent("tool_call", { tool_use_id: "toolu_03", tool_name: "Write", input: { content: boundaryInputContent } })],
    },
  ];

  for (const testCase of testCases) {
    await t.test(testCase.name, () => {
      const events = eventMapperMap(testCase.message);

      assert.deepEqual(events, testCase.expected);
    });
  }
});

// T45 · R13 · edge cases EC56, EC57 (decisions: truncation never leaves half of a surrogate pair; tool_result
// content that is neither a string nor an array gives text "")
test("toForgeEvents keeps truncated text well-formed and tolerates odd tool_result content", async (t) => {
  await t.test("a cut through an emoji drops the lone half", () => {
    const text = "a".repeat(8191) + "\u{1F600}" + "b".repeat(20000);

    const events = toForgeEvents(eventMapperAssistant([{ type: "text", text }]) as never, eventMapperRunId, fixedClock()) as unknown as { data: { text: string } }[];

    const mappedText = events[0].data.text;
    assert.equal(mappedText.isWellFormed(), true, "no lone surrogate");
    assert.ok(mappedText.startsWith("a".repeat(8191)));
    assert.ok(mappedText.endsWith(eventMapperTruncationSuffix));
    assert.ok(mappedText.length <= 8192 + eventMapperTruncationSuffix.length);
  });

  for (const content of [undefined, null, { unexpected: true }, 42]) {
    await t.test(`tool_result content ${JSON.stringify(content) ?? "undefined"} gives empty text`, () => {
      const events = eventMapperMap(eventMapperToolResult({ content }));

      assert.deepEqual(events, [eventMapperEvent("tool_result", { tool_use_id: "toolu_01", is_error: false, text: "" })]);
    });
  }
});


// Feature 012 slice 2b (T7): a long text keeps its cut text and sends the full text once; a long tool result too.
test("toForgeEvents sends full_text once for a long assistant text and tool result", () => {
  const longText = "w".repeat(20000);
  const assistantEvents = eventMapperMap(eventMapperAssistant([{ type: "text", text: longText }])) as { data: Record<string, unknown> }[];
  const resultEvents = eventMapperMap(eventMapperToolResult({ content: longText })) as { data: Record<string, unknown> }[];

  assert.deepEqual(assistantEvents[0].data, { text: "w".repeat(8192) + eventMapperTruncationSuffix, full_text: longText });
  assert.deepEqual(resultEvents[0].data, { tool_use_id: "toolu_01", is_error: false, text: "w".repeat(8192) + eventMapperTruncationSuffix, full_text: longText });
});

// T7: a text above the protocol limit is marked text_too_long and no full_text is sent.
test("toForgeEvents marks a text above the full text limit without sending it", () => {
  const tooLong = "z".repeat(256 * 1024 + 1);
  const events = eventMapperMap(eventMapperAssistant([{ type: "text", text: tooLong }])) as { data: Record<string, unknown> }[];

  assert.deepEqual(events[0].data, { text: "z".repeat(8192) + eventMapperTruncationSuffix, text_too_long: true });
  assert.equal(maxFullTextBytes, 256 * 1024);
  assert.ok(maxFullTextBytes * 6 + 64 * 1024 <= 8 * 1024 * 1024);
});
