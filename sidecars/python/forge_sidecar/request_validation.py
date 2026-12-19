"""Shape checks for the params of sidecar.hello, agent.run, agent.fork and agent.abort (R07, R10, R20, R21).

Each validate_* function returns None when the params are fine, or the -32602 RpcError of the first bad field.
Fields the host does not know are ignored.
"""

import os
import re

from forge_sidecar.json_rpc import ERROR_CODE_INVALID_PARAMS, RpcError

MAX_RUN_ID_CHARACTERS = 128

# The only tools a run may list (D04). Bash and Agent can never reach the SDK.
SUPPORTED_TOOLS = ("Read", "Write", "Edit", "NotebookEdit", "Glob", "Grep", "WebSearch", "WebFetch", "read_page", "search_web")

# A session id is a file name the SDK owns: no path separators, no leading dot or dash, at most 128 characters.
SESSION_ID_PATTERN = re.compile(r"[A-Za-z0-9][A-Za-z0-9._-]{0,127}")

AGENT_RUN_REQUIRED_TEXT_FIELDS = ("phase", "profile_name", "model", "prompt")
AGENT_RUN_POSITIVE_INTEGER_FIELDS = ("max_turns", "token_budget")


def invalid_params(field: str, reason: str) -> RpcError:
    """Builds the -32602 error for one field: `invalid params: <field> <reason>` with data {field}."""
    return RpcError(ERROR_CODE_INVALID_PARAMS, f"invalid params: {field} {reason}", {"field": field})


def validate_hello_params(params: dict) -> RpcError | None:
    """Checks sidecar.hello: forge_version is a string and protocol_version an integer (R07)."""
    if not isinstance(params.get("forge_version"), str):
        return invalid_params("forge_version", "must be a string")
    if not is_integer(params.get("protocol_version")):
        return invalid_params("protocol_version", "must be an integer")
    return None


def validate_agent_run_params(params: dict) -> RpcError | None:
    """Checks agent.run field by field in the spec's order; the first bad field wins (R10)."""
    if not is_non_blank_text(params.get("run_id")) or len(params["run_id"]) > MAX_RUN_ID_CHARACTERS:
        return invalid_params("run_id", "must be a non-blank string of at most 128 characters")
    for field in AGENT_RUN_REQUIRED_TEXT_FIELDS:
        if not is_non_blank_text(params.get(field)):
            return invalid_params(field, "must be a non-blank string")
    if not isinstance(params.get("system_prompt", ""), str):
        return invalid_params("system_prompt", "must be a string")
    tools_error = check_allowed_tools(params.get("allowed_tools", []))
    if tools_error is not None:
        return tools_error
    if not is_list_of_text(params.get("write_allowlist", [])):
        return invalid_params("write_allowlist", "must be an array of strings")
    for field in AGENT_RUN_POSITIVE_INTEGER_FIELDS:
        if field in params and not is_positive_integer(params[field]):
            return invalid_params(field, "must be an integer greater than 0")
    output_schema = params.get("output_schema_json")
    if output_schema is not None and not isinstance(output_schema, dict):
        return invalid_params("output_schema_json", "must be a JSON object")
    if not is_optional_session_id(params.get("resume_session_id", "")):
        return invalid_params("resume_session_id", "is not a valid session id")
    if not is_optional_absolute_path(params.get("working_directory", "")):
        return invalid_params("working_directory", "must be an absolute path")
    if "thinking_level" in params and params["thinking_level"] not in ("off", "low", "medium", "high"):
        return invalid_params("thinking_level", "must be one of off, low, medium or high")
    if "thinking_token_limit" in params and not is_positive_integer(params["thinking_token_limit"]):
        return invalid_params("thinking_token_limit", "must be an integer greater than 0")
    return None


def validate_fork_params(params: dict) -> RpcError | None:
    """Checks agent.fork: a valid session_id and, when given, an absolute working_directory (R21)."""
    session_id = params.get("session_id")
    if not isinstance(session_id, str) or SESSION_ID_PATTERN.fullmatch(session_id) is None:
        return invalid_params("session_id", "is not a valid session id")
    if not is_optional_absolute_path(params.get("working_directory", "")):
        return invalid_params("working_directory", "must be an absolute path")
    if "thinking_level" in params and params["thinking_level"] not in ("off", "low", "medium", "high"):
        return invalid_params("thinking_level", "must be one of off, low, medium or high")
    return None


def validate_abort_params(params: dict) -> RpcError | None:
    """Checks agent.abort: run_id is a non-blank string (R20)."""
    if not is_non_blank_text(params.get("run_id")):
        return invalid_params("run_id", "must be a non-blank string")
    return None


def check_allowed_tools(allowed_tools: object) -> RpcError | None:
    """Checks that allowed_tools lists supported tools only, each once (D04)."""
    if not is_list_of_text(allowed_tools):
        return invalid_params("allowed_tools", "must be an array of strings")
    seen_tools: set[str] = set()
    for tool_name in allowed_tools:
        if tool_name not in SUPPORTED_TOOLS:
            return invalid_params("allowed_tools", f'has unsupported tool "{tool_name}"')
        if tool_name in seen_tools:
            return invalid_params("allowed_tools", f'has duplicate tool "{tool_name}"')
        seen_tools.add(tool_name)
    return None


def is_integer(value: object) -> bool:
    """Reports whether value is an int; a bool is never accepted as an integer."""
    return isinstance(value, int) and not isinstance(value, bool)


def is_positive_integer(value: object) -> bool:
    """Reports whether value is an int greater than 0 (never a bool)."""
    return is_integer(value) and value > 0


def is_non_blank_text(value: object) -> bool:
    """Reports whether value is a string with at least one non-space character."""
    return isinstance(value, str) and value.strip() != ""


def is_list_of_text(value: object) -> bool:
    """Reports whether value is a list whose items are all strings."""
    if not isinstance(value, list):
        return False
    for item in value:
        if not isinstance(item, str):
            return False
    return True


def is_optional_session_id(value: object) -> bool:
    """Reports whether value is "" (no session) or a valid session id."""
    if value == "":
        return True
    return isinstance(value, str) and SESSION_ID_PATTERN.fullmatch(value) is not None


def is_optional_absolute_path(value: object) -> bool:
    """Reports whether value is "" (no directory) or an absolute path."""
    if value == "":
        return True
    return isinstance(value, str) and os.path.isabs(value)
