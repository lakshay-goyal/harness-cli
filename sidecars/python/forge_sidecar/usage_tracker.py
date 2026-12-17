"""Counts a run's tokens while it is going (R19, D10, Q03): for the token budget, for the usage of a run that ends
early, and with the cost the provider names in its answers (OpenRouter does)."""

import math
from dataclasses import dataclass

from forge_sidecar.telemetry_receiver import TelemetryReceiver

# The tool the SDK uses for the answer of a run with an output schema.
STRUCTURED_OUTPUT_TOOL_NAME = "StructuredOutput"


def whole_token_count(value: object) -> int:
    """Returns value when it is a whole number of tokens (or web searches) (an int >= 0, never a bool), else 0."""
    return count_or(value, 0)


def count_or(value: object, known_count: int) -> int:
    """Returns value when it is a whole number of tokens, else the count known so far."""
    if isinstance(value, bool) or not isinstance(value, int) or value < 0:
        return known_count
    return value


def reported_call_cost(usage: dict) -> float | None:
    """The cost in a usage, or None. With the user's own provider key (is_byok) it is only OpenRouter's fee, so None."""
    cost = usage.get("cost")
    if usage.get("is_byok") is True or isinstance(cost, bool) or not isinstance(cost, (int, float)):
        return None
    if not math.isfinite(cost) or cost < 0:
        return None
    return float(cost)


@dataclass
class CountedCall:
    """What one call to the model used so far; cost_usd is None until the provider names a cost."""

    input_tokens: int = 0
    output_tokens: int = 0
    cache_read_tokens: int = 0
    cache_write_tokens: int = 0
    cost_usd: float | None = None


class UsageTracker:
    """Adds up the tokens and the reported cost of a run's calls to the model. Each message id is one call."""

    def __init__(self, token_budget: int | None) -> None:
        self.token_budget = token_budget
        self.calls: dict[str, CountedCall] = {}
        # The receiver that finds the calls the SDK makes on its own, or None when the run has none.
        self.telemetry_receiver: TelemetryReceiver | None = None
        self.streamed_call_id = ""
        # What the answer being streamed did so far.
        self.streamed_tool_names: list[str] = []
        self.streamed_answer_is_finished = False

    def add_assistant_message(self, message: dict) -> None:
        """Counts the message's tokens, unless its call was already counted. Without an id it is a call of its own."""
        call_id = message.get("message_id") or self.call_id_without_message_id()
        if call_id not in self.calls:
            self.update_call(call_id, message.get("usage"))

    def add_stream_event(self, message: dict) -> None:
        """Reads the usage of a streamed answer.

        message_start names the call and its first numbers; message_delta has the final tokens and, from OpenRouter,
        the cost. An assistant message has only the first numbers.
        """
        event = message.get("event")
        if not isinstance(event, dict):
            return
        if event.get("type") == "message_start" and isinstance(event.get("message"), dict):
            self.streamed_tool_names = []
            self.streamed_answer_is_finished = False
            self.streamed_call_id = event["message"].get("id") or self.call_id_without_message_id()
            self.update_call(self.streamed_call_id, event["message"].get("usage"))
        content_block = event.get("content_block")
        if event.get("type") == "content_block_start" and isinstance(content_block, dict) and content_block.get("type") == "tool_use":
            self.streamed_tool_names.append(str(content_block.get("name")))
        if event.get("type") == "message_delta":
            self.update_call(self.streamed_call_id, event.get("usage"))
            delta = event.get("delta")
            self.streamed_answer_is_finished = isinstance(delta, dict) and self.is_final_stop_reason(delta.get("stop_reason"))

    def is_final_stop_reason(self, stop_reason: object) -> bool:
        """True when the model has nothing left to do: it ended its text, or it gave its structured output."""
        gave_structured_output = set(self.streamed_tool_names) == {STRUCTURED_OUTPUT_TOOL_NAME}
        return stop_reason == "end_turn" or (stop_reason == "tool_use" and gave_structured_output)

    def call_id_without_message_id(self) -> str:
        """A new id for a call the SDK gave no id."""
        return f"call without an id {len(self.calls) + 1}"

    def update_call(self, call_id: str, usage: object) -> None:
        """Overwrites the numbers the usage has and keeps the others."""
        call = self.calls.setdefault(call_id, CountedCall())
        if not isinstance(usage, dict):
            return
        call.input_tokens = count_or(usage.get("input_tokens"), call.input_tokens)
        call.output_tokens = count_or(usage.get("output_tokens"), call.output_tokens)
        call.cache_read_tokens = count_or(usage.get("cache_read_input_tokens"), call.cache_read_tokens)
        call.cache_write_tokens = count_or(usage.get("cache_creation_input_tokens"), call.cache_write_tokens)
        cost_usd = reported_call_cost(usage)
        if cost_usd is not None:
            call.cost_usd = cost_usd

    def used_tokens(self) -> int:
        """Returns the input + output tokens counted so far; cache tokens are left out."""
        return sum(call.input_tokens + call.output_tokens for call in self.calls.values())

    def is_over_budget(self) -> bool:
        """Reports whether the run used more tokens than its budget (False when there is no budget)."""
        if self.token_budget is None:
            return False
        return self.used_tokens() > self.token_budget

    def must_stop(self) -> bool:
        """Reports whether the run is over its budget and wants to do more.

        An answer that passed the budget only with its last numbers is finished and paid, so it is kept.
        """
        return self.is_over_budget() and not self.streamed_answer_is_finished

    def over_budget_tokens(self) -> int:
        """How many tokens the run used above its budget, 0 within the budget."""
        if self.token_budget is None:
            return 0
        return max(0, self.used_tokens() - self.token_budget)

    def has_calls(self) -> bool:
        """Reports whether any call to the model was counted."""
        return len(self.calls) > 0

    def usage(self, model: str) -> dict:
        """Everything counted so far. The tokens of helper calls (such as page reading) are not in it, only their ids."""
        usage = {**token_sums(model, list(self.calls.values())), "cost_usd": 0.0}
        reported_cost = self.reported_cost(model)
        if reported_cost is not None:
            usage["reported_cost"] = reported_cost
        return {**usage, **self.helper_call_usage()}

    def helper_call_usage(self) -> dict:
        """What the receiver knows about the SDK's own calls, without the keys that have nothing to say."""
        usage = {}
        if self.telemetry_receiver is not None and self.telemetry_receiver.helper_calls:
            usage["helper_calls"] = list(self.telemetry_receiver.helper_calls)
        if self.telemetry_receiver is not None and self.telemetry_receiver.has_unreadable_calls:
            usage["has_unreadable_helper_calls"] = True
        return usage

    def reported_cost(self, model: str) -> dict | None:
        """The calls whose cost the provider named, added up with their tokens, or None when there are none.

        A cost of 0 next to calls that cost money is a missing number, so Forge prices that call itself.
        """
        named_calls = [call for call in self.calls.values() if call.cost_usd is not None]
        priced_calls = [call for call in named_calls if call.cost_usd != 0] or named_calls
        if not priced_calls:
            return None
        return {**token_sums(model, priced_calls), "cost_usd": sum(call.cost_usd for call in priced_calls)}


def token_sums(model: str, calls: list[CountedCall]) -> dict:
    """The tokens of the calls added up under one model."""
    return {
        "model": model,
        "input_tokens": sum(call.input_tokens for call in calls),
        "output_tokens": sum(call.output_tokens for call in calls),
        "cache_read_tokens": sum(call.cache_read_tokens for call in calls),
        "cache_write_tokens": sum(call.cache_write_tokens for call in calls),
    }
