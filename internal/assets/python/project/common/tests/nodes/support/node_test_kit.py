"""Test helpers shared by generated node tests, including the value rules for JSON Schema formats.

The value rules are read from value_rules.json, the same file the TypeScript node test kit reads.
"""

import datetime
import json
import re
from pathlib import Path

RANDOM_TEXT_MAXIMUM_LENGTH = 40
RANDOM_INTEGER_LIMIT = 1000
RANDOM_ARRAY_MAXIMUM_LENGTH = 5
RANDOM_CHARACTERS = "abcdefghijklmnopqrstuvwxyz0123456789 é"
DATE_FORMATS = ("date", "date-time")


def load_value_rules(path=None):
    """Reads the shared value_rules.json file, or the given path."""
    rules_path = Path(path) if path is not None else Path(__file__).with_name("value_rules.json")
    return json.loads(rules_path.read_text(encoding="utf-8"))


def _format_rule(format_name, rules):
    if not isinstance(format_name, str):
        return None
    formats = (rules if rules is not None else load_value_rules()).get("formats", {})
    return formats.get(format_name)


def _fits_length(text, schema):
    length = len(text)
    minimum = schema.get("minLength", 0)
    maximum = schema.get("maxLength")
    return length >= minimum and (maximum is None or length <= maximum)


def _next_random(random_source):
    if hasattr(random_source, "random"):
        return random_source.random()
    return random_source()


def _random_index(count, random_source):
    return int(_next_random(random_source) * count) % count


def _random_text_value(schema, random_source, minimum, maximum):
    length = minimum + _random_index(maximum - minimum + 1, random_source)
    text = ""
    for _ in range(length):
        text += RANDOM_CHARACTERS[_random_index(len(RANDOM_CHARACTERS), random_source)]
    return text


def sample_text(schema, rules=None):
    """Returns one fixed string that matches the schema, respecting enum, format and length."""
    if schema.get("enum"):
        return str(schema["enum"][0])
    rule = _format_rule(schema.get("format"), rules)
    if rule is not None:
        samples = [str(sample) for sample in rule.get("samples", [])]
        for sample in samples:
            if _fits_length(sample, schema):
                return sample
        if samples:
            return samples[0]
    text = "sample"
    while len(text) < schema.get("minLength", 0):
        text += "x"
    if isinstance(schema.get("maxLength"), int):
        text = text[: schema["maxLength"]]
    return text


def sample_from_schema(schema, rules=None):
    """Returns one fixed value that matches a schema, respecting format rules for strings."""
    if schema is None:
        return {}
    schema_type = schema.get("type")
    if schema_type == "string":
        return sample_text(schema, rules)
    if schema_type in ("number", "integer"):
        return 1
    if schema_type == "boolean":
        return True
    if schema_type == "null":
        return None
    if schema_type == "array":
        items = schema.get("items")
        return [sample_from_schema(items, rules) if isinstance(items, dict) else {}]
    value = {}
    properties = schema.get("properties")
    if isinstance(properties, dict):
        for name in sorted(properties):
            value[name] = sample_from_schema(properties[name], rules)
    return value


def random_text(schema, random_source, rules=None):
    """Returns a seeded random string that matches the schema, respecting enum, format and length."""
    if schema.get("enum"):
        values = schema["enum"]
        return str(values[_random_index(len(values), random_source)])
    rule = _format_rule(schema.get("format"), rules)
    if rule is not None:
        samples = [str(sample) for sample in rule.get("samples", [])]
        fitting = [sample for sample in samples if _fits_length(sample, schema)]
        choices = fitting if fitting else samples
        if choices:
            return choices[_random_index(len(choices), random_source)]
    minimum = schema.get("minLength", 0)
    maximum = schema.get("maxLength", RANDOM_TEXT_MAXIMUM_LENGTH)
    longest = max(minimum, min(maximum, RANDOM_TEXT_MAXIMUM_LENGTH))
    return _random_text_value(schema, random_source, minimum, longest)


def random_from_schema(schema, random_source, rules=None):
    """Returns a seeded random value that matches a schema; a missing schema gives a random string."""
    if schema is None or schema.get("type") in (None, "string"):
        return random_text(schema or {}, random_source, rules)
    schema_type = schema.get("type")
    if schema_type in ("number", "integer"):
        return -RANDOM_INTEGER_LIMIT + _random_index(2 * RANDOM_INTEGER_LIMIT + 1, random_source)
    if schema_type == "boolean":
        return _next_random(random_source) < 0.5
    if schema_type == "null":
        return None
    if schema_type == "array":
        items = schema.get("items")
        item_schema = items if isinstance(items, dict) else None
        length = _random_index(RANDOM_ARRAY_MAXIMUM_LENGTH + 1, random_source)
        return [random_from_schema(item_schema, random_source, rules) for _ in range(length)]
    value = {}
    required = schema.get("required", [])
    properties = schema.get("properties")
    if isinstance(properties, dict):
        for name in sorted(properties):
            if name in required or _next_random(random_source) < 0.5:
                value[name] = random_from_schema(properties[name], random_source, rules)
    return value


def _has_type(value, schema_type):
    if schema_type is None:
        return True
    if schema_type == "object":
        return isinstance(value, dict)
    if schema_type == "array":
        return isinstance(value, list)
    if schema_type == "string":
        return isinstance(value, str)
    if schema_type == "number":
        return isinstance(value, (int, float)) and not isinstance(value, bool)
    if schema_type == "integer":
        return isinstance(value, int) and not isinstance(value, bool)
    if schema_type == "boolean":
        return isinstance(value, bool)
    if schema_type == "null":
        return value is None
    return True


def _is_real_calendar_date(text):
    try:
        datetime.date.fromisoformat(text[:10])
    except ValueError:
        return False
    return True


def _format_problem(value, format_name, where, rules):
    rule = _format_rule(format_name, rules)
    if rule is None:
        return None
    pattern = re.compile(rule["pattern"])
    if pattern.fullmatch(value) is None:
        return f"{where} must be a {format_name}"
    if format_name in DATE_FORMATS and not _is_real_calendar_date(value):
        return f"{where} must be a {format_name}"
    return None


def _text_problems(value, schema, where, rules):
    problems = []
    if "enum" in schema and value not in schema["enum"]:
        problems.append(f"{where} must be one of {schema['enum']}")
    if isinstance(schema.get("minLength"), int) and len(value) < schema["minLength"]:
        problems.append(f"{where} must have at least {schema['minLength']} characters")
    if isinstance(schema.get("maxLength"), int) and len(value) > schema["maxLength"]:
        problems.append(f"{where} must have at most {schema['maxLength']} characters")
    if "format" in schema:
        format_problem = _format_problem(value, schema["format"], where, rules)
        if format_problem is not None:
            problems.append(format_problem)
    return problems


def _value_problems(value, schema, where, rules):
    if not _has_type(value, schema.get("type")):
        return [f"{where} must be {schema.get('type')}"]
    problems = []
    if isinstance(value, str):
        problems.extend(_text_problems(value, schema, where, rules))
    if isinstance(value, list) and isinstance(schema.get("items"), dict):
        for index, item in enumerate(value):
            problems.extend(_value_problems(item, schema["items"], f"{where}[{index}]", rules))
    if isinstance(value, dict) and schema.get("type") == "object":
        for name in schema.get("required", []):
            if name not in value:
                problems.append(f"{where}.{name} is required")
        properties = schema.get("properties")
        if isinstance(properties, dict):
            for name, property_schema in properties.items():
                if name in value:
                    problems.extend(_value_problems(value[name], property_schema, f"{where}.{name}", rules))
    return problems


def validate_against_schema(value, schema, rules=None):
    """Returns every way a value breaks a schema; an empty list means it is valid."""
    return _value_problems(value, schema, "out", rules)
