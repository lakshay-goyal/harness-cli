"""Tests for Forge's read_page/search_web custom SDK MCP tools and the explicit SDK fallback (S10 step 4)."""

import asyncio

from fakes.fake_clock import FIXED_TIME_TEXT
from fakes.fake_core_sdk import FakeSdkModule
from fakes.fake_sdk import CustomToolCallStep, FakeAgentSdk, FakeAgentSession, result_message
from fakes.host_builder import ALLOW_ANSWER, build_test_host, build_test_services, run_params
from forge_sidecar.agent_runner import run_agent
from forge_sidecar.host_services import RunHandle

RUN_ID = "run-20261128T090000-a1b2c3"


def custom_request(allowed_tools):
    return run_params(run_id=RUN_ID, phase="research", profile_name="researcher", allowed_tools=allowed_tools)


def test_custom_tools_register_mcp_server_and_call_tool_call_payload():
    sdk = FakeAgentSdk(
        [FakeAgentSession([
            CustomToolCallStep("read_page", {"url": "https://docs.crewai.com/tokens", "question": "tokens"}),
            result_message(session_id="sess-1", result="Done", input_tokens=1, output_tokens=1, total_cost_usd=0.0001),
        ])],
        sdk_module=FakeSdkModule(),
    )
    services, forge, _ = build_test_services(
        agent_sdk=sdk,
        answers=[ALLOW_ANSWER, {"text": "1. CrewAI returns used tokens in token_usage."}],
    )

    outcome = asyncio.run(run_agent(custom_request(["read_page"]), services, RunHandle()))

    assert outcome.error is None
    assert [method for method, _ in forge.asks] == ["gate.decide_tool_call", "tool.call"]
    assert forge.asks[0][1]["tool_name"] == "mcp__forge__read_page"
    assert forge.asks[1][1] == {
        "run_id": RUN_ID,
        "tool_name": "read_page",
        "input_json": {"url": "https://docs.crewai.com/tokens", "question": "tokens"},
    }
    options = sdk.opened_options[0]
    assert options.tools == []
    assert "forge" in options.mcp_servers
    assert "read_page" in options.mcp_servers["forge"].tool_handlers
    assert sdk.opened_sessions[0].gate_decisions[0].allow is True


def test_custom_tools_fallback_uses_sdk_tools_and_records_notice():
    sdk = FakeAgentSdk([FakeAgentSession([result_message(session_id="sess-1", result="Done")])])
    services, forge, _ = build_test_services(agent_sdk=sdk)

    outcome = asyncio.run(run_agent(custom_request(["search_web", "read_page"]), services, RunHandle()))

    assert outcome.error is None
    options = sdk.opened_options[0]
    assert options.tools == ["WebSearch", "WebFetch"]
    assert options.mcp_servers is None
    notices = [event for event in forge.events() if event["type"] == "assistant_text"]
    assert any("sdk_web_fallback" in event["data"]["text"] for event in notices)


def test_host_hello_reports_custom_tools_only_when_sdk_supports_it():
    async def hello_result(agent_sdk):
        under_test = build_test_host(agent_sdk)
        await under_test.host.handle_line(
            b'{"jsonrpc":"2.0","id":1,"method":"sidecar.hello","params":{"forge_version":"dev","protocol_version":1}}'
        )
        return under_test.writer.frames[0]["result"]

    with_custom = asyncio.run(hello_result(FakeAgentSdk(sdk_module=FakeSdkModule())))
    without_custom = asyncio.run(hello_result(FakeAgentSdk()))

    assert with_custom.get("custom_tools") is True
    assert "custom_tools" not in without_custom


def test_host_tool_call_round_trip_through_forge_request():
    """The host sends tool.call and accepts Forge's answer without a gate timeout cutting it off."""
    sdk = FakeAgentSdk(
        [FakeAgentSession([
            CustomToolCallStep("read_page", {"url": "https://docs.crewai.com/tokens", "question": "tokens"}),
            result_message(session_id="sess-1", result="Done"),
        ])],
        sdk_module=FakeSdkModule(),
    )
    under_test = build_test_host(sdk, gate_timeout_seconds=0.02)

    async def scenario():
        await under_test.host.handle_line(b'{"jsonrpc":"2.0","id":1,"method":"sidecar.hello","params":{"forge_version":"dev","protocol_version":1}}')
        await under_test.host.handle_line(
            b'{"jsonrpc":"2.0","id":2,"method":"agent.run","params":{"run_id":"' + RUN_ID.encode() +
            b'","phase":"research","profile_name":"researcher","prompt":"p","model":"m","allowed_tools":["read_page"]}}'
        )
        gate = await under_test.writer.wait_for_request("gate.decide_tool_call")
        await under_test.host.handle_line(
            f'{{"jsonrpc":"2.0","id":{gate["id"]},"result":{{"allow":true,"capture":false,"rule":"allowed","reason":"ok"}}}}'.encode()
        )
        tool_call = await under_test.writer.wait_for_request("tool.call")
        await asyncio.sleep(0.06)
        await under_test.host.handle_line(
            f'{{"jsonrpc":"2.0","id":{tool_call["id"]},"result":{{"text":"1. page"}}}}'.encode()
        )
        answer = await under_test.writer.wait_for_response(2)
        return answer

    answer = asyncio.run(scenario())

    assert "error" not in answer
    assert answer["result"]["stop_reason"] == "completed"
    assert FIXED_TIME_TEXT  # fixed clock imported for parity with agent tests


def test_host_rejects_pending_tool_call_when_run_ends():
    """A pending tool.call for a finished run is rejected and its late answer dropped."""
    async def scenario():
        sdk = FakeAgentSdk([FakeAgentSession([result_message(session_id="sess-1", result="Done")])])
        under_test = build_test_host(sdk)
        await under_test.host.handle_line(b'{"jsonrpc":"2.0","id":1,"method":"sidecar.hello","params":{"forge_version":"dev","protocol_version":1}}')
        waiter = asyncio.create_task(
            under_test.host.ask_forge("tool.call", {"run_id": RUN_ID, "tool_name": "read_page", "input_json": {}})
        )
        await under_test.writer.wait_for_request("tool.call")
        under_test.host.reject_pending_answers_for_run(RUN_ID, "run ended before Forge answered")
        try:
            await asyncio.wait_for(waiter, 1)
            raise AssertionError("expected the pending tool.call to fail")
        except Exception as error:
            assert "run ended" in str(error)
        late = under_test.writer.requests_for("tool.call")[0]
        await under_test.host.handle_line(f'{{"jsonrpc":"2.0","id":{late["id"]},"result":{{"text":"late"}}}}'.encode())
        assert len(under_test.writer.frames) >= 2

    asyncio.run(scenario())
