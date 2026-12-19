"""Reads the inputs of a step from the outputs of earlier steps."""

from .errors import WorkflowError


def resolve_inputs(definition, outputs):
    """Reads every input binding of a node from the outputs so far, or raises missing_input."""
    inputs = {}
    for input_name, binding in (definition.get("inputs") or {}).items():
        inputs[input_name] = read_binding(definition["id"], binding, outputs)
    return inputs


def read_binding(node_id, binding, outputs):
    """Returns an earlier node's output, or one field of it. An optional field that is absent gives None."""
    if binding["node"] not in outputs:
        raise WorkflowError("missing_input", node_id, f"node {node_id} needs the output of {binding['node']}, which has none")
    output = outputs[binding["node"]]
    field = binding.get("field")
    if field is None:
        return output
    if isinstance(output, dict) and field in output:
        return output[field]
    if binding.get("optional") is True:
        return None
    raise WorkflowError(
        "missing_input", node_id, f"node {node_id} needs field {field} of {binding['node']}, which has none"
    )
