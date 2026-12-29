"""Tests for ResultMessage to AgentRunResult (R14, R16, section 4.8, S07 section 4.1, D09)."""

import math

import pytest

from fakes.fake_sdk import result_message
from forge_sidecar.result_mapper import RunState, to_agent_run_result


def expected_result(**changes) -> dict:
    """The AgentRunResult of a plain successful result_message(), with fields replaced."""
    usage_changes = changes.pop("usage", {})
    usage = {
        "model": "claude-opus-5-5",
        "input_tokens": 10,
        "output_tokens": 5,
        "cache_read_tokens": 0,
        "cache_write_tokens": 0,
        "cost_usd": 0.0001,
    }
    usage.update(usage_changes)
    result = {"session_id": "sess-1", "final_text": "Done", "usage": usage, "stop_reason": "completed", "num_turns": 1}
    result.update(changes)
    return result


def zero_usage(model: str = "claude-opus-5-5") -> dict:
    """Usage of a run that never got a result message."""
    return {"model": model, "input_tokens": 0, "output_tokens": 0, "cache_read_tokens": 0, "cache_write_tokens": 0, "cost_usd": 0.0}


# T15
@pytest.mark.parametrize(
    "case_name, message, run_state, expected",
    [
        ("success", result_message(), RunState(model="claude-opus-5-5"), expected_result()),
        ("max turns", result_message(subtype="error_max_turns", is_error=True), RunState(model="claude-opus-5-5"),
         expected_result(final_text="", stop_reason="max_turns")),
        ("usd budget", result_message(subtype="error_max_budget_usd", is_error=True), RunState(model="claude-opus-5-5"),
         expected_result(final_text="", stop_reason="budget")),
        ("error during execution", result_message(subtype="error_during_execution", is_error=True),
         RunState(model="claude-opus-5-5"), expected_result(final_text="", stop_reason="error")),
        ("structured output retries", result_message(subtype="error_max_structured_output_retries", is_error=True),
         RunState(model="claude-opus-5-5"),
         expected_result(final_text="", stop_reason="error", error_reason="answer_format")),
        ("an abort hides the answer format reason",
         result_message(subtype="error_max_structured_output_retries", is_error=True),
         RunState(model="claude-opus-5-5", abort_reason="aborted"),
         expected_result(final_text="", stop_reason="aborted")),
        ("success flagged as error", result_message(is_error=True), RunState(model="claude-opus-5-5"),
         expected_result(final_text="", stop_reason="error")),
        ("cost is None", result_message(total_cost_usd=None), RunState(model="claude-opus-5-5"),
         expected_result(usage={"cost_usd": 0.0})),
        ("cost is NaN", result_message(total_cost_usd=math.nan), RunState(model="claude-opus-5-5"),
         expected_result(usage={"cost_usd": 0.0})),
        ("cost is infinite", result_message(total_cost_usd=math.inf), RunState(model="claude-opus-5-5"),
         expected_result(usage={"cost_usd": 0.0})),
        ("aborted overrides success", result_message(), RunState(model="claude-opus-5-5", abort_reason="aborted"),
         expected_result(stop_reason="aborted")),
        ("shutdown overrides success", result_message(), RunState(model="claude-opus-5-5", abort_reason="shutdown"),
         expected_result(stop_reason="aborted")),
        ("budget overrides success", result_message(), RunState(model="claude-opus-5-5", abort_reason="budget"),
         expected_result(stop_reason="budget")),
        ("every usage field and init model", result_message(cache_read_tokens=3, cache_write_tokens=2, total_cost_usd=0.0123),
         RunState(model="claude-opus-5-5", init_model="claude-sonnet-5", init_session_id="sess-init"),
         expected_result(usage={"model": "claude-sonnet-5", "cache_read_tokens": 3, "cache_write_tokens": 2, "cost_usd": 0.0123})),
        ("structured output", result_message(structured_output={"title": "x"}), RunState(model="claude-opus-5-5"),
         expected_result(structured_output_json={"title": "x"})),
        ("session id from init", result_message(session_id=None),
         RunState(model="claude-opus-5-5", init_session_id="sess-init", resume_session_id="sess-old"),
         expected_result(session_id="sess-init")),
        ("session id from resume", result_message(session_id=None),
         RunState(model="claude-opus-5-5", resume_session_id="sess-old"), expected_result(session_id="sess-old")),
        ("no session id anywhere", result_message(session_id=None), RunState(model="claude-opus-5-5"),
         expected_result(session_id="")),
        ("no result message", None, RunState(model="claude-opus-5-5", init_session_id="sess-init"),
         {"session_id": "sess-init", "final_text": "", "usage": zero_usage(), "stop_reason": "error"}),
        ("no result message after abort", None, RunState(model="claude-opus-5-5", abort_reason="aborted"),
         {"session_id": "", "final_text": "", "usage": zero_usage(), "stop_reason": "aborted"}),
        ("no result message after budget stop", None, RunState(model="claude-opus-5-5", abort_reason="budget"),
         {"session_id": "", "final_text": "", "usage": zero_usage(), "stop_reason": "budget"}),
    ],
)
def test_to_agent_run_result_maps_every_subtype(case_name, message, run_state, expected):
    result = to_agent_run_result(message, run_state)

    assert result == expected, case_name
    assert ("structured_output_json" in result) == ("structured_output_json" in expected), case_name


# T43
@pytest.mark.parametrize(
    "case_name, usage, total_cost_usd",
    [
        ("usage is None", None, 0.0001),
        ("usage is missing", "missing", 0.0001),
        ("negative tokens", {"input_tokens": -5, "output_tokens": -1, "cache_read_input_tokens": -2,
                             "cache_creation_input_tokens": -3}, 0.0001),
        ("bool tokens", {"input_tokens": True, "output_tokens": False, "cache_read_input_tokens": True,
                         "cache_creation_input_tokens": True}, 0.0001),
        ("text and float tokens", {"input_tokens": "7", "output_tokens": 2.5, "cache_read_input_tokens": None,
                                   "cache_creation_input_tokens": "x"}, 0.0001),
        ("cost as text", {}, "0.5"),
        ("negative cost", {}, -1.0),
        ("cost is bool", {}, True),
    ],
)
def test_to_agent_run_result_zeroes_bad_usage_values(case_name, usage, total_cost_usd):
    message = result_message(total_cost_usd=total_cost_usd)
    if usage == "missing":
        del message["usage"]
    else:
        message["usage"] = usage

    result = to_agent_run_result(message, RunState(model="claude-opus-5-5"))

    for field_name in ("input_tokens", "output_tokens", "cache_read_tokens", "cache_write_tokens"):
        assert result["usage"][field_name] == 0, case_name
        assert type(result["usage"][field_name]) is int, case_name
    expected_cost = 0.0001 if total_cost_usd == 0.0001 else 0.0
    assert result["usage"]["cost_usd"] == expected_cost, case_name
    assert type(result["usage"]["cost_usd"]) is float, case_name


def test_finish_reason_length_maps_to_length_stop_reason():
    for message in (
        result_message(subtype="error_max_tokens"),
        result_message(subtype="length"),
        {**result_message(), "finish_reason": "length"},
        {**result_message(), "stop_reason": "max_tokens"},
    ):
        assert to_agent_run_result(message, RunState(model="claude-opus-5-5"))["stop_reason"] == "length"
