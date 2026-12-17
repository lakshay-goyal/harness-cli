"""The fixture connector, fixture model and simulated write gate shared by --eval-node and --simulate."""

import hashlib
import json
import os

from .errors import ConnectorCallError, LlmOutputError, WorkflowError
from .files import append_json_line, canonical_json, format_time
from .llm_client import LlmResponse

LLM_FIXTURE_FILE = "llm_responses.json"
CONNECTOR_FIXTURE_FILE = "connector_responses.json"


def read_fixture_json(path, fallback):
    """Reads one fixture JSON file, or returns fallback when it does not exist."""
    if not os.path.isfile(path):
        return fallback
    with open(path, encoding="utf-8") as handle:
        return json.load(handle)


class FixtureConnector:
    """Answers connector calls from one connector fixture file, one call at a time."""

    def __init__(self, fixture_file):
        if not isinstance(fixture_file, dict) or fixture_file.get("schema_version") != 1:
            raise WorkflowError("connector_fixture_error", "fixtures", "connector fixture must be schema_version 1")
        self.name = str(fixture_file.get("connector", "fixtures"))
        self.calls = list(fixture_file.get("calls") or [])
        self.used = [False] * len(self.calls)

    def call(self, operation, input_value, idempotency_key=None):
        index = self._next_unused(operation)
        if index < 0:
            raise WorkflowError("connector_fixture_error", operation, f"connector fixture {self.name}.{operation}: exhausted")
        fixture = self.calls[index]
        if fixture.get("input") is not None and canonical_json(fixture["input"]) != canonical_json(input_value):
            raise WorkflowError("connector_fixture_error", operation, f"connector fixture {self.name}.{operation}: input mismatch")
        if fixture.get("repeat") is not True:
            self.used[index] = True
        failure = fixture.get("failure")
        if failure is not None:
            if "status" in failure:
                raise ConnectorCallError(self.name, operation, "status", failure["status"], failure.get("retry_after_seconds"))
            if "timeout" in failure:
                raise ConnectorCallError(self.name, operation, "timeout")
            raise ConnectorCallError(self.name, operation, "malformed")
        return fixture.get("result")

    def _next_unused(self, operation):
        for index, fixture in enumerate(self.calls):
            if fixture.get("operation") == operation and not self.used[index]:
                return index
        return -1

    def close(self):
        pass


def empty_fixture_connector():
    """The connector a simulation uses when tests/fixtures/connector_responses.json is missing."""
    return FixtureConnector({"schema_version": 1, "connector": "fixtures", "calls": []})


class FixtureLlm:
    """Answers model calls from a recorded list, in order; the last answer repeats across fires."""

    def __init__(self, responses):
        self.responses = list(responses)
        self.index = 0

    def complete(self, request):
        if not self.responses:
            raise LlmOutputError("none", "fixture_exhausted")
        raw = self.responses[min(self.index, len(self.responses) - 1)]
        self.index += 1
        return LlmResponse(
            text=raw.get("text", ""),
            json=raw.get("json"),
            model=raw.get("model", "fixture"),
            stop_reason=raw.get("stop_reason", raw.get("stopReason", "end_turn")),
            input_tokens=raw.get("input_tokens", raw.get("inputTokens", 0)),
            output_tokens=raw.get("output_tokens", raw.get("outputTokens", 0)),
        )


def fixture_llm_from_file(path):
    """Builds a FixtureLlm from a recorded JSON array; a missing file means an empty list."""
    parsed = read_fixture_json(path, [])
    if not isinstance(parsed, list):
        raise WorkflowError("llm_fixture_invalid", "fixtures", f"{os.path.basename(path)} must hold a JSON array")
    return FixtureLlm(parsed)


def simulated_result(definition, schemas, idempotency_key, clock_moment):
    """Builds the fake output of a simulated write from the node's output schema."""
    schema_name = definition.get("output_schema")
    schema = (schemas or {}).get(schema_name) if schema_name else None
    properties = schema.get("properties") if isinstance(schema, dict) else None
    if not isinstance(properties, dict):
        return {"simulated": True}
    result = {}
    for field_name, field_schema in properties.items():
        result[field_name] = _placeholder(field_schema, idempotency_key, clock_moment)
    result["simulated"] = True
    return result


def _placeholder(field_schema, idempotency_key, clock_moment):
    schema = field_schema if isinstance(field_schema, dict) else {}
    if isinstance(schema.get("enum"), list) and schema["enum"]:
        return schema["enum"][0]
    if schema.get("type") == "string" and schema.get("format") == "date-time":
        return format_time(clock_moment)
    if schema.get("type") == "string":
        return "sim-" + hashlib.sha256(idempotency_key.encode("utf-8")).hexdigest()[:12]
    if schema.get("type") in ("integer", "number"):
        return 0
    if schema.get("type") == "boolean":
        return False
    if schema.get("type") == "array":
        return []
    if schema.get("type") == "object":
        return {}
    return None


class SimulatedEffectGate:
    """The simulate-mode write gate: it writes one ledger line and returns a fake result, never a connector."""

    mode = "simulate"

    def __init__(self, workflow, ledger_path, clock):
        self.workflow = workflow
        self.ledger_path = ledger_path
        self.clock = clock

    def perform(self, request):
        if request.get("effects") not in ("write", "external_write"):
            raise WorkflowError("effect_gate_refused", request.get("node_id", ""), "the effect gate only passes writes")
        definition = self.workflow.nodes.get(request["node_id"], {})
        entry = {
            "schema_version": 1,
            "at": format_time(self.clock.now()),
            "run_id": request["run_id"],
            "node_id": request["node_id"],
            "connector": request["connector"],
            "operation": request["operation"],
            "effects": request["effects"],
            "payload": request["payload"],
            "idempotency_key": request["idempotency_key"],
        }
        append_json_line(self.ledger_path, entry)
        result = simulated_result(definition, self.workflow.schemas, request["idempotency_key"], self.clock.now())
        return {"mode": "simulate", "status": "performed", "result": result}
