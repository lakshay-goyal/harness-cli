// result_mapper.ts builds the AgentRunResult Forge gets for a run (spec §4.7, S07 §4.1 table).
// Usage comes from the SDK's result message. Only a run that ended without one uses the tokens counted so far.

import { abortReasonAborted, abortReasonBudget, abortReasonShutdown } from "./protocol_types.ts";
import type { AgentRunResult, SessionModelUsage, StopReason, Usage } from "./protocol_types.ts";
import type { SdkResultMessage } from "./sdk_types.ts";
import type { UsageTracker } from "./usage_tracker.ts";

// RunState is what the run knows besides the result message: the init message, the request and the abort reason
// ("" when the run was not aborted; otherwise "aborted", "shutdown" or "budget"), and the tokens counted so far.
export type RunState = { initSessionId: string; initModel: string; requestModel: string; resumeSessionId: string; abortReason: string; usageTracker?: UsageTracker };

// toAgentRunResult maps the SDK result message to the wire result. A null message (the SDK threw or ended without
// a result) gives an empty result whose stop reason is the abort reason, or "error".
export function toAgentRunResult(resultMessage: SdkResultMessage | null, runState: RunState): AgentRunResult {
  const result: AgentRunResult = {
    session_id: sessionIdOf(resultMessage, runState),
    final_text: finalTextOf(resultMessage),
    usage: usageOf(resultMessage, runState),
    stop_reason: stopReasonOf(resultMessage, runState.abortReason),
  };
  if (resultMessage !== null) {
    result.num_turns = numTurnsOf(resultMessage);
  }
  if (result.stop_reason === "error" && resultMessage?.subtype === "error_max_structured_output_retries") {
    result.error_reason = "answer_format";
  }
  const structuredOutput = resultMessage?.structured_output;
  if (structuredOutput !== undefined && structuredOutput !== null) {
    result.structured_output_json = structuredOutput;
  }
  return result;
}

// numTurnsOf returns how many turns the agent took. A missing or broken number counts as 0.
function numTurnsOf(resultMessage: SdkResultMessage): number {
  const turns = resultMessage.num_turns;
  return typeof turns === "number" && Number.isSafeInteger(turns) && turns >= 0 ? turns : 0;
}

// stopReasonOf applies D11: the host's abort reason wins; then the result subtype decides. Unknown subtypes and a
// "success" marked is_error are "error" (fail closed).
export function stopReasonOf(resultMessage: SdkResultMessage | null, abortReason: string): StopReason {
  if (abortReason === abortReasonBudget) {
    return "budget";
  }
  if (abortReason === abortReasonAborted || abortReason === abortReasonShutdown) {
    return "aborted";
  }
  if (resultMessage === null) {
    return "error";
  }
  if (isLengthFinish(resultMessage)) {
    return "length";
  }
  if (resultMessage.subtype === "success") {
    return resultMessage.is_error === true ? "error" : "completed";
  }
  if (resultMessage.subtype === "error_max_turns") {
    return "max_turns";
  }
  if (resultMessage.subtype === "error_max_budget_usd") {
    return "budget";
  }
  return "error";
}

// isLengthFinish reports whether the result was cut at the output limit.
function isLengthFinish(resultMessage: SdkResultMessage): boolean {
  const subtype = resultMessage.subtype;
  const finishReason = resultMessage.finish_reason;
  const stopReason = resultMessage.stop_reason;
  return subtype === "error_max_tokens" || subtype === "max_tokens" || subtype === "length" ||
    finishReason === "length" || finishReason === "max_tokens" || stopReason === "length" || stopReason === "max_tokens";
}

// sessionIdOf takes the result's session id, else the init message's, else the resumed one, else "".
function sessionIdOf(resultMessage: SdkResultMessage | null, runState: RunState): string {
  const candidates = [resultMessage?.session_id, runState.initSessionId, runState.resumeSessionId];
  for (const candidate of candidates) {
    if (typeof candidate === "string" && candidate !== "") {
      return candidate;
    }
  }
  return "";
}

// finalTextOf is the result text of a real success only.
function finalTextOf(resultMessage: SdkResultMessage | null): string {
  if (resultMessage === null || resultMessage.subtype !== "success" || resultMessage.is_error === true) {
    return "";
  }
  return typeof resultMessage.result === "string" ? resultMessage.result : "";
}

// usageOf reads the token counts and cost; a missing or odd number is 0. Without a usage in the result message (the
// run was stopped, or the SDK failed) it is what the host counted.
function usageOf(resultMessage: SdkResultMessage | null, runState: RunState): Usage {
  const model = runState.initModel !== "" ? runState.initModel : runState.requestModel;
  const tokens = resultMessage?.usage;
  if ((tokens === undefined || tokens === null) && runState.usageTracker !== undefined) {
    return runState.usageTracker.usage(model);
  }
  const usage: Usage = {
    model,
    input_tokens: finiteNumberOrZero(tokens?.input_tokens),
    output_tokens: finiteNumberOrZero(tokens?.output_tokens),
    cache_read_tokens: finiteNumberOrZero(tokens?.cache_read_input_tokens),
    cache_write_tokens: finiteNumberOrZero(tokens?.cache_creation_input_tokens),
    cost_usd: finiteNumberOrZero(resultMessage?.total_cost_usd),
  };
  const sessionModels = sessionModelsOf(resultMessage?.modelUsage);
  if (sessionModels.length > 0) {
    usage.session_models = sessionModels;
  }
  const reportedCost = runState.usageTracker?.reportedCost(model) ?? null;
  if (reportedCost !== null) {
    usage.reported_cost = reportedCost;
  }
  const overBudgetTokens = runState.usageTracker?.overBudgetTokens() ?? 0;
  if (overBudgetTokens > 0) {
    usage.over_budget_tokens = overBudgetTokens;
  }
  return { ...usage, ...runState.usageTracker?.helperCallUsage() };
}

// sessionModelsOf lists the session totals of every model in the SDK's modelUsage. Anything that is not an object
// gives an empty list, and an entry without a model id or without an object is skipped.
function sessionModelsOf(modelUsage: unknown): SessionModelUsage[] {
  if (typeof modelUsage !== "object" || modelUsage === null || Array.isArray(modelUsage)) {
    return [];
  }
  const sessionModels: SessionModelUsage[] = [];
  for (const [model, totals] of Object.entries(modelUsage)) {
    if (model.trim() === "" || typeof totals !== "object" || totals === null) {
      continue;
    }
    const thinkingTokens = reportedTokenCount(totals.thinkingTokens);
    const sessionModel: SessionModelUsage = {
      model,
      input_tokens: tokenCountOrZero(totals.inputTokens),
      output_tokens: tokenCountOrZero(totals.outputTokens),
      thinking_tokens: thinkingTokens ?? 0,
      thinking_tokens_known: thinkingTokens !== undefined,
      cache_read_tokens: tokenCountOrZero(totals.cacheReadInputTokens),
      cache_write_tokens: tokenCountOrZero(totals.cacheCreationInputTokens),
    };
    const webSearchRequests = tokenCountOrZero(totals.webSearchRequests);
    if (webSearchRequests > 0) {
      sessionModel.web_search_requests = webSearchRequests;
    }
    sessionModels.push(sessionModel);
  }
  return sessionModels;
}

// reportedTokenCount returns the value when it is a whole number of at least 0, else undefined.
function reportedTokenCount(value: unknown): number | undefined {
  return typeof value === "number" && Number.isInteger(value) && value >= 0 ? value : undefined;
}

// tokenCountOrZero (also for the number of web searches) returns the value when it is a whole number of at least 0, else 0.
function tokenCountOrZero(value: unknown): number {
  return reportedTokenCount(value) ?? 0;
}

// finiteNumberOrZero returns the value when it is a finite number, else 0.
export function finiteNumberOrZero(value: unknown): number {
  if (typeof value === "number" && Number.isFinite(value)) {
    return value;
  }
  return 0;
}
