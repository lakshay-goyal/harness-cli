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


def create_node_context(options, node_id, outputs):
    """Builds the context of one node from the run's options and the outputs so far."""
    return NodeContext(
        run_id=options.run_id,
        node_id=node_id,
        mode="live",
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
    )
