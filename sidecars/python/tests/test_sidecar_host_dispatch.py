"""Tests for hello, dispatch, capability checks and crash handling in SidecarHost (R01, R04–R09, R25, R29)."""

import asyncio
import json

from fakes.fake_sdk import FakeAgentSdk, FirstVersionReadFailsAgentSdk
from fakes.host_builder import HELLO_PARAMS, build_test_host, notification_line, request_line, run_params
from forge_sidecar import capabilities as capabilities_module
from forge_sidecar.capabilities import Capability, registered_capabilities as original_registered_capabilities

HELLO_RESULT_WITH_SDK = {
    "protocol_version": 1,
    "language": "python",
    "sdk_version": "0.2.189",
    "capabilities": ["agent.run", "agent.fork", "agent.abort", "text.extract"],
}


# T07
def test_host_answers_hello_first_and_refuses_methods_before_it():
    agent_sdk = FakeAgentSdk()
    under_test = build_test_host(agent_sdk)

    async def scenario() -> list[dict]:
        await under_test.host.handle_line(request_line(1, "agent.run", run_params()))
        await under_test.host.handle_line(request_line(2, "sidecar.hello", {"forge_version": "dev", "protocol_version": True}))
        await under_test.host.handle_line(request_line(3, "sidecar.hello", {"forge_version": "dev"}))
        await under_test.host.handle_line(request_line(4, "sidecar.hello", {"protocol_version": 1}))
        await under_test.host.handle_line(request_line(5, "sidecar.hello", HELLO_PARAMS))
        return under_test.writer.frames

    frames = asyncio.run(scenario())

    assert frames[0] == {"jsonrpc": "2.0", "id": 1, "error": {"code": -32600, "message": "sidecar.hello must be first"}}
    assert frames[1]["id"] == 2
    assert frames[1]["error"]["code"] == -32602
    assert frames[1]["error"]["message"] == "invalid params: protocol_version must be an integer"
    assert frames[2]["error"]["code"] == -32602
    assert "protocol_version" in frames[2]["error"]["message"]
    assert frames[3]["error"]["code"] == -32602
    assert "forge_version" in frames[3]["error"]["message"]
    assert frames[4] == {"jsonrpc": "2.0", "id": 5, "result": HELLO_RESULT_WITH_SDK}
    assert len(frames) == 5
    assert agent_sdk.opened_sessions == []


# T08 (expectations updated by S31: text.extract needs no SDK, so it is announced and served without one)
def test_host_without_sdk_announces_no_agent_capabilities():
    under_test = build_test_host(None, sdk_reason="No module named claude_agent_sdk", sdk_code="sdk_not_installed")

    async def scenario() -> list[dict]:
        await under_test.host.handle_line(request_line(1, "sidecar.hello", HELLO_PARAMS))
        await under_test.host.handle_line(request_line(2, "agent.run", run_params()))
        await under_test.host.handle_line(request_line(3, "text.extract", {"html": "<p>x</p>", "url": "https://a.example"}))
        await under_test.host.handle_line(request_line(4, "agent.fork", {"session_id": "sess-1"}))
        await under_test.host.handle_line(request_line(5, "agent.abort", {"run_id": "run-1"}))
        await under_test.host.wait_for_request_tasks()
        return under_test.writer.frames

    frames = asyncio.run(scenario())
    frames_by_id = {frame["id"]: frame for frame in frames}

    assert frames[0] == {
        "jsonrpc": "2.0",
        "id": 1,
        "result": {"protocol_version": 1, "language": "python", "sdk_version": "", "capabilities": ["text.extract"], "unavailable": {"code": "sdk_not_installed"}},
    }
    assert frames_by_id[2] == {
        "jsonrpc": "2.0",
        "id": 2,
        "error": {"code": -32001, "message": "capability not supported: agent.run"},
    }
    assert frames_by_id[3] == {"jsonrpc": "2.0", "id": 3, "result": {"text": "x", "title": ""}}
    assert frames_by_id[4]["error"] == {"code": -32001, "message": "capability not supported: agent.fork"}
    assert frames_by_id[5]["error"] == {"code": -32001, "message": "capability not supported: agent.abort"}
    # The refusals are answered at once, in request order; only text.extract's answer comes from a task.
    assert [frame["id"] for frame in frames if "error" in frame] == [2, 4, 5]
    assert len(frames) == 5


# T08b: the hello answer also names the two unavailable codes.
def test_host_hello_names_the_unavailable_reason():
    for sdk_code in ("sdk_not_installed", "sdk_incomplete"):
        under_test = build_test_host(None, sdk_reason="broken", sdk_code=sdk_code)

        async def scenario() -> list[dict]:
            await under_test.host.handle_line(request_line(1, "sidecar.hello", HELLO_PARAMS))
            return under_test.writer.frames

        frames = asyncio.run(scenario())

        assert frames[0]["result"]["unavailable"] == {"code": sdk_code}


# T09
def test_host_rejects_unknown_methods_ignores_notifications_and_reports_crashes():
    under_test = build_test_host(FirstVersionReadFailsAgentSdk())

    async def scenario() -> list[dict]:
        await under_test.host.handle_line(request_line(1, "sidecar.hello", HELLO_PARAMS))
        await under_test.host.handle_line(request_line(2, "sidecar.hello", HELLO_PARAMS))
        await under_test.host.handle_line(request_line(3, "agent.dance", {}))
        await under_test.host.handle_line(notification_line("agent.run", run_params()))
        await under_test.host.handle_line(notification_line("forge.something_new", {}))
        await asyncio.sleep(0.05)
        return under_test.writer.frames

    frames = asyncio.run(scenario())

    assert frames[0] == {"jsonrpc": "2.0", "id": 1, "error": {"code": -32603, "message": "internal error"}}
    assert frames[1] == {"jsonrpc": "2.0", "id": 2, "result": HELLO_RESULT_WITH_SDK}
    assert frames[2] == {"jsonrpc": "2.0", "id": 3, "error": {"code": -32601, "message": "method not found: agent.dance"}}
    assert len(frames) == 3
    assert "Traceback" not in json.dumps(frames)
    assert "RuntimeError" in under_test.log.text()


# T36
def test_host_answers_a_repeated_or_unusual_hello_with_the_same_result():
    under_test = build_test_host(FakeAgentSdk())

    async def scenario() -> list[dict]:
        await under_test.host.handle_line(request_line(1, "sidecar.hello", HELLO_PARAMS))
        await under_test.host.handle_line(request_line(2, "sidecar.hello", HELLO_PARAMS))
        await under_test.host.handle_line(request_line(3, "sidecar.hello", {"forge_version": "", "protocol_version": 2}))
        return under_test.writer.frames

    frames = asyncio.run(scenario())

    assert frames == [
        {"jsonrpc": "2.0", "id": 1, "result": HELLO_RESULT_WITH_SDK},
        {"jsonrpc": "2.0", "id": 2, "result": HELLO_RESULT_WITH_SDK},
        {"jsonrpc": "2.0", "id": 3, "result": HELLO_RESULT_WITH_SDK},
    ]


# T37
def test_host_answers_unreadable_lines_and_keeps_serving():
    under_test = build_test_host(FakeAgentSdk())

    async def scenario() -> list[dict]:
        await under_test.host.handle_line(b"{not json")
        await under_test.host.handle_line(b"\xff\xfe")
        await under_test.host.handle_line_too_long()
        await under_test.host.handle_line(b'[{"jsonrpc":"2.0","id":1,"method":"sidecar.hello"}]')
        await under_test.host.handle_line(b'{"jsonrpc":"1.0","id":4,"method":"x"}')
        await under_test.host.handle_line(request_line(5, "sidecar.hello", HELLO_PARAMS))
        return under_test.writer.frames

    frames = asyncio.run(scenario())

    assert frames[0] == {"jsonrpc": "2.0", "id": None, "error": {"code": -32700, "message": "parse error"}}
    assert frames[1] == {"jsonrpc": "2.0", "id": None, "error": {"code": -32700, "message": "parse error"}}
    assert frames[2] == {"jsonrpc": "2.0", "id": None, "error": {"code": -32700, "message": "line too long"}}
    assert frames[3] == {"jsonrpc": "2.0", "id": None, "error": {"code": -32600, "message": "invalid request"}}
    assert frames[4] == {"jsonrpc": "2.0", "id": 4, "error": {"code": -32600, "message": "invalid request"}}
    assert frames[5] == {"jsonrpc": "2.0", "id": 5, "result": HELLO_RESULT_WITH_SDK}
    assert len(frames) == 6


# T38
def test_host_answers_the_reserved_test_method_with_capability_not_supported():
    for agent_sdk in (FakeAgentSdk(), None):
        under_test = build_test_host(agent_sdk)

        async def scenario() -> list[dict]:
            await under_test.host.handle_line(request_line(1, "sidecar.hello", HELLO_PARAMS))
            await under_test.host.handle_line(request_line(2, "test.not_a_capability", {}))
            return under_test.writer.frames

        frames = asyncio.run(scenario())

        assert frames[1] == {
            "jsonrpc": "2.0",
            "id": 2,
            "error": {"code": -32001, "message": "capability not supported: test.not_a_capability"},
        }


class SidecarHostTaskCrashError(Exception):
    """A failure no capability handler wraps in RequestFailed."""


async def sidecar_host_crashing_fork_handler(services, params: dict) -> dict:
    """An agent.fork handler that crashes inside its task."""
    raise SidecarHostTaskCrashError("secret detail that must not reach stdout")


def sidecar_host_registry_with_crashing_fork() -> list[Capability]:
    """The real registry with agent.fork swapped for a handler that crashes."""
    capabilities = []
    for capability in original_registered_capabilities():
        if capability.method == "agent.fork":
            capability = Capability("agent.fork", True, sidecar_host_crashing_fork_handler, True)
        capabilities.append(capability)
    return capabilities


# T09 (F05 review): a crash inside a capability that runs as a task is answered -32603 and the host keeps serving.
def test_host_answers_internal_error_when_a_task_capability_crashes(monkeypatch):
    monkeypatch.setattr(capabilities_module, "registered_capabilities", sidecar_host_registry_with_crashing_fork)
    under_test = build_test_host(FakeAgentSdk())

    async def scenario() -> list[dict]:
        await under_test.host.handle_line(request_line(1, "sidecar.hello", HELLO_PARAMS))
        await under_test.host.handle_line(request_line(2, "agent.fork", {"session_id": "sess-1"}))
        await under_test.writer.wait_for_response(2)
        await under_test.host.handle_line(request_line(3, "agent.abort", {"run_id": "run-unknown"}))
        return under_test.writer.frames

    frames = asyncio.run(scenario())

    assert frames[1] == {"jsonrpc": "2.0", "id": 2, "error": {"code": -32603, "message": "internal error"}}
    assert frames[2] == {"jsonrpc": "2.0", "id": 3, "result": {"aborted": False}}
    assert len(frames) == 3
    assert "SidecarHostTaskCrashError" in under_test.log.text()
    assert "Traceback" not in under_test.log.text()
    assert "secret detail" not in json.dumps(frames) + under_test.log.text()
