"""Tests for frame parsing and frame building (R02, R05)."""

import json

import pytest

from forge_sidecar.json_rpc import (
    ERROR_CODE_BUDGET_EXCEEDED,
    ERROR_CODE_CAPABILITY_NOT_SUPPORTED,
    ERROR_CODE_INTERNAL,
    ERROR_CODE_INVALID_PARAMS,
    ERROR_CODE_INVALID_REQUEST,
    ERROR_CODE_METHOD_NOT_FOUND,
    ERROR_CODE_PARSE,
    ERROR_CODE_RUN_ABORTED,
    ERROR_CODE_UPSTREAM_SDK,
    RpcError,
    error_frame,
    notification_frame,
    parse_frame,
    request_frame,
    result_frame,
)


# T02
@pytest.mark.parametrize(
    "line, expected",
    [
        ("{not json", {"kind": "invalid", "request_id": None, "code": -32700, "message": "parse error"}),
        ('[{"jsonrpc":"2.0","id":1,"method":"sidecar.hello"}]', {"kind": "invalid", "request_id": None, "code": -32600}),
        ('{"jsonrpc":"1.0","id":4,"method":"x"}', {"kind": "invalid", "request_id": 4, "code": -32600}),
        ('{"jsonrpc":"2.0","id":4,"method":"x","params":[1]}', {"kind": "invalid", "request_id": 4, "code": -32600}),
        ('{"id":4,"method":"x"}', {"kind": "invalid", "request_id": 4, "code": -32600}),
        ('{"jsonrpc":"2.0","id":"a-1","method":7}', {"kind": "invalid", "request_id": "a-1", "code": -32600}),
        ("3", {"kind": "invalid", "request_id": None, "code": -32600, "message": "invalid request"}),
        ('"x"', {"kind": "invalid", "request_id": None, "code": -32600}),
        ("null", {"kind": "invalid", "request_id": None, "code": -32600}),
        ("true", {"kind": "invalid", "request_id": None, "code": -32600}),
        (
            '{"jsonrpc":"2.0","id":2,"method":"agent.run","params":{"run_id":"r"}}',
            {"kind": "request", "request_id": 2, "method": "agent.run", "params": {"run_id": "r"}},
        ),
        (
            '{"jsonrpc":"2.0","id":"req-7","method":"sidecar.shutdown","params":{}}',
            {"kind": "request", "request_id": "req-7", "method": "sidecar.shutdown", "params": {}},
        ),
        (
            '{"jsonrpc":"2.0","method":"agent.event","params":{"a":1}}',
            {"kind": "notification", "request_id": None, "method": "agent.event", "params": {"a": 1}},
        ),
        (
            '{"jsonrpc":"2.0","id":1,"result":{"allow":true}}',
            {"kind": "response", "request_id": 1, "result": {"allow": True}, "error": None},
        ),
        (
            '{"jsonrpc":"2.0","id":1,"error":{"code":-32603,"message":"boom"}}',
            {"kind": "response", "request_id": 1, "error": RpcError(-32603, "boom")},
        ),
    ],
)
def test_parse_frame_classifies_every_frame_kind(line, expected):
    frame = parse_frame(line)

    assert frame.kind == expected["kind"]
    assert frame.request_id == expected["request_id"]
    assert type(frame.request_id) is type(expected["request_id"])
    if "code" in expected:
        assert frame.error.code == expected["code"]
    if "message" in expected:
        assert frame.error.message == expected["message"]
    if "method" in expected:
        assert frame.method == expected["method"]
    if "params" in expected:
        assert frame.params == expected["params"]
    if "result" in expected:
        assert frame.result == expected["result"]
    if expected["kind"] == "response":
        assert frame.error == expected["error"]


# T32
@pytest.mark.parametrize(
    "case_name, line, expected_request_id, expected_code",
    [
        ("bool id is not echoed", '{"jsonrpc":"2.0","id":true,"method":"x"}', None, -32600),
        ("float id is not echoed", '{"jsonrpc":"2.0","id":1.5,"method":"x"}', None, -32600),
        ("object id is not echoed", '{"jsonrpc":"2.0","id":{},"method":"x"}', None, -32600),
        ("null id on a request", '{"jsonrpc":"2.0","id":null,"method":"x"}', None, -32600),
        ("neither request nor response", '{"jsonrpc":"2.0","id":5}', 5, -32600),
        ("params null", '{"jsonrpc":"2.0","id":6,"method":"agent.run","params":null}', 6, -32600),
        ("NaN is not JSON", '{"jsonrpc":"2.0","id":1,"method":"x","params":{"a":NaN}}', None, -32700),
        ("Infinity is not JSON", '{"jsonrpc":"2.0","id":1,"method":"x","params":{"a":-Infinity}}', None, -32700),
        ("nesting too deep to decode", '{"a":' * 200000 + "1" + "}" * 200000, None, -32700),
    ],
)
def test_parse_frame_rejects_bad_ids_non_json_numbers_and_deep_nesting(case_name, line, expected_request_id, expected_code):
    frame = parse_frame(line)

    assert frame.kind == "invalid", case_name
    assert frame.request_id == expected_request_id, case_name
    assert type(frame.request_id) is type(expected_request_id), case_name
    assert frame.error.code == expected_code, case_name


# T32 (F04 review): a response from Forge is never answered, even when it is malformed.
@pytest.mark.parametrize(
    "case_name, line, expected_request_id, expected_error",
    [
        ("error code not an integer", '{"jsonrpc":"2.0","id":3,"error":{"code":"x"}}', 3, RpcError(-32603, "malformed error object")),
        ("error not an object", '{"jsonrpc":"2.0","id":3,"error":"boom"}', 3, RpcError(-32603, "malformed error object")),
        ("error with a null id", '{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"parse error"}}', None, None),
        ("result with a bool id", '{"jsonrpc":"2.0","id":true,"result":{}}', None, None),
    ],
)
def test_parse_frame_keeps_malformed_responses_as_responses(case_name, line, expected_request_id, expected_error):
    frame = parse_frame(line)

    assert frame.kind == "response", case_name
    assert frame.request_id == expected_request_id, case_name
    assert frame.error == expected_error, case_name


# T33
def test_frame_builders_write_jsonrpc_envelopes():
    error_codes = [
        ERROR_CODE_PARSE,
        ERROR_CODE_INVALID_REQUEST,
        ERROR_CODE_METHOD_NOT_FOUND,
        ERROR_CODE_INVALID_PARAMS,
        ERROR_CODE_INTERNAL,
        ERROR_CODE_CAPABILITY_NOT_SUPPORTED,
        ERROR_CODE_RUN_ABORTED,
        ERROR_CODE_UPSTREAM_SDK,
        ERROR_CODE_BUDGET_EXCEEDED,
    ]

    parse_error = error_frame(None, RpcError(ERROR_CODE_PARSE, "parse error"))
    params_error = error_frame(3, RpcError(ERROR_CODE_INVALID_PARAMS, "invalid params: run_id x", {"field": "run_id"}))
    result = result_frame("req-1", {"aborted": True})
    request = request_frame(1, "gate.decide_tool_call", {"run_id": "r"})
    notification = notification_frame("agent.event", {"run_id": "r"})

    assert error_codes == [-32700, -32600, -32601, -32602, -32603, -32001, -32002, -32003, -32004]
    assert json.dumps(parse_error, separators=(",", ":")) == (
        '{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"parse error"}}'
    )
    assert params_error == {
        "jsonrpc": "2.0",
        "id": 3,
        "error": {"code": -32602, "message": "invalid params: run_id x", "data": {"field": "run_id"}},
    }
    assert result == {"jsonrpc": "2.0", "id": "req-1", "result": {"aborted": True}}
    assert request == {"jsonrpc": "2.0", "id": 1, "method": "gate.decide_tool_call", "params": {"run_id": "r"}}
    assert notification == {"jsonrpc": "2.0", "method": "agent.event", "params": {"run_id": "r"}}
