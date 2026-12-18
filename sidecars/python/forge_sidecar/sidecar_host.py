"""SidecarHost: answers Forge's lines, runs capabilities, sends requests to Forge and shuts down cleanly.

main.py feeds it one stdin line at a time. Order of dispatch (spec section 4.5): sidecar.hello and sidecar.shutdown
are built in, then the announced registry entries, then -32001 for protocol methods the host does not announce,
then -32601.
"""

import asyncio
import logging
from collections.abc import Awaitable, Callable

from forge_sidecar.capabilities import PROTOCOL_METHODS, Capability, announced_methods, find_announced_capability
from forge_sidecar.host_services import (
    ABORT_REASON_SHUTDOWN,
    GATE_DENY_SHUTTING_DOWN,
    GateRequestFailed,
    HostServices,
    request_run_abort,
)
from forge_sidecar.json_rpc import (
    ERROR_CODE_CAPABILITY_NOT_SUPPORTED,
    ERROR_CODE_INTERNAL,
    ERROR_CODE_INVALID_REQUEST,
    ERROR_CODE_METHOD_NOT_FOUND,
    ERROR_CODE_PARSE,
    FRAME_KIND_INVALID,
    FRAME_KIND_REQUEST,
    FRAME_KIND_RESPONSE,
    PARSE_ERROR_MESSAGE,
    IncomingFrame,
    RequestFailed,
    RpcError,
    error_frame,
    notification_frame,
    parse_frame,
    request_frame,
    result_frame,
)
from forge_sidecar.line_transport import FrameWriter
from forge_sidecar.request_validation import validate_hello_params
from forge_sidecar.sdk_loader import AgentSdkLoad

PROTOCOL_VERSION = 1
HOST_LANGUAGE = "python"
HELLO_METHOD = "sidecar.hello"
SHUTDOWN_METHOD = "sidecar.shutdown"
# The reserved method no host ever announces; every host answers it with -32001 (protocol README section 1).
RESERVED_TEST_METHOD = "test.not_a_capability"
EXIT_CODE_OK = 0

HELLO_FIRST_ERROR = RpcError(ERROR_CODE_INVALID_REQUEST, "sidecar.hello must be first")
INTERNAL_ERROR = RpcError(ERROR_CODE_INTERNAL, "internal error")
LINE_TOO_LONG_ERROR = RpcError(ERROR_CODE_PARSE, "line too long")
PARSE_ERROR = RpcError(ERROR_CODE_PARSE, PARSE_ERROR_MESSAGE)
OUTPUT_GONE_ERRORS = (BrokenPipeError, ConnectionResetError)


class SidecarHost:
    """The protocol host: one instance per process."""

    def __init__(
        self,
        services_factory: Callable[["SidecarHost"], HostServices],
        sdk_load: AgentSdkLoad,
        writer: FrameWriter,
        logger: logging.Logger,
    ) -> None:
        self.sdk_load = sdk_load
        self.writer = writer
        self.logger = logger
        self.hello_answered = False
        self.stopping = False
        self.output_gone = False
        self.next_request_id = 1
        self.waiting_answers: dict[int, asyncio.Future] = {}
        self.waiting_run_ids: dict[int, str] = {}
        self.request_tasks: set[asyncio.Task] = set()
        # Called when stdout is gone or a signal comes, so main() stops waiting for stdin (R23); main sets it.
        self.on_stop: Callable[[], None] | None = None
        self.services = services_factory(self)

    async def handle_line(self, line: bytes) -> None:
        """Handles one line from Forge: a request, a notification or an answer to a host request."""
        # 1. After shutdown, end of input or a lost stdout, nothing more is read.
        if self.stopping:
            return
        # 2. Decode and parse the line; a line that cannot be read is answered with an error.
        try:
            text = line.decode("utf-8")
        except UnicodeDecodeError:
            await self.send_frame(error_frame(None, PARSE_ERROR))
            return
        frame = parse_frame(text)
        # 3. Hand the frame to the code for its kind.
        if frame.kind == FRAME_KIND_INVALID:
            await self.send_frame(error_frame(frame.request_id, frame.error))
            return
        if frame.kind == FRAME_KIND_RESPONSE:
            self.route_answer(frame)
            return
        if frame.kind == FRAME_KIND_REQUEST:
            await self.answer_request(frame.request_id, frame.method, frame.params or {})
            return
        # Notifications from Forge are never answered (R08).
        self.logger.debug("ignored a notification from Forge")

    async def handle_line_too_long(self) -> None:
        """Answers a stdin line over 8 MiB; the host keeps serving (R04)."""
        if self.stopping:
            return
        await self.send_frame(error_frame(None, LINE_TOO_LONG_ERROR))

    async def handle_end(self) -> int:
        """Stops at end of input, a signal or a lost stdout: aborts every run and waits briefly for its answer (R23)."""
        self.stopping = True
        self.abort_every_run()
        await self.wait_for_request_tasks()
        return EXIT_CODE_OK

    def wants_to_stop(self) -> bool:
        """Reports whether the host stopped reading (shutdown answered, or stdout gone)."""
        return self.stopping

    async def answer_request(self, request_id: str | int, method: str, params: dict) -> None:
        """Dispatches one request; an unexpected crash is answered -32603 and the host keeps serving (R09)."""
        try:
            await self.dispatch_request(request_id, method, params)
        except Exception as error:
            self.logger.error("handling %s failed: %s", method, type(error).__name__)
            await self.send_frame(error_frame(request_id, INTERNAL_ERROR))

    async def dispatch_request(self, request_id: str | int, method: str, params: dict) -> None:
        """Finds who answers method: hello, the hello-first rule, shutdown, the registry, or an error (section 4.5)."""
        if method == HELLO_METHOD:
            await self.answer_hello(request_id, params)
            return
        if not self.hello_answered:
            await self.send_frame(error_frame(request_id, HELLO_FIRST_ERROR))
            return
        if method == SHUTDOWN_METHOD:
            await self.shut_down(request_id)
            return
        capability = find_announced_capability(method, self.agent_sdk_loaded())
        if capability is not None:
            await self.start_capability(request_id, capability, params)
            return
        if method in PROTOCOL_METHODS or method == RESERVED_TEST_METHOD:
            error = RpcError(ERROR_CODE_CAPABILITY_NOT_SUPPORTED, f"capability not supported: {method}")
        else:
            error = RpcError(ERROR_CODE_METHOD_NOT_FOUND, f"method not found: {method}")
        await self.send_frame(error_frame(request_id, error))

    async def answer_hello(self, request_id: str | int, params: dict) -> None:
        """Answers sidecar.hello with the protocol version, language, SDK version and capabilities (R07)."""
        validation_error = validate_hello_params(params)
        if validation_error is not None:
            await self.send_frame(error_frame(request_id, validation_error))
            return
        agent_sdk = self.sdk_load.agent_sdk
        hello_result = {
            "protocol_version": PROTOCOL_VERSION,
            "language": HOST_LANGUAGE,
            "sdk_version": agent_sdk.version if agent_sdk is not None else "",
            "capabilities": announced_methods(self.agent_sdk_loaded()),
        }
        sdk_module = getattr(agent_sdk, "sdk_module", None)
        if sdk_module is not None and hasattr(sdk_module, "tool") and hasattr(sdk_module, "create_sdk_mcp_server"):
            hello_result["custom_tools"] = True
        if agent_sdk is None:
            hello_result["unavailable"] = {"code": self.sdk_load.code or "sdk_not_installed"}
        self.hello_answered = True
        await self.send_frame(result_frame(request_id, hello_result))

    async def start_capability(self, request_id: str | int, capability: Capability, params: dict) -> None:
        """Runs a capability inline, or as its own task so the host keeps reading (D15)."""
        if not capability.runs_as_task:
            await self.run_capability(request_id, capability, params)
            return
        task = asyncio.create_task(self.run_capability(request_id, capability, params))
        self.request_tasks.add(task)
        task.add_done_callback(self.request_tasks.discard)
        # Let the task start now: it registers its run before the next line (an agent.abort) is read.
        await asyncio.sleep(0)

    async def run_capability(self, request_id: str | int, capability: Capability, params: dict) -> None:
        """Calls the capability's handler and answers with its result or its error."""
        try:
            result = await capability.handler(self.services, params)
        except RequestFailed as failure:
            await self.send_frame(error_frame(request_id, failure.error))
            return
        except Exception as error:
            self.logger.error("handling %s failed: %s", capability.method, type(error).__name__)
            await self.send_frame(error_frame(request_id, INTERNAL_ERROR))
            return
        await self.send_frame(result_frame(request_id, result))

    async def shut_down(self, request_id: str | int) -> None:
        """Answers sidecar.shutdown after aborting every run and waiting at most shutdown_wait_seconds (R22)."""
        self.abort_every_run()
        await self.wait_for_request_tasks()
        await self.send_frame(result_frame(request_id, {}))
        self.stopping = True

    def abort_every_run(self) -> None:
        """Stops every running run and denies its pending gate asks."""
        for handle in list(self.services.running_runs.values()):
            request_run_abort(handle, ABORT_REASON_SHUTDOWN, GATE_DENY_SHUTTING_DOWN)

    async def wait_for_request_tasks(self) -> None:
        """Waits at most shutdown_wait_seconds for the running tasks to send their answers."""
        if not self.request_tasks:
            return
        await asyncio.wait(list(self.request_tasks), timeout=self.services.shutdown_wait_seconds)

    async def ask_forge(self, method: str, params: dict) -> object:
        """Sends a request to Forge and waits for its answer; raises GateRequestFailed on an error answer."""
        if self.stopping:
            raise GateRequestFailed(ERROR_CODE_INTERNAL, GATE_DENY_SHUTTING_DOWN)
        request_id = self.next_request_id
        self.next_request_id += 1
        answer = asyncio.get_running_loop().create_future()
        self.waiting_answers[request_id] = answer
        run_id = params.get("run_id")
        if isinstance(run_id, str) and run_id:
            self.waiting_run_ids[request_id] = run_id
        try:
            await self.send_frame(request_frame(request_id, method, params))
            return await answer
        finally:
            # Once nobody waits, a late answer with this id is dropped (R28).
            self.waiting_answers.pop(request_id, None)
            self.waiting_run_ids.pop(request_id, None)

    async def send_notification(self, method: str, params: dict) -> None:
        """Sends a notification to Forge."""
        await self.send_frame(notification_frame(method, params))

    def route_answer(self, frame: IncomingFrame) -> None:
        """Gives Forge's answer to the request waiting for it; an answer nobody waits for is dropped (R28)."""
        answer = self.waiting_answers.pop(frame.request_id, None)
        if answer is None or answer.done():
            self.logger.debug("dropped an answer to unknown request id %r", frame.request_id)
            return
        if frame.error is not None:
            answer.set_exception(GateRequestFailed(frame.error.code, frame.error.message))
            return
        answer.set_result(frame.result)

    async def send_frame(self, frame: dict) -> None:
        """Writes one frame; when stdout's reader is gone, the host stops and aborts every run (R23)."""
        if self.output_gone:
            return
        try:
            await self.writer.send(frame)
        except OUTPUT_GONE_ERRORS as error:
            self.logger.warning("stdout reader is gone (%s); stopping", type(error).__name__)
            self.output_gone = True
            self.stopping = True
            self.abort_every_run()
            self.fail_waiting_answers()
            if self.on_stop is not None:
                self.on_stop()

    def reject_pending_answers_for_run(self, run_id: str, message: str = "run ended before Forge answered") -> None:
        """Rejects every pending request of a finished run, so a late answer is dropped and no waiter hangs."""
        for request_id, answer in list(self.waiting_answers.items()):
            if self.waiting_run_ids.get(request_id) != run_id:
                continue
            if not answer.done():
                answer.set_exception(GateRequestFailed(ERROR_CODE_INTERNAL, message))

    def fail_waiting_answers(self) -> None:
        """Ends every wait for a Forge answer: no answer can come once stdout is gone."""
        for answer in self.waiting_answers.values():
            if not answer.done():
                answer.set_exception(GateRequestFailed(ERROR_CODE_INTERNAL, GATE_DENY_SHUTTING_DOWN))

    def agent_sdk_loaded(self) -> bool:
        """Reports whether the Claude Agent SDK loaded at start-up."""
        return self.sdk_load.agent_sdk is not None
