"""T6 (feature 012, slice 2): the SDK's num_turns goes to Forge as a non-negative integer."""

import math

import pytest

from fakes.fake_sdk import result_message
from forge_sidecar.result_mapper import RunState, to_agent_run_result


@pytest.mark.parametrize(
    "subtype, is_error, turns",
    [("success", False, 4), ("error_max_turns", True, 12), ("error_during_execution", True, 2)],
)
def test_to_agent_run_result_sends_num_turns_of_every_stop_reason(subtype, is_error, turns):
    message = result_message(subtype=subtype, is_error=is_error)
    message["num_turns"] = turns

    result = to_agent_run_result(message, RunState(model="claude-opus-5-5"))

    assert result["num_turns"] == turns


@pytest.mark.parametrize("bad_value", ["missing", -3, 2.5, "4", math.nan, None, True])
def test_to_agent_run_result_sends_zero_turns_when_the_sdk_gives_no_usable_number(bad_value):
    message = result_message()
    if bad_value == "missing":
        del message["num_turns"]
    else:
        message["num_turns"] = bad_value

    result = to_agent_run_result(message, RunState(model="claude-opus-5-5"))

    assert result["num_turns"] == 0
