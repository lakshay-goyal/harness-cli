"""How each node kind runs, the same rules as the TypeScript runtime's run_node.ts.

run_node(definition, context, inputs, body, schemas) picks the kind's runner. Reads and LLM calls are retried
with the node's policy; writes go through the idempotency store and the effect gate, inside the same retry.
"""

import os

from .approval_payload import approval_ask_output, asked_payload_of, require_approval_covers, require_approved_inputs
from .approvals import approval_file_path, check_approval, request_approval
from .connectors import call_mapped
from .errors import WorkflowError
from .failure_route import route_target_of
from .files import RUNTIME_SCHEMA_VERSION, append_json_line, canonical_json, format_time, read_json_lines, sha256_hex
from .input_bindings import read_binding, resolve_inputs
from .llm_client import LlmRequest
from .retry import seed_from_text, with_retry
from .trigger_window import build_trigger_output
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


def idempotency_key_for(definition, context):
    """The SHA-256 of the canonical JSON of the node's key parts: run ids and input values."""
    values = []
    for part in definition.get("idempotency_key") or []:
        if part.get("run_id"):
            values.append(context.run_id)
        elif "literal" in part:
            values.append(part["literal"])
        else:
            values.append(read_binding(definition["id"], part, context.outputs))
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
    require_approved_inputs(definition, context, payload)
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
    """Returns the five fields every trigger gives; a resumed run keeps its first values."""
    return build_trigger_output(
        context.trigger,
        context.fired_at if context.fired_at is not None else context.clock.now(),
        context.run_id,
        context.state_directory,
    )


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
    return route_target_of(definition)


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
    decide_approval = getattr(context, "decide_approval", None)
    path = None
    entry = None
    if decide_approval is None:
        path = approval_file_path(context.state_directory, context.run_id)
        entry = check_approval(path, definition["id"], context.clock)
    asked = asked_payload_of(definition, inputs, context, entry)
    not_known_yet = asked["not_known_yet"]
    human = definition.get("human") or {"channel": "", "timeout_ms": 0}
    summary = human.get("message") or f"approve what node {definition['id']} passes on"
    if not_known_yet:
        summary = f"{summary}; not known yet: {', '.join(not_known_yet)}"
    if decide_approval is not None:
        decision = decide_approval({"node_id": definition["id"], "summary": summary})
        if decision != "approved":
            raise WorkflowError("approval_rejected", definition["id"], f"node {definition['id']} was not approved ({decision})")
        return inputs
    if entry is None:
        request_approval(
            path, context.run_id, definition["id"], human["channel"], summary, asked["payload"],
            human["timeout_ms"], context.clock, not_known_yet=not_known_yet,
        )
    if entry is None or entry["status"] == "pending":
        raise WorkflowError("awaiting_approval", definition["id"], f"node {definition['id']} is waiting for approval")
    if entry["status"] != "approved":
        raise WorkflowError("approval_rejected", definition["id"], f"node {definition['id']} was not approved ({entry['status']})")
    require_approval_covers(definition, entry, asked, context)
    return inputs


def run_store_node(definition, context, inputs):
    """Remembers a key in <state>/store/<id>.jsonl and says whether it was seen before."""
    key = idempotency_key_for(definition, context)
    path = os.path.join(context.state_directory, "store", f"{definition['id']}.jsonl")
    seen = any(record.get("key") == key for record in read_json_lines(path))
    if not seen:
        append_json_line(path, {"schema_version": RUNTIME_SCHEMA_VERSION, "key": key, "at": format_time(context.clock.now())})
    return {"key": key, "seen": seen}


def _run_block_node(definition, context, inputs, body):
    from .blocks import commit_pending_seen, resolve_settings

    block = definition.get("block")
    if block == "email.send":
        settings = resolve_settings(definition.get("settings") or {}, context)
        payload = {"to": str(settings.get("to", "")), "subject": str(settings.get("subject", "")), "body": str(settings.get("body", ""))}
        result = perform_write(definition, context, payload)
        commit_pending_seen(context)
        output = {"sent": True, "to": payload["to"], "subject": payload["subject"]}
        if isinstance(result, dict) and isinstance(result.get("message_id"), str):
            output["message_id"] = result["message_id"]
        return output
    if block == "approval.ask":
        run_human_node(definition, context, inputs)
        entry = check_approval(approval_file_path(context.state_directory, context.run_id), definition["id"], context.clock)
        return approval_ask_output(entry)
    if body is None:
        raise WorkflowError("not_built", definition["id"], f"node {definition['id']} has no block body")
    return body(inputs, context)


def run_node(definition, context, inputs, body, schemas):
    """Runs one node by its kind. A block node runs its generated body function through the engine helpers."""
    if definition.get("block"):
        return _run_block_node(definition, context, inputs, body)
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
