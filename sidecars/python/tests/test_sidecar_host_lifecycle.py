"""Tests for shutdown, end of input and a vanished stdout reader in SidecarHost (R22, R23, D16)."""

import asyncio

import pytest

from fakes.fake_sdk import FakeAgentSdk, FakeAgentSession, IgnoreCancelStep, ToolCallStep, WaitForCancelStep, init_message
from fakes.host_builder import HELLO_PARAMS, build_test_host, request_line, run_params
from fakes.memory_streams import wait_until
from forge_sidecar.main import read_until_stopped

RUN_ID = "run-20261128T090000-a1b2c3"


def waiting_session() -> FakeAgentSession:
    """A session that runs until it is cancelled."""
    return FakeAgentSession([init_message("sess-1"), WaitForCancelStep()])


# T25
def test_host_shuts_down_after_aborting_runs():
    cooperative_session = waiting_session()
    cooperative = build_test_host(FakeAgentSdk([cooperative_session]), shutdown_wait_seconds=1.0)
    stubborn_session = FakeAgentSession([init_message(), IgnoreCancelStep(0.8)])
    stubborn = build_test_host(FakeAgentSdk([stubborn_session]), shutdown_wait_seconds=0.1)

    async def shut_down(under_test, session: FakeAgentSession) -> tuple[list[dict], float, bool, int]:
        loop = asyncio.get_running_loop()
        await under_test.host.handle_line(request_line(1, "sidecar.hello", HELLO_PARAMS))
        await under_test.host.handle_line(request_line(2, "agent.run", run_params(RUN_ID)))
        await wait_until(lambda: session.steps_started >= 2)
        started = loop.time()
        await under_test.host.handle_line(request_line(3, "sidecar.shutdown", {}))
        await under_test.writer.wait_for_response(3)
        elapsed = loop.time() - started
        frames_at_shutdown = list(under_test.writer.frames)
        wants_to_stop = under_test.host.wants_to_stop()
        exit_code = await under_test.host.handle_end()
        return frames_at_shutdown, elapsed, wants_to_stop, exit_code

    async def scenario():
        return await shut_down(cooperative, cooperative_session), await shut_down(stubborn, stubborn_session)

    cooperative_outcome, stubborn_outcome = asyncio.run(scenario())

    frames, _, wants_to_stop, exit_code = cooperative_outcome
    run_answer = [frame for frame in frames if frame.get("id") == 2 and "method" not in frame][0]
    assert run_answer["error"]["code"] == -32002
    assert run_answer["error"]["data"]["stop_reason"] == "aborted"
    assert frames[-1] == {"jsonrpc": "2.0", "id": 3, "result": {}}
    assert frames.index(run_answer) < len(frames) - 1
    assert cooperative_session.was_cancelled is True
    assert cooperative.services[0].running_runs == {}
    assert wants_to_stop is True
    assert exit_code == 0
    stubborn_frames, stubborn_elapsed, stubborn_stops, stubborn_exit = stubborn_outcome
    assert stubborn_frames[-1] == {"jsonrpc": "2.0", "id": 3, "result": {}}
    assert stubborn_elapsed < 0.6
    assert stubborn_stops is True
    assert stubborn_exit == 0


async def host_lifecycle_end_input_while_a_gate_ask_waits(ended) -> int:
    """Starts a run, waits for its gate ask, then ends the input and returns the exit code."""
    await ended.host.handle_line(request_line(1, "sidecar.hello", HELLO_PARAMS))
    await ended.host.handle_line(request_line(2, "agent.run", run_params(RUN_ID)))
    await ended.writer.wait_for_request("gate.decide_tool_call")
    return await ended.host.handle_end()


async def host_lifecycle_break_stdout_while_a_run_waits(broken, session: FakeAgentSession, pipe_error) -> tuple[bool, int]:
    """Starts a run, breaks stdout, writes once more, then returns wants_to_stop() and the exit code."""
    await broken.host.handle_line(request_line(1, "sidecar.hello", HELLO_PARAMS))
    await broken.host.handle_line(request_line(2, "agent.run", run_params(RUN_ID)))
    await wait_until(lambda: session.steps_started >= 2)
    broken.writer.break_pipe(pipe_error)
    await broken.host.handle_line(request_line(3, "agent.abort", {"run_id": "run-unknown"}))
    await wait_until(lambda: session.was_cancelled)
    wants_to_stop = broken.host.wants_to_stop()
    return wants_to_stop, await broken.host.handle_end()


# T26
@pytest.mark.parametrize("pipe_error", [BrokenPipeError("reader gone"), ConnectionResetError("reset")])
def test_host_aborts_runs_on_end_and_broken_pipe(pipe_error):
    gate_session = FakeAgentSession([init_message("sess-1"), ToolCallStep("toolu_1", "Write", {"file_path": "a", "content": "b"})])
    ended = build_test_host(FakeAgentSdk([gate_session]), gate_timeout_seconds=5.0, shutdown_wait_seconds=1.0)
    broken_session = waiting_session()
    broken = build_test_host(FakeAgentSdk([broken_session]), shutdown_wait_seconds=1.0)

    async def scenario():
        end_exit_code = await host_lifecycle_end_input_while_a_gate_ask_waits(ended)
        return end_exit_code, await host_lifecycle_break_stdout_while_a_run_waits(broken, broken_session, pipe_error)

    end_exit_code, (broken_wants_to_stop, broken_exit_code) = asyncio.run(scenario())

    assert end_exit_code == 0
    run_answer = ended.writer.responses_for(2)
    assert len(run_answer) == 1
    assert run_answer[0]["error"]["code"] == -32002
    assert run_answer[0]["error"]["data"]["stop_reason"] == "aborted"
    # Cancelling the run may interrupt the pending ask before the gate returns, so a decision is optional;
    # when one is made it must be the host's deny.
    gate_events = ended.writer.events_of_type("gate_decision")
    assert [(event["data"]["decision"], event["data"]["reason"]) for event in gate_events] in (
        [],
        [("deny", "sidecar shutting down")],
    )
    assert all(decision.allow is False for decision in gate_session.gate_decisions)
    assert broken_wants_to_stop is True
    assert broken_exit_code == 0
    assert broken.services[0].running_runs == {}


# T52
def test_host_ignores_lines_after_shutdown():
    agent_sdk = FakeAgentSdk([FakeAgentSession([init_message()])])
    under_test = build_test_host(agent_sdk)

    async def scenario() -> list[dict]:
        await under_test.host.handle_line(request_line(1, "sidecar.hello", HELLO_PARAMS))
        await under_test.host.handle_line(request_line(2, "sidecar.shutdown", {}))
        await under_test.host.handle_line(request_line(3, "agent.run", run_params(RUN_ID)))
        await under_test.host.handle_line(request_line(4, "sidecar.hello", HELLO_PARAMS))
        await under_test.host.handle_line(b"{not json")
        await asyncio.sleep(0.05)
        return under_test.writer.frames

    frames = asyncio.run(scenario())

    assert [frame["id"] for frame in frames] == [1, 2]
    assert agent_sdk.opened_sessions == []
    assert under_test.host.wants_to_stop() is True


# T53
def test_host_end_is_idempotent():
    session = waiting_session()
    under_test = build_test_host(FakeAgentSdk([session]), shutdown_wait_seconds=1.0)

    async def scenario() -> tuple[int, int]:
        await under_test.host.handle_line(request_line(1, "sidecar.hello", HELLO_PARAMS))
        await under_test.host.handle_line(request_line(2, "agent.run", run_params(RUN_ID)))
        await wait_until(lambda: session.steps_started >= 2)
        first_exit_code = await under_test.host.handle_end()
        second_exit_code = await under_test.host.handle_end()
        return first_exit_code, second_exit_code

    first_exit_code, second_exit_code = asyncio.run(scenario())

    assert (first_exit_code, second_exit_code) == (0, 0)
    assert len(under_test.writer.responses_for(2)) == 1
    assert under_test.writer.responses_for(2)[0]["error"]["code"] == -32002


# F03 (review): a run that loses stdout stops the host even while stdin stays open and sends nothing.
def test_host_stops_reading_open_stdin_when_a_run_loses_stdout():
    session = FakeAgentSession([init_message("sess-1"), IgnoreCancelStep(0.1)])
    under_test = build_test_host(FakeAgentSdk([session]), shutdown_wait_seconds=1.0)
    stdin_lines = request_line(1, "sidecar.hello", HELLO_PARAMS) + b"\n" + request_line(2, "agent.run", run_params(RUN_ID)) + b"\n"

    async def scenario() -> tuple[bool, int]:
        stdin_reader = asyncio.StreamReader()
        stdin_reader.feed_data(stdin_lines)
        reading = asyncio.create_task(read_until_stopped(stdin_reader, under_test.host, under_test.services[0].logger))
        await under_test.writer.wait_for_response(1)
        await wait_until(lambda: session.steps_started >= 2)
        under_test.writer.break_pipe(BrokenPipeError("reader gone"))
        # asyncio.wait never cancels the reading, so a reader that stays parked on stdin shows up as not done.
        finished, _ = await asyncio.wait({reading}, timeout=2.0)
        reading.cancel()
        await reading
        return reading in finished, await under_test.host.handle_end()

    stopped_by_itself, exit_code = asyncio.run(scenario())

    assert stopped_by_itself is True
    assert exit_code == 0
    assert under_test.host.wants_to_stop() is True
    assert under_test.services[0].running_runs == {}
    assert "stdout reader is gone (BrokenPipeError)" in under_test.log.text()
