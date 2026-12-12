"""Makes sure a write node never posts twice.

It keeps an append-only JSONL log at <state>/idempotency.jsonl, the same file and format as the TypeScript runtime:
"begun" is fsynced before the effect runs, "committed" (with the outcome) after it, and "released" when the
connector refused the request (status 400-499) so nothing happened. The latest record for a key decides.
"""

import os

from .errors import IdempotencyError, RuntimeFileError
from .files import (
    RUNTIME_SCHEMA_VERSION,
    append_json_line,
    format_time,
    read_versioned_json_lines,
    require_node_id,
    require_run_id,
    to_plain_json,
)

IDEMPOTENCY_KEY_MAX_BYTES = 1024
_KNOWN_STATES = ("begun", "committed", "released")
_LOWEST_REFUSAL_STATUS = 400
_HIGHEST_REFUSAL_STATUS = 499


def idempotency_store_path(state_directory):
    """Returns <state>/idempotency.jsonl, the log every live run shares."""
    return os.path.join(state_directory, "idempotency.jsonl")


class IdempotencyStore:
    """Reads one idempotency log once and appends to it."""

    def __init__(self, file_path, clock):
        self.file_path = file_path
        self.clock = clock
        self.latest_records = _load_latest_records(file_path)
        self.keys_in_flight = set()

    def lookup(self, key):
        """Returns (state, record); state is absent, begun, committed or released."""
        _require_valid_key(key)
        record = self.latest_records.get(key)
        if record is None:
            return "absent", None
        return record["state"], record

    def perform_once(self, key, replay, run_id, node_id, effect):
        """Runs effect() at most once per key and returns (status, outcome).

        status is performed, replayed (a safe replay of a begun key) or skipped (already committed).
        """
        _require_valid_request(key, replay, run_id, node_id)
        if key in self.keys_in_flight:
            raise IdempotencyError(key, "already_begun")
        self.keys_in_flight.add(key)
        try:
            return self._perform_once(key, replay, run_id, node_id, effect)
        finally:
            self.keys_in_flight.discard(key)

    def _perform_once(self, key, replay, run_id, node_id, effect):
        state, record = self.lookup(key)
        if state == "committed":
            return "skipped", record.get("outcome")
        if state == "begun" and replay == "unsafe":
            raise IdempotencyError(key, "unresolved", record.get("run_id"), record.get("node_id"))
        self._append_record(key, "begun", run_id, node_id, None)
        outcome = self._run_effect(key, run_id, node_id, effect)
        self._append_record(key, "committed", run_id, node_id, _stored_outcome(key, outcome))
        if state == "begun":
            return "replayed", outcome
        return "performed", outcome

    def _run_effect(self, key, run_id, node_id, effect):
        try:
            return effect()
        except Exception as error:
            if _is_refused_request(error):
                self._release_after_refusal(key, run_id, node_id)
            raise

    def _release_after_refusal(self, key, run_id, node_id):
        # If this write fails the key stays begun, which is the safe side: the connector error is what the caller sees.
        try:
            self._append_record(key, "released", run_id, node_id, None)
        except RuntimeFileError:
            pass

    def _append_record(self, key, state, run_id, node_id, outcome):
        record = {
            "schema_version": RUNTIME_SCHEMA_VERSION,
            "key": key,
            "state": state,
            "at": format_time(self.clock.now()),
            "run_id": run_id,
            "node_id": node_id,
        }
        if outcome is not None:
            record["outcome"] = outcome
        append_json_line(self.file_path, record)
        self.latest_records[key] = record


def _load_latest_records(file_path):
    latest_records = {}
    for index, record in enumerate(read_versioned_json_lines(file_path)):
        if not isinstance(record.get("key"), str) or record.get("state") not in _KNOWN_STATES:
            raise RuntimeFileError(file_path, "corrupt_line", index + 1)
        latest_records[record["key"]] = record
    return latest_records


def _require_valid_key(key):
    if not isinstance(key, str):
        raise IdempotencyError(str(key), "invalid_key")
    byte_count = len(key.encode("utf-8"))
    if byte_count < 1 or byte_count > IDEMPOTENCY_KEY_MAX_BYTES:
        raise IdempotencyError(key, "invalid_key")


def _require_valid_request(key, replay, run_id, node_id):
    _require_valid_key(key)
    if replay not in ("safe", "unsafe"):
        raise IdempotencyError(key, "invalid_replay")
    require_run_id(run_id)
    require_node_id(node_id)


def _stored_outcome(key, outcome):
    try:
        return to_plain_json(outcome)
    except (TypeError, ValueError) as cause:
        raise IdempotencyError(key, "outcome_not_json") from cause


def _is_refused_request(error):
    status = getattr(error, "status", None)
    if not isinstance(status, int) or isinstance(status, bool):
        return False
    return _LOWEST_REFUSAL_STATUS <= status <= _HIGHEST_REFUSAL_STATUS
