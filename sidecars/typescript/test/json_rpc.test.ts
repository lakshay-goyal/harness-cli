import { test } from "node:test";
import assert from "node:assert/strict";

import { readFileSync } from "node:fs";

import * as jsonRpc from "../src/json_rpc.ts";
import { parseFrame } from "../src/json_rpc.ts";

// errorCodesFile is the protocol's list of error codes, found next to this package (not from the working directory).
const errorCodesFile = new URL("../../protocol/error_codes.json", import.meta.url);

// plainFrame drops keys whose value is undefined, so the tests compare what a frame says, not how it was built.
function plainFrame(frame: unknown): unknown {
  return JSON.parse(JSON.stringify(frame));
}

// T01 · R05
test("parseFrame classifies requests, notifications, responses and invalid frames", async (t) => {
  const testCases = [
    { name: "E01 not json", line: "{not json", expected: { kind: "invalid", id: null, code: -32700, message: "parse error" } },
    { name: "E02 batch array", line: '[{"jsonrpc":"2.0","id":1,"method":"sidecar.hello"}]', expected: { kind: "invalid", id: null, code: -32600, message: "invalid request" } },
    { name: "E03 wrong jsonrpc version", line: '{"jsonrpc":"1.0","id":4,"method":"x"}', expected: { kind: "invalid", id: 4, code: -32600, message: "invalid request" } },
    { name: "E04 params is an array", line: '{"jsonrpc":"2.0","id":5,"method":"agent.run","params":[1]}', expected: { kind: "invalid", id: 5, code: -32600, message: "invalid request" } },
    { name: "a number is not a request", line: "42", expected: { kind: "invalid", id: null, code: -32600, message: "invalid request" } },
    { name: "valid request", line: '{"jsonrpc":"2.0","id":2,"method":"agent.run","params":{"run_id":"r1"}}', expected: { kind: "request", id: 2, method: "agent.run", params: { run_id: "r1" } } },
    { name: "request without params gets empty params", line: '{"jsonrpc":"2.0","id":3,"method":"sidecar.shutdown"}', expected: { kind: "request", id: 3, method: "sidecar.shutdown", params: {} } },
    { name: "notification", line: '{"jsonrpc":"2.0","method":"agent.run","params":{}}', expected: { kind: "notification", method: "agent.run", params: {} } },
    { name: "response with result", line: '{"jsonrpc":"2.0","id":1,"result":{"allow":true}}', expected: { kind: "response", id: 1, result: { allow: true } } },
    { name: "response with error", line: '{"jsonrpc":"2.0","id":1,"error":{"code":-32603,"message":"boom"}}', expected: { kind: "response", id: 1, error: { code: -32603, message: "boom" } } },
  ];

  for (const testCase of testCases) {
    await t.test(testCase.name, () => {
      const frame = parseFrame(testCase.line);

      assert.deepEqual(plainFrame(frame), testCase.expected);
    });
  }

  await t.test("error code constants match sidecars/protocol/error_codes.json", () => {
    const protocolCodes = JSON.parse(readFileSync(errorCodesFile, "utf8")).codes as { code: number }[];
    const hostCodes = [
      jsonRpc.errorCodeParse, jsonRpc.errorCodeInvalidRequest, jsonRpc.errorCodeMethodNotFound, jsonRpc.errorCodeInvalidParams,
      jsonRpc.errorCodeInternal, jsonRpc.errorCodeCapabilityNotSupported, jsonRpc.errorCodeRunAborted,
      jsonRpc.errorCodeUpstreamSdk, jsonRpc.errorCodeBudgetExceeded,
    ];

    assert.deepEqual(hostCodes, protocolCodes.map((entry) => entry.code));
  });
});

// T29 · R05 · edge cases EC03, EC04, EC05 (decisions: a non string/integer id is answered with id null;
// a frame with both result and error is invalid with id null, so the host never echoes a response id)
test("parseFrame answers bad ids, bad methods and malformed responses as invalid requests", async (t) => {
  const testCases = [
    { name: "float id", line: '{"jsonrpc":"2.0","id":1.5,"method":"x"}', expected: { kind: "invalid", id: null, code: -32600, message: "invalid request" } },
    { name: "boolean id", line: '{"jsonrpc":"2.0","id":true,"method":"x"}', expected: { kind: "invalid", id: null, code: -32600, message: "invalid request" } },
    { name: "object id", line: '{"jsonrpc":"2.0","id":{},"method":"x"}', expected: { kind: "invalid", id: null, code: -32600, message: "invalid request" } },
    { name: "null id", line: '{"jsonrpc":"2.0","id":null,"method":"x"}', expected: { kind: "invalid", id: null, code: -32600, message: "invalid request" } },
    { name: "missing method", line: '{"jsonrpc":"2.0","id":7}', expected: { kind: "invalid", id: 7, code: -32600, message: "invalid request" } },
    { name: "method is not a string", line: '{"jsonrpc":"2.0","id":7,"method":5}', expected: { kind: "invalid", id: 7, code: -32600, message: "invalid request" } },
    { name: "response with result and error", line: '{"jsonrpc":"2.0","id":3,"result":{},"error":{"code":1,"message":"x"}}', expected: { kind: "invalid", id: null, code: -32600, message: "invalid request" } },
    { name: "string id is a request", line: '{"jsonrpc":"2.0","id":"abc","method":"x","params":{}}', expected: { kind: "request", id: "abc", method: "x", params: {} } },
    { name: "negative integer id is a request", line: '{"jsonrpc":"2.0","id":-3,"method":"x","params":{}}', expected: { kind: "request", id: -3, method: "x", params: {} } },
  ];

  for (const testCase of testCases) {
    await t.test(testCase.name, () => {
      const frame = parseFrame(testCase.line);

      assert.deepEqual(plainFrame(frame), testCase.expected);
    });
  }
});
