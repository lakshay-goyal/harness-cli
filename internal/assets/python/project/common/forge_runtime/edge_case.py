"""Runs one generated L2 edge case (`main.py --edge-test <case>`).

A case names a producer and a consumer node, their input bindings and output schemas. For each sample the producer
runs on seeded samples of its inputs, its output must match its schema, and the consumer runs on that real output.
"""

import datetime
import json
import os
import re
import tempfile

from .eval_node import run_eval_case
from .files import compact_json
from .retry import SeededRandom, seed_from_text

USAGE_TEXT = "usage: python3 main.py --edge-test <case-file>"
SAMPLE_VARIANTS = ("typical", "minimal", "maximal")
LETTERS = "abcdefghijklmnopqrstuvwxyz"
MAX_QUOTED_VALUE_CHARACTERS = 200
DATE_TIME_PATTERN = re.compile(
    r"^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2}):(\d{2})(\.\d+)?(Z|[+-](\d{2}):(\d{2}))$"
)
URI_PATTERN = re.compile(r"^([A-Za-z][A-Za-z0-9+.-]*):([^\s]*)$")
_SPECIAL_URI_SCHEMES = ("http", "https", "ws", "wss", "ftp")


class EdgeInfraError(Exception):
    """A problem with the case itself or with starting a node."""


class EdgeFailure(Exception):
    """A producer or consumer gave a wrong result."""


def sample_variant(index):
    return SAMPLE_VARIANTS[index % len(SAMPLE_VARIANTS)]


def random_index(count, random_source):
    return int(random_source() * count) % count


def random_letters(random_source, length):
    return "".join(LETTERS[random_index(len(LETTERS), random_source)] for _ in range(length))


def choose_string_length(schema, random_source, variant):
    minimum = int(schema.get("minLength", 0) or 0)
    maximum = schema.get("maxLength")
    if variant == "minimal":
        return minimum if maximum is None else min(minimum, int(maximum))
    if variant == "maximal":
        return int(maximum) if maximum is not None else max(minimum, 64)
    low = min(max(minimum, 1), int(maximum) if maximum is not None else max(minimum, 1))
    high = max(low, min(int(maximum) if maximum is not None else 40, 40))
    return low + int(random_source() * (high - low + 1))


def format_letters(schema, random_source, variant, fixed_length):
    if "minLength" not in schema and "maxLength" not in schema:
        return 8
    return max(1, choose_string_length(schema, random_source, variant) - fixed_length)


def generate_string(schema, random_source, variant):
    format_name = schema.get("format")
    if format_name == "date-time":
        minutes = int(random_source() * 525600)
        moment = datetime.datetime(2026, 1, 1, tzinfo=datetime.timezone.utc) + datetime.timedelta(minutes=minutes)
        return moment.strftime("%Y-%m-%dT%H:%M:%S.000Z")
    if format_name == "uri":
        prefix = "https://example.com/"
        return prefix + random_letters(random_source, format_letters(schema, random_source, variant, len(prefix)))
    if format_name == "email":
        suffix = "@example.com"
        return random_letters(random_source, format_letters(schema, random_source, variant, len(suffix))) + suffix
    return random_letters(random_source, choose_string_length(schema, random_source, variant))


def generate_sample(schema, random_source, variant):
    if not isinstance(schema, dict):
        return None
    enum_values = schema.get("enum")
    if isinstance(enum_values, list) and enum_values:
        return enum_values[random_index(len(enum_values), random_source)]
    schema_type = schema.get("type")
    if schema_type == "string":
        return generate_string(schema, random_source, variant)
    if schema_type == "integer":
        return int(random_source() * 1001)
    if schema_type == "number":
        return int(random_source() * 1001) / 10
    if schema_type == "boolean":
        return random_source() < 0.5
    if schema_type == "array":
        items = schema.get("items")
        if not isinstance(items, dict) or variant == "minimal":
            return []
        count = 1 if variant == "typical" else 3
        return [generate_sample(items, random_source, variant) for _ in range(count)]
    if schema_type == "object":
        required = schema.get("required") if isinstance(schema.get("required"), list) else []
        properties = schema.get("properties") if isinstance(schema.get("properties"), dict) else {}
        generated = {}
        for name in sorted(properties):
            if name in required or variant != "minimal":
                generated[name] = generate_sample(properties[name], random_source, variant)
        return generated
    return None


def has_type(value, schema_type):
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


def is_date_time(value):
    match = DATE_TIME_PATTERN.match(value)
    if match is None:
        return False
    offset_hour = int(match.group(9)) if match.group(9) is not None else 0
    offset_minute = int(match.group(10)) if match.group(10) is not None else 0
    if offset_hour >= 24 or offset_minute >= 60:
        return False
    try:
        year, month, day, hour, minute, second = [int(part) for part in match.groups()[:6]]
        datetime.datetime(year, month, day, hour, minute, second)
    except ValueError:
        return False
    return True


def is_uri(value):
    match = URI_PATTERN.match(value)
    if match is None:
        return False
    scheme, rest = match.group(1).lower(), match.group(2)
    if scheme in _SPECIAL_URI_SCHEMES:
        return rest.startswith("//") and len(rest) > 2
    return True


def quote_value(value):
    text = value if isinstance(value, str) else compact_json(value)
    if len(text) <= MAX_QUOTED_VALUE_CHARACTERS:
        return '"' + text + '"'
    return '"' + text[:MAX_QUOTED_VALUE_CHARACTERS] + '…"'


def validate_string(value, schema, path):
    problems = []
    length = len(value)
    enum_values = schema.get("enum")
    if isinstance(enum_values, list) and value not in enum_values:
        problems.append(f"{path} must be one of {compact_json(enum_values)}, got {quote_value(value)}")
    if isinstance(schema.get("minLength"), int) and length < schema["minLength"]:
        problems.append(f"{path} is shorter than minLength {schema['minLength']} (length {length})")
    if isinstance(schema.get("maxLength"), int) and length > schema["maxLength"]:
        problems.append(f"{path} is longer than maxLength {schema['maxLength']} (length {length})")
    format_name = schema.get("format")
    if format_name == "date-time" and not is_date_time(value):
        problems.append(f"{path} is not a date-time (RFC 3339), got {quote_value(value)}")
    if format_name == "uri" and not is_uri(value):
        problems.append(f"{path} is not a uri")
    if format_name == "email":
        parts = value.split("@")
        if len(parts) != 2 or not parts[0] or not parts[1]:
            problems.append(f"{path} is not an email")
    return problems


def validate_value(value, schema, path):
    if not isinstance(schema, dict):
        return []
    schema_type = schema.get("type")
    if not has_type(value, schema_type):
        if schema_type == "object":
            kind = "object" if value is not None and not isinstance(value, list) and not isinstance(value, str) else type(value).__name__
        else:
            kind = type(value).__name__
        return [f"{path} must be of type {schema_type}, got {kind}"]
    if isinstance(value, str):
        return validate_string(value, schema, path)
    if isinstance(value, list):
        items = schema.get("items")
        if not isinstance(items, dict):
            return []
        problems = []
        for index, item in enumerate(value):
            problems.extend(validate_value(item, items, f"{path}[{index}]"))
        return problems
    if isinstance(value, dict):
        problems = []
        required = schema.get("required") if isinstance(schema.get("required"), list) else []
        for name in required:
            if name not in value:
                problems.append(f"{path}.{name} is required")
        properties = schema.get("properties") if isinstance(schema.get("properties"), dict) else {}
        for name, property_schema in properties.items():
            if name in value:
                problems.extend(validate_value(value[name], property_schema, f"{path}.{name}"))
        return problems
    return []


def select_path(value, field_path):
    current = value
    for field in field_path or []:
        if not isinstance(current, dict) or field not in current:
            return False, None
        current = current[field]
    return True, current


def output_schema_of(node_id, edge_case):
    node = edge_case.get("nodes", {}).get(node_id)
    if not isinstance(node, dict):
        raise EdgeInfraError(f'edge case has no node "{node_id}"')
    schema_name = node.get("out_schema")
    if schema_name is None:
        raise EdgeInfraError(f'edge case has no output schema for node "{node_id}"')
    schema = edge_case.get("schemas", {}).get(schema_name)
    if not isinstance(schema, dict):
        raise EdgeInfraError(f'edge case has no output schema for node "{node_id}"')
    return schema


def build_inputs(node, edge_case, real_outputs, random_source, variant):
    inputs = {}
    for binding in node.get("inputs") or []:
        producer = binding.get("producer")
        if producer in real_outputs:
            source = real_outputs[producer]
        else:
            source = generate_sample(output_schema_of(producer, edge_case), random_source, variant)
        found, value = select_path(source, binding.get("path") or [])
        if found:
            inputs[binding.get("input")] = value
    return inputs


def eval_node(project_directory, orchestrator, node_id, inputs, temp_directory):
    case_path = os.path.join(temp_directory, "case.json")
    with open(case_path, "w", encoding="utf-8") as handle:
        json.dump({"inputs": inputs}, handle)
    result = run_eval_case(project_directory, orchestrator, node_id, case_path)
    status = result.get("status")
    if status == "ok" and "output" in result:
        return result["output"]
    if status == "node_error":
        raise EdgeFailure(str(result.get("error", "node failed")))
    if status == "error_infra":
        raise EdgeInfraError(str(result.get("infra_error", "the node could not start")))
    raise EdgeInfraError("the node eval result has an unexpected status")


def with_context(error_text, sentence_start):
    if error_text.startswith("[forge-infra]"):
        return error_text
    return sentence_start + error_text


def run_node_or_throw(project_directory, orchestrator, node_id, inputs, temp_directory, sentence_start):
    try:
        return eval_node(project_directory, orchestrator, node_id, inputs, temp_directory)
    except EdgeFailure as error:
        raise EdgeFailure(with_context(str(error), sentence_start)) from error
    except EdgeInfraError as error:
        raise EdgeInfraError("[forge-infra] " + str(error)) from error


def check_edge_sample(project_directory, orchestrator, edge_case, sample_index, temp_directory):
    variant = sample_variant(sample_index)
    random_source = SeededRandom(seed_from_text(f"{edge_case['from']}__{edge_case['to']}:{sample_index}"))
    producer_id, consumer_id = edge_case["from"], edge_case["to"]
    producer = edge_case.get("nodes", {}).get(producer_id)
    consumer = edge_case.get("nodes", {}).get(consumer_id)
    if not isinstance(producer, dict) or not isinstance(consumer, dict):
        raise EdgeInfraError("edge case is missing the producer or the consumer node")

    producer_inputs = build_inputs(producer, edge_case, {}, random_source, variant)
    producer_output = run_node_or_throw(
        project_directory, orchestrator, producer_id, producer_inputs, temp_directory,
        f"producer {producer_id} failed on sample {sample_index}: ",
    )
    producer_problems = validate_value(producer_output, output_schema_of(producer_id, edge_case), "$")
    if producer_problems:
        raise EdgeFailure(
            f"producer {producer_id} output does not match {producer.get('out_schema')}: {'; '.join(producer_problems)}"
        )
    consumer_inputs = build_inputs(consumer, edge_case, {producer_id: producer_output}, random_source, variant)
    consumer_output = run_node_or_throw(
        project_directory, orchestrator, consumer_id, consumer_inputs, temp_directory,
        f"consumer {consumer_id} rejected the output of {producer_id} on sample {sample_index}: ",
    )
    if consumer.get("out_schema") is None:
        return
    consumer_problems = validate_value(consumer_output, output_schema_of(consumer_id, edge_case), "$")
    if consumer_problems:
        raise EdgeFailure(
            f"consumer {consumer_id} output does not match {consumer.get('out_schema')}: {'; '.join(consumer_problems)}"
        )


def run_edge_case(project_directory, orchestrator, case_path):
    """Runs every sample of one edge case and returns one JSON line and its exit code."""
    try:
        with open(case_path, encoding="utf-8") as handle:
            edge_case = json.load(handle)
    except (OSError, ValueError) as error:
        return {"schema_version": 1, "edge": "error_infra", "failure": f"cannot read the edge case: {error}"}, 1
    if not isinstance(edge_case, dict) or edge_case.get("schema_version") != 1:
        return {"schema_version": 1, "edge": "error_infra", "failure": "edge case must have schema_version 1"}, 1
    samples = edge_case.get("samples")
    if not isinstance(samples, int) or isinstance(samples, bool) or samples < 1:
        return {"schema_version": 1, "edge": "error_infra", "failure": "an edge case needs at least one sample"}, 1
    line = {
        "schema_version": 1, "edge": "ok", "from": edge_case.get("from", ""), "to": edge_case.get("to", ""),
        "samples": samples,
    }
    temp_directory = tempfile.mkdtemp(prefix="forge-edge-")
    try:
        for sample_index in range(samples):
            check_edge_sample(project_directory, orchestrator, edge_case, sample_index, temp_directory)
    except EdgeInfraError as error:
        line["edge"] = "error_infra"
        line["failure"] = str(error)
        return line, 1
    except EdgeFailure as error:
        line["edge"] = "failed"
        line["failure"] = str(error)
        return line, 1
    except Exception as error:  # noqa: BLE001 - a broken case or node is reported as one result line
        line["edge"] = "error_infra"
        line["failure"] = f"{type(error).__name__}: {error}"
        return line, 1
    finally:
        import shutil
        shutil.rmtree(temp_directory, ignore_errors=True)
    return line, 0
