"""Keeps step code away from the network while Forge tests or simulates it.

Writes made through Forge's connectors are stubbed in those runs, but a step that calls a service itself would really
send, once per virtual run. The guard stops such a mistake and says what to use instead. It is not a wall against an
attacker: it does not cover files or other programs. Live runs and proof runs never turn it on.
"""

import sys

# The runs of main.py that execute step code nobody has checked yet.
OFFLINE_MODES = ("--test", "--test-node", "--edge-test", "--simulate")
_NETWORK_EVENTS = ("socket.connect", "socket.getaddrinfo", "socket.gethostbyname", "socket.sendto", "socket.sendmsg")
_REFUSAL = (
    "a step may not open a network connection itself in a test or a simulation: read with "
    "context.connectors.get(name).call(operation, input), and send with a connector step, which goes through perform_write"
)
# One entry for every call Forge's own runtime makes right now. It counts for the whole process, not for one thread,
# because CrewAI may make the model call in a thread of its own.
_forge_calls = []


def install_offline_guard():
    """Refuses every network connection of step code. It stays on until the process ends."""
    sys.addaudithook(_refuse_step_code)


def run_forge_call(call):
    """Runs a network call of Forge's own runtime, which the guard lets through: a reading block that reads a website,
    or the model call of an edge test."""
    _forge_calls.append(call)
    try:
        return call()
    finally:
        _forge_calls.pop()


def _refuse_step_code(event, _arguments):
    if event in _NETWORK_EVENTS and not _forge_calls and not _is_own_socket_pair():
        raise PermissionError(_REFUSAL)


def _is_own_socket_pair():
    """On Windows asyncio needs socket.socketpair, which connects two sockets of this process to each other."""
    caller = sys._getframe(2)
    return caller.f_globals.get("__name__") == "socket" and caller.f_code.co_name in ("socketpair", "_fallback_socketpair")
