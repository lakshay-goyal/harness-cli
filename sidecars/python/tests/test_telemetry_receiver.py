"""The receiver of the SDK's telemetry on 127.0.0.1, which keeps the ids of helper calls (012 S08, D66)."""

import asyncio
import os
import re
from urllib.parse import urlsplit

import pytest

from fakes.fake_sdk import FakeAgentSdk, FakeAgentSession, RaiseStep, TelemetryStep, WaitForCancelStep, model_call_messages, result_message
from fakes.fake_telemetry import api_request, post_telemetry, telemetry_body
from fakes.host_builder import ALLOW_ANSWER, build_test_services, run_params
from forge_sidecar.agent_runner import run_agent
from forge_sidecar.host_services import RunHandle, request_run_abort
from forge_sidecar.telemetry_receiver import MAX_EXPORT_BYTES, start_telemetry_receiver

PAGE_READ = api_request("gen-2", "m/one", "web_fetch_apply")
MAIN_LOOP_CALL = api_request("gen-1", "m/one", "sdk")
KEPT_CALLS = [{"generation_id": "gen-2", "model": "m/one"}]
TELEMETRY_VARIABLES = [
    "CLAUDE_CODE_ENABLE_TELEMETRY", "OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", "OTEL_EXPORTER_OTLP_LOGS_PROTOCOL", "OTEL_LOGS_EXPORTER",
    "OTEL_LOGS_EXPORT_INTERVAL",
]


def assert_closed(environment: dict) -> None:
    """Nobody listens at the address any more."""
    with pytest.raises(OSError):
        post_telemetry(environment, "{}")


def test_the_receiver_keeps_only_the_generation_id_and_the_model_of_helper_calls():
    receiver = start_telemetry_receiver({})
    assert receiver is not None

    status = post_telemetry(receiver.environment, telemetry_body([MAIN_LOOP_CALL, PAGE_READ]))
    receiver.close()

    assert status == 200
    assert receiver.helper_calls == KEPT_CALLS
    assert "secret" not in repr(vars(receiver)), "no prompt and no account data is kept"
    assert_closed(receiver.environment)


def test_the_receiver_listens_on_this_computer_only_and_leaves_content_logging_off():
    receiver = start_telemetry_receiver({})
    assert receiver is not None
    receiver.close()

    assert re.fullmatch(r"http://127\.0\.0\.1:\d+/[0-9a-f-]{36}/v1/logs", receiver.environment["OTEL_EXPORTER_OTLP_LOGS_ENDPOINT"])
    assert sorted(receiver.environment) == sorted(TELEMETRY_VARIABLES), "only the logs are sent here, and no option logs content"


def test_the_receiver_ignores_odd_telemetry():
    receiver = start_telemetry_receiver({})
    assert receiver is not None
    odd_calls = [api_request("req_anthropic", "m/one", "x"), api_request(7, "m/one", "x"), api_request("gen-3", " ", "x")]

    for body in ["not json", "null", '{"resourceLogs":[null,{"scopeLogs":"odd"}]}', telemetry_body(odd_calls)]:
        assert post_telemetry(receiver.environment, body) == 200
    receiver.close()

    assert receiver.helper_calls == []


def test_the_receiver_drops_an_export_that_is_too_large_and_keeps_listening():
    receiver = start_telemetry_receiver({})
    assert receiver is not None
    too_large = telemetry_body([PAGE_READ]) + " " * MAX_EXPORT_BYTES

    assert post_telemetry(receiver.environment, too_large) == 413
    assert receiver.helper_calls == []
    assert post_telemetry(receiver.environment, telemetry_body([PAGE_READ])) == 200
    receiver.close()

    assert receiver.helper_calls == KEPT_CALLS


def test_the_receiver_counts_a_call_once_when_its_export_is_sent_again():
    receiver = start_telemetry_receiver({})
    assert receiver is not None

    post_telemetry(receiver.environment, telemetry_body([PAGE_READ]))
    post_telemetry(receiver.environment, telemetry_body([PAGE_READ, api_request("gen-3", "m/one", "web_fetch_apply")]))
    receiver.close()

    assert [call["generation_id"] for call in receiver.helper_calls] == ["gen-2", "gen-3"]


def test_the_receiver_listens_on_127_0_0_1_and_not_on_every_address():
    receiver = start_telemetry_receiver({})
    assert receiver is not None
    address = receiver.socket.getsockname()[0]
    receiver.close()

    assert address == "127.0.0.1"


def test_two_receivers_at_once_do_not_mix_their_calls():
    first = start_telemetry_receiver({})
    second = start_telemetry_receiver({})
    assert first is not None and second is not None
    first_address = urlsplit(first.environment["OTEL_EXPORTER_OTLP_LOGS_ENDPOINT"])
    second_address = urlsplit(second.environment["OTEL_EXPORTER_OTLP_LOGS_ENDPOINT"])

    # The path of the second run on the port of the first: what a late export to a port used again looks like.
    wrong_address = {"OTEL_EXPORTER_OTLP_LOGS_ENDPOINT": f"http://{first_address.netloc}{second_address.path}"}
    assert post_telemetry(wrong_address, telemetry_body([PAGE_READ])) == 404
    post_telemetry(second.environment, telemetry_body([PAGE_READ]))
    first.close()
    second.close()

    assert first.helper_calls == []
    assert second.helper_calls == KEPT_CALLS


@pytest.mark.parametrize("name", ["CLAUDE_CODE_ENABLE_TELEMETRY", "OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_METRICS_EXPORTER", "http_proxy", "HTTPS_PROXY"])
def test_there_is_no_receiver_when_the_user_has_telemetry_or_a_proxy(name):
    assert start_telemetry_receiver({name: "set"}) is None


def test_a_blank_variable_is_not_set():
    receiver = start_telemetry_receiver({"OTEL_LOGS_EXPORTER": "", "PATH": "/bin"})
    assert receiver is not None
    receiver.close()


def run_with_telemetry(script: list, api_requests: list[dict], abort: bool = False, **params: object) -> tuple[dict, dict | None]:
    """Runs one agent.run and returns its result and the environment of the SDK's child process."""
    telemetry = [TelemetryStep(telemetry_body(api_requests))] if api_requests else []
    session = FakeAgentSession([*telemetry, *script])
    services, _, _ = build_test_services(agent_sdk=FakeAgentSdk([session]), answers=[ALLOW_ANSWER])

    async def run() -> dict:
        handle = RunHandle()
        handle.task = asyncio.ensure_future(run_agent(run_params(**params), services, handle))
        while abort and session.steps_started < len(session.script):
            await asyncio.sleep(0.005)
        if abort:
            request_run_abort(handle, "aborted", "run aborted")
        return (await handle.task).result

    result = asyncio.run(run())
    return result, session.options.environment


@pytest.mark.parametrize(("script", "stop_reason", "abort"), [
    ([result_message()], "completed", False),
    (model_call_messages("gen-1", 200, 1), "budget", False),
    ([WaitForCancelStep()], "aborted", True),
    ([RaiseStep(RuntimeError("boom"))], "error", False),
])
def test_run_agent_sends_the_ids_of_the_helper_calls_and_always_closes_the_receiver(script, stop_reason, abort):
    result, environment = run_with_telemetry(script, [MAIN_LOOP_CALL, PAGE_READ], abort, token_budget=100)

    assert result["stop_reason"] == stop_reason
    assert result["usage"]["helper_calls"] == KEPT_CALLS
    assert_closed(environment)


def test_run_agent_without_any_telemetry_has_no_helper_calls():
    result, environment = run_with_telemetry([result_message()], [])

    assert "helper_calls" not in result["usage"]
    assert environment["CLAUDE_CODE_ENABLE_TELEMETRY"] == "1"
    assert "CLAUDE_CODE_ENABLE_TELEMETRY" not in os.environ, "the variables are only for the SDK's child process"


def test_run_agent_leaves_the_users_own_telemetry_alone(monkeypatch):
    monkeypatch.setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "https://telemetry.example")

    result, environment = run_with_telemetry([result_message()], [])

    assert environment is None, "the SDK gets no changed environment"
    assert "helper_calls" not in result["usage"]
