"""Tests for the host token budget counter (R19, D10, Q03)."""

from fakes.fake_sdk import assistant_message
from forge_sidecar.usage_tracker import UsageTracker


# T16
def test_usage_tracker_counts_each_message_once():
    tracker = UsageTracker(100)

    tracker.add_assistant_message(assistant_message("msg_1", [], 40, 20))
    tracker.add_assistant_message(assistant_message("msg_1", [], 40, 20))
    used_after_duplicate = tracker.used_tokens()
    over_after_duplicate = tracker.is_over_budget()
    tracker.add_assistant_message(assistant_message("msg_2", [], 30, 30))

    assert used_after_duplicate == 60
    assert over_after_duplicate is False
    assert tracker.used_tokens() == 120
    assert tracker.is_over_budget() is True


# T44
def test_usage_tracker_budget_boundaries_and_unidentified_messages():
    exactly_at_budget = UsageTracker(100)
    no_budget = UsageTracker(None)
    unidentified = UsageTracker(1000)
    cache_only = UsageTracker(10)
    cache_message = assistant_message("msg_cache", [], 4, 4)
    cache_message["usage"]["cache_read_input_tokens"] = 500
    cache_message["usage"]["cache_creation_input_tokens"] = 500
    no_usage = assistant_message("msg_none", [])
    no_usage["usage"] = None

    exactly_at_budget.add_assistant_message(assistant_message("msg_1", [], 50, 50))
    no_budget.add_assistant_message(assistant_message("msg_1", [], 10**9, 10**9))
    unidentified.add_assistant_message(assistant_message(None, [], 10, 10))
    unidentified.add_assistant_message(assistant_message(None, [], 10, 10))
    unidentified.add_assistant_message(no_usage)
    cache_only.add_assistant_message(cache_message)

    assert exactly_at_budget.used_tokens() == 100
    assert exactly_at_budget.is_over_budget() is False
    assert no_budget.is_over_budget() is False
    assert unidentified.used_tokens() == 40
    assert cache_only.used_tokens() == 8
    assert cache_only.is_over_budget() is False
