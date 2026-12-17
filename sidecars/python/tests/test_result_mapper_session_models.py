"""T4: usage.session_models comes from the SDK's model_usage (per model, session totals, camelCase keys)."""

import pytest

from fakes.fake_sdk import result_message
from forge_sidecar.result_mapper import RunState, to_agent_run_result


def usage_of(model_usage: object, include_key: bool = True) -> dict:
    message = result_message()
    if include_key:
        message["model_usage"] = model_usage
    return to_agent_run_result(message, RunState(model="claude-opus-5-5"))["usage"]


def test_every_model_is_mapped_with_renamed_cache_fields_and_thinking_tokens():
    usage = usage_of({
        "claude-opus-5-5": {"inputTokens": 122014, "outputTokens": 29965, "thinkingTokens": 1000,
                            "cacheReadInputTokens": 62208, "cacheCreationInputTokens": 7, "costUSD": 1.1},
        "claude-haiku-5-5": {"inputTokens": 900, "outputTokens": 40, "cacheReadInputTokens": 0,
                             "cacheCreationInputTokens": 0, "costUSD": 0.01},
    })

    assert usage["session_models"] == [
        {"model": "claude-opus-5-5", "input_tokens": 122014, "output_tokens": 29965, "thinking_tokens": 1000,
         "thinking_tokens_known": True, "cache_read_tokens": 62208, "cache_write_tokens": 7},
        {"model": "claude-haiku-5-5", "input_tokens": 900, "output_tokens": 40, "thinking_tokens": 0,
         "thinking_tokens_known": False, "cache_read_tokens": 0, "cache_write_tokens": 0},
    ]
    assert usage["input_tokens"] == 10, "the main loop usage is kept as it is"


@pytest.mark.parametrize("model_usage", [None, {}, [], "text", 7])
def test_absent_empty_or_not_a_dict_gives_no_session_models_key(model_usage):
    assert "session_models" not in usage_of(model_usage)


def test_a_message_without_model_usage_gives_no_session_models_key():
    assert "session_models" not in usage_of(None, include_key=False)


def test_odd_numbers_are_zero_and_odd_entries_are_skipped():
    usage = usage_of({
        "model-a": {"inputTokens": "10", "outputTokens": -5, "thinkingTokens": float("nan"),
                    "cacheReadInputTokens": None, "cacheCreationInputTokens": True},
        "model-b": "not a dict",
        "model-c": None,
        "": {"inputTokens": 1},
    })

    assert usage["session_models"] == [
        {"model": "model-a", "input_tokens": 0, "output_tokens": 0, "thinking_tokens": 0,
         "thinking_tokens_known": False, "cache_read_tokens": 0, "cache_write_tokens": 0},
    ]


def test_the_web_searches_of_a_model_are_passed_on():
    """V01: OpenRouter charges a fee for each search. A count that is missing, 0 or odd is left out."""
    tokens = {"inputTokens": 5, "outputTokens": 1}
    usage = usage_of({
        "model-a": {**tokens, "webSearchRequests": 2},
        "model-b": {**tokens, "webSearchRequests": 0},
        "model-c": tokens,
        "model-d": {**tokens, "webSearchRequests": "3"},
    })

    assert [session_model.get("web_search_requests") for session_model in usage["session_models"]] == [2, None, None, None]


def test_reported_zero_thinking_tokens_is_known_while_missing_is_unknown():
    usage = usage_of({
        "model-zero": {"inputTokens": 1, "outputTokens": 2, "thinkingTokens": 0},
        "model-missing": {"inputTokens": 1, "outputTokens": 2},
    })
    assert [(row["model"], row["thinking_tokens"], row["thinking_tokens_known"]) for row in usage["session_models"]] == [
        ("model-zero", 0, True),
        ("model-missing", 0, False),
    ]
