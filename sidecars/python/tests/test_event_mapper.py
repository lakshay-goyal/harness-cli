"""Tests for SDK message dicts to Forge events (R13, section 4.7, D20)."""

import json

from fakes.fake_clock import FIXED_TIME_TEXT, fixed_clock, fixed_clock_one_hour_east
from fakes.fake_sdk import (
    assistant_message,
    init_message,
    result_message,
    text_block,
    tool_result_block,
    tool_use_block,
    user_message,
)
from forge_sidecar.event_mapper import MAX_FULL_TEXT_BYTES, to_forge_events

RUN_ID = "run-20261128T090000-a1b2c3"
TRUNCATED_SUFFIX = "…[truncated]"
MAX_EVENT_TEXT_CHARACTERS = 8192
MAX_EVENT_INPUT_BYTES = 32768


def forge_event(event_type: str, data: dict) -> dict:
    """The full ForgeEvent the mapper must build at FIXED_TIME."""
    return {"at": FIXED_TIME_TEXT, "run_id": RUN_ID, "type": event_type, "data": data, "schema_version": 2}


def tool_input_of_json_bytes(byte_count: int) -> dict:
    """A tool input whose compact UTF-8 JSON is exactly byte_count bytes long."""
    overhead = len(json.dumps({"content": ""}, separators=(",", ":")).encode("utf-8"))
    return {"content": "x" * (byte_count - overhead)}


def event_mapper_assistant_with_thinking() -> dict:
    """An assistant message with a text block, a thinking block and a tool_use block."""
    thinking_block = {"type": "thinking", "thinking": "I should read the spec.", "signature": "sig"}
    return assistant_message(
        "msg_1",
        [text_block("Reading the spec."), thinking_block, tool_use_block("toolu_1", "Read", {"file_path": "spec.yaml"})],
        10,
        5,
    )


def event_mapper_user_with_tool_results() -> dict:
    """A user message with a plain tool result and one whose parts mix text and an image (E39)."""
    return user_message(
        [
            tool_result_block("toolu_1", "file body", None),
            tool_result_block(
                "toolu_2",
                [{"type": "text", "text": "part one"}, {"type": "image", "source": {}}, {"type": "text", "text": "part two"}],
                True,
            ),
        ]
    )


# T14
def test_to_forge_events_maps_assistant_user_and_other_messages():
    assistant = event_mapper_assistant_with_thinking()
    user = event_mapper_user_with_tool_results()
    long_text = assistant_message("msg_2", [text_block("a" * 20000)])
    big_input = tool_input_of_json_bytes(40000)
    big_tool_call = assistant_message("msg_3", [tool_use_block("toolu_3", "Write", big_input)])

    assistant_events = to_forge_events(assistant, RUN_ID, fixed_clock)
    user_events = to_forge_events(user, RUN_ID, fixed_clock)
    long_text_events = to_forge_events(long_text, RUN_ID, fixed_clock)
    big_input_events = to_forge_events(big_tool_call, RUN_ID, fixed_clock)
    silent_events = [
        to_forge_events(init_message(), RUN_ID, fixed_clock),
        to_forge_events(result_message(), RUN_ID, fixed_clock),
        to_forge_events({"type": "stream_event", "event": {}}, RUN_ID, fixed_clock),
    ]

    assert assistant_events == [
        forge_event("assistant_text", {"text": "Reading the spec."}),
        forge_event("tool_call", {"tool_use_id": "toolu_1", "tool_name": "Read", "input": {"file_path": "spec.yaml"}}),
    ]
    assert user_events == [
        forge_event("tool_result", {"tool_use_id": "toolu_1", "is_error": False, "text": "file body"}),
        forge_event("tool_result", {"tool_use_id": "toolu_2", "is_error": True, "text": "part one\n[image]\npart two"}),
    ]
    assert long_text_events == [
        forge_event("assistant_text", {"text": "a" * MAX_EVENT_TEXT_CHARACTERS + TRUNCATED_SUFFIX, "full_text": "a" * 20000})
    ]
    assert big_input_events == [
        forge_event("tool_call", {"tool_use_id": "toolu_3", "tool_name": "Write", "input": {"truncated": True, "bytes": 40000}})
    ]
    assert silent_events == [[], [], []]


# T42
def test_to_forge_events_cuts_at_exact_limits_and_writes_utc():
    at_text_limit = assistant_message("msg_1", [text_block("b" * MAX_EVENT_TEXT_CHARACTERS)])
    over_text_limit = assistant_message("msg_2", [text_block("c" * (MAX_EVENT_TEXT_CHARACTERS + 1))])
    long_tool_output = user_message([tool_result_block("toolu_1", "d" * 20000, False)])
    at_input_limit = tool_input_of_json_bytes(MAX_EVENT_INPUT_BYTES)
    over_input_limit = tool_input_of_json_bytes(MAX_EVENT_INPUT_BYTES + 1)
    tool_calls = assistant_message(
        "msg_3",
        [tool_use_block("toolu_2", "Write", at_input_limit), tool_use_block("toolu_3", "Write", over_input_limit)],
    )

    at_text_events = to_forge_events(at_text_limit, RUN_ID, fixed_clock)
    over_text_events = to_forge_events(over_text_limit, RUN_ID, fixed_clock)
    long_output_events = to_forge_events(long_tool_output, RUN_ID, fixed_clock)
    tool_call_events = to_forge_events(tool_calls, RUN_ID, fixed_clock)
    offset_clock_events = to_forge_events(at_text_limit, RUN_ID, fixed_clock_one_hour_east)

    assert at_text_events[0]["data"]["text"] == "b" * MAX_EVENT_TEXT_CHARACTERS
    assert over_text_events[0]["data"]["text"] == "c" * MAX_EVENT_TEXT_CHARACTERS + TRUNCATED_SUFFIX
    assert long_output_events[0]["data"]["text"] == "d" * MAX_EVENT_TEXT_CHARACTERS + TRUNCATED_SUFFIX
    assert long_output_events[0]["data"]["full_text"] == "d" * 20000
    assert tool_call_events[0]["data"]["input"] == at_input_limit
    assert tool_call_events[1]["data"]["input"] == {"truncated": True, "bytes": MAX_EVENT_INPUT_BYTES + 1}
    assert offset_clock_events[0]["at"] == FIXED_TIME_TEXT


# Feature 012 slice 2b (T7): a long tool result also sends the full text once.
def test_long_tool_result_sends_the_full_text_once():
    long_text = "w" * 20000
    events = to_forge_events(user_message([tool_result_block("toolu_1", long_text, False)]), RUN_ID, fixed_clock)

    assert events == [
        forge_event(
            "tool_result",
            {
                "tool_use_id": "toolu_1",
                "is_error": False,
                "text": "w" * MAX_EVENT_TEXT_CHARACTERS + TRUNCATED_SUFFIX,
                "full_text": long_text,
            },
        )
    ]


# T7: a text above the protocol limit is marked text_too_long and no full_text is sent.
def test_text_above_the_full_text_limit_is_marked_too_long():
    too_long = "z" * (MAX_FULL_TEXT_BYTES + 1)
    events = to_forge_events(assistant_message("msg_1", [text_block(too_long)]), RUN_ID, fixed_clock)

    assert events == [
        forge_event(
            "assistant_text",
            {"text": "z" * MAX_EVENT_TEXT_CHARACTERS + TRUNCATED_SUFFIX, "text_too_long": True},
        )
    ]
    assert MAX_FULL_TEXT_BYTES == 256 * 1024
    assert MAX_FULL_TEXT_BYTES * 6 + 64 * 1024 <= 8 * 1024 * 1024
