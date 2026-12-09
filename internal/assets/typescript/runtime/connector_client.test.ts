import { test } from "node:test";
import assert from "node:assert/strict";

import {
  ConnectorCallError,
  ConnectorConfigurationError,
  ConnectorFixtureError,
  createFixtureConnectorClient,
  createMcpConnectorClient,
  mcpClientPackage,
  mcpStdioTransportPackage,
} from "./connector_client.ts";

const connectorInstallHint = "live mode needs the npm package @modelcontextprotocol/client in the generated project; run npm install";

// connectorFixtureFile wraps fixture calls in a version 1 fixture file for connector x.
function connectorFixtureFile(calls: unknown[]): any {
  return { schema_version: 1, connector: "x", calls };
}

// connectorFirstFailure builds a fixture client and makes one call, returning whatever was thrown at either step.
// The spec allows a bad fixture file to be refused when the client is built or at the first call.
async function connectorFirstFailure(fixtureFile: unknown, operation: string, input: unknown): Promise<unknown> {
  try {
    const client = createFixtureConnectorClient(fixtureFile as any);
    await client.call(operation, input);
  } catch (thrown) {
    return thrown;
  }
  return undefined;
}

// connectorIsFixtureError checks that a value is a ConnectorFixtureError with the given reason.
function connectorIsFixtureError(value: unknown, reason: string): void {
  assert.ok(value instanceof ConnectorFixtureError, `expected ConnectorFixtureError, got ${String(value)}`);
  assert.equal(value.reason, reason);
}

// ConnectorFakeSdkRecord is everything the fake MCP SDK saw.
type ConnectorFakeSdkRecord = {
  loadCount: number;
  transportOptions: unknown[];
  clientInfos: unknown[];
  connectedTransports: unknown[];
  toolCalls: unknown[];
  closeCount: number;
};

// ConnectorFakeSdkBehaviour says how the fake MCP SDK answers.
type ConnectorFakeSdkBehaviour = { connectError?: unknown; callToolError?: unknown; callToolResult?: unknown };

// connectorFakeSdk builds fake MCP SDK modules and a loadSdk that counts how often it was called.
function connectorFakeSdk(behaviour: ConnectorFakeSdkBehaviour = {}) {
  const record: ConnectorFakeSdkRecord = { loadCount: 0, transportOptions: [], clientInfos: [], connectedTransports: [], toolCalls: [], closeCount: 0 };
  class ConnectorFakeTransport {
    options: unknown;
    constructor(options: unknown) {
      this.options = options;
      record.transportOptions.push(options);
    }
  }
  class ConnectorFakeClient {
    constructor(info: unknown) {
      record.clientInfos.push(info);
    }
    async connect(transport: unknown): Promise<void> {
      record.connectedTransports.push(transport);
      if (behaviour.connectError !== undefined) {
        throw behaviour.connectError;
      }
    }
    async callTool(request: unknown): Promise<any> {
      record.toolCalls.push(request);
      if (behaviour.callToolError !== undefined) {
        throw behaviour.callToolError;
      }
      return behaviour.callToolResult ?? { content: [{ type: "text", text: "posted" }] };
    }
    async close(): Promise<void> {
      record.closeCount += 1;
    }
  }
  const loadSdk = async () => {
    record.loadCount += 1;
    return { Client: ConnectorFakeClient, StdioClientTransport: ConnectorFakeTransport } as any;
  };
  return { record, loadSdk, ConnectorFakeTransport };
}

// connectorMcpOptions builds live MCP options for connector x.
function connectorMcpOptions(overrides: Record<string, unknown>): any {
  return { name: "x", mode: "live", command: "npx", args: ["-y", "x-mcp-server"], clientVersion: "v1.2.0", ...overrides };
}

// T20 · R25 · per-operation queues; idempotencyKey recorded
test("the fixture client returns results in order and records calls", async () => {
  const client = createFixtureConnectorClient(connectorFixtureFile([
    { operation: "create_post", result: { post_id: "p-1" } },
    { operation: "list_posts", result: { posts: ["a"] } },
    { operation: "create_post", result: { post_id: "p-2" } },
  ]));

  const firstPost = await client.call("create_post", { text: "one" }, { idempotencyKey: "key-1" });
  const posts = await client.call("list_posts", {});
  const secondPost = await client.call("create_post", { text: "two" });
  await client.close();

  assert.equal(client.name, "x");
  assert.deepEqual(firstPost, { post_id: "p-1" });
  assert.deepEqual(posts, { posts: ["a"] });
  assert.deepEqual(secondPost, { post_id: "p-2" });
  assert.deepEqual(client.calls, [
    { operation: "create_post", input: { text: "one" }, idempotencyKey: "key-1" },
    { operation: "list_posts", input: {}, idempotencyKey: undefined },
    { operation: "create_post", input: { text: "two" }, idempotencyKey: undefined },
  ]);
});

// T21 · R25 · E29
test("a repeat fixture is never used up", async () => {
  const client = createFixtureConnectorClient(connectorFixtureFile([{ operation: "list_posts", result: { posts: [] }, repeat: true }]));
  const repeatCount = 1000;

  for (let callNumber = 0; callNumber < repeatCount; callNumber += 1) {
    assert.deepEqual(await client.call("list_posts", {}), { posts: [] });
  }

  assert.equal(client.calls.length, repeatCount);
});

// T22 · R26 · E27, timeout, malformed
test("fixture failures become connector call errors", async () => {
  const client = createFixtureConnectorClient(connectorFixtureFile([
    { operation: "create_post", failure: { status: 429, retry_after_seconds: 2 } },
    { operation: "create_post", failure: { timeout: true } },
    { operation: "create_post", failure: { malformed: true } },
    { operation: "create_post", failure: { status: 500 } },
  ]));
  const expectedFailures = [
    { kind: "status", status: 429, retryAfterSeconds: 2 },
    { kind: "timeout", status: undefined, retryAfterSeconds: undefined },
    { kind: "malformed", status: undefined, retryAfterSeconds: undefined },
    { kind: "status", status: 500, retryAfterSeconds: undefined },
  ];

  for (const expectedFailure of expectedFailures) {
    await assert.rejects(client.call("create_post", { text: "hello" }), (error: unknown) => {
      assert.ok(error instanceof ConnectorCallError, `expected ConnectorCallError, got ${String(error)}`);
      assert.equal(error.connector, "x");
      assert.equal(error.operation, "create_post");
      assert.equal(error.kind, expectedFailure.kind);
      assert.equal(error.status, expectedFailure.status);
      assert.equal(error.retryAfterSeconds, expectedFailure.retryAfterSeconds);
      return true;
    });
  }

  assert.equal(client.calls.length, expectedFailures.length, "failed calls are recorded too");
});

// T23 · R27 · E28
test("the fixture client fails closed on missing or mismatched fixtures", async (t) => {
  await t.test("a used-up operation is exhausted", async () => {
    const client = createFixtureConnectorClient(connectorFixtureFile([{ operation: "create_post", result: { post_id: "p-1" } }]));
    await client.call("create_post", { text: "one" });

    await assert.rejects(client.call("create_post", { text: "two" }), (error: unknown) => {
      connectorIsFixtureError(error, "exhausted");
      assert.equal((error as ConnectorFixtureError).connector, "x");
      assert.equal((error as ConnectorFixtureError).operation, "create_post");
      return true;
    });
  });

  await t.test("a different input is input_mismatch", async () => {
    const client = createFixtureConnectorClient(connectorFixtureFile([{ operation: "create_post", input: { text: "hello" }, result: { post_id: "p-1" } }]));

    await assert.rejects(client.call("create_post", { text: "bye" }), (error: unknown) => {
      connectorIsFixtureError(error, "input_mismatch");
      return true;
    });
  });

  await t.test("schema_version 2 is unsupported_version", async () => {
    const thrown = await connectorFirstFailure({ schema_version: 2, connector: "x", calls: [{ operation: "create_post", result: {} }] }, "create_post", {});

    connectorIsFixtureError(thrown, "unsupported_version");
  });

  await t.test("an unknown failure form is invalid_fixture", async () => {
    const thrown = await connectorFirstFailure(connectorFixtureFile([{ operation: "create_post", failure: { boom: true } }]), "create_post", {});

    connectorIsFixtureError(thrown, "invalid_fixture");
  });
});

// T24 · R28
test("the MCP client loads the SDK in live mode and calls tools by name", async () => {
  const toolResult = { content: [{ type: "text", text: "posted p-1" }] };
  const fakeSdk = connectorFakeSdk({ callToolResult: toolResult });

  const client = await createMcpConnectorClient(connectorMcpOptions({ loadSdk: fakeSdk.loadSdk }));
  const result = await client.call("create_post", { text: "hi" }, { idempotencyKey: "key-1" });
  await client.close();

  assert.equal(client.name, "x");
  assert.equal(fakeSdk.record.loadCount, 1);
  assert.deepEqual(fakeSdk.record.transportOptions, [{ command: "npx", args: ["-y", "x-mcp-server"] }]);
  assert.deepEqual(fakeSdk.record.clientInfos, [{ name: "forge-workflow-x", version: "v1.2.0" }]);
  assert.equal(fakeSdk.record.connectedTransports.length, 1);
  assert.ok(fakeSdk.record.connectedTransports[0] instanceof fakeSdk.ConnectorFakeTransport);
  assert.deepEqual(fakeSdk.record.toolCalls, [{ name: "create_post", arguments: { text: "hi" } }]);
  assert.deepEqual(result, toolResult);
  assert.equal(fakeSdk.record.closeCount, 1);
  assert.equal(mcpClientPackage, "@modelcontextprotocol/client");
  assert.equal(mcpStdioTransportPackage, "@modelcontextprotocol/client/stdio");
});

// T25 · R29 · E30, blank command
test("the MCP client refuses to start outside live mode or without a command", async (t) => {
  for (const mode of ["simulate", "", "Live"]) {
    await t.test(`mode ${JSON.stringify(mode)} is not_live and loads nothing`, async () => {
      const fakeSdk = connectorFakeSdk();

      await assert.rejects(createMcpConnectorClient(connectorMcpOptions({ mode, loadSdk: fakeSdk.loadSdk })), (error: unknown) => {
        assert.ok(error instanceof ConnectorConfigurationError, `expected ConnectorConfigurationError, got ${String(error)}`);
        assert.equal(error.reason, "not_live");
        return true;
      });

      assert.equal(fakeSdk.record.loadCount, 0);
    });
  }

  for (const command of ["", "   "]) {
    await t.test(`command ${JSON.stringify(command)} is invalid_command`, async () => {
      const fakeSdk = connectorFakeSdk();

      await assert.rejects(createMcpConnectorClient(connectorMcpOptions({ command, loadSdk: fakeSdk.loadSdk })), (error: unknown) => {
        assert.ok(error instanceof ConnectorConfigurationError);
        assert.equal(error.reason, "invalid_command");
        return true;
      });

      assert.equal(fakeSdk.record.transportOptions.length, 0, "no server may be started");
    });
  }
});

// T26 · R29 · E31
test("a missing MCP package gives an install hint", async () => {
  const loadFailure = Object.assign(new Error("Cannot find package '@modelcontextprotocol/client'"), { code: "ERR_MODULE_NOT_FOUND" });
  const failingLoadSdk = async () => {
    throw loadFailure;
  };

  await assert.rejects(createMcpConnectorClient(connectorMcpOptions({ loadSdk: failingLoadSdk })), (error: unknown) => {
    assert.ok(error instanceof ConnectorConfigurationError, `expected ConnectorConfigurationError, got ${String(error)}`);
    assert.equal(error.reason, "sdk_missing");
    assert.ok(error.message.includes(connectorInstallHint), `message: ${error.message}`);
    assert.equal(error.cause, loadFailure);
    return true;
  });
});

// connectorCircularInput is a plain object that holds itself, so it cannot be written as JSON.
function connectorCircularInput(): unknown {
  const input: Record<string, unknown> = { text: "hi" };
  input.self = input;
  return input;
}

// T27 · R30 · E32, E33; review F02: an object that cannot be written as JSON is invalid_input too
test("MCP tool errors and bad inputs fail without leaking tool text", async (t) => {
  await t.test("a tool error is tool_error without the tool text", async () => {
    const fakeSdk = connectorFakeSdk({ callToolResult: { isError: true, content: [{ type: "text", text: "secret-ish detail" }] } });
    const client = await createMcpConnectorClient(connectorMcpOptions({ loadSdk: fakeSdk.loadSdk }));

    await assert.rejects(client.call("create_post", { text: "hi" }), (error: unknown) => {
      assert.ok(error instanceof ConnectorCallError, `expected ConnectorCallError, got ${String(error)}`);
      assert.equal(error.kind, "tool_error");
      assert.equal(error.connector, "x");
      assert.equal(error.operation, "create_post");
      assert.equal(error.status, undefined);
      assert.equal(error.message.includes("secret-ish detail"), false);
      return true;
    });
  });

  const badInputs = [
    { name: "an array", input: [1, 2] as unknown },
    { name: "a string", input: "x" as unknown },
    { name: "null", input: null as unknown },
    { name: "a BigInt member", input: { n: 1n } as unknown },
    { name: "a circular object", input: connectorCircularInput() },
  ];
  for (const badInput of badInputs) {
    await t.test(`${badInput.name} input is invalid_input and never sent`, async () => {
      const fakeSdk = connectorFakeSdk();
      const client = await createMcpConnectorClient(connectorMcpOptions({ loadSdk: fakeSdk.loadSdk }));

      await assert.rejects(client.call("create_post", badInput.input), (error: unknown) => {
        assert.ok(error instanceof ConnectorCallError);
        assert.equal(error.kind, "invalid_input");
        return true;
      });

      assert.equal(fakeSdk.record.toolCalls.length, 0);
    });
  }
});

// T77 · R27 · finder EC32: malformed fixture files
test("malformed fixture files are refused as invalid_fixture", async (t) => {
  const malformedFiles = [
    { name: "calls missing", file: { schema_version: 1, connector: "x" } as unknown },
    { name: "both result and failure", file: connectorFixtureFile([{ operation: "create_post", result: {}, failure: { status: 429 } }]) },
    { name: "a blank operation", file: connectorFixtureFile([{ operation: "  ", result: {} }]) },
    { name: "a non-integer status", file: connectorFixtureFile([{ operation: "create_post", failure: { status: 429.5 } }]) },
    { name: "a negative retry_after_seconds", file: connectorFixtureFile([{ operation: "create_post", failure: { status: 429, retry_after_seconds: -1 } }]) },
    { name: "a blank connector", file: { schema_version: 1, connector: " ", calls: [{ operation: "create_post", result: {} }] } as unknown },
  ];
  for (const malformedFile of malformedFiles) {
    await t.test(malformedFile.name, async () => {
      const thrown = await connectorFirstFailure(malformedFile.file, "create_post", {});

      connectorIsFixtureError(thrown, "invalid_fixture");
    });
  }
});

// T78 · R25, R27 · finder EC33: canonical input match, unknown operations, recorded calls are copies
test("fixture inputs match by canonical JSON unknown operations are exhausted and recorded calls are copies", async (t) => {
  await t.test("key order does not matter", async () => {
    const client = createFixtureConnectorClient(connectorFixtureFile([{ operation: "create_post", input: { a: 1, b: { c: 2, d: 3 } }, result: { post_id: "p-1" } }]));

    assert.deepEqual(await client.call("create_post", { b: { d: 3, c: 2 }, a: 1 }), { post_id: "p-1" });
  });

  await t.test("an operation with no fixture is exhausted", async () => {
    const client = createFixtureConnectorClient(connectorFixtureFile([{ operation: "create_post", result: {} }]));

    await assert.rejects(client.call("delete_post", {}), (error: unknown) => {
      connectorIsFixtureError(error, "exhausted");
      assert.equal((error as ConnectorFixtureError).operation, "delete_post");
      return true;
    });
  });

  await t.test("changing the caller's input later does not change the recorded call", async () => {
    const client = createFixtureConnectorClient(connectorFixtureFile([{ operation: "create_post", result: {} }]));
    const input = { text: "hi", tags: ["a"] };
    await client.call("create_post", input);

    input.text = "changed";
    input.tags.push("b");

    assert.deepEqual(client.calls[0].input, { text: "hi", tags: ["a"] });
  });
});

// T79 · R28 · finder EC34: connect and callTool failures
test("an MCP connect failure closes the client and a callTool failure is rethrown unchanged", async (t) => {
  await t.test("connect fails", async () => {
    const connectFailure = Object.assign(new Error("spawn npx ENOENT"), { code: "ENOENT" });
    const fakeSdk = connectorFakeSdk({ connectError: connectFailure });

    await assert.rejects(createMcpConnectorClient(connectorMcpOptions({ loadSdk: fakeSdk.loadSdk })), (error: unknown) => {
      assert.equal(error, connectFailure);
      return true;
    });

    assert.equal(fakeSdk.record.closeCount, 1, "a half-started server must be closed");
  });

  await t.test("callTool fails", async () => {
    const transportFailure = new Error("MCP error -32001: Request timed out");
    const fakeSdk = connectorFakeSdk({ callToolError: transportFailure });
    const client = await createMcpConnectorClient(connectorMcpOptions({ loadSdk: fakeSdk.loadSdk }));

    await assert.rejects(client.call("create_post", { text: "hi" }), (error: unknown) => {
      assert.equal(error, transportFailure);
      return true;
    });
  });
});
