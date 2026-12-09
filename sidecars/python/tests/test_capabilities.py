"""Tests for the one capability registry (R29, section 4.5)."""

from forge_sidecar.capabilities import PROTOCOL_METHODS, Capability, announced_methods, registered_capabilities


# T10
def test_registry_lists_agent_capabilities_in_order():
    capabilities = registered_capabilities()
    methods = [capability.method for capability in capabilities]
    agent_capabilities = [capability for capability in capabilities if capability.method.startswith("agent.")]

    with_sdk = announced_methods(True)
    without_sdk = announced_methods(False)

    # S31 appends text.extract, which needs no Agent SDK, so it is announced either way.
    assert with_sdk == ["agent.run", "agent.fork", "agent.abort", "text.extract"]
    assert without_sdk == ["text.extract"]
    for method in ("agent.run", "agent.fork", "agent.abort", "text.extract"):
        assert method in PROTOCOL_METHODS
    assert len(methods) == len(set(methods))
    for capability in capabilities:
        assert isinstance(capability, Capability)
        assert capability.method in PROTOCOL_METHODS
        assert callable(capability.handler)
    assert [(capability.method, capability.needs_agent_sdk, capability.runs_as_task) for capability in agent_capabilities] == [
        ("agent.run", True, True),
        ("agent.fork", True, True),
        ("agent.abort", True, False),
    ]
