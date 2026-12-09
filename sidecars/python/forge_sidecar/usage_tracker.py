"""Counts a run's tokens for the host token budget (R19, D10, Q03)."""


def whole_token_count(value: object) -> int:
    """Returns value when it is a whole number of tokens (an int >= 0, never a bool), else 0."""
    if isinstance(value, bool) or not isinstance(value, int):
        return 0
    if value < 0:
        return 0
    return value


class UsageTracker:
    """Adds up input + output tokens of each assistant message once; cache tokens are not counted."""

    def __init__(self, token_budget: int | None) -> None:
        self.token_budget = token_budget
        self.counted_message_ids: set[str] = set()
        self.total_tokens = 0

    def add_assistant_message(self, message: dict) -> None:
        """Counts the message's tokens, unless a message with the same message_id was already counted."""
        message_id = message.get("message_id")
        if message_id is not None:
            if message_id in self.counted_message_ids:
                return
            self.counted_message_ids.add(message_id)
        usage = message.get("usage")
        if not isinstance(usage, dict):
            return
        self.total_tokens += whole_token_count(usage.get("input_tokens"))
        self.total_tokens += whole_token_count(usage.get("output_tokens"))

    def used_tokens(self) -> int:
        """Returns the tokens counted so far."""
        return self.total_tokens

    def is_over_budget(self) -> bool:
        """Reports whether the run used more tokens than its budget (False when there is no budget)."""
        if self.token_budget is None:
            return False
        return self.total_tokens > self.token_budget
