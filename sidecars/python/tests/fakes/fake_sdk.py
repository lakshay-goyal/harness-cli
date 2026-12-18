"""A scripted fake of the AgentSdk / AgentSession protocols (sdk_loader.py), so tests need no SDK or network.

A session runs a script. Each step is one of:
- a dict: a bridge message dict (spec section 4.7) yielded by receive_response();
- ToolCallStep: the SDK is about to call a tool, so it asks the gate hook and/or can_use_tool;
- RaiseStep: the SDK raises an exception;
- WaitForCancelStep: the SDK waits until the run task is cancelled;
- TelemetryStep: the SDK's child process sends telemetry;
- IgnoreCancelStep: the SDK ignores cancellation for a while, then ends without a result.
"""

import asyncio
from dataclasses import dataclass

from fakes.fake_telemetry import post_telemetry


class CLINotFoundError(Exception):
    """Same class name as the SDK's error, so the host's error message names it."""


class ProcessError(Exception):
    """Same class name as the SDK's error, so the host's error message names it."""


@dataclass
class ToolCallStep:
    """The SDK wants to run a tool; via is "hook", "can_use_tool" or "both"."""

    tool_use_id: str
    tool_name: str
    tool_input: dict
    via: str = "hook"


@dataclass
class CustomToolCallStep:
    """The SDK asks the gate and then invokes one in-process Forge MCP tool handler."""

    tool_name: str
    tool_input: dict


@dataclass
class RaiseStep:
    """The SDK raises error."""

    error: BaseException


@dataclass
class WaitForCancelStep:
    """The SDK waits until the run task is cancelled."""


@dataclass
class TelemetryStep:
    """The SDK's child process sends body as telemetry."""

    body: str


@dataclass
class IgnoreCancelStep:
    """The SDK swallows every cancel for seconds, then the response ends."""

    seconds: float


class FakeAgentSession:
    """One scripted SDK session; records what the host did with it."""

    def __init__(self, script: list | None = None, enter_error: BaseException | None = None) -> None:
        self.script = list(script or [])
        self.enter_error = enter_error
        self.options = None
        self.prompts: list[str] = []
        self.entered = False
        self.exited = False
        self.steps_started = 0
        self.gate_decisions: list = []
        self.was_cancelled = False

    async def __aenter__(self) -> "FakeAgentSession":
        self.entered = True
        if self.enter_error is not None:
            raise self.enter_error
        return self

    async def __aexit__(self, *exception_info) -> None:
        self.exited = True
        return None

    async def send_prompt(self, prompt: str) -> None:
        """Records the prompt the host sent."""
        self.prompts.append(prompt)

    def receive_response(self):
        """Returns an async iterator over the script's message dicts."""
        return self.run_script()

    async def run_script(self):
        """Plays the script step by step."""
        for step in self.script:
            self.steps_started += 1
            if isinstance(step, dict):
                yield step
                continue
            if isinstance(step, RaiseStep):
                raise step.error
            if isinstance(step, ToolCallStep):
                await self.ask_gate(step)
                continue
            if isinstance(step, CustomToolCallStep):
                await self.call_custom_tool(step)
                continue
            if isinstance(step, WaitForCancelStep):
                await self.wait_for_cancel()
                continue
            if isinstance(step, TelemetryStep):
                await asyncio.to_thread(post_telemetry, self.options.environment, step.body)
                continue
            if isinstance(step, IgnoreCancelStep):
                await ignore_cancel_for(step.seconds)

    async def call_custom_tool(self, step: CustomToolCallStep) -> None:
        """Asks the PreToolUse hook for the MCP tool name, then calls the registered handler when allowed."""
        mcp_name = f"mcp__forge__{step.tool_name}"
        hook_input = {"hook_event_name": "PreToolUse", "tool_name": mcp_name, "tool_input": step.tool_input}
        decision = await self.options.pre_tool_use_hook(hook_input, f"mcp_{step.tool_name}")
        self.gate_decisions.append(decision)
        if not decision.allow:
            return
        server = (self.options.mcp_servers or {}).get("forge")
        handlers = getattr(server, "tool_handlers", {})
        handler = handlers.get(step.tool_name)
        if handler is None:
            raise RuntimeError(f"no Forge MCP tool handler for {step.tool_name}")
        await handler(step.tool_input)

    async def ask_gate(self, step: ToolCallStep) -> None:
        """Calls the gate callbacks the way the SDK would before running a tool."""
        if step.via in ("hook", "both"):
            hook_input = {"hook_event_name": "PreToolUse", "tool_name": step.tool_name, "tool_input": step.tool_input}
            decision = await self.options.pre_tool_use_hook(hook_input, step.tool_use_id)
            self.gate_decisions.append(decision)
        if step.via in ("can_use_tool", "both"):
            decision = await self.options.can_use_tool(step.tool_name, step.tool_input, step.tool_use_id)
            self.gate_decisions.append(decision)

    async def wait_for_cancel(self) -> None:
        """Waits forever; remembers that the wait ended by cancellation."""
        try:
            await asyncio.Event().wait()
        except asyncio.CancelledError:
            self.was_cancelled = True
            raise


async def ignore_cancel_for(seconds: float) -> None:
    """Sleeps for seconds and swallows every cancel that arrives meanwhile."""
    loop = asyncio.get_running_loop()
    deadline = loop.time() + seconds
    while loop.time() < deadline:
        try:
            await asyncio.sleep(deadline - loop.time())
        except asyncio.CancelledError:
            continue


class FakeAgentSdk:
    """Hands out scripted sessions in order and records every call."""

    def __init__(
        self,
        sessions: list[FakeAgentSession] | None = None,
        sdk_version: str = "0.2.189",
        forked_session_id: str = "sess-2",
        fork_error: BaseException | None = None,
        sdk_module: object | None = None,
    ) -> None:
        self.sdk_version = sdk_version
        self.sdk_module = sdk_module
        self.sessions = list(sessions or [])
        self.forked_session_id = forked_session_id
        self.fork_error = fork_error
        self.opened_options: list = []
        self.opened_sessions: list[FakeAgentSession] = []
        self.fork_calls: list[tuple] = []

    @property
    def version(self) -> str:
        """The installed SDK version the host announces."""
        return self.sdk_version

    def open_session(self, options) -> FakeAgentSession:
        """Returns the next scripted session (an empty one when the script list is used up)."""
        self.opened_options.append(options)
        session = self.sessions.pop(0) if self.sessions else FakeAgentSession([])
        session.options = options
        self.opened_sessions.append(session)
        return session

    def fork_session(self, session_id: str, directory: str | None) -> str:
        """Records the call and returns the new session id, or raises fork_error."""
        self.fork_calls.append((session_id, directory))
        if self.fork_error is not None:
            raise self.fork_error
        return self.forked_session_id


class FirstVersionReadFailsAgentSdk(FakeAgentSdk):
    """An SDK whose version raises the first time it is read, so a handler crashes once."""

    def __init__(self) -> None:
        super().__init__()
        self.version_reads = 0

    @property
    def version(self) -> str:
        self.version_reads += 1
        if self.version_reads == 1:
            raise RuntimeError("version lookup broke")
        return self.sdk_version


def init_message(session_id: str = "sess-1", model: str = "claude-opus-5-5") -> dict:
    """The bridge dict of a SystemMessage init."""
    return {"type": "system", "subtype": "init", "session_id": session_id, "model": model}


def text_block(text: str) -> dict:
    """An assistant text block."""
    return {"type": "text", "text": text}


def tool_use_block(tool_use_id: str, tool_name: str, tool_input: dict) -> dict:
    """An assistant tool_use block."""
    return {"type": "tool_use", "id": tool_use_id, "name": tool_name, "input": tool_input}


def tool_result_block(tool_use_id: str, content: object, is_error: object = None) -> dict:
    """A user tool_result block."""
    return {"type": "tool_result", "tool_use_id": tool_use_id, "content": content, "is_error": is_error}


def assistant_message(message_id: object, blocks: list, input_tokens: int = 0, output_tokens: int = 0) -> dict:
    """The bridge dict of an AssistantMessage."""
    usage = {"input_tokens": input_tokens, "output_tokens": output_tokens}
    return {"type": "assistant", "message_id": message_id, "usage": usage, "content": blocks}


def user_message(blocks: list) -> dict:
    """The bridge dict of a UserMessage."""
    return {"type": "user", "content": blocks}


def result_message(
    subtype: str = "success",
    session_id: object = "sess-1",
    result: str = "Done",
    is_error: bool = False,
    input_tokens: int = 10,
    output_tokens: int = 5,
    cache_read_tokens: int = 0,
    cache_write_tokens: int = 0,
    total_cost_usd: object = 0.0001,
    structured_output: object = None,
) -> dict:
    """The bridge dict of a ResultMessage."""
    usage = {
        "input_tokens": input_tokens,
        "output_tokens": output_tokens,
        "cache_read_input_tokens": cache_read_tokens,
        "cache_creation_input_tokens": cache_write_tokens,
    }
    return {
        "type": "result",
        "subtype": subtype,
        "is_error": is_error,
        "num_turns": 1,
        "session_id": session_id,
        "total_cost_usd": total_cost_usd,
        "usage": usage,
        "result": result,
        "structured_output": structured_output,
    }


def model_call_messages(message_id: str, input_tokens: int, output_tokens: int, cache_read_tokens: object = None, cost_usd: object = None) -> list[dict]:
    """The bridge dicts of the two stream events that carry one call's usage, as OpenRouter sends them."""
    final_usage = {
        "input_tokens": input_tokens,
        "output_tokens": output_tokens,
        "cache_read_input_tokens": cache_read_tokens,
        "cache_creation_input_tokens": None,
    }
    if cost_usd is not None:
        final_usage["cost"] = cost_usd
        final_usage["is_byok"] = False
    first_usage = {"input_tokens": 0, "output_tokens": 0}
    return [
        {"type": "stream_event", "event": {"type": "message_start", "message": {"id": message_id, "usage": first_usage}}},
        {"type": "stream_event", "event": {"type": "message_delta", "usage": final_usage}},
    ]
