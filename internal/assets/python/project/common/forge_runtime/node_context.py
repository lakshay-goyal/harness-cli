"""What a node body gets as its `context` argument, and the options one run is built from.

A body is `def body(inputs: dict, context: NodeContext) -> object`. It may use:
  context.run_id, context.node_id, context.mode ("live"), context.framework ("python", "crewai" or "langgraph")
  context.clock.now()                     the current UTC time (a datetime); context.clock.sleep(milliseconds)
  context.llm.complete(LlmRequest(prompt=..., max_tokens=..., system=None, model=None, output_schema=None))
                                          returns LlmResponse(text, json, model, stop_reason, input_tokens, output_tokens)
  context.connectors.get(name).call(operation, input_dict)
                                          a read through a connector named in connectors.json
  context.outputs                         a dict of every earlier node's output, by node id
  context.state_directory, context.project_directory, context.version
Writes do not belong in a body: an action node with effects write or external_write does them through the
effect gate and the idempotency store, so a write never happens twice.
"""

import dataclasses


@dataclasses.dataclass
class RunOptions:
    """Everything one run of the workflow needs. bodies maps a node id to its body (or build_prompt) function."""

    run_id: str
    clock: object
    state_directory: str
    project_directory: str
    version: str
    llm: object
    connectors: object
    effect_gate: object
    idempotency_store: object
    seed_base: str
    trace_file: str
    framework: str
    bodies: dict
    environment: dict = dataclasses.field(default_factory=dict)
    mode: str = "live"
    # live_files is True only for the real --run-once path; only then file.write writes its real path.
    live_files: bool = False
    decide_approval: object = None
    sample_stubs: bool = False
    stub_nodes: object = None
    stub_outputs: object = None
    fetch_text: object = None
    resolve_host: object = None
    # read_once(key, read) is set only in a simulation: reads of the same address happen once for all virtual runs.
    read_once: object = None
    framework_metrics: dict = None
    # report_node_failure(node_id, error) hears why a step failed; the proof run prints it.
    report_node_failure: object = None


@dataclasses.dataclass
class NodeContext:
    """The context one node body runs with."""

    run_id: str
    node_id: str
    mode: str
    framework: str
    clock: object
    state_directory: str
    project_directory: str
    version: str
    llm: object
    connectors: object
    effect_gate: object
    idempotency_store: object
    outputs: dict
    seed_base: str
    trigger: dict = dataclasses.field(default_factory=dict)
    fired_at: object = None
    next_writes: list = dataclasses.field(default_factory=list)
    approvers: list = dataclasses.field(default_factory=list)
    environment: dict = dataclasses.field(default_factory=dict)
    decide_approval: object = None
    fetch_text: object = None
    resolve_host: object = None
    read_once: object = None
    live_files: bool = False


def create_node_context(options, node_id, outputs, surroundings=None):
    """Builds the context of one node from the run's options and the outputs so far."""
    surroundings = surroundings or {}
    return NodeContext(
        run_id=options.run_id,
        node_id=node_id,
        mode=options.mode,
        framework=options.framework,
        clock=options.clock,
        state_directory=options.state_directory,
        project_directory=options.project_directory,
        version=options.version,
        llm=options.llm,
        connectors=options.connectors,
        effect_gate=options.effect_gate,
        idempotency_store=options.idempotency_store,
        outputs=outputs,
        seed_base=options.seed_base,
        trigger=surroundings.get("trigger", {}),
        fired_at=surroundings.get("fired_at"),
        next_writes=surroundings.get("next_writes", []),
        approvers=surroundings.get("approvers", []),
        environment=dict(getattr(options, "environment", {}) or {}),
        decide_approval=options.decide_approval,
        fetch_text=getattr(options, "fetch_text", None),
        resolve_host=getattr(options, "resolve_host", None),
        read_once=getattr(options, "read_once", None),
        live_files=getattr(options, "live_files", False) is True,
    )
