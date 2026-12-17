"""Behaviour 6 (feature 012, slice 2): thinking text is in no event."""

import json

from fakes.fake_clock import fixed_clock
from fakes.fake_sdk import assistant_message, text_block
from forge_sidecar.event_mapper import to_forge_events

RUN_ID = "run-20261128T090000-a1b2c3"


def test_to_forge_events_never_puts_the_text_of_a_thinking_block_into_any_event():
    thinking_block = {"type": "thinking", "thinking": "PRIVATE-THOUGHT my password is hunter2", "signature": "sig"}
    redacted_block = {"type": "redacted_thinking", "data": "ENCRYPTED-THOUGHT"}
    message = assistant_message("msg_1", [thinking_block, text_block("Done."), redacted_block])

    events = to_forge_events(message, RUN_ID, fixed_clock)

    saved = json.dumps(events)
    assert "PRIVATE-THOUGHT" not in saved and "hunter2" not in saved and "ENCRYPTED-THOUGHT" not in saved
    assert [event["type"] for event in events] == ["assistant_text"]
