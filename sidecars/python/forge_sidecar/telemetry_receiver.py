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
    """A running receiver. environment holds the variables for the SDK's child process only.

    has_unreadable_calls is true after a helper call, or an export that can hold one, that could not be read: its cost is
    missing (D103). open_export_count is how many exports of this run are being read right now; close() treats those as
    unreadable, because it does not wait for them.
    """

    daemon_threads = True

    def __init__(self) -> None:
        super().__init__((LOCAL_ADDRESS, 0), LogsRequestHandler)
        self.helper_calls: list[dict] = []
        self.has_unreadable_calls = False
        self.open_export_count = 0
        self.open_export_lock = threading.Lock()  # handler threads change the count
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

    def keep_helper_calls(self, body: bytes) -> None:
        """Adds the helper calls of an export that are not in the list yet, and notes one it cannot read.

        The SDK sends an export again when it got no answer.
        """
        try:
            logs_export = json.loads(body)
        except (ValueError, RecursionError):
            self.has_unreadable_calls = True
            return
        for log_record in filter(is_helper_call, log_records_of(logs_export)):
            new_call = helper_call_of(log_record)
            if new_call is None:
                self.has_unreadable_calls = True
            elif all(call["generation_id"] != new_call["generation_id"] for call in self.helper_calls):
                self.helper_calls.append(new_call)

    def close(self) -> None:
        """Stops the server and frees its port. An export that is still being read is noted as unreadable (D98)."""
        with self.open_export_lock:
            if self.open_export_count > 0:
                self.has_unreadable_calls = True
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
        if self.path != self.server.logs_path:
            self.read_body()
            self.answer(404)
            return
        self.change_open_export_count(1)
        try:
            status = self.keep_export()
        finally:
            self.change_open_export_count(-1)  # only now: close() must not miss a call that is read but not kept yet
        self.answer(status)

    def keep_export(self) -> int:
        """Reads an export of this run, keeps its helper calls and returns the status of the answer."""
        try:
            body = self.read_body()
        except OSError:  # a reset or a stall (TimeoutError is an OSError): the export may hold a helper call
            self.server.has_unreadable_calls = True
            raise
        if body is None:
            self.server.has_unreadable_calls = True
            return 413
        self.server.keep_helper_calls(body)
        return 200

    def answer(self, status: int) -> None:
        """Sends an empty answer."""
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.end_headers()
        self.wfile.write(b"{}")

    def change_open_export_count(self, change: int) -> None:
        """Counts an export of this run that is being read."""
        with self.server.open_export_lock:
            self.server.open_export_count += change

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


def log_records_of(logs_export: object) -> list:
    """Lists the log records of one export (OTLP: resourceLogs, scopeLogs, logRecords)."""
    log_records = []
    for resource_log in list_in(logs_export, "resourceLogs"):
        for scope_log in list_in(resource_log, "scopeLogs"):
            log_records += list_in(scope_log, "logRecords")
    return log_records


def is_helper_call(log_record: object) -> bool:
    """True for a call to a model that the SDK made on its own."""
    return text_attribute(log_record, "event.name") == "api_request" and text_attribute(log_record, "query_source") != MAIN_LOOP_SOURCE


def helper_call_of(log_record: object) -> dict | None:
    """Reads the record of a helper call; None when it has no OpenRouter id or no model."""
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
