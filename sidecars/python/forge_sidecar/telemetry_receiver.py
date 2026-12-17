"""Finds the calls the SDK makes on its own, such as reading a web page for the model.

They are not in the SDK's messages, but the SDK's child process can log every call to a telemetry address. For one run
this is a small server on this computer. It keeps the generation id and the model of those helper calls and nothing
else, so Forge can ask OpenRouter what they cost.
"""

from __future__ import annotations

import json
import re
import threading
from collections.abc import Mapping
from http.server import BaseHTTPRequestHandler
from socketserver import ThreadingTCPServer

LOCAL_ADDRESS = "127.0.0.1"
# Marks the calls the host already sees in the SDK's messages.
MAIN_LOOP_SOURCE = "sdk"
# What OpenRouter's ids look like. Other providers have no cost record to ask for.
GENERATION_ID_PATTERN = re.compile(r"gen-[A-Za-z0-9-]+")
# Telemetry the user has set up must not be redirected, and a proxy could carry the telemetry away from this computer.
USER_SETTING_PATTERN = re.compile(r"OTEL_.*|CLAUDE_CODE_ENABLE_TELEMETRY|HTTPS?_PROXY|ALL_PROXY", re.IGNORECASE)
# How often the server looks whether it must stop.
STOP_CHECK_SECONDS = 0.02


class TelemetryReceiver(ThreadingTCPServer):
    """A running receiver. environment holds the variables for the SDK's child process only."""

    daemon_threads = True

    def __init__(self) -> None:
        super().__init__((LOCAL_ADDRESS, 0), LogsRequestHandler)
        self.helper_calls: list[dict] = []
        # The options that log prompts or answers stay off.
        self.environment = {
            "CLAUDE_CODE_ENABLE_TELEMETRY": "1",
            "OTEL_LOGS_EXPORTER": "otlp",
            "OTEL_EXPORTER_OTLP_PROTOCOL": "http/json",
            "OTEL_EXPORTER_OTLP_ENDPOINT": f"http://{LOCAL_ADDRESS}:{self.server_address[1]}",
            "OTEL_LOGS_EXPORT_INTERVAL": "100",
        }

    def close(self) -> None:
        """Stops the server and frees its port."""
        self.shutdown()
        self.server_close()

    def handle_error(self, request: object, client_address: object) -> None:
        """Stays quiet: the default prints to stderr, and a broken connection only means an estimated cost."""


def start_telemetry_receiver(user_environment: Mapping[str, str]) -> TelemetryReceiver | None:
    """Starts a receiver on a free port.

    Returns None when the user has telemetry or a proxy, or when no port can be opened; Forge then estimates the cost of
    helper calls.
    """
    if any(value != "" and USER_SETTING_PATTERN.fullmatch(name) for name, value in user_environment.items()):
        return None
    try:
        receiver = TelemetryReceiver()
    except OSError:
        return None
    threading.Thread(target=receiver.serve_forever, args=(STOP_CHECK_SECONDS,), daemon=True).start()
    return receiver


class LogsRequestHandler(BaseHTTPRequestHandler):
    """Reads one export, keeps its helper calls and drops the rest."""

    server: TelemetryReceiver

    def do_POST(self) -> None:
        """Answers 200 to everything: odd telemetry is dropped, a missing id only means an estimated cost."""
        try:
            body = self.rfile.read(int(self.headers.get("Content-Length", 0)))
            self.server.helper_calls.extend(helper_calls_of(json.loads(body)))
        except ValueError:
            pass
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(b"{}")

    def log_message(self, format: str, *args: object) -> None:
        """Stays quiet: the default writes every request to stderr."""


def helper_calls_of(logs_export: object) -> list[dict]:
    """Finds the helper calls in one export (OTLP: resourceLogs, scopeLogs, logRecords)."""
    helper_calls = []
    for resource_log in list_in(logs_export, "resourceLogs"):
        for scope_log in list_in(resource_log, "scopeLogs"):
            for log_record in list_in(scope_log, "logRecords"):
                helper_call = helper_call_of(log_record)
                if helper_call is not None:
                    helper_calls.append(helper_call)
    return helper_calls


def helper_call_of(log_record: object) -> dict | None:
    """Reads one log record; None when it is not a helper call with an OpenRouter id."""
    if text_attribute(log_record, "event.name") != "api_request" or text_attribute(log_record, "query_source") == MAIN_LOOP_SOURCE:
        return None
    generation_id = text_attribute(log_record, "request_id")
    model = text_attribute(log_record, "model")
    if GENERATION_ID_PATTERN.fullmatch(generation_id) is None or model.strip() == "":
        return None
    return {"generation_id": generation_id, "model": model}


def text_attribute(log_record: object, name: str) -> str:
    """One text attribute of a log record, "" when it is missing or not text."""
    for attribute in list_in(log_record, "attributes"):
        if isinstance(attribute, dict) and attribute.get("key") == name and isinstance(attribute.get("value"), dict):
            text = attribute["value"].get("stringValue")
            return text if isinstance(text, str) else ""
    return ""


def list_in(value: object, name: str) -> list:
    """The list under the name, or an empty list."""
    found = value.get(name) if isinstance(value, dict) else None
    return found if isinstance(found, list) else []
