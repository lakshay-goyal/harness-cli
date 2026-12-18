"""Spans and run records, in the TypeScript runtime's format so `forge monitor` and `forge status` read them.

<state>/runs/<run_id>/run.json    the run record, rewritten atomically when the run starts and when it ends
<state>/runs/<run_id>/trace.jsonl one span per node: ok, error or skipped
"""

import datetime
import os

from .errors import TraceError
from .files import (
    RUNTIME_SCHEMA_VERSION,
    append_json_line,
    canonical_json,
    compact_json,
    format_time,
    is_blank_text,
    require_node_id,
    require_run_id,
    sha256_hex,
    to_plain_json,
    write_json_file_atomically,
)

SPAN_OUTPUT_MAX_BYTES = 65536
_SPAN_STATUSES = ("ok", "error", "skipped")
COST_SOURCE_UNKNOWN = "unknown"
_COST_SOURCES = ("openrouter_list_price", "claude_list_price", COST_SOURCE_UNKNOWN)
_RUN_STATUSES = ("running", "succeeded", "failed", "waiting_approval")
_MILLISECONDS_IN_SECOND = 1000


def run_trace_path(state_directory, run_id):
    """Returns <state>/runs/<run_id>/trace.jsonl."""
    require_run_id(run_id)
    return os.path.join(state_directory, "runs", run_id, "trace.jsonl")


def run_record_path(state_directory, run_id):
    """Returns <state>/runs/<run_id>/run.json."""
    require_run_id(run_id)
    return os.path.join(state_directory, "runs", run_id, "run.json")


def run_output_path(state_directory, run_id, node_id):
    """Returns <state>/runs/<run_id>/outputs/<node_id>.json."""
    require_run_id(run_id)
    require_node_id(node_id)
    return os.path.join(state_directory, "runs", run_id, "outputs", f"{node_id}.json")


def hash_inputs(value):
    """The SHA-256 of the canonical JSON of a node's inputs."""
    try:
        return sha256_hex(canonical_json(value))
    except (TypeError, ValueError):
        return sha256_hex("unserializable")


class OpenSpan:
    """A node that started and has not finished yet."""

    def __init__(self, run_id, node_id, version, inputs, clock):
        require_run_id(run_id)
        require_node_id(node_id)
        if is_blank_text(version):
            raise TraceError("version", "must not be blank")
        self.run_id = run_id
        self.node_id = node_id
        self.version = version
        self.inputs_hash = hash_inputs(inputs)
        self.started = clock.now()
        self.clock = clock

    def finish(self, status, output, error_code=None, cost_source=None, tokens=0, model_calls=()):
        """Returns the finished span as the dict written to trace.jsonl.

        cost_source says where the cost of the node's model calls comes from; None means the node called no model.
        tokens is what those calls used, and model_calls the same tokens per model, so Forge can price them.
        """
        if status not in _SPAN_STATUSES:
            raise TraceError("status", "must be ok, error or skipped")
        if cost_source is not None and cost_source not in _COST_SOURCES:
            raise TraceError("cost_source", "must be openrouter_list_price, claude_list_price or unknown")
        elapsed = self.clock.now() - self.started
        span = {
            "schema_version": RUNTIME_SCHEMA_VERSION,
            "run_id": self.run_id,
            "node_id": self.node_id,
            "started_at": format_time(self.started),
            "latency_ms": max(0, int(elapsed / datetime.timedelta(milliseconds=1))),
            "inputs_hash": self.inputs_hash,
            "output": bounded_span_output(output),
            "cost_usd": 0,
            "version": self.version,
            "status": status,
        }
        if status == "error" and error_code is not None:
            span["error_code"] = error_code
        if cost_source is not None:
            span["cost_source"] = cost_source
            span["tokens"] = tokens
            span["model_calls"] = list(model_calls)
        return span


def bounded_span_output(output):
    """Returns the output as JSON, or a {truncated, bytes, sha256} stub when it is over 64 KiB."""
    try:
        output_json = compact_json(output)
    except (TypeError, ValueError, RecursionError):
        return {"unserializable": True}
    byte_count = len(output_json.encode("utf-8"))
    if byte_count > SPAN_OUTPUT_MAX_BYTES:
        return {"truncated": True, "bytes": byte_count, "sha256": sha256_hex(output_json)}
    return to_plain_json(output)


def append_span(path, span):
    """Appends one span to trace.jsonl."""
    append_json_line(path, span)


def write_run_record(path, record):
    """Checks a run record and writes run.json atomically."""
    require_run_id(record.get("run_id"))
    for field in ("version", "spec_hash"):
        if is_blank_text(record.get(field)):
            raise TraceError(field, "must not be blank")
    if record.get("status") not in _RUN_STATUSES:
        raise TraceError("status", "must be running, succeeded, failed or waiting_approval")
    write_json_file_atomically(path, dict(record, schema_version=RUNTIME_SCHEMA_VERSION))
