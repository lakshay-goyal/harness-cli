// event_mapper.ts turns SDK messages into Forge events (spec §4.6, R13).
// Assistant text becomes assistant_text, a tool_use block becomes tool_call, a tool_result block becomes
// tool_result. Everything else (system, result, thinking, stream events …) gives no event.
// The host never makes run_started, usage or run_finished: the Go adapter adds those (D14).

import { isPlainObject } from "./json_rpc.ts";
import type { ForgeEvent } from "./protocol_types.ts";
import type { SdkContentBlock, SdkMessage } from "./sdk_types.ts";

// maxEventTextCharacters is the longest text an event carries before it is cut (D21).
export const maxEventTextCharacters = 8192;

// truncationSuffix marks a cut text.
export const truncationSuffix = "…[truncated]";

// maxToolInputBytes is the largest tool input (as JSON) a tool_call event carries in full (D21).
export const maxToolInputBytes = 32768;

// maxFullTextBytes is the largest full text a sidecar sends next to its cut text, so one event stays in one
// protocol line. A longer text is not sent; the event has text_too_long: true instead.
export const maxFullTextBytes = 256 * 1024;

// toForgeEvents maps one SDK message to zero or more events, in the order of its content blocks.
export function toForgeEvents(message: SdkMessage, runId: string, clock: () => Date): ForgeEvent[] {
  const contentBlocks = contentBlocksOf(message);
  const events: ForgeEvent[] = [];
  for (const block of contentBlocks) {
    const event = eventForBlock(message.type, block, runId, clock);
    if (event !== null) {
      events.push(event);
    }
  }
  return events;
}

// buildForgeEvent stamps an event with the run id and the clock's time.
export function buildForgeEvent(type: string, data: Record<string, unknown>, runId: string, clock: () => Date): ForgeEvent {
  return { at: clock().toISOString(), run_id: runId, type, data, schema_version: 2 };
}

// textEventData returns the event text fields: a short text as it is; a long text cut, with the full text once
// next to it when it fits in one protocol line, else marked text_too_long.
function textEventData(text: string): Record<string, unknown> {
  if (text.length <= maxEventTextCharacters) {
    return { text };
  }
  const data: Record<string, unknown> = { text: truncateText(text) };
  if (Buffer.byteLength(text, "utf8") <= maxFullTextBytes) {
    data.full_text = text;
  } else {
    data.text_too_long = true;
  }
  return data;
}

// truncateText cuts a text to maxEventTextCharacters plus the suffix, never leaving half of a surrogate pair.
export function truncateText(text: string): string {
  if (text.length <= maxEventTextCharacters) {
    return text;
  }
  let kept = text.slice(0, maxEventTextCharacters);
  const lastCode = kept.charCodeAt(kept.length - 1);
  const endsWithHighSurrogate = lastCode >= 0xd800 && lastCode <= 0xdbff;
  if (endsWithHighSurrogate) {
    kept = kept.slice(0, -1);
  }
  return kept + truncationSuffix;
}

// contentBlocksOf returns the content blocks of an assistant or user message, and none for any other message.
function contentBlocksOf(message: SdkMessage): SdkContentBlock[] {
  if (message.type !== "assistant" && message.type !== "user") {
    return [];
  }
  const inner = message.message;
  if (!isPlainObject(inner) || !Array.isArray(inner.content)) {
    return [];
  }
  return inner.content.filter((block: unknown) => isPlainObject(block)) as SdkContentBlock[];
}

// eventForBlock maps one block: assistant text and tool_use, and user tool_result.
function eventForBlock(messageType: unknown, block: SdkContentBlock, runId: string, clock: () => Date): ForgeEvent | null {
  if (messageType === "assistant" && block.type === "text") {
    return buildForgeEvent("assistant_text", textEventData(stringOrEmpty(block.text)), runId, clock);
  }
  if (messageType === "assistant" && block.type === "tool_use") {
    const data = { tool_use_id: block.id, tool_name: block.name, input: capToolInput(block.input) };
    return buildForgeEvent("tool_call", data, runId, clock);
  }
  if (messageType === "user" && block.type === "tool_result") {
    const data = { tool_use_id: block.tool_use_id, is_error: block.is_error === true, ...textEventData(toolResultText(block.content)) };
    return buildForgeEvent("tool_result", data, runId, clock);
  }
  return null;
}

// capToolInput keeps a tool input whose JSON fits in maxToolInputBytes, and otherwise only says how big it was.
function capToolInput(input: unknown): unknown {
  let bytes: number;
  try {
    bytes = Buffer.byteLength(JSON.stringify(input) ?? "", "utf8");
  } catch {
    return { truncated: true, bytes: 0 };
  }
  if (bytes > maxToolInputBytes) {
    return { truncated: true, bytes };
  }
  return input;
}

// toolResultText is the string content, or the text parts joined with "\n" where any other part shows as [<type>].
function toolResultText(content: unknown): string {
  if (typeof content === "string") {
    return content;
  }
  if (!Array.isArray(content)) {
    return "";
  }
  const parts: string[] = [];
  for (const part of content) {
    parts.push(toolResultPartText(part));
  }
  return parts.join("\n");
}

function toolResultPartText(part: unknown): string {
  if (!isPlainObject(part)) {
    return "[unknown]";
  }
  if (part.type === "text" && typeof part.text === "string") {
    return part.text;
  }
  return `[${typeof part.type === "string" ? part.type : "unknown"}]`;
}

function stringOrEmpty(value: unknown): string {
  return typeof value === "string" ? value : "";
}
