"""Makes an approval cover exactly what is sent.

A person sees the human step's own inputs plus every input of the external writes right after it that is already
known. Before such a write is sent, each value must still be the one the person approved.
"""

from .approvals import approval_file_path, approval_payload_hash, check_approval
from .errors import WorkflowError
from .files import canonical_json
from .failure_route import route_target_of
from .input_bindings import read_binding

_APPROVE_AGAIN_TEXT = "nothing was sent; start a new run and approve again"


_MISSING = object()


def approval_ask_output(entry=None):
    """The output an approval.ask step returns: approved, with a decision-independent decider marker.

    This output is part of the asked payload before the approval is decided, when the decider is not known yet.
    Keeping it decision-independent means the previewed payload and the resumed step output always match, whichever
    tool (cli, proof, autonomy) decides the entry.
    """
    return {"approved": True, "decided_by": "person"}


def human_output_of(definition, human_inputs, approval_entry=None):
    """The output a human step returns: its inputs for kind human, the approval result for approval.ask."""
    if definition.get("block") == "approval.ask":
        return approval_ask_output(approval_entry)
    return human_inputs


def asked_payload_of(human_definition, human_inputs, context, approval_entry=None):
    """Returns {"payload": ..., "not_known_yet": [...]} for a human step."""
    payload = dict(human_inputs)
    not_known_yet = []
    outputs = dict(context.outputs)
    outputs[human_definition["id"]] = human_output_of(human_definition, human_inputs, approval_entry)
    for write in context.next_writes or []:
        for input_name, binding in (write.get("inputs") or {}).items():
            known = _read_known_binding(write["id"], binding, outputs)
            if known is _MISSING:
                not_known_yet.append(f"{write['id']}.{input_name}")
                continue
            _add_payload_value(payload, write["id"], input_name, known)
        settings = write.get("settings")
        if write.get("block") is not None and isinstance(settings, dict):
            for setting_name in sorted(settings.keys()):
                resolved = _resolve_block_setting(settings[setting_name], outputs)
                if resolved is _MISSING:
                    not_known_yet.append(f"{write['id']}.{setting_name}")
                    continue
                _add_payload_value(payload, write["id"], setting_name, resolved)
    return {"payload": payload, "not_known_yet": not_known_yet}


def _add_payload_value(payload, write_id, name, value):
    same_value = name in payload and canonical_json(payload[name]) == canonical_json(value)
    payload[f"{write_id}.{name}" if name in payload and not same_value else name] = value


def _resolve_block_setting(value, outputs):
    if isinstance(value, list):
        parts = []
        for part in value:
            resolved = _resolve_block_setting(part, outputs)
            if resolved is _MISSING:
                return _MISSING
            parts.append(resolved)
        return parts
    if isinstance(value, dict):
        binding = value.get("$node_binding", value.get("$python_binding"))
        if isinstance(binding, str):
            return _read_block_binding(binding, outputs)
        template = value.get("$node_template", value.get("$python_template"))
        if isinstance(template, list):
            text = ""
            for part in template:
                resolved = _resolve_block_setting(part, outputs)
                if resolved is _MISSING:
                    return _MISSING
                text += resolved if isinstance(resolved, str) else canonical_json(resolved)
            return text
        resolved_object = {}
        for key, child in value.items():
            resolved = _resolve_block_setting(child, outputs)
            if resolved is _MISSING:
                return _MISSING
            resolved_object[key] = resolved
        return resolved_object
    return value


def _read_block_binding(binding, outputs):
    parts = binding.split(".")
    node_id = parts[0]
    if node_id not in outputs:
        return _MISSING
    current = outputs[node_id]
    for field in parts[2:]:
        if not isinstance(current, dict) or field not in current:
            return _MISSING
        current = current[field]
    return current


def _read_known_binding(node_id, binding, outputs):
    try:
        return read_binding(node_id, binding, outputs)
    except Exception:
        return _MISSING


def require_approval_covers(human_definition, entry, asked, context):
    """Checks an approved entry against what the person would be asked now."""
    has_next_write = len(context.next_writes or []) > 0
    if "payload_sha256" not in entry and not has_next_write:
        return
    _require_valid_hash(human_definition["id"], human_definition["id"], entry)
    if canonical_json(entry.get("payload")) != canonical_json(asked["payload"]):
        raise _mismatch_error(human_definition["id"], human_definition["id"], "what would be sent is not what was approved")


def require_approved_inputs(write_definition, context, inputs):
    """The last check before an external write: every covering human step said yes to these inputs."""
    if getattr(context, "decide_approval", None) is not None:
        return
    for human in context.approvers or []:
        if human["id"] not in context.outputs:
            continue
        path = approval_file_path(context.state_directory, context.run_id)
        entry = check_approval(path, human["id"], context.clock)
        if entry is None or entry.get("status") != "approved":
            raise WorkflowError(
                "approval_rejected", write_definition["id"],
                f"node {write_definition['id']} was not approved by node {human['id']}; nothing was sent",
            )
        _require_valid_hash(write_definition["id"], human["id"], entry)
        _require_same_inputs(write_definition, human["id"], entry, inputs)


def _require_valid_hash(node_id, human_id, entry):
    if entry.get("payload_sha256") is None:
        raise WorkflowError(
            "approval_hash_missing", node_id,
            f"the approval of node {human_id} does not say what was approved; {_APPROVE_AGAIN_TEXT}",
        )
    if entry.get("payload_sha256") != approval_payload_hash(entry.get("payload")):
        raise _mismatch_error(node_id, human_id, "the saved payload was changed after it was shown")


def _require_same_inputs(write_definition, human_id, entry, inputs):
    approved = entry.get("payload") if isinstance(entry.get("payload"), dict) else {}
    for input_name, value in inputs.items():
        long_name = f"{write_definition['id']}.{input_name}"
        approved_name = long_name if long_name in approved else input_name
        if approved_name not in approved or canonical_json(approved[approved_name]) != canonical_json(value):
            raise _mismatch_error(write_definition["id"], human_id, f"input {input_name} of node {write_definition['id']} is not what was approved")


def _mismatch_error(node_id, human_id, problem):
    return WorkflowError(
        "approval_mismatch", node_id,
        f"the approval of node {human_id} does not match: {problem}; {_APPROVE_AGAIN_TEXT}",
    )


def normal_successors_of(workflow, node_id):
    """The steps after a step, without its failure step."""
    failure_step = route_target_of(workflow.nodes[node_id])
    return [edge[1] for edge in workflow.edges if edge[0] == node_id and edge[1] != failure_step]


def next_writes_of(workflow, human_id):
    """External writes reached after a human step without passing another human step."""
    writes = []
    visited = set()
    waiting = list(normal_successors_of(workflow, human_id))
    while waiting:
        node_id = waiting.pop(0)
        definition = workflow.nodes[node_id]
        if node_id in visited or definition.get("kind") == "human":
            continue
        visited.add(node_id)
        if definition.get("effects") == "external_write":
            writes.append(definition)
        waiting.extend(normal_successors_of(workflow, node_id))
    return writes


def approvers_of(workflow, write_id):
    """The human steps whose approval covers an external write."""
    humans = [workflow.nodes[node_id] for node_id in workflow.order if workflow.nodes[node_id].get("kind") == "human"]
    return [human for human in humans if any(write.get("id") == write_id for write in next_writes_of(workflow, human["id"]))]
