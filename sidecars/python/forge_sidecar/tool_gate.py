"""The fail-closed tool gate: asks Forge before every tool call and allows the tool only on a clear yes (R17, R18).

Spec section 4.9. Forge is asked once per tool_use_id; a timeout, an error answer, a malformed answer or a stopped
run all deny the tool.
"""

import asyncio
from collections.abc import Awaitable, Callable
from dataclasses import dataclass

from forge_sidecar.host_services import GateRequestFailed, HostServices
from forge_sidecar.json_rpc import ERROR_CODE_INTERNAL

GATE_METHOD = "gate.decide_tool_call"
GATE_EVENT = "gate_decision"
FAIL_CLOSED_RULE = "sidecar_fail_closed"
MALFORMED_ANSWER_REASON = "gate answer malformed"
CAPTURE_STUB = "Forge captured this call instead of running it ({reason}). The effect is recorded for review; continue without it."

DECISION_ALLOW = "allow"
DECISION_DENY = "deny"
DECISION_CAPTURE = "capture"


@dataclass(frozen=True)
class GateDecision:
    """Forge's answer for one tool call; the tool runs only when allow is True and capture is False."""

    allow: bool
    capture: bool
    rule: str
    reason: str


def read_gate_decision(answer: object) -> GateDecision | None:
    """Reads Forge's gate answer; returns None when it is malformed (allow not a bool, capture not a bool, or both true)."""
    if not isinstance(answer, dict):
        return None
    allow = answer.get("allow")
    capture = answer.get("capture", False)
    if not isinstance(allow, bool) or not isinstance(capture, bool):
        return None
    if allow and capture:
        return None
    return GateDecision(allow, capture, text_or_empty(answer.get("rule")), text_or_empty(answer.get("reason")))


def text_or_empty(value: object) -> str:
    """Returns value when it is a string, else ""."""
    return value if isinstance(value, str) else ""


def fail_closed(reason: str) -> GateDecision:
    """A deny the host decided on its own."""
    return GateDecision(False, False, FAIL_CLOSED_RULE, reason)


class ToolGate:
    """Asks Forge's gate for one run's tool calls and emits one gate_decision event per decision."""

    def __init__(
        self,
        services: HostServices,
        run_id: str,
        phase: str,
        profile_name: str,
        emit_event: Callable[[str, dict], Awaitable[None]],
    ) -> None:
        self.services = services
        self.run_id = run_id
        self.phase = phase
        self.profile_name = profile_name
        self.emit_event = emit_event
        self.decisions_by_tool_use_id: dict[str, GateDecision] = {}
        self.pending_asks: list[asyncio.Task] = []
        self.deny_reason = ""

    async def decide(self, tool_name: str, tool_input: object, tool_use_id: str) -> GateDecision:
        """Returns the decision for one tool call; never raises an exception (a cancelled run still stops it)."""
        # 1. The PreToolUse hook and can_use_tool both ask for the same call: Forge is asked once.
        if tool_use_id and tool_use_id in self.decisions_by_tool_use_id:
            return self.decisions_by_tool_use_id[tool_use_id]
        # 2. Ask Forge, unless the run is already stopping.
        if self.deny_reason != "":
            decision = fail_closed(self.deny_reason)
        else:
            decision = await self.ask_forge_for_decision(tool_name, tool_input)
        # 3. Remember the decision and tell Forge about it.
        if tool_use_id:
            self.decisions_by_tool_use_id[tool_use_id] = decision
        await self.emit_event(GATE_EVENT, gate_event_data(tool_name, decision))
        return decision

    async def decide_for_hook(self, hook_input: dict, tool_use_id: str | None) -> GateDecision:
        """The PreToolUse hook's way in: reads the tool name and input from the hook input."""
        tool_name = text_or_empty(hook_input.get("tool_name"))
        return await self.decide(tool_name, hook_input.get("tool_input"), tool_use_id or "")

    def deny_pending(self, reason: str) -> None:
        """Denies every ask still waiting for Forge, and every later ask, with reason (the run is stopping)."""
        self.deny_reason = reason
        for ask in self.pending_asks:
            ask.cancel()

    async def ask_forge_for_decision(self, tool_name: str, tool_input: object) -> GateDecision:
        """Sends gate.decide_tool_call and waits at most gate_timeout_seconds for a valid answer."""
        params = {
            "run_id": self.run_id,
            "phase": self.phase,
            "profile_name": self.profile_name,
            "tool_name": tool_name,
            "input_json": tool_input,
        }
        ask = asyncio.ensure_future(self.services.ask_forge(GATE_METHOD, params))
        self.pending_asks.append(ask)
        try:
            await asyncio.wait([ask], timeout=self.services.gate_timeout_seconds)
        finally:
            self.pending_asks.remove(ask)
            # A late answer is dropped by the host once nobody waits for it.
            ask.cancel()
        return self.decision_from_finished_ask(ask)

    def decision_from_finished_ask(self, ask: asyncio.Future) -> GateDecision:
        """Turns the ask's outcome into a decision: every failure is a deny."""
        if ask.cancelled():
            return fail_closed(self.deny_reason or self.timeout_reason())
        if not ask.done():
            return fail_closed(self.timeout_reason())
        failure = ask.exception()
        if isinstance(failure, GateRequestFailed):
            return fail_closed(f"gate error {failure.code}: {failure.message}")
        if failure is not None:
            return fail_closed(f"gate error {ERROR_CODE_INTERNAL}: {type(failure).__name__}")
        decision = read_gate_decision(ask.result())
        if decision is None:
            return fail_closed(MALFORMED_ANSWER_REASON)
        if decision.capture:
            return GateDecision(False, True, decision.rule, CAPTURE_STUB.format(reason=decision.reason))
        return decision

    def timeout_reason(self) -> str:
        """The deny reason when Forge did not answer in time, for example "gate timeout after 5s"."""
        return f"gate timeout after {self.services.gate_timeout_seconds:g}s"


def gate_event_data(tool_name: str, decision: GateDecision) -> dict:
    """The data of a gate_decision event: capture, allow or deny, and the reason."""
    if decision.capture:
        decision_name = DECISION_CAPTURE
    elif decision.allow:
        decision_name = DECISION_ALLOW
    else:
        decision_name = DECISION_DENY
    return {"tool_name": tool_name, "decision": decision_name, "reason": decision.reason}
