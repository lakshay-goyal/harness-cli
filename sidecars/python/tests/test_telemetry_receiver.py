"""The receiver of the SDK's telemetry on 127.0.0.1, which keeps the ids of helper calls (012 S08, D66)."""

import asyncio
import http.client
import os
import re
import socket
import struct
import time
from urllib.parse import urlsplit

import pytest

from fakes.fake_sdk import FakeAgentSdk, FakeAgentSession, RaiseStep, TelemetryStep, WaitForCancelStep, model_call_messages, result_message
from fakes.fake_settings import EMPTY_HOME, FORGE_PROVIDER, NO_POLICY, FakeSettings
from fakes.fake_telemetry import api_request, post_telemetry, telemetry_body
from fakes.host_builder import ALLOW_ANSWER, build_test_services, run_params
from forge_sidecar.agent_runner import run_agent
from forge_sidecar.host_services import RunHandle, request_run_abort
from forge_sidecar.telemetry_receiver import MAX_EXPORT_BYTES, LogsRequestHandler, TelemetryReceiver, start_telemetry_receiver
from forge_sidecar.telemetry_settings import PolicyPlaces

PAGE_READ = api_request("gen-2", "m/one", "web_fetch_apply")
MAIN_LOOP_CALL = api_request("gen-1", "m/one", "sdk")
KEPT_CALLS = [{"generation_id": "gen-2", "model": "m/one"}]
TELEMETRY_VARIABLES = [
    "CLAUDE_CODE_ENABLE_TELEMETRY", "OTEL_EXPORTER_OTLP_LOGS_ENDPOINT", "OTEL_EXPORTER_OTLP_LOGS_PROTOCOL", "OTEL_LOGS_EXPORTER",
    "OTEL_LOGS_EXPORT_INTERVAL",
]


def start_receiver(variables: dict | None = None) -> TelemetryReceiver | None:
    """Starts a receiver for a user who has the given variables and no settings."""
    return start_telemetry_receiver({**FORGE_PROVIDER, "HOME": EMPTY_HOME, **(variables or {})}, NO_POLICY)


def post_in_chunks(environment: dict, parts: list[str]) -> int:
    """Posts a body without its length, part by part, and returns the HTTP status."""
    address = urlsplit(environment["OTEL_EXPORTER_OTLP_LOGS_ENDPOINT"])
    connection = http.client.HTTPConnection(address.netloc, timeout=5)
    try:
        connection.request("POST", address.path, iter(part.encode() for part in parts), encode_chunked=True, headers={"Transfer-Encoding": "chunked"})
        return connection.getresponse().status
    finally:
        connection.close()


def assert_closed(environment: dict) -> None:
    """Nobody listens at the address any more."""
    with pytest.raises(OSError):
        post_telemetry(environment, "{}")


def test_the_receiver_keeps_only_the_generation_id_and_the_model_of_helper_calls():
    receiver = start_receiver()
    assert receiver is not None

    status = post_telemetry(receiver.environment, telemetry_body([MAIN_LOOP_CALL, PAGE_READ]))
    receiver.close()

    assert status == 200
    assert receiver.helper_calls == KEPT_CALLS
    assert "secret" not in repr(vars(receiver)), "no prompt and no account data is kept"
    assert_closed(receiver.environment)


def test_the_receiver_listens_on_this_computer_only_and_leaves_content_logging_off():
    receiver = start_receiver()
    assert receiver is not None
    receiver.close()

    assert re.fullmatch(r"http://127\.0\.0\.1:\d+/[0-9a-f-]{36}/v1/logs", receiver.environment["OTEL_EXPORTER_OTLP_LOGS_ENDPOINT"])
    assert sorted(receiver.environment) == sorted(TELEMETRY_VARIABLES), "only the logs are sent here, and no option logs content"


def test_the_receiver_ignores_odd_telemetry():
    receiver = start_receiver()
    assert receiver is not None
    odd_calls = [api_request("req_anthropic", "m/one", "x"), api_request(7, "m/one", "x"), api_request("gen-3", " ", "x")]

    for body in ["not json", "null", '{"resourceLogs":[null,{"scopeLogs":"odd"}]}', telemetry_body(odd_calls)]:
        assert post_telemetry(receiver.environment, body) == 200
    receiver.close()

    assert receiver.helper_calls == []


@pytest.mark.parametrize(("body", "expected"), [
    pytest.param(telemetry_body([api_request("req_anthropic", "m/one", "x")]), True, id="an id of another provider"),
    pytest.param(telemetry_body([api_request(7, "m/one", "x")]), True, id="an id that is not text"),
    pytest.param(telemetry_body([api_request("gen-3", " ", "x")]), True, id="no model"),
    pytest.param(telemetry_body([PAGE_READ, api_request("req_anthropic", "m/one", "x")]), True, id="next to a readable call"),
    pytest.param("not json", True, id="an export that is not JSON"),
    pytest.param(telemetry_body([PAGE_READ]) + " " * MAX_EXPORT_BYTES, True, id="an export that is too large"),
    pytest.param(telemetry_body([PAGE_READ]), False, id="only readable calls"),
    pytest.param(telemetry_body([api_request("", "m/one", "sdk")]), False, id="a main call without an id, which the SDK's messages have too"),
    pytest.param("{}", False, id="an export without log records"),
])
def test_the_receiver_notes_that_it_could_not_read_a_helper_call(body, expected):
    """D103 (F05): a helper call that cannot be read has a cost all the same, so Forge must hear about it."""
    receiver = start_receiver()
    assert receiver is not None

    post_telemetry(receiver.environment, body)
    receiver.close()

    assert receiver.has_unreadable_calls is expected


def send_half_an_export(environment: dict) -> socket.socket:
    """Sends the head of an export and only part of the body it promises, and keeps the connection open."""
    address = urlsplit(environment["OTEL_EXPORTER_OTLP_LOGS_ENDPOINT"])
    connection = socket.create_connection((address.hostname, address.port), timeout=2)
    connection.sendall(f"POST {address.path} HTTP/1.1\r\nContent-Length: 1000\r\n\r\n{{".encode())
    return connection


def wait_for_unreadable_calls(receiver: TelemetryReceiver) -> bool:
    """Gives the receiver's thread up to 3 seconds to note that it could not read a call."""
    for _ in range(150):
        if receiver.has_unreadable_calls:
            break
        time.sleep(0.02)
    return receiver.has_unreadable_calls


def test_the_receiver_notes_an_export_that_is_reset_halfway_and_counts_its_resend_once():
    """D98, D103, D106: a half-read export may hold a helper call, so the run is an estimate."""
    receiver = start_receiver()
    assert receiver is not None

    connection = send_half_an_export(receiver.environment)
    connection.setsockopt(socket.SOL_SOCKET, socket.SO_LINGER, struct.pack("ii", 1, 0))  # close with a reset
    connection.close()
    noted = wait_for_unreadable_calls(receiver)
    assert post_telemetry(receiver.environment, telemetry_body([PAGE_READ])) == 200
    receiver.close()

    assert noted
    assert receiver.helper_calls == KEPT_CALLS


def test_the_receiver_notes_an_export_that_stalls_halfway(monkeypatch):
    monkeypatch.setattr(LogsRequestHandler, "timeout", 0.2)  # not the 5 real seconds
    receiver = start_receiver()
    assert receiver is not None

    connection = send_half_an_export(receiver.environment)
    noted = wait_for_unreadable_calls(receiver)
    connection.close()
    receiver.close()

    assert noted


def wait_until_reading(receiver: TelemetryReceiver) -> None:
    """Waits until the receiver has begun to read an export, so a test never closes it too early."""
    for _ in range(250):
        if receiver.open_export_count > 0:
            return
        time.sleep(0.02)
    raise AssertionError("the receiver did not begin to read")


def test_closing_the_receiver_notes_an_export_that_is_still_open():
    """D98 (F08): close() does not wait for a half-read export, so it must count as unreadable at once."""
    receiver = start_receiver()
    assert receiver is not None

    connection = send_half_an_export(receiver.environment)
    wait_until_reading(receiver)
    receiver.close()
    noted = receiver.has_unreadable_calls
    connection.close()

    assert noted


def test_an_export_stays_open_until_its_helper_calls_are_kept(monkeypatch):
    """close() between reading an export and keeping its calls must still see it as open (F08)."""
    receiver = start_receiver()
    assert receiver is not None
    open_counts = []
    monkeypatch.setattr(receiver, "keep_helper_calls", lambda body: open_counts.append(receiver.open_export_count))

    post_telemetry(receiver.environment, telemetry_body([PAGE_READ]))
    receiver.close()

    assert open_counts == [1]


def test_closing_the_receiver_after_a_finished_export_notes_nothing():
    receiver = start_receiver()
    assert receiver is not None

    assert post_telemetry(receiver.environment, telemetry_body([PAGE_READ])) == 200
    receiver.close()

    assert receiver.has_unreadable_calls is False
    assert receiver.open_export_count == 0


def test_the_receiver_drops_an_export_that_is_too_large_and_keeps_listening():
    receiver = start_receiver()
    assert receiver is not None
    too_large = telemetry_body([PAGE_READ]) + " " * MAX_EXPORT_BYTES

    assert post_telemetry(receiver.environment, too_large) == 413
    assert receiver.helper_calls == []
    assert post_telemetry(receiver.environment, telemetry_body([PAGE_READ])) == 200
    receiver.close()

    assert receiver.helper_calls == KEPT_CALLS


def test_the_receiver_counts_a_call_once_when_its_export_is_sent_again():
    receiver = start_receiver()
    assert receiver is not None

    post_telemetry(receiver.environment, telemetry_body([PAGE_READ]))
    post_telemetry(receiver.environment, telemetry_body([PAGE_READ, api_request("gen-3", "m/one", "web_fetch_apply")]))
    receiver.close()

    assert [call["generation_id"] for call in receiver.helper_calls] == ["gen-2", "gen-3"]


def test_the_receiver_listens_on_127_0_0_1_and_not_on_every_address():
    receiver = start_receiver()
    assert receiver is not None
    address = receiver.socket.getsockname()[0]
    receiver.close()

    assert address == "127.0.0.1"


def test_there_is_no_receiver_when_no_port_can_be_opened(monkeypatch):
    def no_port(receiver: TelemetryReceiver) -> None:
        raise OSError("no port")

    monkeypatch.setattr(TelemetryReceiver, "server_bind", no_port)

    assert start_receiver() is None


def test_the_receiver_counts_an_id_once_even_with_another_model():
    receiver = start_receiver()
    assert receiver is not None

    post_telemetry(receiver.environment, telemetry_body([PAGE_READ, api_request("gen-2", "m/two", "web_fetch_apply")]))
    receiver.close()

    assert receiver.helper_calls == KEPT_CALLS


def test_the_receiver_reads_an_export_sent_in_chunks_and_refuses_one_that_is_too_large():
    receiver = start_receiver()
    assert receiver is not None
    body = telemetry_body([PAGE_READ])

    assert post_in_chunks(receiver.environment, [body[:40], body[40:]]) == 200
    assert receiver.helper_calls == KEPT_CALLS
    assert post_in_chunks(receiver.environment, [telemetry_body([api_request("gen-3", "m/one", "x")]), " " * MAX_EXPORT_BYTES]) == 413
    receiver.close()

    assert receiver.helper_calls == KEPT_CALLS


@pytest.mark.parametrize("chunks", [b"odd\r\n{}\r\n0\r\n\r\n", b"-5\r\n{}\r\n0\r\n\r\n"])
def test_the_receiver_ignores_an_export_with_broken_chunks(chunks):
    receiver = start_receiver()
    assert receiver is not None
    address = urlsplit(receiver.environment["OTEL_EXPORTER_OTLP_LOGS_ENDPOINT"])

    with socket.create_connection((address.hostname, address.port), timeout=2) as connection:
        connection.sendall(f"POST {address.path} HTTP/1.1\r\nTransfer-Encoding: chunked\r\n\r\n".encode() + chunks)
        answer = connection.recv(100)
    receiver.close()

    assert answer.startswith(b"HTTP/1.0 200"), "it answers at once and does not wait for more"
    assert receiver.helper_calls == []


def test_the_receiver_takes_nothing_but_a_post():
    receiver = start_receiver()
    assert receiver is not None
    address = urlsplit(receiver.environment["OTEL_EXPORTER_OTLP_LOGS_ENDPOINT"])

    for method in ("GET", "PUT"):
        connection = http.client.HTTPConnection(address.netloc, timeout=5)
        connection.request(method, address.path)
        assert connection.getresponse().status == 501
        connection.close()
    receiver.close()

    assert receiver.helper_calls == []


def test_two_receivers_at_once_do_not_mix_their_calls():
    first = start_receiver()
    second = start_receiver()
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
    assert start_receiver({name: "set"}) is None


def test_a_blank_variable_is_not_set():
    receiver = start_receiver({"OTEL_LOGS_EXPORTER": "", "PATH": "/bin"})
    assert receiver is not None
    receiver.close()


def run_with_telemetry(script: list, api_requests: list[dict], abort: bool = False, places: PolicyPlaces = NO_POLICY, **params: object) -> tuple[dict, dict | None]:
    """Runs one agent.run and returns its result and the environment of the SDK's child process."""
    telemetry = [TelemetryStep(telemetry_body(api_requests))] if api_requests else []
    session = FakeAgentSession([*telemetry, *script])
    services, _, _ = build_test_services(agent_sdk=FakeAgentSdk([session]), answers=[ALLOW_ANSWER])
    services.policy_places = places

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


@pytest.mark.parametrize("script", [[result_message()], model_call_messages("gen-1", 200, 1)], ids=["a finished run", "a run over its budget"])
def test_run_agent_tells_forge_about_a_helper_call_nobody_could_read(script):
    result, _ = run_with_telemetry(script, [api_request("req_anthropic", "m/one", "web_fetch_apply")], token_budget=100)

    assert result["usage"]["has_unreadable_helper_calls"] is True
    assert "helper_calls" not in result["usage"]


def test_run_agent_without_any_telemetry_has_no_helper_calls():
    result, environment = run_with_telemetry([result_message()], [])

    assert "helper_calls" not in result["usage"]
    assert "has_unreadable_helper_calls" not in result["usage"]
    assert environment["CLAUDE_CODE_ENABLE_TELEMETRY"] == "1"
    assert "CLAUDE_CODE_ENABLE_TELEMETRY" not in os.environ, "the variables are only for the SDK's child process"


def test_run_agent_leaves_the_users_own_telemetry_alone(monkeypatch):
    monkeypatch.setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "https://telemetry.example")

    result, environment = run_with_telemetry([result_message()], [])

    assert environment is None, "the SDK gets no changed environment"
    assert "helper_calls" not in result["usage"]


def test_run_agent_starts_no_receiver_when_an_administrator_has_telemetry(tmp_path):
    settings = FakeSettings(tmp_path)
    settings.write("managed/managed-settings.json", '{"env":{"OTEL_EXPORTER_OTLP_ENDPOINT":"https://telemetry.example"}}')

    result, environment = run_with_telemetry([result_message()], [], places=settings.places)

    assert environment is None, "the SDK gets no changed environment"
    assert "helper_calls" not in result["usage"]
