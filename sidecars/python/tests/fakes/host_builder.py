"""Builds a SidecarHost or HostServices wired to in-memory fakes, plus small helpers to write request lines."""

import asyncio
import itertools
import json
import logging
from dataclasses import dataclass, field

from fakes.fake_clock import fixed_clock
from fakes.fake_settings import NO_POLICY
from fakes.memory_streams import MemoryFrameWriter
from forge_sidecar.host_services import GateRequestFailed, HostServices
from forge_sidecar.sdk_loader import AgentSdkLoad
from forge_sidecar.sidecar_host import SidecarHost

HELLO_PARAMS = {"forge_version": "dev", "protocol_version": 1}

ALLOW_ANSWER = {"allow": True, "capture": False, "rule": "write_allowed", "reason": "inside the write allowlist"}

# A scripted Forge answer that never arrives.
NEVER_ANSWERS = object()

logger_numbers = itertools.count(1)


class RecordingLogHandler(logging.Handler):
    """Keeps every log record so tests can read what the host logged."""

    def __init__(self) -> None:
        super().__init__(level=logging.DEBUG)
        self.records: list[logging.LogRecord] = []

    def emit(self, record: logging.LogRecord) -> None:
        self.records.append(record)

    def text(self) -> str:
        """Every message, its level and any exception text, one per line."""
        lines = []
        for record in self.records:
            line = f"{record.levelname} {record.getMessage()}"
            if record.exc_info:
                line += " " + logging.Formatter().formatException(record.exc_info)
            lines.append(line)
        return "\n".join(lines)

    def has_level(self, level: int) -> bool:
        """Reports whether anything was logged at exactly this level."""
        return any(record.levelno == level for record in self.records)


def memory_logger() -> tuple[logging.Logger, RecordingLogHandler]:
    """Returns a fresh debug-level logger that only records into memory."""
    logger = logging.getLogger(f"forge_sidecar_tests.{next(logger_numbers)}")
    logger.setLevel(logging.DEBUG)
    logger.propagate = False
    handler = RecordingLogHandler()
    logger.addHandler(handler)
    return logger, handler


@dataclass
class HostUnderTest:
    """A SidecarHost plus the fakes it writes to."""

    host: SidecarHost
    writer: MemoryFrameWriter
    log: RecordingLogHandler
    services: list[HostServices] = field(default_factory=list)


def build_test_host(
    agent_sdk=None,
    sdk_reason: str = "",
    sdk_code: str = "",
    gate_timeout_seconds: float = 2.0,
    shutdown_wait_seconds: float = 0.5,
) -> HostUnderTest:
    """Builds a SidecarHost on a MemoryFrameWriter, the fixed clock and a recording logger."""
    writer = MemoryFrameWriter()
    logger, log = memory_logger()
    created_services: list[HostServices] = []

    def services_factory(host: SidecarHost) -> HostServices:
        services = HostServices(
            agent_sdk=agent_sdk,
            clock=fixed_clock,
            logger=logger,
            ask_forge=host.ask_forge,
            send_notification=host.send_notification,
            running_runs={},
            gate_timeout_seconds=gate_timeout_seconds,
            shutdown_wait_seconds=shutdown_wait_seconds,
            policy_places=NO_POLICY,
            reject_run_requests=host.reject_pending_answers_for_run,
        )
        created_services.append(services)
        return services

    host = SidecarHost(services_factory, AgentSdkLoad(agent_sdk, sdk_reason, sdk_code), writer, logger)
    return HostUnderTest(host, writer, log, created_services)


class RecordingForge:
    """Plays Forge for code below the host: answers gate asks from a script and records notifications."""

    def __init__(self, answers: list | None = None) -> None:
        self.answers = list(answers or [])
        self.asks: list[tuple[str, dict]] = []
        self.notifications: list[tuple[str, dict]] = []

    async def ask_forge(self, method: str, params: dict) -> object:
        """Returns the next scripted answer, raises it when it is an exception, or never returns."""
        self.asks.append((method, params))
        answer = self.answers.pop(0) if self.answers else ALLOW_ANSWER
        if answer is NEVER_ANSWERS:
            await asyncio.Event().wait()
        if isinstance(answer, BaseException):
            raise answer
        return answer

    async def send_notification(self, method: str, params: dict) -> None:
        """Records the notification."""
        self.notifications.append((method, params))

    def events(self) -> list[dict]:
        """The event objects of every agent.event notification, in order."""
        return [params["event"] for method, params in self.notifications if method == "agent.event"]


def build_test_services(
    agent_sdk=None,
    answers: list | None = None,
    gate_timeout_seconds: float = 2.0,
) -> tuple[HostServices, RecordingForge, RecordingLogHandler]:
    """Builds HostServices whose ask_forge and send_notification go to a RecordingForge."""
    forge = RecordingForge(answers)
    logger, log = memory_logger()
    services = HostServices(
        agent_sdk=agent_sdk,
        clock=fixed_clock,
        logger=logger,
        ask_forge=forge.ask_forge,
        send_notification=forge.send_notification,
        running_runs={},
        gate_timeout_seconds=gate_timeout_seconds,
        shutdown_wait_seconds=0.5,
        policy_places=NO_POLICY,
    )
    return services, forge, log


def gate_error(code: int, message: str) -> GateRequestFailed:
    """The exception ask_forge raises when Forge answers the gate with an error."""
    return GateRequestFailed(code, message)


def run_params(run_id: str = "run-20261128T090000-a1b2c3", **changes) -> dict:
    """agent.run params with the five required fields; keyword arguments add or replace fields."""
    params = {
        "run_id": run_id,
        "phase": "build",
        "profile_name": "builder",
        "prompt": "Write src/nodes/draft_post/body.ts",
        "model": "claude-opus-5-5",
    }
    params.update(changes)
    return params


def request_line(request_id: object, method: str, params: dict | None = None) -> bytes:
    """One Forge request line, without the newline (the host gets lines already split)."""
    frame = {"jsonrpc": "2.0", "id": request_id, "method": method}
    if params is not None:
        frame["params"] = params
    return json.dumps(frame).encode("utf-8")


def notification_line(method: str, params: dict) -> bytes:
    """One Forge notification line."""
    return json.dumps({"jsonrpc": "2.0", "method": method, "params": params}).encode("utf-8")


def result_line(request_id: object, result: object) -> bytes:
    """One Forge response line with a result."""
    return json.dumps({"jsonrpc": "2.0", "id": request_id, "result": result}).encode("utf-8")


def error_line(request_id: object, code: int, message: str) -> bytes:
    """One Forge response line with an error."""
    frame = {"jsonrpc": "2.0", "id": request_id, "error": {"code": code, "message": message}}
    return json.dumps(frame).encode("utf-8")
