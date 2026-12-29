"""The runtime's parts on their own: effect gate, idempotency store, retry, canonical JSON and the LLM client."""

import json

import pytest

from conftest import RUN_ID, FakeClock, FakeConnector, status_failure
from forge_runtime.connectors import ConnectorRegistry, call_mapped, connectors_file_path
from forge_runtime.effect_gate import EffectGate
from forge_runtime.errors import (
    ConnectorError,
    EffectGateError,
    IdempotencyError,
    LlmConfigurationError,
    LlmOutputError,
    LlmRequestError,
    RetryExhaustedError,
    WorkflowError,
)
from forge_runtime.files import canonical_json, format_time
from forge_runtime.idempotency_store import IdempotencyStore
from forge_runtime.llm_client import LlmRequest, OpenRouterLlmClient, read_saved_openrouter_api_key, to_openrouter_model
from forge_runtime.output_shape import gives_its_own_fields
from forge_runtime.retry import SeededRandom, seed_from_text, with_retry


class OneConnectorRegistry:
    def __init__(self, connector):
        self.connector = connector

    def get(self, name):
        return self.connector


def write_request(**changes):
    request = {
        "run_id": RUN_ID,
        "node_id": "send",
        "connector": "gmail",
        "operation": "send_mail",
        "effects": "external_write",
        "payload": {"to": "referrer@example.com"},
        "idempotency_key": "k" * 64,
    }
    request.update(changes)
    return request


def test_the_effect_gate_sends_a_valid_write_once_with_its_key():
    connector = FakeConnector("gmail", [{"message_id": "m-1"}])

    result = EffectGate(OneConnectorRegistry(connector)).perform(write_request())

    assert result == {"mode": "live", "status": "performed", "result": {"message_id": "m-1"}}
    assert connector.calls == [{"operation": "send_mail", "input": {"to": "referrer@example.com"}, "idempotency_key": "k" * 64}]


@pytest.mark.parametrize(
    "changes, reason",
    [
        ({"effects": "read"}, "not_a_write"),
        ({"run_id": "../escape"}, "invalid_request"),
        ({"node_id": "Send"}, "invalid_request"),
        ({"operation": " "}, "invalid_request"),
        ({"idempotency_key": ""}, "invalid_request"),
        ({"payload": {"when": object()}}, "invalid_request"),
        ({"connector": "slack"}, "connector_mismatch"),
    ],
)
def test_the_effect_gate_refuses_a_bad_write_before_calling_the_connector(changes, reason):
    connector = FakeConnector("gmail", [{"message_id": "m-1"}])

    with pytest.raises(EffectGateError) as raised:
        EffectGate(OneConnectorRegistry(connector)).perform(write_request(**changes))

    assert raised.value.reason == reason
    assert raised.value.code == "effect_gate_refused"
    assert connector.calls == []


def test_perform_once_skips_a_committed_key_and_returns_its_outcome(tmp_path):
    clock = FakeClock()
    path = str(tmp_path / "idempotency.jsonl")
    calls = []

    first = IdempotencyStore(path, clock).perform_once("key-1", "unsafe", RUN_ID, "send", lambda: calls.append(1) or {"id": 7})
    second = IdempotencyStore(path, clock).perform_once("key-1", "unsafe", RUN_ID, "send", lambda: calls.append(1) or {"id": 8})

    assert first == ("performed", {"id": 7})
    assert second == ("skipped", {"id": 7})
    assert calls == [1]


def test_perform_once_replays_a_begun_safe_key_and_refuses_a_begun_unsafe_key(tmp_path):
    clock = FakeClock()
    path = tmp_path / "idempotency.jsonl"
    begun = {"schema_version": 1, "key": "key-1", "state": "begun", "at": format_time(clock.now()), "run_id": RUN_ID, "node_id": "send"}
    path.write_text(json.dumps(begun) + "\n")

    with pytest.raises(IdempotencyError) as raised:
        IdempotencyStore(str(path), clock).perform_once("key-1", "unsafe", RUN_ID, "send", lambda: "sent")
    replayed = IdempotencyStore(str(path), clock).perform_once("key-1", "safe", RUN_ID, "send", lambda: "sent")

    assert raised.value.reason == "unresolved"
    assert replayed == ("replayed", "sent")


def test_the_idempotency_log_drops_a_torn_last_line_and_refuses_a_corrupt_one(tmp_path):
    clock = FakeClock()
    path = tmp_path / "idempotency.jsonl"
    path.write_text('{"schema_version": 1, "key": "a", "state": "committed", "at": "x", "run_id": "r", "node_id": "n"}\n{"schema_ver')

    store = IdempotencyStore(str(path), clock)
    store.perform_once("key-2", "safe", RUN_ID, "send", lambda: "ok")

    assert store.lookup("a")[0] == "committed"
    assert [json.loads(line)["key"] for line in path.read_text().splitlines()] == ["a", "key-2", "key-2"]
    path.write_text("not json\n")
    with pytest.raises(Exception) as raised:
        IdempotencyStore(str(path), clock)
    assert raised.value.reason == "corrupt_line"


def test_with_retry_waits_with_retry_after_and_gives_up_after_max_retries():
    clock = FakeClock()
    policy = {"retryOn": ["429"], "maxRetries": 2, "backoff": "fixed", "respectRetryAfter": True,
              "baseDelayMilliseconds": 100, "maxDelayMilliseconds": 100, "maxRetryAfterSeconds": 10, "seed": 1}
    attempts = []

    def always_429():
        attempts.append(1)
        raise ConnectorError("gmail", "send_mail", 429, 3)

    with pytest.raises(RetryExhaustedError) as raised:
        with_retry(always_429, policy, clock)

    assert raised.value.reason == "attempts_exhausted"
    assert len(attempts) == 3
    assert clock.sleeps == [3000, 3000]


def test_with_retry_never_retries_a_4xx_other_than_429():
    clock = FakeClock()
    policy = {"retryOn": ["429", "5xx"], "maxRetries": 3, "backoff": "none", "respectRetryAfter": False,
              "baseDelayMilliseconds": 1, "maxDelayMilliseconds": 1, "maxRetryAfterSeconds": 0, "seed": 1}

    def refused():
        raise status_failure("gmail", "send", 404)

    with pytest.raises(ConnectorError) as raised:
        with_retry(lambda: call_mapped(refused), policy, clock)

    assert raised.value.status == 404

    assert clock.sleeps == []


def test_the_seeded_random_source_matches_the_typescript_mulberry32():
    random = SeededRandom(1)

    values = [random() for _ in range(3)]

    assert values == [0.6270739405881613, 0.002735721180215478, 0.5274470399599522]
    assert seed_from_text("run-20261128T090000-3fa9c1:send") == 3235946022
    assert seed_from_text("") == 2166136261


def test_canonical_json_sorts_keys_and_writes_whole_floats_like_javascript():
    assert canonical_json({"b": 2.0, "a": [1.5, float("nan")], "c": "é"}) == '{"a":[1.5,null],"b":2,"c":"é"}'


def test_the_connector_registry_reports_a_missing_connectors_file(tmp_path):
    registry = ConnectorRegistry(str(tmp_path), lambda name, command, args: None)

    with pytest.raises(WorkflowError) as raised:
        registry.get("gmail")

    assert raised.value.code == "connector_not_configured"
    assert raised.value.node_id == "connectors"


@pytest.mark.parametrize(
    "in_export, in_project, project_variable, expected",
    [
        (True, True, True, "export"),
        (False, True, True, "project"),
        (False, False, True, "export"),
        (False, True, False, "export"),
    ],
)
def test_connectors_json_is_read_from_the_export_else_from_the_forge_project(tmp_path, in_export, in_project, project_variable, expected):
    export_directory = tmp_path / "project" / "exports" / "python"
    export_directory.mkdir(parents=True)
    project_directory = tmp_path / "project"
    if in_export:
        (export_directory / "connectors.json").write_text("{}", encoding="utf-8")
    if in_project:
        (project_directory / "connectors.json").write_text("{}", encoding="utf-8")
    environment = {"FORGE_PROJECT_DIR": str(project_directory)} if project_variable else {}

    path = connectors_file_path(str(export_directory), environment)

    expected_directory = export_directory if expected == "export" else project_directory
    assert path == str(expected_directory / "connectors.json")


def test_the_openrouter_client_posts_a_messages_request_and_parses_the_json():
    sent = []

    def send(url, headers, body, timeout_seconds):
        sent.append((url, headers, body))
        return {"content": [{"type": "text", "text": '{"subject": "Hi"}'}], "model": "m", "stop_reason": "end_turn",
                "usage": {"input_tokens": 3, "output_tokens": 4}}

    schema = {"type": "object", "additionalProperties": False}
    response = OpenRouterLlmClient("test-key", send=send).complete(LlmRequest(prompt="Draft", max_tokens=10, output_schema=schema))

    url, headers, body = sent[0]
    assert url == "https://openrouter.ai/api/v1/messages"
    assert headers["authorization"] == "Bearer test-key"
    assert body["model"] == "anthropic/claude-opus-5.5"
    assert body["output_config"] == {"format": {"type": "json_schema", "schema": schema}}
    assert response.json == {"subject": "Hi"}
    assert (response.input_tokens, response.output_tokens) == (3, 4)


def test_the_openrouter_client_fails_closed_on_a_refusal_and_a_blank_prompt():
    def refuse(url, headers, body, timeout_seconds):
        return {"content": [], "model": "m", "stop_reason": "refusal", "usage": {}}

    client = OpenRouterLlmClient("test-key", send=refuse)

    with pytest.raises(LlmOutputError):
        client.complete(LlmRequest(prompt="Draft", max_tokens=10))
    with pytest.raises(LlmRequestError):
        client.complete(LlmRequest(prompt=" ", max_tokens=10))


def test_the_saved_key_is_read_from_credentials_json_and_its_absence_is_typed(tmp_path):
    with pytest.raises(LlmConfigurationError):
        read_saved_openrouter_api_key(str(tmp_path))
    (tmp_path / "credentials.json").write_text(json.dumps({"schema_version": 1, "openrouter_api_key": "test-key"}))

    assert read_saved_openrouter_api_key(str(tmp_path)) == "test-key"


@pytest.mark.parametrize(
    "model, openrouter_model",
    [("claude-opus-5-5", "anthropic/claude-opus-5.5"), ("claude-haiku-5-5-20261001", "anthropic/claude-haiku-5.5"),
     ("openai/gpt-5", "openai/gpt-5"), ("claude-instant", "anthropic/claude-instant")],
)
def test_model_ids_become_openrouter_ids_like_the_go_side(model, openrouter_model):
    assert to_openrouter_model(model) == openrouter_model


@pytest.mark.parametrize("kind, block, expected", [
    ("trigger", None, True),
    ("action", None, True),
    ("store", None, True),
    ("check", None, True),
    ("branch", None, True),
    ("human", None, True),
    ("llm", None, False),
    ("agent", None, False),
    ("transform", None, False),
    ("transform", "list.limit", True),
    ("transform", "code.custom", True),
    ("transform", "", False),
    ("llm", "text.write", False),
    ("agent", "agent.task", False),
])
def test_only_a_model_or_a_written_body_must_keep_to_the_fields_the_design_names(kind, block, expected):
    assert gives_its_own_fields({"kind": kind, "block": block}) is expected
