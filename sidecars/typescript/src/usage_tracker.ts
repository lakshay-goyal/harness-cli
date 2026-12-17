// usage_tracker.ts counts the tokens of one run while it is going (spec R19, D13, Q03): against its token_budget,
// for the usage of a run that ends early, and with the cost the provider names in its answers (OpenRouter does).
// The SDK may send the same assistant message more than once, so each message.id is counted once.
// Only input + output tokens count against the budget; cache tokens do not.

import { isPlainObject } from "./json_rpc.ts";
import type { ReportedCost, Usage } from "./protocol_types.ts";
import type { SdkAssistantMessage, SdkMessage } from "./sdk_types.ts";
import type { TelemetryReceiver } from "./telemetry_receiver.ts";

// structuredOutputToolName is the tool the SDK uses for the answer of a run with an output schema.
const structuredOutputToolName = "StructuredOutput";

// CountedCall is what one call to the model used so far. costUsd is null until the provider names a cost.
type CountedCall = { inputTokens: number; outputTokens: number; cacheReadTokens: number; cacheWriteTokens: number; costUsd: number | null };

// UsageTracker adds up the tokens and the reported cost of a run's calls to the model.
export class UsageTracker {
  // The receiver that finds the calls the SDK makes on its own, or null when the run has none.
  telemetryReceiver: TelemetryReceiver | null = null;
  private tokenBudget: number | undefined;
  private calls = new Map<string, CountedCall>();
  private streamedCallId = "";
  // What the answer being streamed did so far.
  private streamedToolNames: string[] = [];
  private streamedAnswerIsFinished = false;

  // tokenBudget is undefined for a run without a budget.
  constructor(tokenBudget: number | undefined) {
    this.tokenBudget = tokenBudget;
  }

  // addAssistantMessage counts a message the first time its id is seen. A message without an id is counted every
  // time it arrives, so a missing id can only make the budget stricter.
  addAssistantMessage(message: SdkAssistantMessage): void {
    const inner = message.message;
    if (!isPlainObject(inner)) {
      return;
    }
    const callId = typeof inner.id === "string" ? inner.id : this.callIdWithoutMessageId();
    if (!this.calls.has(callId)) {
      this.updateCall(callId, inner.usage);
    }
  }

  // addStreamEvent reads the usage of a streamed answer. message_start names the call and its first numbers;
  // message_delta has the final tokens and, from OpenRouter, the cost. An assistant message has only the first numbers.
  addStreamEvent(message: SdkMessage): void {
    const event = message.event;
    if (!isPlainObject(event)) {
      return;
    }
    if (event.type === "message_start" && isPlainObject(event.message)) {
      this.streamedToolNames = [];
      this.streamedAnswerIsFinished = false;
      this.streamedCallId = typeof event.message.id === "string" ? event.message.id : this.callIdWithoutMessageId();
      this.updateCall(this.streamedCallId, event.message.usage);
    }
    if (event.type === "content_block_start" && isPlainObject(event.content_block) && event.content_block.type === "tool_use") {
      this.streamedToolNames.push(String(event.content_block.name));
    }
    if (event.type === "message_delta") {
      this.updateCall(this.streamedCallId, event.usage);
      this.streamedAnswerIsFinished = isPlainObject(event.delta) && this.isFinalStopReason(event.delta.stop_reason);
    }
  }

  // isFinalStopReason is true when the model has nothing left to do: it ended its text, or it gave its structured output.
  private isFinalStopReason(stopReason: unknown): boolean {
    const gaveStructuredOutput = this.streamedToolNames.length > 0 && this.streamedToolNames.every((name) => name === structuredOutputToolName);
    return stopReason === "end_turn" || (stopReason === "tool_use" && gaveStructuredOutput);
  }

  // usedTokens is the number of tokens counted so far, cache tokens left out.
  usedTokens(): number {
    let tokens = 0;
    for (const call of this.calls.values()) {
      tokens += call.inputTokens + call.outputTokens;
    }
    return tokens;
  }

  // budget is the token budget the tracker checks against, or undefined.
  budget(): number | undefined {
    return this.tokenBudget;
  }

  // isOverBudget is true once the run used more tokens than its budget (equal is still fine).
  isOverBudget(): boolean {
    return this.tokenBudget !== undefined && this.usedTokens() > this.tokenBudget;
  }

  // mustStop is true when the run is over its budget and wants to do more. An answer that passed the budget only with
  // its last numbers is finished and paid, so it is kept.
  mustStop(): boolean {
    return this.isOverBudget() && !this.streamedAnswerIsFinished;
  }

  // overBudgetTokens is how many tokens the run used above its budget, 0 within the budget.
  overBudgetTokens(): number {
    return this.isOverBudget() ? this.usedTokens() - (this.tokenBudget ?? 0) : 0;
  }

  // hasCalls is true once any call to the model was counted.
  hasCalls(): boolean {
    return this.calls.size > 0;
  }

  // usage is everything counted so far. The tokens of helper calls (such as page reading) are not in it, only their ids.
  usage(model: string): Usage {
    const usage: Usage = { ...tokenSums(model, [...this.calls.values()]), cost_usd: 0 };
    const reportedCost = this.reportedCost(model);
    if (reportedCost !== null) {
      usage.reported_cost = reportedCost;
    }
    return { ...usage, ...this.helperCallUsage() };
  }

  // helperCallUsage is what the receiver knows about the SDK's own calls, without the keys that have nothing to say.
  helperCallUsage(): Pick<Usage, "helper_calls" | "has_unreadable_helper_calls"> {
    const usage: Pick<Usage, "helper_calls" | "has_unreadable_helper_calls"> = {};
    if (this.telemetryReceiver !== null && this.telemetryReceiver.helperCalls.length > 0) {
      usage.helper_calls = [...this.telemetryReceiver.helperCalls];
    }
    if (this.telemetryReceiver?.hasUnreadableCalls) {
      usage.has_unreadable_helper_calls = true;
    }
    return usage;
  }

  // reportedCost adds up the calls whose cost the provider named, with their tokens, or is null when there are none.
  // A cost of 0 next to calls that cost money is a missing number, so Forge prices that call itself.
  reportedCost(model: string): ReportedCost | null {
    const namedCalls = [...this.calls.values()].filter((call) => call.costUsd !== null);
    const paidCalls = namedCalls.filter((call) => call.costUsd !== 0);
    const pricedCalls = paidCalls.length > 0 ? paidCalls : namedCalls;
    if (pricedCalls.length === 0) {
      return null;
    }
    let costUsd = 0;
    for (const call of pricedCalls) {
      costUsd += call.costUsd ?? 0;
    }
    return { ...tokenSums(model, pricedCalls), cost_usd: costUsd };
  }

  private callIdWithoutMessageId(): string {
    return `call without an id ${this.calls.size + 1}`;
  }

  // updateCall overwrites the numbers the usage has and keeps the others.
  private updateCall(callId: string, usage: unknown): void {
    const call = this.calls.get(callId) ?? { inputTokens: 0, outputTokens: 0, cacheReadTokens: 0, cacheWriteTokens: 0, costUsd: null };
    this.calls.set(callId, call);
    if (!isPlainObject(usage)) {
      return;
    }
    call.inputTokens = countOr(usage.input_tokens, call.inputTokens);
    call.outputTokens = countOr(usage.output_tokens, call.outputTokens);
    call.cacheReadTokens = countOr(usage.cache_read_input_tokens, call.cacheReadTokens);
    call.cacheWriteTokens = countOr(usage.cache_creation_input_tokens, call.cacheWriteTokens);
    call.costUsd = costOf(usage) ?? call.costUsd;
  }
}

// tokenSums adds up the tokens of the calls under one model.
function tokenSums(model: string, calls: CountedCall[]): Omit<ReportedCost, "cost_usd"> {
  const sums = { model, input_tokens: 0, output_tokens: 0, cache_read_tokens: 0, cache_write_tokens: 0 };
  for (const call of calls) {
    sums.input_tokens += call.inputTokens;
    sums.output_tokens += call.outputTokens;
    sums.cache_read_tokens += call.cacheReadTokens;
    sums.cache_write_tokens += call.cacheWriteTokens;
  }
  return sums;
}

// costOf returns the cost in a usage, or null when it has none. With the user's own provider key (is_byok) the cost is
// only the fee of OpenRouter, so it does not count as the cost of the call.
function costOf(usage: Record<string, unknown>): number | null {
  const isCost = typeof usage.cost === "number" && Number.isFinite(usage.cost) && usage.cost >= 0;
  return isCost && usage.is_byok !== true ? (usage.cost as number) : null;
}

// countOr returns the value when it is a whole number of at least 0, else the count known so far.
function countOr(value: unknown, knownCount: number): number {
  return typeof value === "number" && Number.isInteger(value) && value >= 0 ? value : knownCount;
}
