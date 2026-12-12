"""How each node kind runs, the same rules as the TypeScript runtime's run_node.ts.

run_node(definition, context, inputs, body, schemas) picks the kind's runner. Reads and LLM calls are retried
with the node's policy; writes go through the idempotency store and the effect gate, inside the same retry.
"""

import os

from .approvals import approval_file_path, check_approval, request_approval
from .connectors import call_mapped
from .errors import WorkflowError
from .files import RUNTIME_SCHEMA_VERSION, append_json_line, canonical_json, format_time, read_json_lines, sha256_hex
from .llm_client import LlmRequest
from .retry import seed_from_text, with_retry
from .workflow import prompt_file_of

LLM_MAX_TOKENS = 4096
MAX_MAP_ITEMS = 1000
_MODEL_TIER_PREFIX = "tier:"
_ROUTE_PREFIX = "route("
_ROUTE_SUFFIX = ")"
_WRITE_EFFECTS = ("write", "external_write")


def retry_policy_for(definition, seed_base):
    """The node's retry policy with a seed derived from the run and the node."""
    return dict(definition["retry"], seed=seed_from_text(f"{seed_base}:{definition['id']}"))


def resolve_inputs(definition, outputs):
    """Reads every input binding of a node from the outputs so far, or raises missing_input."""
    inputs = {}
    for input_name, binding in (definition.get("inputs") or {}).items():
        inputs[input_name] = _read_binding(definition["id"], binding, outputs)
    return inputs


def _read_binding(node_id, binding, outputs):
    if binding["node"] not in outputs:
        raise WorkflowError("missing_input", node_id, f"node {node_id} needs the output of {binding['node']}, which has none")
    output = outputs[binding["node"]]
    field = binding.get("field")
    if field is None:
        return output
    if not isinstance(output, dict) or field not in output:
        raise WorkflowError(
            "missing_input", node_id, f"node {node_id} needs field {field} of {binding['node']}, which has none"
        )
    return output[field]


def idempotency_key_for(definition, context):
    """The SHA-256 of the canonical JSON of the node's key parts: run ids and input values."""
    values = []
    for part in definition.get("idempotency_key") or []:
        if part.get("run_id"):
            values.append(context.run_id)
        else:
            values.append(_read_binding(definition["id"], part, context.outputs))
    return sha256_hex(canonical_json(values))


def call_connector(definition, context, input):
    """Calls the node's connector once per attempt, retrying with the node's policy."""
    connector = context.connectors.get(_require_connector(definition))
    operation = definition.get("operation", "")
    return with_retry(
        lambda: call_mapped(lambda: connector.call(operation, input)),
        retry_policy_for(definition, context.seed_base),
        context.clock,
    )


def perform_write(definition, context, payload):
    """Writes through the idempotency store and the effect gate, so the write happens at most once per key."""
    key = idempotency_key_for(definition, context)
    request = {
        "run_id": context.run_id,
        "node_id": definition["id"],
        "connector": _require_connector(definition),
        "operation": definition.get("operation", ""),
        "effects": definition["effects"],
        "payload": payload,
        "idempotency_key": key,
    }

    def send_through_gate():
        return context.effect_gate.perform(request)["result"]

    def write_once():
        status, outcome = context.idempotency_store.perform_once(
            key, definition["replay"], context.run_id, definition["id"], lambda: call_mapped(send_through_gate)
        )
        return outcome

    return with_retry(write_once, retry_policy_for(definition, context.seed_base), context.clock)


def _require_connector(definition):
    connector = definition.get("connector")
    if connector is None:
        raise WorkflowError("connector_not_configured", definition["id"], f"node {definition['id']} names no connector")
    return connector


def run_action_node(definition, context, inputs):
    if definition["effects"] in _WRITE_EFFECTS:
        return perform_write(definition, context, inputs)
    if definition.get("connector") is None:
        return inputs
    return call_connector(definition, context, inputs)


def run_trigger_node(definition, context, inputs):
    return {"fired_at": format_time(context.clock.now())}


def run_llm_node(definition, context, inputs, build_prompt, schemas):
    """Reads the prompt file, builds the prompt with the body's build_prompt and asks the model."""
    with open(os.path.join(context.project_directory, prompt_file_of(definition)), encoding="utf-8") as handle:
        prompt_text = handle.read()
    request = LlmRequest(prompt=build_prompt(prompt_text, inputs), max_tokens=LLM_MAX_TOKENS)
    model = definition.get("model")
    if model is not None and not model.startswith(_MODEL_TIER_PREFIX):
        request.model = model
    if definition.get("output_schema") is not None:
        request.output_schema = schemas.get(definition["output_schema"])
    response = with_retry(
        lambda: context.llm.complete(request), retry_policy_for(definition, context.seed_base), context.clock
    )
    if response.json is None:
        return response.text
    return response.json


def run_body_node(definition, context, inputs, body):
    """agent and transform nodes return what their body returns."""
    return body(inputs, context)


def run_check_node(definition, context, inputs, body):
    result = body(inputs, context)
    if not _is_check_result(result):
        raise WorkflowError(
            "bad_check_result", definition["id"], f"check {definition['id']} must return {{passed: bool, failures: [str]}}"
        )
    if not result["passed"] and check_route_target(definition) is None:
        raise WorkflowError("check_failed", definition["id"], f"check {definition['id']} failed: {'; '.join(result['failures'])}")
    return result


def _is_check_result(value):
    if not isinstance(value, dict) or not isinstance(value.get("passed"), bool) or not isinstance(value.get("failures"), list):
        return False
    return all(isinstance(failure, str) for failure in value["failures"])


def check_route_target(definition):
    """The node a failed check routes to (on_fail "route(<id>)"), or None."""
    on_fail = definition.get("on_fail") or ""
    if not on_fail.startswith(_ROUTE_PREFIX) or not on_fail.endswith(_ROUTE_SUFFIX):
        return None
    return on_fail[len(_ROUTE_PREFIX) : len(on_fail) - len(_ROUTE_SUFFIX)]


def run_branch_node(definition, context, inputs, body):
    result = body(inputs, context)
    take = result.get("take") if isinstance(result, dict) else None
    if not isinstance(take, list) or not all(isinstance(name, str) for name in take):
        raise WorkflowError("bad_branch_result", definition["id"], f"branch {definition['id']} must return {{take: [str]}}")
    return result


def run_map_node(definition, context, inputs):
    items = inputs.get("items")
    if not isinstance(items, list) or len(items) > MAX_MAP_ITEMS:
        raise WorkflowError(
            "fan_out_too_large", definition["id"], f"map {definition['id']} needs an items list of at most {MAX_MAP_ITEMS} entries"
        )
    return {"items": items}


def run_wait_node(definition, context, inputs):
    if definition.get("timeout_ms") is not None:
        context.clock.sleep(definition["timeout_ms"])
    return inputs


def run_human_node(definition, context, inputs):
    """Asks for approval once, stops the run while it is pending, and passes the inputs on once approved."""
    summary = f"approve what node {definition['id']} passes on"
    path = approval_file_path(context.state_directory, context.run_id)
    entry = check_approval(path, definition["id"], context.clock)
    if entry is None:
        human = definition.get("human") or {"channel": "", "timeout_ms": 0}
        request_approval(
            path, context.run_id, definition["id"], human["channel"], summary, inputs, human["timeout_ms"], context.clock
        )
        raise WorkflowError("awaiting_approval", definition["id"], f"node {definition['id']} is waiting for approval")
    if entry["status"] == "pending":
        raise WorkflowError("awaiting_approval", definition["id"], f"node {definition['id']} is waiting for approval")
    if entry["status"] == "approved":
        return inputs
    raise WorkflowError("approval_rejected", definition["id"], f"node {definition['id']} was not approved ({entry['status']})")


def run_store_node(definition, context, inputs):
    """Remembers a key in <state>/store/<id>.jsonl and says whether it was seen before."""
    key = idempotency_key_for(definition, context)
    path = os.path.join(context.state_directory, "store", f"{definition['id']}.jsonl")
    seen = any(record.get("key") == key for record in read_json_lines(path))
    if not seen:
        append_json_line(path, {"schema_version": RUNTIME_SCHEMA_VERSION, "key": key, "at": format_time(context.clock.now())})
    return {"key": key, "seen": seen}


def run_node(definition, context, inputs, body, schemas):
    """Runs one node by its kind. body is the node's body function, or None for kinds without one."""
    kind = definition["kind"]
    if kind == "trigger":
        return run_trigger_node(definition, context, inputs)
    if kind == "action":
        return run_action_node(definition, context, inputs)
    if kind == "llm":
        return run_llm_node(definition, context, inputs, body, schemas)
    if kind in ("agent", "transform"):
        return run_body_node(definition, context, inputs, body)
    if kind == "check":
        return run_check_node(definition, context, inputs, body)
    if kind == "branch":
        return run_branch_node(definition, context, inputs, body)
    if kind == "map":
        return run_map_node(definition, context, inputs)
    if kind == "wait":
        return run_wait_node(definition, context, inputs)
    if kind == "human":
        return run_human_node(definition, context, inputs)
    if kind == "store":
        return run_store_node(definition, context, inputs)
    raise WorkflowError("not_built", definition["id"], f"node {definition['id']} has an unknown kind {kind!r}")
