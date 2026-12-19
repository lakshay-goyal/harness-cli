"""Turns a conformance transcript's language-neutral fake_core script into a FakeAgentSdk (spec T24, S09 section 4.5)."""

from fakes.fake_sdk import (
    CustomToolCallStep,
    FakeAgentSdk,
    FakeAgentSession,
    RaiseStep,
    TelemetryStep,
    ToolCallStep,
    WaitForCancelStep,
    assistant_message,
    init_message,
    model_call_messages,
    text_block,
    tool_result_block,
    tool_use_block,
    user_message,
)
from fakes.fake_telemetry import api_request, telemetry_body

# The SDK result subtype that makes the host report each Forge stop reason (S07 section 4.1).
SUBTYPE_FOR_STOP_REASON = {
    "completed": "success",
    "max_turns": "error_max_turns",
    "budget": "error_max_budget_usd",
    "error": "error_during_execution",
    "length": "error_max_tokens",
}


class FakeSdkTool:
    """A custom tool returned by the fake SDK module's tool() decorator."""

    def __init__(self, name: str, handler) -> None:
        self.name = name
        self.handler = handler


class FakeSdkServer:
    """The in-process MCP server returned by the fake SDK module."""

    def __init__(self, name: str, tools: list[FakeSdkTool]) -> None:
        self.name = name
        self.tool_handlers = {tool.name: tool.handler for tool in tools}


class FakeSdkModule:
    """The small part of the real SDK module that Forge's custom tools use."""

    def tool(self, name: str, description: str, schema: object):
        def decorator(handler):
            return FakeSdkTool(name, handler)
        return decorator

    def create_sdk_mcp_server(self, name: str, version: str = "1.0.0", tools: list | None = None) -> FakeSdkServer:
        return FakeSdkServer(name, list(tools or []))


def fake_agent_sdk_from_fake_core(fake_core: dict) -> FakeAgentSdk:
    """Builds a FakeAgentSdk whose one session plays fake_core: model calls, telemetry, events, then tool calls, then the end."""
    script: list = []
    if "result" in fake_core:
        script.append(init_message(fake_core["result"]["session_id"], fake_core["result"]["usage"]["model"]))
    for call in fake_core.get("model_calls", []):
        script += model_call_messages(
            call["id"], call["input_tokens"], call["output_tokens"], call["cache_read_tokens"], call["cost_usd"]
        )
    if "telemetry_calls" in fake_core:
        calls = [api_request(call["request_id"], call["model"], call["query_source"]) for call in fake_core["telemetry_calls"]]
        script.append(TelemetryStep(telemetry_body(calls)))
    for index, event in enumerate(fake_core.get("events", [])):
        script.append(message_for_event(event, index))
    for tool_call in fake_core.get("tool_calls", []):
        script.append(ToolCallStep(tool_call["tool_use_id"], tool_call["tool_name"], tool_call["input"]))
    for tool_call in fake_core.get("custom_tool_calls", []):
        script.append(CustomToolCallStep(tool_call["tool_name"], tool_call.get("input", {})))
    if fake_core.get("wait_for_abort"):
        script.append(WaitForCancelStep())
    if "result" in fake_core:
        script.append(result_message_for_result(fake_core["result"]))
    if "error" in fake_core:
        script.append(RaiseStep(RuntimeError(fake_core["error"]["message"])))
    sdk_module = FakeSdkModule() if fake_core.get("custom_tools_supported") is True else None
    return FakeAgentSdk([FakeAgentSession(script)], sdk_module=sdk_module)


def message_for_event(event: dict, index: int) -> dict:
    """Returns the SDK message dict that makes the host emit this Forge event."""
    data = event["data"]
    if event["type"] == "assistant_text":
        return assistant_message(f"msg_fake_{index}", [text_block(data["text"])])
    if event["type"] == "tool_call":
        return assistant_message(f"msg_fake_{index}", [tool_use_block(data["tool_use_id"], data["tool_name"], data["input"])])
    if event["type"] == "tool_result":
        return user_message([tool_result_block(data["tool_use_id"], data["text"], data.get("is_error", False))])
    raise ValueError("fake_core event type not supported by the Python fake: " + event["type"])


def result_message_for_result(result: dict) -> dict:
    """Returns the ResultMessage dict that the host maps back to exactly this agent.run result."""
    usage = result["usage"]
    message = {
        "type": "result",
        "subtype": SUBTYPE_FOR_STOP_REASON[result["stop_reason"]],
        "is_error": result["stop_reason"] != "completed",
        "num_turns": 1,
        "session_id": result["session_id"],
        "total_cost_usd": usage["cost_usd"],
        "usage": {
            "input_tokens": usage["input_tokens"],
            "output_tokens": usage["output_tokens"],
            "cache_read_input_tokens": usage["cache_read_tokens"],
            "cache_creation_input_tokens": usage["cache_write_tokens"],
        },
        "result": result.get("final_text", ""),
        "structured_output": result.get("structured_output_json"),
    }
    if "session_models" in usage:
        message["model_usage"] = model_usage_for_session_models(usage["session_models"])
    return message


def model_usage_for_session_models(session_models: list[dict]) -> dict:
    """Turns the wire's session_models back into the SDK's model_usage."""
    model_usage = {}
    for session_model in session_models:
        totals = {
            "inputTokens": session_model["input_tokens"],
            "outputTokens": session_model["output_tokens"],
            "webSearchRequests": session_model.get("web_search_requests"),
            "cacheReadInputTokens": session_model["cache_read_tokens"],
            "cacheCreationInputTokens": session_model["cache_write_tokens"],
        }
        if session_model.get("thinking_tokens_known") is True:
            totals["thinkingTokens"] = session_model["thinking_tokens"]
        model_usage[session_model["model"]] = totals
    return model_usage
