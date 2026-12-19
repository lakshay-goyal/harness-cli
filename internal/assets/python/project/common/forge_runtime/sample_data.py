"""Builds one sample value per JSON Schema field, for preflight sample-data runs and simulated writes."""

import hashlib

from .files import format_time


def sample_from_schema(schema, moment=None, key=""):
    """Returns a sample object for an object schema, or a plain value for another schema."""
    if not isinstance(schema, dict):
        return None
    if schema.get("type") == "object":
        sample = {}
        properties = schema.get("properties")
        if isinstance(properties, dict):
            for name, property_schema in properties.items():
                sample[name] = _field_sample(property_schema, moment, key)
        return sample
    return _field_sample(schema, moment, key)


def _field_sample(schema, moment, key):
    schema = schema if isinstance(schema, dict) else {}
    enum = schema.get("enum")
    if isinstance(enum, list) and enum:
        return enum[0]
    type_name = schema.get("type")
    if type_name == "string":
        if schema.get("format") == "date-time":
            return format_time(moment) if moment is not None else "2027-01-01T09:00:00.000Z"
        if schema.get("format") == "date":
            return "2027-01-01"
        if schema.get("format") == "uri":
            return "https://example.com"
        if schema.get("format") == "email":
            return "person@example.com"
        return "sample-" + hashlib.sha256(str(key).encode("utf-8")).hexdigest()[:8] if key else "sample text"
    if type_name in ("integer", "number"):
        return 0
    if type_name == "boolean":
        return False
    if type_name == "array":
        return []
    if type_name == "object":
        return sample_from_schema(schema, moment, key)
    return None


def stub_output_for(definition, workflow, moment, stub_outputs=None):
    """The output a preflight stub step returns, by kind, without running a body or a model."""
    node_id = definition.get("id", "")
    if isinstance(stub_outputs, dict) and node_id in stub_outputs:
        value = stub_outputs[node_id]
        if definition.get("kind") == "branch" and isinstance(value, dict):
            successors = [edge[1] for edge in workflow.edges if edge[0] == node_id]
            take = value.get("take")
            if not isinstance(take, list) or not take or any(name not in successors for name in take):
                return dict(value, take=successors)
        return value
    kind = definition.get("kind")
    if kind == "check":
        return {"passed": True, "failures": []}
    if kind == "branch":
        return {"take": [edge[1] for edge in workflow.edges if edge[0] == node_id]}
    if kind == "store":
        return {"key": "sample", "seen": False}
    if kind == "map":
        return {"items": []}
    if kind == "human":
        return {}
    schema_name = definition.get("output_schema")
    schema = (workflow.schemas or {}).get(schema_name) if schema_name else None
    if schema is not None:
        return sample_from_schema(schema, moment, definition.get("id", ""))
    return {"simulated": True}
