"""Tests for runs, aborts, forks and gate answers through SidecarHost (R10, R11, R20, R21, R26, R28, D15, D23)."""

import asyncio
import logging

from fakes.fake_sdk import (
    FakeAgentSdk,
    FakeAgentSession,
    ToolCallStep,
    assistant_message,
    init_message,
    result_message,
    text_block,
    tool_result_block,
    tool_use_block,
    user_message,
)
from fakes.host_builder import (
    ALLOW_ANSWER,
    HELLO_PARAMS,
    build_test_host,
    error_line,
    request_line,
    result_line,
    run_params,
)

RUN_ID = "run-20261128T090000-a1b2c3"
WRITE_INPUT = {"file_path": "src/nodes/draft_post/body.ts", "content": "export {}"}


def completing_session(session_id: str = "sess-1") -> FakeAgentSession:
    """A session that finishes at once with a successful result."""
    return FakeAgentSession([init_message(session_id), result_message(session_id=session_id)])


async def host_runs_duplicate_then_abort_twice(host, writer) -> None:
    """Starts a run, sends a duplicate run_id, aborts it twice, then sends bad aborts and a run without params."""
    await host.handle_line(request_line(1, "sidecar.hello", HELLO_PARAMS))
    await host.handle_line(request_line(2, "agent.run", run_params(RUN_ID)))
    await writer.wait_for_request("gate.decide_tool_call")
    await host.handle_line(request_line(3, "agent.run", run_params(RUN_ID)))
    await writer.wait_for_response(3)
    await host.handle_line(request_line(4, "agent.abort", {"run_id": RUN_ID}))
    await writer.wait_for_response(2)
    await host.handle_line(request_line(5, "agent.abort", {"run_id": RUN_ID}))
    await host.handle_line(request_line(6, "agent.abort", {"run_id": "run-unknown"}))
    await host.handle_line(request_line(7, "agent.abort", {"run_id": "  "}))
    await host.handle_line(request_line(8, "agent.abort", {}))
    await host.handle_line(request_line(9, "agent.run"))
    await writer.wait_for_response(9)
    await asyncio.sleep(0.05)


# T22
def test_host_aborts_a_running_run_and_refuses_duplicate_run_ids():
    waiting_session = FakeAgentSession([init_message("sess-1"), ToolCallStep("toolu_1", "Write", WRITE_INPUT)])
    agent_sdk = FakeAgentSdk([waiting_session])
    under_test = build_test_host(agent_sdk, gate_timeout_seconds=5.0)
    host, writer = under_test.host, under_test.writer

    asyncio.run(host_runs_duplicate_then_abort_twice(host, writer))

    duplicate = writer.responses_for(3)[0]
    assert duplicate["error"]["code"] == -32602
    assert duplicate["error"]["message"] == "invalid params: run_id is already running"
    assert writer.responses_for(4)[0]["result"] == {"aborted": True}
    run_answer = writer.responses_for(2)[0]
    assert run_answer["error"]["code"] == -32002
    assert run_answer["error"]["message"] == "run aborted"
    assert run_answer["error"]["data"]["stop_reason"] == "aborted"
    assert writer.frames.index(writer.responses_for(4)[0]) < writer.frames.index(run_answer)
    assert writer.responses_for(5)[0]["result"] == {"aborted": False}
    assert writer.responses_for(6)[0]["result"] == {"aborted": False}
    assert writer.responses_for(7)[0]["error"]["code"] == -32602
    assert writer.responses_for(8)[0]["error"]["code"] == -32602
    no_params = writer.responses_for(9)[0]
    assert no_params["error"]["code"] == -32602
    assert "run_id" in no_params["error"]["message"]
    for request_id in range(2, 10):
        assert len(writer.responses_for(request_id)) == 1, request_id
    # Cancelling the run may interrupt the pending ask before the gate returns, so a decision is optional;
    # when one is made it must be the host's deny.
    gate_events = writer.events_of_type("gate_decision")
    assert [(event["data"]["decision"], event["data"]["reason"]) for event in gate_events] in ([], [("deny", "run aborted")])
    assert all(decision.allow is False for decision in waiting_session.gate_decisions)
    assert len(agent_sdk.opened_sessions) == 1
    assert under_test.services[0].running_runs == {}


# T23
def test_host_forks_a_session_through_the_sdk():
    forking_sdk = FakeAgentSdk(forked_session_id="sess-2")
    failing_sdks = [FakeAgentSdk(fork_error=FileNotFoundError("no session file")), FakeAgentSdk(fork_error=ValueError("bad id"))]

    async def fork_frames(agent_sdk: FakeAgentSdk, requests: list[tuple[int, dict]]) -> list[dict]:
        under_test = build_test_host(agent_sdk)
        await under_test.host.handle_line(request_line(1, "sidecar.hello", HELLO_PARAMS))
        for request_id, params in requests:
            await under_test.host.handle_line(request_line(request_id, "agent.fork", params))
            await under_test.writer.wait_for_response(request_id)
        return under_test.writer.frames

    async def scenario() -> tuple[list[dict], list[dict], list[dict]]:
        forked = await fork_frames(
            forking_sdk,
            [(2, {"session_id": "sess-1", "working_directory": "/w"}), (3, {"session_id": "sess-1"}), (4, {"session_id": "  "})],
        )
        file_missing = await fork_frames(failing_sdks[0], [(2, {"session_id": "sess-1"})])
        bad_value = await fork_frames(failing_sdks[1], [(2, {"session_id": "sess-1"})])
        return forked, file_missing, bad_value

    forked, file_missing, bad_value = asyncio.run(scenario())

    assert forked[1] == {"jsonrpc": "2.0", "id": 2, "result": {"session_id": "sess-2"}}
    assert forked[2] == {"jsonrpc": "2.0", "id": 3, "result": {"session_id": "sess-2"}}
    assert forked[3]["error"]["code"] == -32602
    assert forking_sdk.fork_calls == [("sess-1", "/w"), ("sess-1", None)]
    assert file_missing[1]["error"]["code"] == -32003
    assert file_missing[1]["error"]["message"] == "upstream SDK error: FileNotFoundError: no session file"
    assert bad_value[1]["error"]["code"] == -32003
    assert bad_value[1]["error"]["message"] == "upstream SDK error: ValueError: bad id"


# T27
def test_host_drops_answers_to_unknown_requests():
    session = FakeAgentSession([init_message("sess-1"), ToolCallStep("toolu_1", "Write", WRITE_INPUT), result_message()])
    under_test = build_test_host(FakeAgentSdk([session]), gate_timeout_seconds=0.05)
    host, writer = under_test.host, under_test.writer

    async def scenario() -> tuple[int, int]:
        await host.handle_line(request_line(1, "sidecar.hello", HELLO_PARAMS))
        await host.handle_line(request_line(2, "agent.run", run_params(RUN_ID)))
        await writer.wait_for_response(2)
        frames_before = len(writer.frames)
        await host.handle_line(result_line(1, ALLOW_ANSWER))
        await host.handle_line(result_line(99, {}))
        await host.handle_line(error_line(98, -32603, "late failure"))
        await host.handle_line(request_line(3, "sidecar.hello", HELLO_PARAMS))
        await writer.wait_for_response(3)
        return frames_before, len(writer.frames)

    frames_before, frames_after = asyncio.run(scenario())

    gate_events = writer.events_of_type("gate_decision")
    assert len(gate_events) == 1
    assert gate_events[0]["data"]["reason"].startswith("gate timeout after")
    assert writer.responses_for(2)[0]["result"]["stop_reason"] == "completed"
    assert frames_after == frames_before + 1
    assert session.gate_decisions[0].allow is False
    assert under_test.log.has_level(logging.DEBUG)


# T32 (F04 review): a malformed answer from Forge denies the waiting gate ask at once and is never answered.
def test_host_denies_a_gate_ask_answered_with_a_malformed_error_and_never_replies():
    session = FakeAgentSession([init_message("sess-1"), ToolCallStep("toolu_1", "Write", WRITE_INPUT), result_message()])
    under_test = build_test_host(FakeAgentSdk([session]), gate_timeout_seconds=5.0)
    host, writer = under_test.host, under_test.writer
    malformed_answer = b'{"jsonrpc":"2.0","id":%d,"error":{"code":"x"}}'
    null_id_answer = b'{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"parse error"}}'

    async def scenario() -> None:
        await host.handle_line(request_line(1, "sidecar.hello", HELLO_PARAMS))
        await host.handle_line(request_line(2, "agent.run", run_params(RUN_ID)))
        gate_request = await writer.wait_for_request("gate.decide_tool_call")
        await host.handle_line(malformed_answer % gate_request["id"])
        await writer.wait_for_response(2, timeout_seconds=1.0)
        await host.handle_line(null_id_answer)
        await host.handle_line(request_line(3, "sidecar.hello", HELLO_PARAMS))
        await writer.wait_for_response(3)

    asyncio.run(scenario())

    gate_events = writer.events_of_type("gate_decision")
    assert [(event["data"]["decision"], event["data"]["reason"]) for event in gate_events] == [
        ("deny", "gate error -32603: malformed error object")
    ]
    assert writer.responses_for(2)[0]["result"]["stop_reason"] == "completed"
    assert writer.responses_for(1) == [writer.frames[0]]
    assert writer.responses_for(None) == []
    assert len(writer.responses_for(3)) == 1


# T49
def test_host_reuses_a_finished_run_id_and_answers_each_run_once():
    agent_sdk = FakeAgentSdk(
        [
            FakeAgentSession([], enter_error=RuntimeError("cannot start")),
            completing_session("sess-2"),
            completing_session("sess-3"),
        ]
    )
    under_test = build_test_host(agent_sdk)
    host, writer = under_test.host, under_test.writer

    async def scenario() -> None:
        await host.handle_line(request_line(1, "sidecar.hello", HELLO_PARAMS))
        await host.handle_line(request_line(2, "agent.run", run_params(RUN_ID)))
        await writer.wait_for_response(2)
        await host.handle_line(request_line(3, "agent.run", run_params(RUN_ID)))
        await writer.wait_for_response(3)
        await host.handle_line(request_line(4, "agent.abort", {"run_id": RUN_ID}))
        await host.handle_line(request_line(5, "agent.run", run_params(RUN_ID)))
        await writer.wait_for_response(5)
        await asyncio.sleep(0.05)

    asyncio.run(scenario())

    assert writer.responses_for(2)[0]["error"]["code"] == -32003
    assert writer.responses_for(3)[0]["result"]["session_id"] == "sess-2"
    assert writer.responses_for(4)[0]["result"] == {"aborted": False}
    assert writer.responses_for(5)[0]["result"]["session_id"] == "sess-3"
    for request_id in range(2, 6):
        assert len(writer.responses_for(request_id)) == 1, request_id
    assert under_test.services[0].running_runs == {}


# T50
def test_host_numbers_gate_requests_from_one_and_routes_answers_by_id():
    first_session = FakeAgentSession([init_message("sess-a"), ToolCallStep("toolu_a", "Read", {"file_path": "a"}), result_message(session_id="sess-a")])
    second_session = FakeAgentSession([init_message("sess-b"), ToolCallStep("toolu_b", "Write", WRITE_INPUT), result_message(session_id="sess-b")])
    under_test = build_test_host(FakeAgentSdk([first_session, second_session]), gate_timeout_seconds=5.0)
    host, writer = under_test.host, under_test.writer
    deny_answer = {"allow": False, "capture": False, "rule": "write_denied", "reason": "outside the allowlist"}

    async def scenario() -> None:
        await host.handle_line(request_line(1, "sidecar.hello", HELLO_PARAMS))
        await host.handle_line(request_line(2, "agent.run", run_params("run-a")))
        await host.handle_line(request_line(3, "agent.run", run_params("run-b")))
        await writer.wait_for_request("gate.decide_tool_call", count=2)
        gate_ids = {request["params"]["run_id"]: request["id"] for request in writer.requests_for("gate.decide_tool_call")}
        await host.handle_line(result_line(gate_ids["run-b"], deny_answer))
        await host.handle_line(result_line(gate_ids["run-a"], ALLOW_ANSWER))
        await writer.wait_for_response(2)
        await writer.wait_for_response(3)

    asyncio.run(scenario())

    gate_requests = writer.requests_for("gate.decide_tool_call")
    assert sorted(request["id"] for request in gate_requests) == [1, 2]
    assert all(type(request["id"]) is int for request in gate_requests)
    assert first_session.gate_decisions[0].allow is True
    assert second_session.gate_decisions[0].allow is False
    assert second_session.gate_decisions[0].rule == "write_denied"
    assert writer.responses_for(2)[0]["result"]["session_id"] == "sess-a"
    assert writer.responses_for(3)[0]["result"]["session_id"] == "sess-b"


# T51
def test_host_never_logs_prompts_tool_inputs_or_outputs():
    secret_values = ["SYSTEM-SECRET-4", "PROMPT-SECRET-1", "INPUT-SECRET-2", "OUTPUT-SECRET-3", "ANSWER-SECRET-5"]
    session = FakeAgentSession(
        [
            init_message("sess-1"),
            assistant_message("msg_1", [text_block("text"), tool_use_block("toolu_1", "Write", {"content": "INPUT-SECRET-2"})]),
            ToolCallStep("toolu_1", "Write", {"content": "INPUT-SECRET-2"}),
            user_message([tool_result_block("toolu_1", "OUTPUT-SECRET-3", False)]),
            result_message(result="ANSWER-SECRET-5"),
        ]
    )
    under_test = build_test_host(FakeAgentSdk([session]), gate_timeout_seconds=5.0)
    host, writer = under_test.host, under_test.writer
    params = run_params(RUN_ID, system_prompt="SYSTEM-SECRET-4", prompt="PROMPT-SECRET-1", allowed_tools=["Write"])

    async def scenario() -> None:
        await host.handle_line(request_line(1, "sidecar.hello", HELLO_PARAMS))
        await host.handle_line(request_line(2, "agent.run", params))
        gate_request = await writer.wait_for_request("gate.decide_tool_call")
        await host.handle_line(result_line(gate_request["id"], ALLOW_ANSWER))
        await writer.wait_for_response(2)
        await host.handle_line(request_line(3, "agent.run", dict(params, max_turns="PROMPT-SECRET-1")))
        await writer.wait_for_response(3)

    asyncio.run(scenario())

    log_text = under_test.log.text()
    assert writer.responses_for(2)[0]["result"]["final_text"] == "ANSWER-SECRET-5"
    for secret in secret_values:
        assert secret not in log_text, secret
