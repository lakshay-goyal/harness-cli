// result_mapper.ts builds the AgentRunResult Forge gets for a run (spec §4.7, S07 §4.1 table).
// Usage comes from the SDK's result message only, never from summing steps (D13).

import { abortReasonAborted, abortReasonBudget, abortReasonShutdown } from "./protocol_types.ts";
import type { AgentRunResult, StopReason, Usage } from "./protocol_types.ts";
import type { SdkResultMessage } from "./sdk_types.ts";

// RunState is what the run knows besides the result message: the init message, the request and the abort reason
// ("" when the run was not aborted; otherwise "aborted", "shutdown" or "budget").
export type RunState = { initSessionId: string; initModel: string; requestModel: string; resumeSessionId: string; abortReason: string };

// toAgentRunResult maps the SDK result message to the wire result. A null message (the SDK threw or ended without
// a result) gives an empty result whose stop reason is the abort reason, or "error".
export function toAgentRunResult(resultMessage: SdkResultMessage | null, runState: RunState): AgentRunResult {
  const result: AgentRunResult = {
    session_id: sessionIdOf(resultMessage, runState),
    final_text: finalTextOf(resultMessage),
    usage: usageOf(resultMessage, runState),
    stop_reason: stopReasonOf(resultMessage, runState.abortReason),
  };
  const structuredOutput = resultMessage?.structured_output;
  if (structuredOutput !== undefined && structuredOutput !== null) {
    result.structured_output_json = structuredOutput;
  }
  return result;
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

// usageOf reads the token counts and cost; a missing or odd number is 0.
function usageOf(resultMessage: SdkResultMessage | null, runState: RunState): Usage {
  const tokens = resultMessage?.usage ?? {};
  return {
    model: runState.initModel !== "" ? runState.initModel : runState.requestModel,
    input_tokens: finiteNumberOrZero(tokens.input_tokens),
    output_tokens: finiteNumberOrZero(tokens.output_tokens),
    cache_read_tokens: finiteNumberOrZero(tokens.cache_read_input_tokens),
    cache_write_tokens: finiteNumberOrZero(tokens.cache_creation_input_tokens),
    cost_usd: finiteNumberOrZero(resultMessage?.total_cost_usd),
  };
}

// finiteNumberOrZero returns the value when it is a finite number, else 0.
export function finiteNumberOrZero(value: unknown): number {
  if (typeof value === "number" && Number.isFinite(value)) {
    return value;
  }
  return 0;
}
