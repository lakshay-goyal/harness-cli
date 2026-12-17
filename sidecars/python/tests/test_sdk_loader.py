"""Tests for the one SDK bridge (R12, R25, D03, D05, D21)."""

import asyncio
import pathlib
import re
import sys
import types
from dataclasses import dataclass, replace

import pytest

from fakes.host_builder import build_test_services, memory_logger, run_params
from forge_sidecar.options_mapper import to_query_options
from forge_sidecar.sdk_loader import AgentSdkLoad, ClaudeAgentSession, GateCallbacks, build_claude_agent_options, load_agent_sdk
from forge_sidecar.tool_gate import GateDecision, ToolGate

PACKAGE_FOLDER = pathlib.Path(__file__).resolve().parent.parent / "forge_sidecar"

SDK_IMPORT_PATTERN = re.compile(
    r"^\s*(from|import)\s+claude_agent_sdk\b|import_module\(\s*[\"']claude_agent_sdk",
    re.MULTILINE,
)


async def ignore_event(event_type: str, data: dict) -> None:
    """Gate events are not under test here."""
    return None


# T13
def test_sdk_bridge_builds_claude_agent_options():
    # Without the SDK installed this test is reported as SKIPPED, never as passed.
    pytest.importorskip("claude_agent_sdk")
    services, _, _ = build_test_services()
    params = run_params(allowed_tools=["Read"], max_turns=5, working_directory="/home/a/project")
    gate = ToolGate(services, params["run_id"], "build", "builder", ignore_event)
    logger, _ = memory_logger()
    load = load_agent_sdk()

    session = load.agent_sdk.open_session(to_query_options(params, gate, logger))
    options = session.client.options

    assert load.reason == ""
    assert isinstance(load.agent_sdk.version, str) and load.agent_sdk.version != ""
    assert list(options.allowed_tools) == []
    assert options.tools == ["Read"]
    assert options.permission_mode == "default"
    assert options.setting_sources == []
    assert options.include_partial_messages is True
    assert options.max_turns == 5
    assert options.cwd == "/home/a/project"
    assert options.can_use_tool is not None
    assert len(options.hooks["PreToolUse"]) == 1
    hook_matcher = options.hooks["PreToolUse"][0]
    assert hook_matcher.matcher is None
    assert hook_matcher.on_failure == "block"
    assert hook_matcher.timeout == 10
    assert len(hook_matcher.hooks) == 1


def options_settings(environment: dict | None) -> dict:
    """The settings the bridge gives to ClaudeAgentOptions, read with a stub of the SDK."""
    sdk_module = types.SimpleNamespace(HookMatcher=dict, ClaudeAgentOptions=dict)
    logger, _ = memory_logger()
    services, _, _ = build_test_services()
    gate = ToolGate(services, "run-1", "build", "builder", ignore_event)
    options = replace(to_query_options(run_params(), gate, logger), environment=environment)
    return build_claude_agent_options(options, sdk_module, GateCallbacks(options, sdk_module))


# S08-076: the telemetry variables reach the SDK's child process, and only when a receiver is running.
def test_sdk_bridge_gives_the_telemetry_environment_to_the_child_process():
    telemetry_environment = {"CLAUDE_CODE_ENABLE_TELEMETRY": "1"}

    assert options_settings(telemetry_environment)["env"] == telemetry_environment
    assert "env" not in options_settings(None)


# T41
def test_load_agent_sdk_reports_the_reason_and_is_the_only_sdk_import(monkeypatch):
    monkeypatch.setitem(sys.modules, "claude_agent_sdk", None)

    load = load_agent_sdk()

    assert isinstance(load, AgentSdkLoad)
    assert load.agent_sdk is None
    assert "claude_agent_sdk" in load.reason
    assert load.code == "sdk_not_installed"
    for source_file in sorted(PACKAGE_FOLDER.glob("*.py")):
        if source_file.name == "sdk_loader.py":
            continue
        assert SDK_IMPORT_PATTERN.search(source_file.read_text(encoding="utf-8")) is None, source_file.name


def test_load_agent_sdk_reports_sdk_incomplete_when_the_import_breaks(monkeypatch):
    import builtins

    real_import = builtins.__import__

    def broken_import(name, *args, **kwargs):
        if name == "claude_agent_sdk":
            raise ImportError("claude_agent_sdk is incomplete")
        return real_import(name, *args, **kwargs)

    monkeypatch.setattr(builtins, "__import__", broken_import)

    load = load_agent_sdk()

    assert load.agent_sdk is None
    assert load.code == "sdk_incomplete"


def test_load_agent_sdk_reports_sdk_incomplete_for_a_missing_transitive_dependency(monkeypatch):
    import builtins

    real_import = builtins.__import__

    def broken_import(name, *args, **kwargs):
        if name == "claude_agent_sdk":
            error = ModuleNotFoundError("No module named 'some_transitive_dependency'", name="some_transitive_dependency")
            raise error
        return real_import(name, *args, **kwargs)

    monkeypatch.setattr(builtins, "__import__", broken_import)

    load = load_agent_sdk()

    assert load.agent_sdk is None
    assert load.code == "sdk_incomplete"


# A stub of the claude_agent_sdk classes the bridge reads (same field names as the real SDK), so the bridge is
# tested without the SDK installed.
@dataclass
class SdkBridgeSystemMessage:
    subtype: str
    data: dict


@dataclass
class SdkBridgeAssistantMessage:
    content: list
    usage: dict | None = None
    message_id: str | None = None


@dataclass
class SdkBridgeUserMessage:
    content: object


@dataclass
class SdkBridgeResultMessage:
    subtype: str
    is_error: bool
    num_turns: int
    session_id: str
    total_cost_usd: float | None = None
    usage: dict | None = None
    result: str | None = None
    structured_output: object = None


@dataclass
class SdkBridgeTextBlock:
    text: str


@dataclass
class SdkBridgeToolUseBlock:
    id: str
    name: str
    input: dict


@dataclass
class SdkBridgeToolResultBlock:
    tool_use_id: str
    content: object
    is_error: bool | None


@dataclass
class SdkBridgeThinkingBlock:
    thinking: str
    signature: str


@dataclass
class SdkBridgeOtherBlock:
    payload: str


@dataclass
class SdkBridgeStreamEvent:
    """One event of a streamed answer."""

    event: dict


@dataclass
class SdkBridgeRateLimitEvent:
    """A message type the bridge does not convert."""

    rate_limit_info: dict


class SdkBridgeResultError(Exception):
    """Like the SDK's ResultError: a terminal error result delivered as an exception."""

    def __init__(self, subtype: str | None, session_id: str | None) -> None:
        super().__init__("result error")
        self.subtype = subtype
        self.session_id = session_id


@dataclass
class SdkBridgePermissionResultAllow:
    updated_input: dict


@dataclass
class SdkBridgePermissionResultDeny:
    message: str


SDK_BRIDGE_STUB_MODULE = types.SimpleNamespace(
    SystemMessage=SdkBridgeSystemMessage,
    AssistantMessage=SdkBridgeAssistantMessage,
    UserMessage=SdkBridgeUserMessage,
    ResultMessage=SdkBridgeResultMessage,
    StreamEvent=SdkBridgeStreamEvent,
    TextBlock=SdkBridgeTextBlock,
    ToolUseBlock=SdkBridgeToolUseBlock,
    ToolResultBlock=SdkBridgeToolResultBlock,
    ThinkingBlock=SdkBridgeThinkingBlock,
    ResultError=SdkBridgeResultError,
    PermissionResultAllow=SdkBridgePermissionResultAllow,
    PermissionResultDeny=SdkBridgePermissionResultDeny,
)

SDK_BRIDGE_RESULT = SdkBridgeResultMessage("success", False, 2, "sess-1", 0.002, {"input_tokens": 3}, "Done", {"ok": 1})
SDK_BRIDGE_RESULT_DICT = {
    "type": "result",
    "subtype": "success",
    "is_error": False,
    "num_turns": 2,
    "session_id": "sess-1",
    "total_cost_usd": 0.002,
    "usage": {"input_tokens": 3},
    "result": "Done",
    "structured_output": {"ok": 1},
}


class SdkBridgeScriptedClient:
    """Stands in for ClaudeSDKClient: receive_response() yields the script's messages and raises its exceptions."""

    def __init__(self, script: list) -> None:
        self.script = script
        self.calls: list = []

    async def connect(self) -> None:
        self.calls.append("connect")

    async def disconnect(self) -> None:
        self.calls.append("disconnect")

    async def query(self, prompt: str) -> None:
        self.calls.append(("query", prompt))

    async def receive_response(self):
        for step in self.script:
            if isinstance(step, BaseException):
                raise step
            yield step


class SdkBridgeScriptedGate:
    """Stands in for QueryOptions' gate callbacks: returns one decision and records each call."""

    def __init__(self, decision: GateDecision) -> None:
        self.decision = decision
        self.calls: list = []

    async def pre_tool_use_hook(self, hook_input: dict, tool_use_id: str | None) -> GateDecision:
        self.calls.append(("hook", hook_input["tool_name"], tool_use_id))
        return self.decision

    async def can_use_tool(self, tool_name: str, tool_input: dict, tool_use_id: str) -> GateDecision:
        self.calls.append(("can_use_tool", tool_name, tool_use_id))
        return self.decision


async def sdk_bridge_read_session(script: list) -> tuple[list[dict], list]:
    """Opens a ClaudeAgentSession on a scripted client, sends a prompt and returns the dicts read and the client calls."""
    client = SdkBridgeScriptedClient(script)
    messages = []
    async with ClaudeAgentSession(client, SDK_BRIDGE_STUB_MODULE) as session:
        await session.send_prompt("Write it")
        async for message in session.receive_response():
            messages.append(message)
    return messages, client.calls


def sdk_bridge_assistant_message() -> SdkBridgeAssistantMessage:
    """An assistant message with a text, a tool_use, a thinking and an unknown block."""
    return SdkBridgeAssistantMessage(
        [
            SdkBridgeTextBlock("Reading."),
            SdkBridgeToolUseBlock("toolu_1", "Read", {"file_path": "a"}),
            SdkBridgeThinkingBlock("hmm", "sig"),
            SdkBridgeOtherBlock("x"),
        ],
        {"input_tokens": 10, "output_tokens": 5},
        "msg_1",
    )


# F02 (review): section 4.7 message shapes
def test_sdk_bridge_turns_sdk_messages_into_dicts_and_skips_other_types():
    script = [
        SdkBridgeSystemMessage("init", {"session_id": "sess-1", "model": "claude-opus-5-5", "tools": []}),
        SdkBridgeSystemMessage("compact_boundary", {"session_id": "sess-1"}),
        sdk_bridge_assistant_message(),
        SdkBridgeUserMessage([SdkBridgeToolResultBlock("toolu_1", "body", None)]),
        SdkBridgeUserMessage("plain text from the user"),
        SdkBridgeStreamEvent({"type": "message_delta"}),
        SdkBridgeRateLimitEvent({}),
        SDK_BRIDGE_RESULT,
    ]

    messages, calls = asyncio.run(sdk_bridge_read_session(script))

    assert messages == [
        {"type": "system", "subtype": "init", "session_id": "sess-1", "model": "claude-opus-5-5"},
        {
            "type": "assistant",
            "message_id": "msg_1",
            "usage": {"input_tokens": 10, "output_tokens": 5},
            "content": [
                {"type": "text", "text": "Reading."},
                {"type": "tool_use", "id": "toolu_1", "name": "Read", "input": {"file_path": "a"}},
                {"type": "thinking"},
                {"type": "SdkBridgeOtherBlock"},
            ],
        },
        {"type": "user", "content": [{"type": "tool_result", "tool_use_id": "toolu_1", "content": "body", "is_error": None}]},
        {"type": "user", "content": []},
        {"type": "stream_event", "event": {"type": "message_delta"}},
        SDK_BRIDGE_RESULT_DICT,
    ]
    assert calls == ["connect", ("query", "Write it"), "disconnect"]


# 012 slice 1, T4: the per-model session totals reach the result mapper
def test_sdk_bridge_keeps_the_model_usage_of_the_result():
    result = SdkBridgeResultMessage("success", False, 2, "sess-1", 0.002, {"input_tokens": 3}, "Done", None)
    result.model_usage = {"claude-opus-5-5": {"inputTokens": 3}}

    messages, _ = asyncio.run(sdk_bridge_read_session([result]))

    assert messages[0]["model_usage"] == {"claude-opus-5-5": {"inputTokens": 3}}


# F02 (review): R15 in the bridge
@pytest.mark.parametrize(
    "case_name, result_error, expected_result",
    [
        ("max turns", SdkBridgeResultError("error_max_turns", "sess-1"),
         {"type": "result", "subtype": "error_max_turns", "is_error": True, "session_id": "sess-1"}),
        ("no subtype and no session", SdkBridgeResultError(None, None),
         {"type": "result", "subtype": "error_during_execution", "is_error": True, "session_id": ""}),
    ],
)
def test_sdk_bridge_turns_a_result_error_before_any_result_into_a_result_dict(case_name, result_error, expected_result):
    script = [SdkBridgeSystemMessage("init", {"session_id": "sess-1", "model": "m"}), result_error]

    messages, calls = asyncio.run(sdk_bridge_read_session(script))

    assert messages[-1] == expected_result, case_name
    assert len(messages) == 2, case_name
    assert calls[-1] == "disconnect", case_name


# F02 (review): R15/R16 in the bridge
@pytest.mark.parametrize(
    "case_name, script, expected_error",
    [
        ("result error after a result", [SDK_BRIDGE_RESULT, SdkBridgeResultError("error_max_turns", "sess-1")],
         SdkBridgeResultError),
        ("other error before a result", [SdkBridgeSystemMessage("init", {}), ValueError("bad frame")], ValueError),
    ],
)
def test_sdk_bridge_reraises_every_other_sdk_error(case_name, script, expected_error):
    with pytest.raises(expected_error):
        asyncio.run(sdk_bridge_read_session(script))


# F02 (review): R17 and the section 4.3 callback shapes
@pytest.mark.parametrize(
    "decision, expected_permission, expected_result",
    [
        (GateDecision(True, False, "write_allowed", "inside the write allowlist"), "allow",
         SdkBridgePermissionResultAllow(updated_input={"file_path": "a"})),
        (GateDecision(False, False, "sidecar_fail_closed", "gate timeout after 5s"), "deny",
         SdkBridgePermissionResultDeny(message="gate timeout after 5s")),
    ],
)
def test_sdk_bridge_gate_callbacks_answer_with_the_gate_decision(decision, expected_permission, expected_result):
    gate = SdkBridgeScriptedGate(decision)
    callbacks = GateCallbacks(gate, SDK_BRIDGE_STUB_MODULE)
    hook_input = {"hook_event_name": "PreToolUse", "tool_name": "Write", "tool_input": {"file_path": "a"}}

    async def scenario() -> tuple[dict, object, object]:
        hook_output = await callbacks.pre_tool_use(hook_input, "toolu_1", None)
        with_id = await callbacks.can_use_tool("Write", {"file_path": "a"}, types.SimpleNamespace(tool_use_id="toolu_2"))
        without_id = await callbacks.can_use_tool("Write", {"file_path": "a"}, types.SimpleNamespace())
        return hook_output, with_id, without_id

    hook_output, with_id, without_id = asyncio.run(scenario())

    assert hook_output == {
        "hookSpecificOutput": {
            "hookEventName": "PreToolUse",
            "permissionDecision": expected_permission,
            "permissionDecisionReason": decision.reason,
        }
    }
    assert with_id == expected_result
    assert without_id == expected_result
    assert gate.calls == [("hook", "Write", "toolu_1"), ("can_use_tool", "Write", "toolu_2"), ("can_use_tool", "Write", "")]


def test_thinking_token_limit_uses_real_sdk_fields_and_cli_keys():
    """The pinned SDK accepts only declared options, and its CLI reads budget_tokens."""
    pytest.importorskip("claude_agent_sdk")
    import dataclasses
    import claude_agent_sdk
    from claude_agent_sdk.types import ClaudeAgentOptions
    from claude_agent_sdk._internal.transport.subprocess_cli import SubprocessCLITransport

    services, _, _ = build_test_services(answers=[])
    gate = ToolGate(services, run_params()["run_id"], "build", "builder", ignore_event)
    logger, _ = memory_logger()
    options = to_query_options(run_params(thinking_level="high", thinking_token_limit=4000), gate, logger)
    callbacks = GateCallbacks(options, claude_agent_sdk)
    built = build_claude_agent_options(options, claude_agent_sdk, callbacks)
    declared = {field.name for field in dataclasses.fields(ClaudeAgentOptions)}
    assert set(built.__dict__) <= declared
    assert "max_tokens" not in built.__dict__
    assert built.thinking == {"type": "enabled", "budget_tokens": 4000}
    transport = SubprocessCLITransport(prompt="hi", options=replace(built, cli_path="/bin/true"))
    command = transport._build_command()
    assert "--max-thinking-tokens" in command and "4000" in command
    assert "--max-tokens" not in command
