// fake_core_sdk.ts turns the language-neutral `fake_core` of an S09 conformance transcript
// (sidecars/protocol/README.md §4) into a FakeAgentSdk script.

import { FakeAgentSdk, installFakeCustomTools, modelCallMessages } from "./fake_sdk.ts";
import type { FakeModelCall, FakeSdkStep } from "./fake_sdk.ts";
import { telemetryBody } from "./fake_telemetry.ts";

// stopReasonSubtypes maps a wire stop_reason to the SDK result subtype that produces it (spec D11).
const stopReasonSubtypes: Record<string, string> = {
  completed: "success",
  max_turns: "error_max_turns",
  budget: "error_max_budget_usd",
  error: "error_during_execution",
  length: "error_max_tokens",
};

// fakeSdkFromCore builds a FakeAgentSdk whose every query plays the transcript's fake_core.
export function fakeSdkFromCore(fakeCore: Record<string, unknown>): FakeAgentSdk {
  const sdk = new FakeAgentSdk([scriptFromCore(fakeCore)]);
  if (fakeCore.custom_tools_supported === true) {
    installFakeCustomTools(sdk);
  }
  return sdk;
}

// scriptFromCore lists the steps in fake_core order: init, model calls, telemetry, events, tool calls, then the end of the run.
export function scriptFromCore(fakeCore: Record<string, unknown>): FakeSdkStep[] {
  const result = (fakeCore.result ?? {}) as Record<string, unknown>;
  const usage = (result.usage ?? {}) as Record<string, unknown>;
  const steps: FakeSdkStep[] = [];
  steps.push({ kind: "message", message: { type: "system", subtype: "init", session_id: String(result.session_id ?? ""), model: String(usage.model ?? "claude-opus-5-5"), tools: [] } });
  for (const modelCall of (fakeCore.model_calls ?? []) as Record<string, unknown>[]) {
    for (const message of modelCallMessages(fakeModelCallFrom(modelCall))) {
      steps.push({ kind: "message", message });
    }
  }
  if (fakeCore.telemetry_calls !== undefined) {
    const calls = fakeCore.telemetry_calls as Record<string, unknown>[];
    steps.push({ kind: "telemetry", body: telemetryBody(calls.map((call) => ({ requestId: call.request_id, model: call.model, querySource: String(call.query_source) }))) });
  }
  const events = (fakeCore.events ?? []) as Record<string, unknown>[];
  for (let index = 0; index < events.length; index += 1) {
    steps.push({ kind: "message", message: messageFromEvent(events[index], index) });
  }
  const toolCalls = (fakeCore.tool_calls ?? []) as Record<string, unknown>[];
  for (const toolCall of toolCalls) {
    steps.push({ kind: "tool", toolName: String(toolCall.tool_name), input: toolCall.input, toolUseId: String(toolCall.tool_use_id), via: "hook" });
  }
  const customToolCalls = (fakeCore.custom_tool_calls ?? []) as Record<string, unknown>[];
  for (const toolCall of customToolCalls) {
    steps.push({ kind: "mcp_tool", toolName: String(toolCall.tool_name), input: (toolCall.input ?? {}) as Record<string, unknown> });
  }
  steps.push(endOfRun(fakeCore));
  return steps;
}

// fakeModelCallFrom reads one entry of fake_core.model_calls.
function fakeModelCallFrom(modelCall: Record<string, unknown>): FakeModelCall {
  return {
    id: String(modelCall.id),
    inputTokens: Number(modelCall.input_tokens),
    outputTokens: Number(modelCall.output_tokens),
    cacheReadTokens: Number(modelCall.cache_read_tokens ?? 0),
    cacheWriteTokens: Number(modelCall.cache_write_tokens ?? 0),
    costUsd: modelCall.cost_usd as number | undefined,
  };
}

function messageFromEvent(event: Record<string, unknown>, index: number): Record<string, unknown> {
  const data = (event.data ?? {}) as Record<string, unknown>;
  const messageId = `msg_fake_core_${index + 1}`;
  const noUsage = { input_tokens: 0, output_tokens: 0 };
  if (event.type === "assistant_text") {
    return { type: "assistant", parent_tool_use_id: null, message: { id: messageId, content: [{ type: "text", text: data.text }], usage: noUsage } };
  }
  if (event.type === "tool_call") {
    return { type: "assistant", parent_tool_use_id: null, message: { id: messageId, content: [{ type: "tool_use", id: data.tool_use_id, name: data.tool_name, input: data.input }], usage: noUsage } };
  }
  if (event.type === "tool_result") {
    return { type: "user", parent_tool_use_id: null, message: { role: "user", content: [{ type: "tool_result", tool_use_id: data.tool_use_id, content: data.text, is_error: data.is_error === true }] } };
  }
  throw new Error(`fake_core event type "${String(event.type)}" has no SDK message`);
}

function endOfRun(fakeCore: Record<string, unknown>): FakeSdkStep {
  if (fakeCore.wait_for_abort === true) {
    return { kind: "wait_for_abort" };
  }
  if (fakeCore.error !== undefined) {
    const error = fakeCore.error as Record<string, unknown>;
    return { kind: "throw", message: String(error.message) };
  }
  return { kind: "message", message: resultMessageFromCore((fakeCore.result ?? {}) as Record<string, unknown>) };
}

function resultMessageFromCore(result: Record<string, unknown>): Record<string, unknown> {
  const usage = (result.usage ?? {}) as Record<string, unknown>;
  const subtype = stopReasonSubtypes[String(result.stop_reason)] ?? "error_during_execution";
  const message: Record<string, unknown> = {
    type: "result",
    subtype,
    is_error: subtype !== "success",
    session_id: result.session_id,
    num_turns: 1,
    result: result.final_text ?? "",
    total_cost_usd: usage.cost_usd,
    usage: {
      input_tokens: usage.input_tokens,
      output_tokens: usage.output_tokens,
      cache_read_input_tokens: usage.cache_read_tokens,
      cache_creation_input_tokens: usage.cache_write_tokens,
    },
  };
  if (Array.isArray(usage.session_models)) {
    message.modelUsage = modelUsageFromSessionModels(usage.session_models as Record<string, unknown>[]);
  }
  if (result.structured_output_json !== undefined) {
    message.structured_output = result.structured_output_json;
  }
  return message;
}

// modelUsageFromSessionModels turns the wire's session_models back into the SDK's modelUsage.
function modelUsageFromSessionModels(sessionModels: Record<string, unknown>[]): Record<string, unknown> {
  const modelUsage: Record<string, unknown> = {};
  for (const sessionModel of sessionModels) {
    const totals: Record<string, unknown> = {
      inputTokens: sessionModel.input_tokens,
      outputTokens: sessionModel.output_tokens,
      webSearchRequests: sessionModel.web_search_requests,
      cacheReadInputTokens: sessionModel.cache_read_tokens,
      cacheCreationInputTokens: sessionModel.cache_write_tokens,
    };
    if (sessionModel.thinking_tokens_known === true) {
      totals.thinkingTokens = sessionModel.thinking_tokens;
    }
    modelUsage[String(sessionModel.model)] = totals;
  }
  return modelUsage;
}
