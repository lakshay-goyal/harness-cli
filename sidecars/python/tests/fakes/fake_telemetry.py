"""Sends telemetry the way the SDK's child process does: to the address in the run's environment."""

import http.client
import json
from urllib.parse import urlsplit


def api_request(request_id: object, model: object, query_source: str) -> dict:
    """One finished call to the model as the SDK logs it. "sdk" is the main loop, anything else a helper."""
    return log_record("api_request", {"request_id": request_id, "model": model, "query_source": query_source})


def log_record(event_name: str, attributes: dict) -> dict:
    """One log record, with an account field as the real SDK sends it."""
    all_attributes = {"event.name": event_name, "user.id": "my secret account", **attributes}
    return {"attributes": [{"key": key, "value": {"stringValue": value}} for key, value in all_attributes.items()]}


def telemetry_body(api_requests: list[dict]) -> str:
    """One OTLP log export: a prompt event, then the calls."""
    prompt = log_record("user_prompt", {"prompt": "my secret prompt", "request_id": "gen-not-a-call", "model": "m/one", "query_source": "helper"})
    return json.dumps({"resourceLogs": [{"scopeLogs": [{"logRecords": [prompt, *api_requests]}]}]})


def post_telemetry(environment: dict, body: str) -> int:
    """Posts a body to the receiver and returns the HTTP status."""
    address = urlsplit(environment["OTEL_EXPORTER_OTLP_LOGS_ENDPOINT"])
    connection = http.client.HTTPConnection(address.netloc, timeout=5)
    try:
        connection.request("POST", address.path, body, {"Content-Type": "application/json"})
        return connection.getresponse().status
    finally:
        connection.close()
