"""Checks what a step gives against the JSON Schema its design names (output_schema).

A field the schema does not name is refused only when the schema sets additionalProperties false and the design
decides the fields of the step (see gives_its_own_fields). Pattern and date/date-time formats are checked.
"""

import datetime
import re

from .errors import WorkflowError

_MAX_REPORTED_PROBLEMS = 5

# The kinds of a step without a block whose fields the design decides: a model or a written body gives them. A
# trigger, a service or the runtime gives the fields of the other kinds, and the runtime itself asks for the fields of a
# check and a branch.
_WRITTEN_KINDS = ("llm", "agent", "transform")

# The blocks whose output a model writes.
_MODEL_BLOCKS = ("text.write", "agent.task")


def require_output_shape(definition, context, output, schemas):
    """Raises bad_output_shape when a step's output does not match its schema."""
    schema_name = definition.get("output_schema")
    if schema_name is None:
        return
    schema = (schemas or {}).get(schema_name)
    if not isinstance(schema, dict):
        return
    if context.mode == "simulate" and definition.get("effects") in ("write", "external_write"):
        return
    problems = _find_shape_problems("out", output, schema, gives_its_own_fields(definition))
    if problems:
        problem_text = "; ".join(problems[:_MAX_REPORTED_PROBLEMS])
        raise WorkflowError(
            "bad_output_shape", definition["id"],
            f"node {definition['id']} gave an output that is not {schema_name}: {problem_text}",
        )


def gives_its_own_fields(definition):
    """Reports whether a step may give fields the design did not name.

    Such a step is a trigger, a service behind an action, or a block. A later step cannot bind to such a field by
    name, but it gets it inside a list item or an object that it binds to as a whole.
    """
    if definition.get("block"):
        return definition["block"] not in _MODEL_BLOCKS
    return definition.get("kind") not in _WRITTEN_KINDS


def find_shape_problems(value, schema):
    """Returns the problems of value against a JSON Schema, each a short text."""
    return _find_shape_problems("$", value, schema, False)


def _find_shape_problems(path, value, schema, allows_more_fields):
    type_name = schema.get("type")
    if isinstance(type_name, str) and not _matches_type(value, type_name):
        return [f"{path} must be {type_name}"]
    allowed = schema.get("enum")
    if isinstance(allowed, list) and not any(value == item for item in allowed):
        return [f"{path} must be one of {', '.join(str(item) for item in allowed)}"]
    if isinstance(value, str):
        return _find_string_problems(path, value, schema)
    if isinstance(value, list):
        return _find_item_problems(path, value, schema, allows_more_fields)
    if isinstance(value, dict):
        return _find_field_problems(path, value, schema, allows_more_fields)
    return []


def _matches_type(value, type_name):
    if type_name == "object":
        return isinstance(value, dict)
    if type_name == "array":
        return isinstance(value, list)
    if type_name == "null":
        return value is None
    if type_name == "integer":
        return isinstance(value, int) and not isinstance(value, bool)
    if type_name == "number":
        return isinstance(value, (int, float)) and not isinstance(value, bool)
    if type_name == "boolean":
        return isinstance(value, bool)
    if type_name == "string":
        return isinstance(value, str)
    return False


def _find_string_problems(path, text, schema):
    problems = []
    length = len(text)
    minimum = schema.get("minLength")
    maximum = schema.get("maxLength")
    if isinstance(minimum, int) and length < minimum:
        problems.append(f"{path} must have at least {minimum} characters")
    if isinstance(maximum, int) and length > maximum:
        problems.append(f"{path} must have at most {maximum} characters")
    pattern = schema.get("pattern")
    if isinstance(pattern, str):
        try:
            if re.search(pattern, text) is None:
                problems.append(f"{path} must match pattern {pattern!r}")
        except re.error:
            pass
    format_name = schema.get("format")
    if format_name == "date" and not _is_date_text(text):
        problems.append(f"{path} must be a date")
    if format_name == "date-time" and not _is_date_time_text(text):
        problems.append(f"{path} must be a date-time")
    return problems


def _is_date_text(text):
    if re.match(r"^\d{4}-\d{2}-\d{2}$", text) is None:
        return False
    try:
        datetime.date.fromisoformat(text)
    except ValueError:
        return False
    return True


def _is_date_time_text(text):
    if re.match(r"^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?(?:Z|[+-]\d{2}:\d{2})$", text) is None:
        return False
    try:
        datetime.datetime.fromisoformat(text.replace("Z", "+00:00"))
    except ValueError:
        return False
    return True


def _find_item_problems(path, items, schema, allows_more_fields):
    item_schema = schema.get("items")
    if not isinstance(item_schema, dict):
        return []
    problems = []
    for index, item in enumerate(items):
        problems.extend(_find_shape_problems(f"{path}[{index}]", item, item_schema, allows_more_fields))
    return problems


def _find_field_problems(path, value, schema, allows_more_fields):
    problems = []
    required = schema.get("required") if isinstance(schema.get("required"), list) else []
    for name in required:
        if name not in value:
            problems.append(f"{path}.{name} is required")
    properties = schema.get("properties") if isinstance(schema.get("properties"), dict) else {}
    for name, field_schema in properties.items():
        if name in value and isinstance(field_schema, dict):
            problems.extend(_find_shape_problems(f"{path}.{name}", value[name], field_schema, allows_more_fields))
    if schema.get("additionalProperties") is False and not allows_more_fields:
        for name in value:
            if name not in properties:
                problems.append(f"{path}.{name} is not allowed")
    return problems
