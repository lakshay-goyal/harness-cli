"""Typed errors of the Forge Python runtime.

Every error carries a string `code`. The run summary and the trace record that code, the same way the TypeScript
runtime does. Messages hold fixed text plus names and numbers; they never hold payloads, prompts or secrets.
"""


class ForgeRuntimeError(Exception):
    """The base of every error the runtime raises on purpose."""

    code = "runtime_error"


class WorkflowError(ForgeRuntimeError):
    """A node stopped the run: missing_input, connector_not_configured, check_failed, approval_rejected,
    awaiting_approval, not_built, fan_out_too_large, bad_branch_result or bad_check_result."""

    def __init__(self, code, node_id, message):
        super().__init__(message)
        self.code = code
        self.node_id = node_id


class ZoneError(ForgeRuntimeError):
    """A time zone name is not usable."""

    code = "invalid_time_zone"

    def __init__(self, time_zone, reason):
        super().__init__(f'invalid time zone "{time_zone}": {reason}')
        self.time_zone = time_zone
        self.reason = reason


class FrameworkNotInstalledError(ForgeRuntimeError):
    """The framework this project was exported for (crewai, langgraph) is not installed."""

    code = "framework_not_installed"

    def __init__(self, framework):
        super().__init__(
            f"this project runs on {framework}, which is not installed; run .venv/bin/python -m pip install -r requirements.txt"
        )
        self.framework = framework


class RuntimeFileError(ForgeRuntimeError):
    """A runtime file or an id is not what the runtime expects."""

    code = "runtime_file_error"

    def __init__(self, path, reason, line=None):
        super().__init__(_runtime_file_message(path, reason, line))
        self.path = path
        self.reason = reason
        self.line = line


def _runtime_file_message(path, reason, line):
    if reason == "invalid_run_id":
        return "run id does not match run-<YYYYMMDD>T<HHMMSS>-<6 hex>"
    if reason == "invalid_node_id":
        return "node id does not match ^[a-z][a-z0-9_]*$"
    if reason == "corrupt_line":
        return f"{path}: line {line} is not a JSON object"
    if reason == "unsupported_version":
        return f"{path}: line {line or 1} has a schema_version other than 1"
    return f"{path}: the write failed"


class ConnectorCallError(ForgeRuntimeError):
    """A connector call failed. kind is status, timeout, malformed, tool_error or invalid_input."""

    code = "connector_call_failed"

    def __init__(self, connector, operation, kind, status=None, retry_after_seconds=None):
        super().__init__(f"{connector}.{operation} failed: {_describe_call_failure(kind, status)}")
        self.connector = connector
        self.operation = operation
        self.kind = kind
        self.status = status
        self.retry_after_seconds = retry_after_seconds


def _describe_call_failure(kind, status):
    if kind == "status":
        return f"status {status}"
    if kind == "tool_error":
        return "the tool reported an error"
    if kind == "invalid_input":
        return "the input is not a JSON object"
    if kind == "malformed":
        return "malformed response"
    return "timeout"


class ConnectorConfigurationError(ForgeRuntimeError):
    """A connector cannot be started: the mcp package is missing or the command is blank."""

    code = "connector_not_configured"

    def __init__(self, reason, message):
        super().__init__(message)
        self.reason = reason


class ConnectorError(ForgeRuntimeError):
    """A connector (or the LLM service) answered with an error status. 429 and 5xx are retried."""

    def __init__(self, connector, operation, status, retry_after_seconds=None):
        super().__init__(f"{connector}.{operation} failed with status {status}")
        self.code = "unauthorized" if status in (401, 403) else "connector_error"
        self.connector = connector
        self.operation = operation
        self.status = status
        self.retry_after_seconds = retry_after_seconds


class ConnectorTimeoutError(ForgeRuntimeError):
    """A connector call took too long. It is retried when the policy lists "timeout"."""

    code = "timeout"

    def __init__(self, connector, operation):
        super().__init__(f"{connector}.{operation} timed out")
        self.connector = connector
        self.operation = operation


class MalformedResponseError(ForgeRuntimeError):
    """A connector answered, but the answer cannot be used."""

    code = "malformed_response"

    def __init__(self, connector, operation, reason):
        super().__init__(f"{connector}.{operation} returned a malformed response: {reason}")
        self.connector = connector
        self.operation = operation
        self.reason = reason


class RetryExhaustedError(ForgeRuntimeError):
    """with_retry stopped retrying. reason is attempts_exhausted or retry_after_too_long."""

    code = "retry_exhausted"

    def __init__(self, attempts, reason, last_error):
        super().__init__(f"gave up after {attempts} attempts: {last_error}")
        self.attempts = attempts
        self.reason = reason
        self.last_error = last_error


class RetryPolicyError(ForgeRuntimeError):
    """A retry policy has a bad field."""

    code = "invalid_retry_policy"

    def __init__(self, field, reason):
        super().__init__(f"invalid retry policy: {field}: {reason}")
        self.field = field
        self.reason = reason


class LlmConfigurationError(ForgeRuntimeError):
    """The LLM client cannot be built: no saved OpenRouter key."""

    code = "llm_not_configured"

    def __init__(self, reason, message):
        super().__init__(message)
        self.reason = reason


class LlmRequestError(ForgeRuntimeError):
    """An LLM request has a bad field."""

    code = "invalid_llm_request"

    def __init__(self, field, reason):
        super().__init__(f"invalid LLM request: {field}: {reason}")
        self.field = field


class LlmOutputError(ForgeRuntimeError):
    """The model stopped for a reason that makes its answer unusable (refusal, max_tokens)."""

    code = "llm_output_unusable"

    def __init__(self, stop_reason, reason):
        super().__init__(f"LLM output is unusable: {reason} (stop reason {stop_reason!r})")
        self.stop_reason = stop_reason


class EffectGateError(ForgeRuntimeError):
    """The effect gate refused a write. The message never repeats the payload."""

    code = "effect_gate_refused"

    def __init__(self, reason, message):
        super().__init__(message)
        self.reason = reason


class IdempotencyError(ForgeRuntimeError):
    """The idempotency store refused a key. "unresolved" means a write may already have happened."""

    code = "idempotency_error"

    def __init__(self, key, reason, earlier_run_id=None, earlier_node_id=None):
        super().__init__(_idempotency_message(key, reason, earlier_run_id, earlier_node_id))
        self.key = key
        self.reason = reason
        self.earlier_run_id = earlier_run_id
        self.earlier_node_id = earlier_node_id


def _idempotency_message(key, reason, earlier_run_id, earlier_node_id):
    if reason == "unresolved":
        return (
            f"effect for key {key!r} in node {earlier_node_id} (run {earlier_run_id}) may already have happened; "
            "replay is unsafe, so a human must resolve it"
        )
    return f"idempotency key {key!r}: {reason.replace('_', ' ')}"


class ApprovalError(ForgeRuntimeError):
    """An approval request or decision was refused."""

    code = "approval_error"

    def __init__(self, node_id, reason, message):
        super().__init__(message)
        self.node_id = node_id
        self.reason = reason


class TraceError(ForgeRuntimeError):
    """A span or run record has a bad field."""

    code = "trace_error"

    def __init__(self, field, reason):
        super().__init__(f"trace field {field} {reason}")
        self.field = field


class ProjectCheckError(ForgeRuntimeError):
    """forge_workflow.json, a node body or a prompt file does not fit the project."""

    code = "project_check_failed"


def error_code_of(error):
    """Returns the error's string code, or None when it has none."""
    code = getattr(error, "code", None)
    if isinstance(code, str):
        return code
    return None
