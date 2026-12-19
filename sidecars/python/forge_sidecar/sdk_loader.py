"""The one bridge to the Claude Agent SDK (R12, R25, D21).

This is the only file that imports claude_agent_sdk, once at start-up. Everything else talks to the SDK through the
AgentSdk / AgentSession protocols below and sees plain message dicts (sdk_types.py), so tests use a fake SDK and the
host still starts when the SDK is not installed (it then announces no agent capabilities).
"""

from __future__ import annotations

import importlib.metadata
from collections.abc import AsyncIterator
from dataclasses import dataclass
from types import ModuleType
from typing import Protocol

from forge_sidecar.options_mapper import QueryOptions

SDK_DISTRIBUTION_NAME = "claude-agent-sdk"
# The SDK waits this many seconds for the gate hook before it blocks the tool (D03).
GATE_HOOK_TIMEOUT_SECONDS = 10


class AgentSession(Protocol):
    """One SDK conversation: open it with `async with`, send the prompt, read the response."""

    async def __aenter__(self) -> "AgentSession": ...
    async def __aexit__(self, *exception_info) -> None: ...
    async def send_prompt(self, prompt: str) -> None: ...
    def receive_response(self) -> AsyncIterator[dict]: ...


class AgentSdk(Protocol):
    """The SDK as the host uses it."""

    version: str

    def open_session(self, options: QueryOptions) -> AgentSession: ...
    def fork_session(self, session_id: str, directory: str | None) -> str: ...


@dataclass(frozen=True)
class AgentSdkLoad:
    """The outcome of loading the SDK: the SDK, or None, the reason and the code it could not load."""

    agent_sdk: AgentSdk | None
    reason: str
    code: str = ""


def load_agent_sdk() -> AgentSdkLoad:
    """Imports claude_agent_sdk; when that fails, returns no SDK, the reason and the code (R25)."""
    try:
        import claude_agent_sdk
    except ModuleNotFoundError as error:
        code = "sdk_not_installed" if error.name == "claude_agent_sdk" else "sdk_incomplete"
        return AgentSdkLoad(None, f"{type(error).__name__}: {error}", code)
    except Exception as error:  # an SDK that fails to import for any reason means "no SDK"
        return AgentSdkLoad(None, f"{type(error).__name__}: {error}", "sdk_incomplete")
    return AgentSdkLoad(ClaudeAgentSdk(claude_agent_sdk, installed_sdk_version()), "")


def installed_sdk_version() -> str:
    """The installed claude-agent-sdk version, or "" when the package metadata is missing."""
    try:
        return importlib.metadata.version(SDK_DISTRIBUTION_NAME)
    except importlib.metadata.PackageNotFoundError:
        return ""


class ClaudeAgentSdk:
    """The real SDK behind the AgentSdk protocol."""

    def __init__(self, sdk_module: ModuleType, version: str) -> None:
        self.sdk_module = sdk_module
        self.version = version

    def open_session(self, options: QueryOptions) -> "ClaudeAgentSession":
        """Builds a ClaudeSDKClient with exactly the option mapping of spec section 4.6."""
        callbacks = GateCallbacks(options, self.sdk_module)
        client = self.sdk_module.ClaudeSDKClient(options=build_claude_agent_options(options, self.sdk_module, callbacks))
        return ClaudeAgentSession(client, self.sdk_module)

    def fork_session(self, session_id: str, directory: str | None) -> str:
        """Forks a saved session into a new one and returns the new session id."""
        return self.sdk_module.fork_session(session_id, directory=directory).session_id


def build_claude_agent_options(options: QueryOptions, sdk_module: ModuleType, callbacks: "GateCallbacks") -> object:
    """Builds ClaudeAgentOptions: never allowed_tools, permission_mode "default", no settings files (D02, D05)."""
    gate_hook = sdk_module.HookMatcher(
        matcher=None, hooks=[callbacks.pre_tool_use], timeout=GATE_HOOK_TIMEOUT_SECONDS, on_failure="block"
    )
    settings: dict = {
        "tools": list(options.tools),
        "model": options.model,
        "permission_mode": "default",
        "setting_sources": [],
        "can_use_tool": callbacks.can_use_tool,
        "hooks": {"PreToolUse": [gate_hook]},
        "stderr": options.on_sdk_stderr,
        # Only the stream events have the final tokens of each call and the cost OpenRouter names.
        "include_partial_messages": True,
    }
    if options.system_prompt is not None:
        settings["system_prompt"] = options.system_prompt
    if options.max_turns is not None:
        settings["max_turns"] = options.max_turns
    if options.output_schema is not None:
        settings["output_format"] = {"type": "json_schema", "schema": options.output_schema}
    if options.resume is not None:
        settings["resume"] = options.resume
    if options.cwd is not None:
        settings["cwd"] = options.cwd
    if options.thinking is not None:
        settings["thinking"] = options.thinking
    if options.effort is not None:
        settings["effort"] = options.effort
    if options.environment is not None:
        settings["env"] = options.environment
    if options.mcp_servers is not None:
        settings["mcp_servers"] = options.mcp_servers
    return sdk_module.ClaudeAgentOptions(**settings)


class GateCallbacks:
    """Wraps the gate for the SDK: a PreToolUse hook and a can_use_tool back-stop (D03)."""

    def __init__(self, options: QueryOptions, sdk_module: ModuleType) -> None:
        self.options = options
        self.sdk_module = sdk_module

    async def pre_tool_use(self, hook_input: dict, tool_use_id: str | None, context: object) -> dict:
        """The PreToolUse hook: answers allow or deny with the gate's reason."""
        decision = await self.options.pre_tool_use_hook(hook_input, tool_use_id)
        permission = "allow" if decision.allow else "deny"
        return {
            "hookSpecificOutput": {
                "hookEventName": "PreToolUse",
                "permissionDecision": permission,
                "permissionDecisionReason": decision.reason,
            }
        }

    async def can_use_tool(self, tool_name: str, tool_input: dict, context: object) -> object:
        """The can_use_tool back-stop: the same gate decision as a PermissionResult."""
        tool_use_id = getattr(context, "tool_use_id", None) or ""
        decision = await self.options.can_use_tool(tool_name, tool_input, tool_use_id)
        if decision.allow:
            return self.sdk_module.PermissionResultAllow(updated_input=tool_input)
        return self.sdk_module.PermissionResultDeny(message=decision.reason)


class ClaudeAgentSession:
    """One ClaudeSDKClient behind the AgentSession protocol; yields plain message dicts."""

    def __init__(self, client: object, sdk_module: ModuleType) -> None:
        self.client = client
        self.sdk_module = sdk_module

    async def __aenter__(self) -> "ClaudeAgentSession":
        await self.client.connect()
        return self

    async def __aexit__(self, *exception_info) -> None:
        await self.client.disconnect()

    async def send_prompt(self, prompt: str) -> None:
        """Sends the run's one prompt."""
        await self.client.query(prompt)

    async def receive_response(self) -> AsyncIterator[dict]:
        """Yields each SDK message as a dict; a ResultError raised before any result becomes a result dict (R15)."""
        result_seen = False
        try:
            async for message in self.client.receive_response():
                message_dict = to_message_dict(message, self.sdk_module)
                if message_dict is None:
                    continue
                result_seen = result_seen or message_dict["type"] == "result"
                yield message_dict
        except Exception as error:
            if result_seen or not is_result_error(error, self.sdk_module):
                raise
            yield result_error_dict(error)


def is_result_error(error: Exception, sdk_module: ModuleType) -> bool:
    """Reports whether error is the SDK's ResultError (a result delivered as an exception)."""
    result_error_class = getattr(sdk_module, "ResultError", None)
    return result_error_class is not None and isinstance(error, result_error_class)


def result_error_dict(error: Exception) -> dict:
    """The result dict of a ResultError: its subtype and session id, marked as an error."""
    return {
        "type": "result",
        "subtype": getattr(error, "subtype", None) or "error_during_execution",
        "is_error": True,
        "session_id": getattr(error, "session_id", "") or "",
    }


def to_message_dict(message: object, sdk_module: ModuleType) -> dict | None:
    """Turns one SDK message object into its dict (spec section 4.7), or None for message types the host skips."""
    if isinstance(message, sdk_module.SystemMessage):
        return system_message_dict(message)
    if isinstance(message, sdk_module.AssistantMessage):
        return {
            "type": "assistant",
            "message_id": getattr(message, "message_id", None),
            "usage": getattr(message, "usage", None),
            "content": [content_block_dict(block, sdk_module) for block in message.content],
        }
    if isinstance(message, sdk_module.UserMessage):
        content = message.content
        if isinstance(content, str):
            return {"type": "user", "content": []}
        return {"type": "user", "content": [content_block_dict(block, sdk_module) for block in content]}
    if isinstance(message, sdk_module.ResultMessage):
        return result_message_dict(message)
    if isinstance(message, sdk_module.StreamEvent):
        return {"type": "stream_event", "event": message.event}
    return None


def system_message_dict(message: object) -> dict | None:
    """The init system message carries the session id and model; other system messages are skipped."""
    if getattr(message, "subtype", "") != "init":
        return None
    data = getattr(message, "data", None) or {}
    return {"type": "system", "subtype": "init", "session_id": data.get("session_id", ""), "model": data.get("model", "")}


def result_message_dict(message: object) -> dict:
    """The fields of a ResultMessage the result mapper reads. An older SDK has no model_usage, so then the key is absent."""
    message_fields = {
        "type": "result",
        "subtype": message.subtype,
        "is_error": message.is_error,
        "num_turns": message.num_turns,
        "session_id": message.session_id,
        "total_cost_usd": getattr(message, "total_cost_usd", None),
        "usage": getattr(message, "usage", None),
        "result": getattr(message, "result", None),
        "structured_output": getattr(message, "structured_output", None),
    }
    if getattr(message, "model_usage", None) is not None:
        message_fields["model_usage"] = message.model_usage
    return message_fields


def content_block_dict(block: object, sdk_module: ModuleType) -> dict:
    """Turns one content block into its dict; unknown blocks keep only a type name."""
    if isinstance(block, sdk_module.TextBlock):
        return {"type": "text", "text": block.text}
    if isinstance(block, sdk_module.ToolUseBlock):
        return {"type": "tool_use", "id": block.id, "name": block.name, "input": block.input}
    if isinstance(block, sdk_module.ToolResultBlock):
        return {"type": "tool_result", "tool_use_id": block.tool_use_id, "content": block.content, "is_error": block.is_error}
    if isinstance(block, sdk_module.ThinkingBlock):
        return {"type": "thinking"}
    return {"type": type(block).__name__}
