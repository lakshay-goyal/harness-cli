"""One agent.run from prompt to answer: stream events, ask the gate, build the result (R12–R16, R19)."""

import asyncio
import os
from dataclasses import dataclass, replace

from forge_sidecar.event_mapper import build_forge_event, to_forge_events
from forge_sidecar.host_services import ABORT_REASON_BUDGET, ABORT_REASON_SHUTDOWN, HostServices, RunHandle
from forge_sidecar.json_rpc import (
    ERROR_CODE_BUDGET_EXCEEDED,
    ERROR_CODE_RUN_ABORTED,
    ERROR_CODE_UPSTREAM_SDK,
    RpcError,
)
from forge_sidecar.options_mapper import to_query_options
from forge_sidecar.protocol_types import AgentRunParams, AgentRunResult
from forge_sidecar.result_mapper import (
    STOP_REASON_ABORTED,
    STOP_REASON_BUDGET,
    STOP_REASON_ERROR,
    RunState,
    to_agent_run_result,
)
from forge_sidecar.telemetry_receiver import start_telemetry_receiver
from forge_sidecar.tool_gate import ToolGate
from forge_sidecar.usage_tracker import UsageTracker

AGENT_EVENT_METHOD = "agent.event"
EVENT_ERROR = "error"
UPSTREAM_ERROR_CODE_NAME = "upstream_sdk_error"
MAX_ERROR_MESSAGE_CHARACTERS = 2000
NO_RESULT_MESSAGE = "SDK ended without a result"


@dataclass(frozen=True)
class RunOutcome:
    """How to answer agent.run: with result when error is None, else with error (whose data is the result)."""

    result: AgentRunResult
    error: RpcError | None


class AgentRun:
    """The pieces one run shares between its steps."""

    def __init__(self, params: AgentRunParams, services: HostServices, handle: RunHandle) -> None:
        self.params = params
        self.services = services
        self.handle = handle
        self.run_id = params["run_id"]
        self.usage_tracker = UsageTracker(params.get("token_budget"))
        self.run_state = RunState(
            model=params["model"], resume_session_id=params.get("resume_session_id", ""), usage_tracker=self.usage_tracker
        )
        # agent.abort answers with the tokens counted so far.
        handle.usage_so_far = self.usage_so_far
        self.result_message: dict | None = None

    def usage_so_far(self) -> dict | None:
        """The usage counted so far, or None before the first call to the model."""
        return self.usage_tracker.usage(self.params["model"]) if self.usage_tracker.has_calls() else None

    async def send_event(self, event_type: str, data: dict) -> None:
        """Sends one agent.event notification for this run."""
        await self.send_built_event(build_forge_event(self.run_id, event_type, data, self.services.clock))

    async def send_built_event(self, event: dict) -> None:
        """Sends an event that is already built as an agent.event notification."""
        await self.services.send_notification(AGENT_EVENT_METHOD, {"run_id": self.run_id, "event": event})


async def run_agent(params: AgentRunParams, services: HostServices, handle: RunHandle) -> RunOutcome:
    """Runs one validated agent.run and returns how to answer it; never raises an exception."""
    run = AgentRun(params, services, handle)
    # 1. Build the run's gate (Forge decides every tool call) and the SDK options that use it.
    gate = ToolGate(services, run.run_id, params["phase"], params["profile_name"], run.send_event)
    handle.deny_pending_gate_asks = gate.deny_pending
    options = to_query_options(params, gate, services.logger)
    options, fallback_notice = add_custom_tools(options, params, run)
    if fallback_notice:
        await run.send_event("assistant_text", {"text": fallback_notice, "notice": True})
    # 2. Listen for the calls the SDK makes on its own, so Forge can ask what they cost.
    telemetry_receiver = start_telemetry_receiver(os.environ, services.policy_places)
    if telemetry_receiver is not None:
        options = replace(options, environment=telemetry_receiver.environment)
        run.usage_tracker.telemetry_receiver = telemetry_receiver
    # 3. Talk to the SDK until it gives a result, the budget runs out, the run is aborted or the SDK fails.
    sdk_failure: Exception | None = None
    try:
        async with services.agent_sdk.open_session(options) as session:
            await session.send_prompt(params["prompt"])
            await read_response(run, session)
    except asyncio.CancelledError:
        # agent.abort, shutdown or end of input cancelled the task and recorded why on the handle.
        if handle.abort_reason == "":
            handle.abort_reason = ABORT_REASON_SHUTDOWN
    except Exception as error:
        sdk_failure = error
    finally:
        if telemetry_receiver is not None:
            telemetry_receiver.close()
    # 4. A raise after the result keeps the result; no result and no abort is an SDK failure.
    sdk_failure = keep_result_over_late_failure(run, sdk_failure)
    # 5. Build the result and say whether it is an answer or an error.
    run.run_state.abort_reason = handle.abort_reason
    result = to_agent_run_result(run.result_message, run.run_state)
    if sdk_failure is not None and result["stop_reason"] == STOP_REASON_ERROR:
        return await upstream_failure_outcome(run, result, sdk_failure)
    return RunOutcome(result, error_for_stop_reason(run, result))


async def read_response(run: AgentRun, session: object) -> None:
    """Reads SDK messages in order; returns early when the run goes over its token budget."""
    async for message in session.receive_response():
        over_budget = await handle_sdk_message(run, message)
        if over_budget:
            # Leaving the session's `async with` closes the SDK client (R19).
            return


async def handle_sdk_message(run: AgentRun, message: dict) -> bool:
    """Handles one SDK message; returns True when the run must stop for its token budget."""
    message_type = message.get("type")
    if run.result_message is not None:
        run.services.logger.debug("ignored a %s message after the result", message_type)
        return False
    if message_type == "result":
        run.result_message = message
        return False
    remember_init_message(run.run_state, message)
    for event in to_forge_events(message, run.run_id, run.services.clock):
        await run.send_built_event(event)
    if message_type == "assistant":
        run.usage_tracker.add_assistant_message(message)
    if message_type == "stream_event":
        run.usage_tracker.add_stream_event(message)
    if not run.usage_tracker.must_stop():
        return False
    run.handle.abort_reason = ABORT_REASON_BUDGET
    return True


def remember_init_message(run_state: RunState, message: dict) -> None:
    """Keeps the session id and model of the SDK's init message for the result."""
    if message.get("type") != "system" or message.get("subtype") != "init":
        return
    run_state.init_session_id = text_or_empty(message.get("session_id"))
    run_state.init_model = text_or_empty(message.get("model"))


def text_or_empty(value: object) -> str:
    """Returns value when it is a string, else ""."""
    return value if isinstance(value, str) else ""


def keep_result_over_late_failure(run: AgentRun, sdk_failure: Exception | None) -> Exception | None:
    """Returns the failure the run must report, if any (R15, R16)."""
    if sdk_failure is not None and run.result_message is not None:
        # The SDK already delivered the result; the raise after it does not change the answer.
        run.services.logger.debug("SDK raised %s after its result; the result is kept", type(sdk_failure).__name__)
        return None
    if sdk_failure is None and run.result_message is None and run.handle.abort_reason == "":
        return RuntimeError(NO_RESULT_MESSAGE)
    return sdk_failure


async def upstream_failure_outcome(run: AgentRun, result: AgentRunResult, sdk_failure: Exception) -> RunOutcome:
    """Emits one error event and answers -32003 with the SDK's failure (R16)."""
    message = upstream_error_message(type(sdk_failure).__name__, str(sdk_failure))
    run.services.logger.warning("run failed in the SDK: %s", type(sdk_failure).__name__)
    try:
        await run.send_event(EVENT_ERROR, {"message": message, "code": UPSTREAM_ERROR_CODE_NAME})
    except asyncio.CancelledError:
        # The run was stopped while its error event was being sent; run_agent must still answer (R20, R22, R23).
        return stopped_while_finishing_outcome(run)
    return RunOutcome(result, RpcError(ERROR_CODE_UPSTREAM_SDK, message, result))


def stopped_while_finishing_outcome(run: AgentRun) -> RunOutcome:
    """The answer of a run that was cancelled after the SDK was done: the stop reason of the abort (R14)."""
    if run.handle.abort_reason == "":
        run.handle.abort_reason = ABORT_REASON_SHUTDOWN
    run.run_state.abort_reason = run.handle.abort_reason
    result = to_agent_run_result(run.result_message, run.run_state)
    return RunOutcome(result, error_for_stop_reason(run, result))


def upstream_error_message(error_type: str, error_text: str) -> str:
    """`upstream SDK error: <type>: <message>`, cut to MAX_ERROR_MESSAGE_CHARACTERS characters."""
    return f"upstream SDK error: {error_type}: {error_text}"[:MAX_ERROR_MESSAGE_CHARACTERS]


def error_for_stop_reason(run: AgentRun, result: AgentRunResult) -> RpcError | None:
    """None for completed and max_turns; otherwise the error code of the stop reason, with the result as data (R14)."""
    stop_reason = result["stop_reason"]
    if stop_reason == STOP_REASON_ABORTED:
        return RpcError(ERROR_CODE_RUN_ABORTED, "run aborted", result)
    if stop_reason == STOP_REASON_BUDGET:
        return RpcError(ERROR_CODE_BUDGET_EXCEEDED, budget_message(run.usage_tracker), result)
    if stop_reason == STOP_REASON_ERROR:
        subtype = text_or_empty((run.result_message or {}).get("subtype"))
        return RpcError(ERROR_CODE_UPSTREAM_SDK, upstream_error_message("ResultMessage", subtype), result)
    return None


def budget_message(usage_tracker: UsageTracker) -> str:
    """`token budget exceeded: <used> > <budget>` for the host budget; the SDK's own cost budget has no numbers."""
    if usage_tracker.is_over_budget():
        return f"token budget exceeded: {usage_tracker.used_tokens()} > {usage_tracker.token_budget}"
    return "budget exceeded"


FORGE_TOOL_NAMES = ("read_page", "search_web")


def add_custom_tools(options, params: AgentRunParams, run: "AgentRun"):
    """Registers Forge's in-process read_page/search_web tools, or returns the SDK fallback notice."""
    requested = [name for name in params.get("allowed_tools", []) if name in FORGE_TOOL_NAMES]
    if not requested:
        return options, ""
    sdk_module = getattr(run.services.agent_sdk, "sdk_module", None)
    if sdk_module is None or not hasattr(sdk_module, "tool") or not hasattr(sdk_module, "create_sdk_mcp_server"):
        fallback = []
        for name in options.tools:
            if name == "read_page":
                fallback.append("WebFetch")
            elif name == "search_web":
                fallback.append("WebSearch")
            else:
                fallback.append(name)
        return replace(options, tools=fallback), "Research tools: sdk_web_fallback (SDK lacks custom tools)"
    schemas = {
        "read_page": ({"url": str, "question": str}, "Read one public page and return 3 to 5 numbered paragraphs word for word plus related heading links."),
        "search_web": ({"query": str}, "Search the web and return at most 5 results with title, link and short text, official sites first."),
    }
    tools = []
    for name in requested:
        schema, description = schemas[name]
        async def handler(args, tool_name=name):
            try:
                result = await run.services.ask_forge(
                    "tool.call", {"run_id": run.run_id, "tool_name": tool_name, "input_json": args}
                )
                text = result.get("text", "") if isinstance(result, dict) else str(result)
                is_error = bool(result.get("is_error", False)) if isinstance(result, dict) else False
                return {"content": [{"type": "text", "text": text}], "is_error": is_error}
            except Exception as error:
                return {"content": [{"type": "text", "text": str(error)}], "is_error": True}
        tools.append(sdk_module.tool(name, description, schema)(handler))
    server = sdk_module.create_sdk_mcp_server(name="forge", version="1.0.0", tools=tools)
    return replace(options, tools=[name for name in options.tools if name not in FORGE_TOOL_NAMES], mcp_servers={"forge": server}), ""
