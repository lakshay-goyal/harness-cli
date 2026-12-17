"""Tests for one agent.run from prompt to RunOutcome (R12–R16, R19, section 4.7, section 4.8)."""

import asyncio

import pytest

from fakes.fake_clock import FIXED_TIME_TEXT
from fakes.fake_sdk import (
    CLINotFoundError,
    FakeAgentSdk,
    FakeAgentSession,
    ProcessError,
    RaiseStep,
    ToolCallStep,
    assistant_message,
    init_message,
    result_message,
    text_block,
    tool_result_block,
    tool_use_block,
    user_message,
)
from fakes.host_builder import ALLOW_ANSWER, build_test_services, run_params
from forge_sidecar.agent_runner import RunOutcome, run_agent
from forge_sidecar.host_services import ABORT_REASON_ABORTED, GATE_DENY_RUN_ABORTED, RunHandle, request_run_abort

RUN_ID = "run-20261128T090000-a1b2c3"
PROMPT_WITH_UNUSUAL_TEXT = "Write the body \U0001f600 and keep this line"
MAX_ERROR_MESSAGE_CHARACTERS = 2000


def run_one(session: FakeAgentSession, params: dict | None = None) -> tuple[RunOutcome, object, object, FakeAgentSdk]:
    """Runs run_agent on one scripted session and returns the outcome, the recording Forge, the log and the SDK."""
    agent_sdk = FakeAgentSdk([session])
    services, forge, log = build_test_services(agent_sdk=agent_sdk, answers=[ALLOW_ANSWER])
    outcome = asyncio.run(run_agent(params or run_params(), services, RunHandle()))
    return outcome, forge, log, agent_sdk


AGENT_RUNNER_COMPLETED_RESULT = {
    "session_id": "sess-1",
    "final_text": "Done",
    "usage": {
        "model": "claude-opus-5-5",
        "input_tokens": 20,
        "output_tokens": 10,
        "cache_read_tokens": 0,
        "cache_write_tokens": 0,
        "cost_usd": 0.002,
    },
    "stop_reason": "completed",
    "num_turns": 1,
}


def agent_runner_streaming_session() -> FakeAgentSession:
    """A session that reads a file through the gate, says Done and ends with a successful result."""
    return FakeAgentSession(
        [
            init_message("sess-1", "claude-opus-5-5"),
            assistant_message(
                "msg_1",
                [text_block("Reading the spec."), tool_use_block("toolu_1", "Read", {"file_path": "spec.yaml"})],
                10,
                5,
            ),
            ToolCallStep("toolu_1", "Read", {"file_path": "spec.yaml"}),
            user_message([tool_result_block("toolu_1", "file body", False)]),
            assistant_message("msg_2", [text_block("Done")], 10, 5),
            result_message(session_id="sess-1", result="Done", input_tokens=20, output_tokens=10, total_cost_usd=0.002),
        ]
    )


# T19
def test_run_agent_streams_events_then_returns_completed_result():
    session = agent_runner_streaming_session()

    outcome, forge, _, agent_sdk = run_one(session, run_params(prompt=PROMPT_WITH_UNUSUAL_TEXT, allowed_tools=["Read"]))

    assert outcome.error is None
    assert outcome.result == AGENT_RUNNER_COMPLETED_RESULT
    events = forge.events()
    assert [event["type"] for event in events] == ["assistant_text", "tool_call", "gate_decision", "tool_result", "assistant_text"]
    for method, params in forge.notifications:
        assert method == "agent.event"
        assert params["run_id"] == RUN_ID
        assert params["event"]["run_id"] == RUN_ID
        assert params["event"]["at"] == FIXED_TIME_TEXT
        assert params["event"]["schema_version"] == 2
    assert events[2]["data"]["tool_name"] == "Read"
    assert events[2]["data"]["decision"] == "allow"
    assert session.prompts == [PROMPT_WITH_UNUSUAL_TEXT]
    assert session.exited is True
    assert session.gate_decisions[0].allow is True
    assert agent_sdk.opened_options[0].tools == ["Read"]


# T20
@pytest.mark.parametrize(
    "case_name, session, expected_code, expected_message, expected_stop_reason, expected_session_id, expects_error_event",
    [
        ("CLI not found when the session opens",
         FakeAgentSession([], enter_error=CLINotFoundError("Claude Code not found")),
         -32003, "upstream SDK error: CLINotFoundError: Claude Code not found", "error", "", True),
        ("ResultError for max turns",
         FakeAgentSession([{"type": "result", "subtype": "error_max_turns", "is_error": True, "session_id": "sess-1"}]),
         None, None, "max_turns", "sess-1", False),
        ("error result then ProcessError",
         FakeAgentSession([result_message(subtype="error_during_execution", is_error=True, session_id="sess-21"),
                           RaiseStep(ProcessError("exit code 1"))]),
         -32003, "upstream SDK error", "error", "sess-21", None),
        ("structured output retries",
         FakeAgentSession([result_message(subtype="error_max_structured_output_retries", is_error=True)]),
         -32003, "upstream SDK error", "error", "sess-1", None),
        ("success flagged as error",
         FakeAgentSession([result_message(is_error=True)]),
         -32003, "upstream SDK error", "error", "sess-1", None),
        ("usd budget result",
         FakeAgentSession([result_message(subtype="error_max_budget_usd", is_error=True)]),
         -32004, "", "budget", "sess-1", None),
        ("response ends without a result",
         FakeAgentSession([init_message("sess-24")]),
         -32003, "upstream SDK error: RuntimeError: SDK ended without a result", "error", "sess-24", True),
        ("SDK raises before a result",
         FakeAgentSession([init_message("sess-25"), RaiseStep(ValueError("bad frame"))]),
         -32003, "upstream SDK error: ValueError: bad frame", "error", "sess-25", True),
    ],
)
def test_run_agent_maps_sdk_failures_and_keeps_result_before_trailing_raise(
    case_name, session, expected_code, expected_message, expected_stop_reason, expected_session_id, expects_error_event
):
    outcome, forge, log, _ = run_one(session)

    assert outcome.result["stop_reason"] == expected_stop_reason, case_name
    assert outcome.result["session_id"] == expected_session_id, case_name
    if expected_code is None:
        assert outcome.error is None, case_name
        return
    assert outcome.error.code == expected_code, case_name
    assert outcome.error.message.startswith(expected_message), case_name
    assert outcome.error.data == outcome.result, case_name
    error_events = [event for event in forge.events() if event["type"] == "error"]
    if expects_error_event is True:
        assert [event["data"] for event in error_events] == [
            {"message": outcome.error.message, "code": "upstream_sdk_error"}
        ], case_name
    if case_name == "error result then ProcessError":
        assert "ProcessError" in log.text()


# T21
def test_run_agent_stops_a_run_over_its_token_budget():
    session = FakeAgentSession(
        [
            init_message("sess-1"),
            assistant_message("msg_1", [text_block("one")], 40, 20),
            assistant_message("msg_2", [text_block("two")], 30, 30),
            assistant_message("msg_3", [text_block("three")], 1, 1),
            result_message(),
        ]
    )

    outcome, forge, _, _ = run_one(session, run_params(token_budget=100))

    assert outcome.error.code == -32004
    assert outcome.error.message == "token budget exceeded: 120 > 100"
    assert outcome.error.data == outcome.result
    assert outcome.result["stop_reason"] == "budget"
    assert session.exited is True
    assert session.steps_started == 3
    assert [event["data"]["text"] for event in forge.events() if event["type"] == "assistant_text"] == ["one", "two"]


# T47
def test_run_agent_cuts_long_sdk_error_messages():
    long_message = "é\n" * 3000
    session = FakeAgentSession([], enter_error=RuntimeError(long_message))

    outcome, forge, _, _ = run_one(session)

    assert outcome.error.code == -32003
    assert len(outcome.error.message) == MAX_ERROR_MESSAGE_CHARACTERS
    assert outcome.error.message.startswith("upstream SDK error: RuntimeError: é\n")
    error_events = [event for event in forge.events() if event["type"] == "error"]
    assert [event["data"]["message"] for event in error_events] == [outcome.error.message]


# T48
def test_run_agent_ignores_messages_after_the_first_result():
    session = FakeAgentSession(
        [
            result_message(result="First"),
            assistant_message("msg_late", [text_block("late text")]),
            result_message(result="Second"),
        ]
    )

    outcome, forge, _, _ = run_one(session)

    assert outcome.error is None
    assert outcome.result["final_text"] == "First"
    assert [event for event in forge.events() if event["type"] == "assistant_text"] == []


class AgentRunnerStalledErrorEventForge:
    """Plays Forge's stdout under backpressure: the run's `error` event write waits until the run is cancelled."""

    def __init__(self) -> None:
        self.error_event_waiting = asyncio.Event()

    async def send_notification(self, method: str, params: dict) -> None:
        """Waits forever on the error event; other notifications go through at once."""
        if params["event"]["type"] != "error":
            return
        self.error_event_waiting.set()
        await asyncio.Event().wait()


async def agent_runner_abort_while_error_event_waits(session: FakeAgentSession) -> RunOutcome:
    """Runs run_agent until it sends its error event, aborts it there, and returns its outcome."""
    services, _, _ = build_test_services(agent_sdk=FakeAgentSdk([session]))
    stalled_forge = AgentRunnerStalledErrorEventForge()
    services.send_notification = stalled_forge.send_notification
    handle = RunHandle()
    handle.task = asyncio.create_task(run_agent(run_params(), services, handle))
    await asyncio.wait_for(stalled_forge.error_event_waiting.wait(), 2.0)
    request_run_abort(handle, ABORT_REASON_ABORTED, GATE_DENY_RUN_ABORTED)
    return await asyncio.wait_for(handle.task, 2.0)


# F01 (review): run_agent never raises, even when it is aborted while it sends its error event.
def test_run_agent_answers_aborted_when_aborted_while_sending_its_error_event():
    session = FakeAgentSession([init_message("sess-26"), RaiseStep(ProcessError("exit code 1"))])

    outcome = asyncio.run(agent_runner_abort_while_error_event_waits(session))

    assert outcome.error.code == -32002
    assert outcome.error.message == "run aborted"
    assert outcome.result["stop_reason"] == "aborted"
    assert outcome.result["session_id"] == "sess-26"
    assert outcome.error.data == outcome.result
