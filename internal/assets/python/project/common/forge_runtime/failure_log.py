"""The built-in "log:" target: one line per failed run in logs/failures.log of the state folder.

It also takes the secrets out of an error message before the message is logged.
"""

import os
import re

from .files import format_time

HIDDEN_TEXT = "[hidden]"
MIN_SECRET_LENGTH = 4
SECRET_NAME_PATTERN = re.compile(r"TOKEN|SECRET|PASSWORD|PASSWD|CREDENTIAL|API_?KEY|PRIVATE_?KEY", re.IGNORECASE)


def failure_log_path(state_directory):
    """Returns <state>/logs/failures.log."""
    return os.path.join(state_directory, "logs", "failures.log")


def append_failure_line(path, moment, run_id, failed_node, error_code, message):
    """Adds one whole line for a failed run at the end of the file."""
    line = f"{format_time(moment)} {run_id} {failed_node} {error_code or '-'} {_to_one_line(message)}\n"
    os.makedirs(os.path.dirname(path), exist_ok=True)
    descriptor = os.open(path, os.O_WRONLY | os.O_APPEND | os.O_CREAT, 0o644)
    try:
        os.write(descriptor, line.encode("utf-8"))
        os.fsync(descriptor)
    finally:
        os.close(descriptor)


def _to_one_line(message):
    return " ".join(str(message).split())


def secret_values_of(secret_names, environment, state_directory):
    """Returns the secrets the product really uses: named variables, secret-looking names and the saved key."""
    from .llm_client import credentials_directory, read_saved_openrouter_api_key

    values = []
    for name, value in (environment or {}).items():
        if not isinstance(value, str):
            continue
        if name in (secret_names or []) or SECRET_NAME_PATTERN.search(name):
            values.append(value)
    try:
        values.append(read_saved_openrouter_api_key(credentials_directory(state_directory, environment or {})))
    except Exception:
        pass
    return values


def hide_secrets(text, secret_values):
    """Replaces every secret in a text; the longest goes first."""
    trimmed = [value.strip() for value in secret_values if isinstance(value, str) and len(value.strip()) >= MIN_SECRET_LENGTH]
    safe_text = str(text)
    for value in sorted(trimmed, key=len, reverse=True):
        safe_text = safe_text.replace(value, HIDDEN_TEXT)
    return safe_text
