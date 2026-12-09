"""The one capability registry (R29, spec section 4.5).

The host announces and dispatches protocol methods only through this list, so adding a capability is one new entry.
"""

from collections.abc import Awaitable, Callable
from dataclasses import dataclass

from forge_sidecar.agent_handlers import handle_agent_abort, handle_agent_fork, handle_agent_run
from forge_sidecar.host_services import HostServices
from forge_sidecar.text_extract import handle_text_extract

# Every method of the protocol a host may announce (S09). A method here that is not announced is -32001.
PROTOCOL_METHODS = ("agent.run", "agent.fork", "agent.abort", "text.extract")

CapabilityHandler = Callable[[HostServices, dict], Awaitable[dict]]


@dataclass(frozen=True)
class Capability:
    """One protocol method the host can serve."""

    method: str
    needs_agent_sdk: bool
    handler: CapabilityHandler
    # True: the handler runs as its own task, so the host keeps reading while it works (D15).
    runs_as_task: bool


def registered_capabilities() -> list[Capability]:
    """Every capability this host has, in the order hello lists them."""
    return [
        Capability("agent.run", True, handle_agent_run, True),
        Capability("agent.fork", True, handle_agent_fork, True),
        Capability("agent.abort", True, handle_agent_abort, False),
        Capability("text.extract", False, handle_text_extract, True),
    ]


def announced_methods(agent_sdk_loaded: bool) -> list[str]:
    """The methods hello announces: capabilities that need no SDK, plus the agent ones when the SDK loaded."""
    methods = []
    for capability in registered_capabilities():
        if capability.needs_agent_sdk and not agent_sdk_loaded:
            continue
        methods.append(capability.method)
    return methods


def find_announced_capability(method: str, agent_sdk_loaded: bool) -> Capability | None:
    """Returns the capability that serves method, or None when the host does not announce it."""
    for capability in registered_capabilities():
        if capability.method != method:
            continue
        if capability.needs_agent_sdk and not agent_sdk_loaded:
            return None
        return capability
    return None
