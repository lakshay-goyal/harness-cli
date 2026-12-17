"""Finds the calls the SDK makes on its own, such as reading a web page for the model.

They are not in the SDK's messages, but the SDK's child process can log every call to a telemetry address. For one run
this is a small server on this computer. It keeps the generation id and the model of those helper calls and nothing
else, so Forge can ask OpenRouter what they cost.
"""

from __future__ import annotations

import json
import re
import threading
import uuid
from collections.abc import Iterator, Mapping
from http.server import BaseHTTPRequestHandler
from socketserver import ThreadingTCPServer

from forge_sidecar.telemetry_settings import PolicyPlaces, telemetry_is_unused

LOCAL_ADDRESS = "127.0.0.1"
# The largest export the receiver reads. A larger one is dropped.
MAX_EXPORT_BYTES = 4 * 1024 * 1024
READ_BLOCK_BYTES = 64 * 1024
# Marks the calls the host already sees in the SDK's messages.
MAIN_LOOP_SOURCE = "sdk"
# What OpenRouter's ids look like. Other providers have no cost record to ask for.
GENERATION_ID_PATTERN = re.compile(r"gen-[A-Za-z0-9-]+")
# The length of a chunk in an export that is sent in chunks.
CHUNK_LENGTH_PATTERN = re.compile(rb"[0-9A-Fa-f]+")
# How often the server looks whether it must stop.
STOP_CHECK_SECONDS = 0.02


class TelemetryReceiver(ThreadingTCPServer):
    """A running receiver. environment holds the variables for the SDK's child process only."""

    daemon_threads = True

    def __init__(self) -> None:
        super().__init__((LOCAL_ADDRESS, 0), LogsRequestHandler)
        self.helper_calls: list[dict] = []
        # A secret path, so an export of another run or another program is never counted here.
        self.logs_path = f"/{uuid.uuid4()}/v1/logs"
        # Only the log events are sent here. The options that log prompts or answers stay off.
        self.environment = {
            "CLAUDE_CODE_ENABLE_TELEMETRY": "1",
            "OTEL_LOGS_EXPORTER": "otlp",
            "OTEL_EXPORTER_OTLP_LOGS_PROTOCOL": "http/json",
            "OTEL_EXPORTER_OTLP_LOGS_ENDPOINT": f"http://{LOCAL_ADDRESS}:{self.server_address[1]}{self.logs_path}",
            "OTEL_LOGS_EXPORT_INTERVAL": "100",
        }

    def keep_new_calls(self, new_calls: list[dict]) -> None:
        """Adds the calls that are not in the list yet. The SDK sends an export again when it got no answer."""
        for new_call in new_calls:
            if all(call["generation_id"] != new_call["generation_id"] for call in self.helper_calls):
                self.helper_calls.append(new_call)

    def close(self) -> None:
        """Stops the server and frees its port."""
        self.shutdown()
        self.server_close()

    def handle_error(self, request: object, client_address: object) -> None:
        """Stays quiet: the default prints to stderr, and a broken connection only means an estimated cost."""


def start_telemetry_receiver(user_environment: Mapping[str, str], policy_places: PolicyPlaces | None) -> TelemetryReceiver | None:
    """Starts a receiver on a free port.

    Returns None when the user or an administrator has telemetry or a proxy (telemetry_settings.py), or when no port can
    be opened; Forge then estimates the cost of helper calls.
    """
    if not telemetry_is_unused(user_environment, policy_places):
        return None
    try:
        receiver = TelemetryReceiver()
    except OSError:
        return None
    threading.Thread(target=receiver.serve_forever, args=(STOP_CHECK_SECONDS,), daemon=True).start()
    return receiver


class LogsRequestHandler(BaseHTTPRequestHandler):
    """Reads one export of this run, keeps its helper calls and drops the rest."""

    server: TelemetryReceiver
    timeout = 5  # seconds to wait for the rest of a request

    def do_POST(self) -> None:
        """Answers one export."""
        body = self.read_body()
        status = 200
        if self.path != self.server.logs_path:
            status = 404
        elif body is None:
            status = 413
        else:
            self.server.keep_new_calls(helper_calls_in(body))
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(b"{}")

    def read_body(self) -> bytes | None:
        """Reads the whole request, or returns None when it is too large."""
        is_in_chunks = "chunked" in self.headers.get("Transfer-Encoding", "").lower()
        length = self.headers.get("Content-Length", "")
        blocks = self.chunked_blocks() if is_in_chunks else self.blocks(int(length) if length.isdecimal() else 0)
        body = bytearray()
        byte_count = 0
        for block in blocks:
            byte_count += len(block)
            if byte_count <= MAX_EXPORT_BYTES:
                body += block
        return bytes(body) if byte_count <= MAX_EXPORT_BYTES else None

    def blocks(self, byte_count: int) -> Iterator[bytes]:
        """Reads the given number of bytes in small blocks."""
        while byte_count > 0 and (block := self.rfile.read(min(byte_count, READ_BLOCK_BYTES))):
            byte_count -= len(block)
            yield block

    def chunked_blocks(self) -> Iterator[bytes]:
        """Reads a request sent in chunks: each has its length on a line before it, and the last one has length 0."""
        while (chunk_length := self.next_chunk_length()) > 0:
            yield from self.blocks(chunk_length)
            self.rfile.readline()  # the line end after the chunk
        while self.rfile.readline(READ_BLOCK_BYTES).strip() != b"":
            pass  # lines after the last chunk

    def next_chunk_length(self) -> int:
        """Reads the length of the next chunk; 0 when the line is broken."""
        length = self.rfile.readline(READ_BLOCK_BYTES).split(b";")[0].strip()
        return int(length, 16) if CHUNK_LENGTH_PATTERN.fullmatch(length) else 0

    def log_message(self, format: str, *args: object) -> None:
        """Stays quiet: the default writes every request to stderr."""


def helper_calls_in(body: bytes) -> list[dict]:
    """Reads the helper calls from an export. Odd text has none: a missing id only means an estimated cost."""
    try:
        return helper_calls_of(json.loads(body))
    except ValueError:
        return []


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
