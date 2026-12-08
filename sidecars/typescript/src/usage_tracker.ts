// usage_tracker.ts counts the tokens of one run against its token_budget (spec R19, D13, Q03).
// The SDK may send the same assistant message more than once, so each message.id is counted once.
// Only input + output tokens count; cache tokens do not.

import { isPlainObject } from "./json_rpc.ts";
import { finiteNumberOrZero } from "./result_mapper.ts";
import type { SdkAssistantMessage } from "./sdk_types.ts";

// UsageTracker adds up the tokens of a run's assistant messages.
export class UsageTracker {
  private tokenBudget: number;
  private countedMessageIds = new Set<string>();
  private tokensUsed = 0;

  constructor(tokenBudget: number) {
    this.tokenBudget = tokenBudget;
  }

  // addAssistantMessage counts a message the first time its id is seen. A message without an id is counted every
  // time it arrives, so a missing id can only make the budget stricter.
  addAssistantMessage(message: SdkAssistantMessage): void {
    const inner = message.message;
    if (!isPlainObject(inner)) {
      return;
    }
    if (typeof inner.id === "string") {
      if (this.countedMessageIds.has(inner.id)) {
        return;
      }
      this.countedMessageIds.add(inner.id);
    }
    const usage = isPlainObject(inner.usage) ? inner.usage : {};
    this.tokensUsed += finiteNumberOrZero(usage.input_tokens) + finiteNumberOrZero(usage.output_tokens);
  }

  // usedTokens is the number of tokens counted so far.
  usedTokens(): number {
    return this.tokensUsed;
  }

  // budget is the token budget the tracker checks against.
  budget(): number {
    return this.tokenBudget;
  }

  // isOverBudget is true once the run used more tokens than its budget (equal is still fine).
  isOverBudget(): boolean {
    return this.tokensUsed > this.tokenBudget;
  }
}
