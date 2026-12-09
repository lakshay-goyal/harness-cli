"""JSON-RPC 2.0 frames: the error codes, parse_frame() for incoming lines and builders for outgoing frames."""

import json
from dataclasses import dataclass

# Error codes of the Forge sidecar protocol (sidecars/protocol/error_codes.json).
ERROR_CODE_PARSE = -32700
ERROR_CODE_INVALID_REQUEST = -32600
ERROR_CODE_METHOD_NOT_FOUND = -32601
ERROR_CODE_INVALID_PARAMS = -32602
ERROR_CODE_INTERNAL = -32603
ERROR_CODE_CAPABILITY_NOT_SUPPORTED = -32001
ERROR_CODE_RUN_ABORTED = -32002
ERROR_CODE_UPSTREAM_SDK = -32003
ERROR_CODE_BUDGET_EXCEEDED = -32004

JSONRPC_VERSION = "2.0"
PARSE_ERROR_MESSAGE = "parse error"
INVALID_REQUEST_MESSAGE = "invalid request"
MALFORMED_ERROR_OBJECT_MESSAGE = "malformed error object"

FRAME_KIND_REQUEST = "request"
FRAME_KIND_NOTIFICATION = "notification"
FRAME_KIND_RESPONSE = "response"
FRAME_KIND_INVALID = "invalid"


@dataclass(frozen=True)
class RpcError:
    """One JSON-RPC error: a code, a message and optional data."""

    code: int
    message: str
    data: object | None = None


# The error a waiting request gets when Forge answers it with an error object the host cannot read.
MALFORMED_ERROR_OBJECT = RpcError(ERROR_CODE_INTERNAL, MALFORMED_ERROR_OBJECT_MESSAGE)


@dataclass(frozen=True)
class IncomingFrame:
    """One parsed line from Forge: a request, a notification, a response, or an invalid line."""

    kind: str
    request_id: str | int | None
    method: str = ""
    params: dict | None = None
    result: object | None = None
    error: RpcError | None = None


class RequestFailed(Exception):
    """Raised by a capability handler to answer its request with this JSON-RPC error."""

    def __init__(self, error: RpcError) -> None:
        super().__init__(error.message)
        self.error = error


def parse_frame(line: str) -> IncomingFrame:
    """Parses one line from Forge and says what kind of frame it is (R05)."""
    try:
        value = json.loads(line, parse_constant=refuse_non_json_number)
    except (ValueError, RecursionError):
        return invalid_frame(None, ERROR_CODE_PARSE, PARSE_ERROR_MESSAGE)
    if not isinstance(value, dict):
        return invalid_frame(None, ERROR_CODE_INVALID_REQUEST, INVALID_REQUEST_MESSAGE)
    request_id = usable_request_id(value.get("id"))
    if value.get("jsonrpc") != JSONRPC_VERSION:
        return invalid_frame(request_id, ERROR_CODE_INVALID_REQUEST, INVALID_REQUEST_MESSAGE)
    if "method" in value:
        return parse_request_or_notification(value, request_id)
    if "result" in value or "error" in value:
        return parse_response(value, request_id)
    return invalid_frame(request_id, ERROR_CODE_INVALID_REQUEST, INVALID_REQUEST_MESSAGE)


def refuse_non_json_number(name: str) -> object:
    """Rejects NaN, Infinity and -Infinity, which Python accepts but JSON does not."""
    raise ValueError("not a JSON number: " + name)


def usable_request_id(raw_id: object) -> str | int | None:
    """Returns the id when it is a string or an integer (never a bool), else None."""
    if isinstance(raw_id, bool):
        return None
    if isinstance(raw_id, (str, int)):
        return raw_id
    return None


def invalid_frame(request_id: str | int | None, code: int, message: str) -> IncomingFrame:
    """Builds the frame for a line that must be answered with an error."""
    return IncomingFrame(kind=FRAME_KIND_INVALID, request_id=request_id, error=RpcError(code, message))


def parse_request_or_notification(value: dict, request_id: str | int | None) -> IncomingFrame:
    """Reads a frame that has a method: a request when it has an id, a notification when it has none."""
    method = value["method"]
    params = value.get("params", {})
    if not isinstance(method, str) or not isinstance(params, dict):
        return invalid_frame(request_id, ERROR_CODE_INVALID_REQUEST, INVALID_REQUEST_MESSAGE)
    if "id" not in value:
        return IncomingFrame(kind=FRAME_KIND_NOTIFICATION, request_id=None, method=method, params=params)
    if request_id is None:
        return invalid_frame(None, ERROR_CODE_INVALID_REQUEST, INVALID_REQUEST_MESSAGE)
    return IncomingFrame(kind=FRAME_KIND_REQUEST, request_id=request_id, method=method, params=params)


def parse_response(value: dict, request_id: str | int | None) -> IncomingFrame:
    """Reads Forge's answer to a request the host sent. A response is never answered, even a malformed one."""
    if request_id is None:
        # No request of the host has this id, so the host drops the answer (R28).
        return IncomingFrame(kind=FRAME_KIND_RESPONSE, request_id=None)
    if "error" not in value:
        return IncomingFrame(kind=FRAME_KIND_RESPONSE, request_id=request_id, result=value["result"])
    error = read_error_object(value["error"])
    if error is None:
        # Fail closed: the request waiting for this answer ends at once with an error.
        error = MALFORMED_ERROR_OBJECT
    return IncomingFrame(kind=FRAME_KIND_RESPONSE, request_id=request_id, error=error)


def read_error_object(raw_error: object) -> RpcError | None:
    """Turns a response's error object into an RpcError, or None when it is not a valid error object."""
    if not isinstance(raw_error, dict):
        return None
    code = raw_error.get("code")
    message = raw_error.get("message", "")
    if isinstance(code, bool) or not isinstance(code, int) or not isinstance(message, str):
        return None
    return RpcError(code, message, raw_error.get("data"))


def result_frame(request_id: str | int, result: object) -> dict:
    """Builds a response that carries a result."""
    return {"jsonrpc": JSONRPC_VERSION, "id": request_id, "result": result}


def error_frame(request_id: str | int | None, error: RpcError) -> dict:
    """Builds a response that carries an error; data is left out when there is none."""
    error_object: dict = {"code": error.code, "message": error.message}
    if error.data is not None:
        error_object["data"] = error.data
    return {"jsonrpc": JSONRPC_VERSION, "id": request_id, "error": error_object}


def request_frame(request_id: int, method: str, params: dict) -> dict:
    """Builds a request the host sends to Forge."""
    return {"jsonrpc": JSONRPC_VERSION, "id": request_id, "method": method, "params": params}


def notification_frame(method: str, params: dict) -> dict:
    """Builds a notification the host sends to Forge (never answered)."""
    return {"jsonrpc": JSONRPC_VERSION, "method": method, "params": params}
