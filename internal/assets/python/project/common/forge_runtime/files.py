"""The file helpers every runtime module shares: JSON lines, atomic JSON files, ids, times and canonical JSON.

The formats match the TypeScript runtime byte for byte where Forge reads them back (run records, traces, the
idempotency log, approvals), so Forge's Go side and a TypeScript run can share one .forge folder with this runtime.
"""

import datetime
import hashlib
import json
import math
import os
import re
import secrets

from .errors import RuntimeFileError

RUNTIME_SCHEMA_VERSION = 1
RUN_ID_PATTERN = re.compile(r"^run-[0-9]{8}T[0-9]{6}-[0-9a-f]{6}$")
NODE_ID_PATTERN = re.compile(r"^[a-z][a-z0-9_]*$")

# Integral floats below this size are written as whole numbers, like JavaScript's JSON.stringify writes them.
_LARGEST_WHOLE_FLOAT_WRITTEN_AS_INTEGER = 1e21


def require_run_id(run_id):
    """Raises invalid_run_id unless run_id has the run id shape, so it can never point outside the state folder."""
    if not isinstance(run_id, str) or RUN_ID_PATTERN.match(run_id) is None:
        raise RuntimeFileError("", "invalid_run_id")


def require_node_id(node_id):
    """Raises invalid_node_id unless node_id has the node id shape."""
    if not isinstance(node_id, str) or NODE_ID_PATTERN.match(node_id) is None:
        raise RuntimeFileError("", "invalid_node_id")


def format_time(moment):
    """Writes a time the way JavaScript's toISOString does: 2026-11-28T09:00:00.000Z."""
    utc_moment = moment.astimezone(datetime.timezone.utc)
    milliseconds = utc_moment.microsecond // 1000
    return utc_moment.strftime("%Y-%m-%dT%H:%M:%S") + f".{milliseconds:03d}Z"


def parse_time(text):
    """Reads a time written by format_time (or any ISO time with a zone)."""
    return datetime.datetime.fromisoformat(text)


def is_iso_time(value):
    """Reports whether a value is a time string parse_time can read."""
    if not isinstance(value, str):
        return False
    try:
        parse_time(value)
    except ValueError:
        return False
    return True


def new_run_id(moment):
    """Builds a run id from the UTC time and 3 random bytes, for example run-20261128T090000-3fa9c1."""
    compact_time = moment.astimezone(datetime.timezone.utc).strftime("%Y%m%dT%H%M%S")
    return f"run-{compact_time}-{secrets.token_hex(3)}"


def is_blank_text(value):
    """Reports whether a value is not a string, or only white space."""
    return not isinstance(value, str) or value.strip() == ""


def to_plain_json(value):
    """Returns the JSON tree JavaScript would write for a value, or raises TypeError when it is not JSON.

    Whole floats become ints and NaN or infinity become None, so a hash of the same data is the same in a
    TypeScript run and a Python run.
    """
    if value is None or isinstance(value, (bool, str)):
        return value
    if isinstance(value, int):
        return value
    if isinstance(value, float):
        return _plain_float(value)
    if isinstance(value, (list, tuple)):
        return [to_plain_json(item) for item in value]
    if isinstance(value, dict):
        return _plain_object(value)
    raise TypeError("the value cannot be written as JSON")


def _plain_float(value):
    if math.isnan(value) or math.isinf(value):
        return None
    if value.is_integer() and abs(value) < _LARGEST_WHOLE_FLOAT_WRITTEN_AS_INTEGER:
        return int(value)
    return value


def _plain_object(value):
    plain = {}
    for key, item in value.items():
        if not isinstance(key, str):
            raise TypeError("a JSON object key must be text")
        plain[key] = to_plain_json(item)
    return plain


def is_json_value(value):
    """Reports whether a value can be written as JSON."""
    try:
        to_plain_json(value)
    except (TypeError, ValueError, RecursionError):
        return False
    return True


def compact_json(value):
    """Writes a value as JSON with no spaces, like JSON.stringify."""
    return json.dumps(to_plain_json(value), separators=(",", ":"), ensure_ascii=False)


def canonical_json(value):
    """Writes a value as JSON with object keys sorted at every level and no spaces."""
    return json.dumps(to_plain_json(value), separators=(",", ":"), ensure_ascii=False, sort_keys=True)


def sha256_hex(text):
    """Returns the SHA-256 of the UTF-8 bytes of text, as 64 lowercase hex characters."""
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def append_json_line(path, value):
    """Appends value as one JSON line and fsyncs it. A line torn by an earlier kill is cut off first."""
    line = (compact_json(value) + "\n").encode("utf-8")
    try:
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(path, "a+b") as handle:
            size_before = _cut_torn_last_line(handle)
            _write_whole_line(handle, line, size_before)
    except OSError as cause:
        raise RuntimeFileError(path, "write_failed") from cause


def _cut_torn_last_line(handle):
    handle.seek(0, os.SEEK_END)
    size = handle.tell()
    if size == 0:
        return 0
    handle.seek(size - 1)
    if handle.read(1) == b"\n":
        return size
    handle.seek(0)
    content = handle.read()
    size_without_torn_line = content.rfind(b"\n") + 1
    handle.truncate(size_without_torn_line)
    return size_without_torn_line


def _write_whole_line(handle, line, size_before):
    try:
        handle.seek(0, os.SEEK_END)
        handle.write(line)
        handle.flush()
        os.fsync(handle.fileno())
    except OSError:
        handle.truncate(size_before)
        raise


def read_json_lines(path):
    """Returns the JSON objects of a JSONL file in file order. A missing file has none; a torn last line is skipped."""
    content = _read_text_if_present(path)
    if content is None:
        return []
    lines = content.split("\n")
    lines.pop()
    records = []
    for index, line in enumerate(lines):
        records.append(_parse_json_object(path, line, index + 1))
    return records


def read_versioned_json_lines(path):
    """Reads a JSONL file and checks that every record carries schema_version 1."""
    records = read_json_lines(path)
    for index, record in enumerate(records):
        require_schema_version(path, record, index + 1)
    return records


def require_schema_version(path, record, line_number):
    """Raises unsupported_version unless a stored record carries schema_version 1."""
    if record.get("schema_version") != RUNTIME_SCHEMA_VERSION:
        raise RuntimeFileError(path, "unsupported_version", line_number)


def read_json_file(path):
    """Reads a whole JSON file. A missing file is None; anything but a JSON object is corrupt_line 1."""
    content = _read_text_if_present(path)
    if content is None:
        return None
    return _parse_json_object(path, content, 1)


def write_json_file_atomically(path, value):
    """Writes value to a temporary file, fsyncs it and renames it over path, so readers never see a mix."""
    write_text_file_atomically(path, compact_json(value))


def write_text_file_atomically(path, text):
    """Writes text the same way as write_json_file_atomically; a step output may be any JSON value."""
    content = text.encode("utf-8")
    temporary_path = f"{path}.{os.getpid()}.{secrets.token_hex(4)}.tmp"
    try:
        os.makedirs(os.path.dirname(path), exist_ok=True)
        with open(temporary_path, "xb") as handle:
            handle.write(content)
            handle.flush()
            os.fsync(handle.fileno())
        os.replace(temporary_path, path)
    except OSError as cause:
        _remove_without_raising(temporary_path)
        raise RuntimeFileError(path, "write_failed") from cause


def _remove_without_raising(path):
    try:
        os.remove(path)
    except OSError:
        pass


def _read_text_if_present(path):
    try:
        with open(path, encoding="utf-8") as handle:
            return handle.read()
    except FileNotFoundError:
        return None


def _parse_json_object(path, text, line_number):
    try:
        parsed = json.loads(text)
    except ValueError as cause:
        raise RuntimeFileError(path, "corrupt_line", line_number) from cause
    if not isinstance(parsed, dict):
        raise RuntimeFileError(path, "corrupt_line", line_number)
    return parsed
