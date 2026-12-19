"""Human approvals, stored in <state>/approvals/<run_id>.json in the same format as the TypeScript runtime.

`forge approve` writes the decision into that file; a re-run of the same run id then reads it.
The file is {"schema_version": 1, "run_id": ..., "entries": [{node_id, status, channel, summary, payload,
requested_at, timeout_at, decided_at?, decided_by?, reason?}]}, entries sorted by node_id.
"""

import datetime
import os

from .errors import ApprovalError, RuntimeFileError
from .files import (
    RUNTIME_SCHEMA_VERSION,
    canonical_json,
    format_time,
    is_blank_text,
    is_json_value,
    parse_time,
    read_json_file,
    require_node_id,
    require_run_id,
    require_schema_version,
    sha256_hex,
    write_json_file_atomically,
)

_TIMEOUT_DECIDER = "timeout"


def approval_file_path(state_directory, run_id):
    """Returns <state>/approvals/<run_id>.json."""
    require_run_id(run_id)
    return os.path.join(state_directory, "approvals", f"{run_id}.json")


def request_approval(path, run_id, node_id, channel, summary, payload, timeout_milliseconds, clock, not_known_yet=None):
    """Adds a pending entry for a node, or returns the node's existing entry unchanged."""
    _require_valid_request(run_id, node_id, channel, summary, payload, timeout_milliseconds)
    requested_at = clock.now()
    timeout_at = requested_at + datetime.timedelta(milliseconds=timeout_milliseconds)
    approval_file = _load_or_start(path, run_id, node_id)
    existing_entry = _find_entry(approval_file, node_id)
    if existing_entry is not None:
        return existing_entry
    pending_entry = {
        "node_id": node_id,
        "status": "pending",
        "channel": channel,
        "summary": summary,
        "payload": payload,
        "payload_sha256": approval_payload_hash(payload),
        "requested_at": format_time(requested_at),
        "timeout_at": format_time(timeout_at),
    }
    if not_known_yet:
        pending_entry["not_known_yet"] = list(not_known_yet)
    _save_with_entry(path, approval_file, pending_entry)
    return pending_entry


def approval_payload_hash(payload):
    """The SHA-256 of the canonical JSON of a payload (keys sorted, no spaces)."""
    return sha256_hex(canonical_json(payload))


def check_approval(path, node_id, clock):
    """Returns a node's entry, first turning a pending entry whose deadline has come into timed_out."""
    require_node_id(node_id)
    checked_at = clock.now()
    approval_file = _read_approval_file(path)
    if approval_file is None:
        return None
    entry = _find_entry(approval_file, node_id)
    if entry is None:
        return None
    if entry["status"] != "pending" or parse_time(entry["timeout_at"]) > checked_at:
        return entry
    timed_out_entry = dict(entry, status="timed_out", decided_at=format_time(checked_at), decided_by=_TIMEOUT_DECIDER)
    _save_with_entry(path, approval_file, timed_out_entry)
    return timed_out_entry


def decide_approval(path, run_id, node_id, decision, decided_by, clock, reason=None):
    """Approves or rejects a pending entry. A missing or already decided entry raises ApprovalError."""
    require_node_id(node_id)
    require_run_id(run_id)
    if decision not in ("approved", "rejected"):
        raise ApprovalError(node_id, "invalid_request", f"approval for node {node_id}: decision must be approved or rejected")
    if is_blank_text(decided_by):
        raise ApprovalError(node_id, "invalid_request", f"approval for node {node_id}: decided_by must not be blank")
    approval_file = _read_approval_file(path)
    entry = None if approval_file is None else _find_entry(approval_file, node_id)
    if entry is None:
        raise ApprovalError(node_id, "not_found", f"no approval was requested for node {node_id}")
    _require_same_run(node_id, approval_file, run_id)
    if entry["status"] != "pending":
        raise ApprovalError(node_id, "already_decided", f"the approval for node {node_id} is already {entry['status']}")
    decided_entry = dict(entry, status=decision, decided_at=format_time(clock.now()), decided_by=decided_by)
    if reason is not None:
        decided_entry["reason"] = reason
    _save_with_entry(path, approval_file, decided_entry)
    return decided_entry


def _require_valid_request(run_id, node_id, channel, summary, payload, timeout_milliseconds):
    require_run_id(run_id)
    require_node_id(node_id)
    if is_blank_text(channel):
        raise _invalid_request(node_id, "channel must not be blank")
    if is_blank_text(summary):
        raise _invalid_request(node_id, "summary must not be blank")
    if isinstance(timeout_milliseconds, bool) or not isinstance(timeout_milliseconds, int) or timeout_milliseconds <= 0:
        raise _invalid_request(node_id, "timeout_ms must be a positive whole number")
    if not is_json_value(payload):
        raise _invalid_request(node_id, "payload cannot be stored as JSON")


def _invalid_request(node_id, problem):
    return ApprovalError(node_id, "invalid_request", f"approval for node {node_id}: {problem}")


def _load_or_start(path, run_id, node_id):
    approval_file = _read_approval_file(path)
    if approval_file is None:
        return {"schema_version": RUNTIME_SCHEMA_VERSION, "run_id": run_id, "entries": []}
    _require_same_run(node_id, approval_file, run_id)
    return approval_file


def _read_approval_file(path):
    stored = read_json_file(path)
    if stored is None:
        return None
    require_schema_version(path, stored, 1)
    if not isinstance(stored.get("entries"), list):
        raise RuntimeFileError(path, "corrupt_line", 1)
    return stored


def _require_same_run(node_id, approval_file, run_id):
    if approval_file.get("run_id") != run_id:
        raise _invalid_request(node_id, f"run {run_id} does not own this approvals file")


def _find_entry(approval_file, node_id):
    for entry in approval_file["entries"]:
        if entry.get("node_id") == node_id:
            return entry
    return None


def _save_with_entry(path, approval_file, new_entry):
    entries = [entry for entry in approval_file["entries"] if entry.get("node_id") != new_entry["node_id"]]
    entries.append(new_entry)
    entries.sort(key=lambda entry: entry["node_id"])
    write_json_file_atomically(
        path, {"schema_version": RUNTIME_SCHEMA_VERSION, "run_id": approval_file["run_id"], "entries": entries}
    )
