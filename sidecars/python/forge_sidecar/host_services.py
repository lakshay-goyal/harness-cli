"""What every capability handler gets from the host: the SDK, the clock, the logger and the ways to talk to Forge."""

from __future__ import annotations

import asyncio
import logging
from collections.abc import Awaitable, Callable
from dataclasses import dataclass, field
from datetime import datetime
from typing import TYPE_CHECKING

from forge_sidecar.telemetry_settings import PolicyPlaces, policy_places_of_system

if TYPE_CHECKING:
    # Only for type hints: importing sdk_loader at run time would make an import cycle.
    from forge_sidecar.sdk_loader import AgentSdk

# Why a run was stopped from outside (RunHandle.abort_reason).
ABORT_REASON_ABORTED = "aborted"
ABORT_REASON_SHUTDOWN = "shutdown"
ABORT_REASON_BUDGET = "budget"

# The reasons a pending gate ask is denied when its run stops.
GATE_DENY_RUN_ABORTED = "run aborted"
GATE_DENY_SHUTTING_DOWN = "sidecar shutting down"


class GateRequestFailed(Exception):
    """Raised by ask_forge when Forge answers a host request with an error."""

    def __init__(self, code: int, message: str) -> None:
        super().__init__(f"{code}: {message}")
        self.code = code
        self.message = message


@dataclass
class RunHandle:
    """One running agent.run: its task, why it was stopped ("" while it runs normally), how to deny its gate asks and
    how to read the usage counted so far (None before the first call to the model)."""

    task: asyncio.Task | None = None
    abort_reason: str = ""
    deny_pending_gate_asks: Callable[[str], None] | None = None
    usage_so_far: Callable[[], dict | None] | None = None


@dataclass
class HostServices:
    """The host's shared pieces, passed to every capability handler."""

    agent_sdk: AgentSdk | None
    clock: Callable[[], datetime]
    logger: logging.Logger
    ask_forge: Callable[[str, dict], Awaitable[object]]
    send_notification: Callable[[str, dict], Awaitable[None]]
    running_runs: dict[str, RunHandle]
    gate_timeout_seconds: float = 5.0
    shutdown_wait_seconds: float = 1.0
    # Where an administrator's settings are; None when this system has a place Forge cannot read.
    policy_places: PolicyPlaces | None = field(default_factory=policy_places_of_system)
    # Rejects pending Forge requests of one run when that run ends; None in direct handler tests.
    reject_run_requests: Callable[[str], None] | None = None


def request_run_abort(handle: RunHandle, abort_reason: str, gate_deny_reason: str) -> bool:
    """Stops a running run: records why, denies its pending gate asks and cancels its task.

    Returns False when the run was already being stopped, so each run is stopped once.
    """
    if handle.abort_reason != "":
        return False
    handle.abort_reason = abort_reason
    if handle.deny_pending_gate_asks is not None:
        handle.deny_pending_gate_asks(gate_deny_reason)
    if handle.task is not None:
        handle.task.cancel()
    return True
