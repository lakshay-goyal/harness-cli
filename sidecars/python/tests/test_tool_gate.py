"""Tests for the fail-closed tool gate (R17, R18, section 4.9, D06, D07)."""

import asyncio

import pytest

from fakes.host_builder import ALLOW_ANSWER, NEVER_ANSWERS, build_test_services, gate_error
from fakes.memory_streams import wait_until
from forge_sidecar.tool_gate import GateDecision, ToolGate, read_gate_decision

RUN_ID = "run-20261128T090000-a1b2c3"
WRITE_INPUT = {"file_path": ".forge/judge/x", "content": "y"}
CAPTURE_STUB = (
    "Forge captured this call instead of running it (judge writes are captured). "
    "The effect is recorded for review; continue without it."
)


class GateEventRecorder:
    """Collects the events the gate emits."""

    def __init__(self) -> None:
        self.events: list[tuple[str, dict]] = []

    async def emit_event(self, event_type: str, data: dict) -> None:
        self.events.append((event_type, data))


# T17
def test_tool_gate_allows_only_on_valid_allow_and_asks_once():
    services, forge, _ = build_test_services(answers=[ALLOW_ANSWER])
    recorder = GateEventRecorder()
    gate = ToolGate(services, RUN_ID, "build", "builder", recorder.emit_event)

    async def scenario() -> tuple[GateDecision, GateDecision]:
        from_hook = await gate.decide("Write", WRITE_INPUT, "toolu_01")
        from_can_use_tool = await gate.decide("Write", WRITE_INPUT, "toolu_01")
        return from_hook, from_can_use_tool

    from_hook, from_can_use_tool = asyncio.run(scenario())

    assert forge.asks == [
        (
            "gate.decide_tool_call",
            {"run_id": RUN_ID, "phase": "build", "profile_name": "builder", "tool_name": "Write", "input_json": WRITE_INPUT},
        )
    ]
    assert from_hook.allow is True
    assert from_hook.capture is False
    assert from_can_use_tool == from_hook
    assert recorder.events == [
        ("gate_decision", {"tool_name": "Write", "decision": "allow", "reason": "inside the write allowlist"})
    ]


# T18
@pytest.mark.parametrize(
    "case_name, answer, abort_while_waiting, expected_decision, expected_rule, expected_reason_start",
    [
        ("forge denies", {"allow": False, "capture": False, "rule": "read_denied", "reason": "no judge files"}, False,
         "deny", "read_denied", "no judge files"),
        ("answer times out", NEVER_ANSWERS, False, "deny", "sidecar_fail_closed", "gate timeout after"),
        ("gate error", gate_error(-32603, "boom"), False, "deny", "sidecar_fail_closed", "gate error -32603: boom"),
        ("allow is 1", {"allow": 1, "capture": False, "rule": "r", "reason": "x"}, False,
         "deny", "sidecar_fail_closed", "gate answer malformed"),
        ("allow and capture both true", {"allow": True, "capture": True, "rule": "r", "reason": "x"}, False,
         "deny", "sidecar_fail_closed", "gate answer malformed"),
        ("capture", {"allow": False, "capture": True, "rule": "judge_capture", "reason": "judge writes are captured"}, False,
         "capture", "judge_capture", CAPTURE_STUB),
        ("run aborted while waiting", NEVER_ANSWERS, True, "deny", "sidecar_fail_closed", "run aborted"),
    ],
)
def test_tool_gate_denies_on_timeout_error_malformed_abort_and_capture(
    case_name, answer, abort_while_waiting, expected_decision, expected_rule, expected_reason_start
):
    timeout_seconds = 0.05 if case_name == "answer times out" else 2.0
    services, forge, _ = build_test_services(answers=[answer], gate_timeout_seconds=timeout_seconds)
    recorder = GateEventRecorder()
    gate = ToolGate(services, RUN_ID, "build", "builder", recorder.emit_event)

    async def scenario() -> GateDecision:
        decide_task = asyncio.create_task(gate.decide("Write", WRITE_INPUT, "toolu_01"))
        if abort_while_waiting:
            await wait_until(lambda: len(forge.asks) == 1)
            gate.deny_pending("run aborted")
        return await asyncio.wait_for(decide_task, 1.5)

    decision = asyncio.run(scenario())

    assert decision.allow is False, case_name
    assert decision.rule == expected_rule, case_name
    assert decision.reason.startswith(expected_reason_start), case_name
    assert len(recorder.events) == 1, case_name
    event_type, event_data = recorder.events[0]
    assert event_type == "gate_decision", case_name
    assert event_data["tool_name"] == "Write", case_name
    assert event_data["decision"] == expected_decision, case_name


# T45
@pytest.mark.parametrize(
    "case_name, answer, expected",
    [
        ("allow", {"allow": True, "capture": False, "rule": "r", "reason": "ok"}, GateDecision(True, False, "r", "ok")),
        ("allow without optional fields", {"allow": True}, GateDecision(True, False, "", "")),
        ("deny", {"allow": False, "capture": False, "rule": "d", "reason": "no"}, GateDecision(False, False, "d", "no")),
        ("capture", {"allow": False, "capture": True, "rule": "c", "reason": "x"}, GateDecision(False, True, "c", "x")),
        ("unknown extra field", {"allow": True, "capture": False, "rule": "r", "reason": "ok", "extra": 1},
         GateDecision(True, False, "r", "ok")),
        ("allow is 1", {"allow": 1}, None),
        ("allow is a string", {"allow": "true"}, None),
        ("allow missing", {"capture": False}, None),
        ("capture is null", {"allow": True, "capture": None}, None),
        ("capture is 0", {"allow": True, "capture": 0}, None),
        ("allow and capture both true", {"allow": True, "capture": True}, None),
        ("answer is a string", "yes", None),
        ("answer is null", None, None),
        ("answer is an array", [True], None),
    ],
)
def test_read_gate_decision_accepts_only_well_formed_answers(case_name, answer, expected):
    decision = read_gate_decision(answer)

    assert decision == expected, case_name


# T46
def test_tool_gate_never_caches_calls_without_a_tool_use_id():
    services, forge, _ = build_test_services(answers=[ALLOW_ANSWER, ALLOW_ANSWER, ALLOW_ANSWER])
    recorder = GateEventRecorder()
    gate = ToolGate(services, RUN_ID, "build", "builder", recorder.emit_event)

    async def scenario() -> None:
        await gate.decide("Read", {"file_path": "a"}, "")
        await gate.decide("Read", {"file_path": "b"}, "")
        await gate.decide("Read", {"file_path": "c"}, None)

    asyncio.run(scenario())

    assert [params["input_json"] for method, params in forge.asks] == [{"file_path": "a"}, {"file_path": "b"}, {"file_path": "c"}]
    assert len(recorder.events) == 3
