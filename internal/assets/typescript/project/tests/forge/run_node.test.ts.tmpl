// run_node.test.ts tests the node wrapper of a generated project (spec S34 T37, T38, T39).
// It runs inside a compiled project (S34 T42), because it imports src/forge/ and src/runtime/.
import { after, test } from "node:test";
import assert from "node:assert/strict";
import { createHash } from "node:crypto";
import { mkdirSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";

import { VirtualClock } from "../../src/runtime/clock.ts";
import { ConnectorCallError, createFixtureConnectorClient } from "../../src/runtime/connector_client.ts";
import type { ConnectorFixture, FixtureConnectorClient } from "../../src/runtime/connector_client.ts";
import { EffectGate } from "../../src/runtime/effect_gate.ts";
import { ConnectorError, MalformedResponseError, TimeoutError } from "../../src/runtime/errors.ts";
import { IdempotencyError, IdempotencyStore } from "../../src/runtime/idempotency_store.ts";
import { canonicalJson, readLedger } from "../../src/runtime/ledger.ts";
import { seedFromText } from "../../src/runtime/retry.ts";
import { createNodeContext } from "../../src/forge/node_context.ts";
import type { NodeContext, NodeContextOptions, NodeDefinition } from "../../src/forge/node_context.ts";
import { toRuntimeError } from "../../src/forge/connector_errors.ts";
import { idempotencyKeyFor, performWrite, retryPolicyFor, runActionNode } from "../../src/forge/run_node.ts";
import {
  fixtureContextOptions,
  fixtureDefinition,
  fixtureOtherRunId,
  fixtureRegistry,
  fixtureRetryPolicy,
  fixtureRunId,
  fixtureStart,
} from "./fixtures/workflow_fixture.ts";

const runNodeTemporaryRoot = mkdtempSync(join(tmpdir(), "forge-run-node-"));
after(() => {
  rmSync(runNodeTemporaryRoot, { recursive: true, force: true });
});

let runNodeFolderCounter = 0;

// runNodeNewStateFolder returns a fresh empty state folder for one test.
function runNodeNewStateFolder(): string {
  runNodeFolderCounter += 1;
  const folder = join(runNodeTemporaryRoot, `case-${runNodeFolderCounter}`);
  mkdirSync(folder, { recursive: true });
  return folder;
}

// runNodeSha256 returns the lowercase hex SHA-256 of a text.
function runNodeSha256(text: string): string {
  return createHash("sha256").update(text, "utf8").digest("hex");
}

// runNodeFetchDefinition is a read node on the sheets connector.
function runNodeFetchDefinition(retryOverrides: Record<string, unknown> = {}): NodeDefinition {
  return fixtureDefinition("fetch", "action", {
    effects: "read",
    connector: "sheets",
    operation: "read_rows",
    retry: fixtureRetryPolicy(retryOverrides),
  });
}

// runNodePublishDefinition is the external write of §4.6, keyed on next_post.out.row_id.
function runNodePublishDefinition(): NodeDefinition {
  return fixtureDefinition("publish", "action", {
    effects: "external_write",
    connector: "x",
    operation: "create_post",
    inputs: { text: { node: "draft", field: "text" } },
    idempotency_key: [{ node: "next_post", field: "row_id" }],
    replay: "unsafe",
    retry: fixtureRetryPolicy({ retryOn: ["429", "5xx"], maxRetries: 3, respectRetryAfter: true }),
  });
}

// runNodeOutputs are the outputs of the nodes before publish.
function runNodeOutputs(): Map<string, unknown> {
  return new Map<string, unknown>([
    ["next_post", { row_id: "r1", text: "hello" }],
    ["draft", { text: "hello" }],
  ]);
}

// runNodeConnector returns a fixture client for one connector and operation.
function runNodeConnector(connector: string, calls: ConnectorFixture[]): FixtureConnectorClient {
  return createFixtureConnectorClient({ schema_version: 1, connector, calls });
}

// runNodeContext builds the context of one node.
function runNodeContext(nodeId: string, options: NodeContextOptions, outputs: Map<string, unknown> = new Map()): NodeContext {
  return createNodeContext(options, nodeId, outputs);
}

// runNodeLiveOptions returns live-mode options whose gate sends writes to the given connector.
function runNodeLiveOptions(stateFolder: string, client: FixtureConnectorClient, clock: VirtualClock): NodeContextOptions {
  const now = (): Date => clock.now();
  return fixtureContextOptions(stateFolder, {
    mode: "live",
    clock,
    connectors: fixtureRegistry([client]),
    effectGate: new EffectGate({ mode: "live", now, connector: client }),
    idempotencyStore: new IdempotencyStore(join(stateFolder, "idempotency.jsonl"), now),
  });
}

// T37 (R27, R29, E40): a read retries a 429 (waiting the Retry-After 2 s on the virtual clock) and a timeout.
test("read retries map 429/timeout and honour Retry-After", async () => {
  const client = runNodeConnector("sheets", [
    { operation: "read_rows", failure: { status: 429, retry_after_seconds: 2 } },
    { operation: "read_rows", failure: { timeout: true } },
    { operation: "read_rows", result: { rows: [1] } },
  ]);
  const clock = new VirtualClock(fixtureStart);
  const definition = runNodeFetchDefinition({ retryOn: ["429", "timeout"], maxRetries: 3, backoff: "none", respectRetryAfter: true });
  const context = runNodeContext("fetch", fixtureContextOptions(runNodeNewStateFolder(), { clock, connectors: fixtureRegistry([client]) }));

  const result = await runActionNode(definition, context, {});

  assert.deepEqual(result, { rows: [1] });
  assert.equal(client.calls.length, 3);
  assert.equal(clock.now().getTime() - fixtureStart.getTime(), 2000);
});

// T37 (R27, D10): the retry seed is seedFromText(runId + ":" + nodeId); every other field is the node's policy.
test("read retries use a seed from run:node", () => {
  const definition = runNodeFetchDefinition({ maxRetries: 2 });

  const policy = retryPolicyFor(definition, fixtureRunId);

  assert.equal(policy.seed, seedFromText(`${fixtureRunId}:fetch`));
  assert.deepEqual({ ...policy, seed: 0 }, definition.retry);
});

// T37 (R29): every ConnectorCallError kind maps to S26's errors; tool_error and invalid_input pass unchanged.
test("connector call errors map to runtime errors", () => {
  const rateLimited = new ConnectorCallError({ connector: "x", operation: "create_post", kind: "status", status: 429, retryAfterSeconds: 2 });
  const forbidden = new ConnectorCallError({ connector: "x", operation: "create_post", kind: "status", status: 403 });
  const timedOut = new ConnectorCallError({ connector: "x", operation: "create_post", kind: "timeout" });
  const malformed = new ConnectorCallError({ connector: "x", operation: "create_post", kind: "malformed" });
  const toolError = new ConnectorCallError({ connector: "x", operation: "create_post", kind: "tool_error" });
  const invalidInput = new ConnectorCallError({ connector: "x", operation: "create_post", kind: "invalid_input" });
  const plainError = new Error("other");

  const mappedRateLimit = toRuntimeError(rateLimited) as ConnectorError;
  const mappedForbidden = toRuntimeError(forbidden) as ConnectorError;
  const mappedTimeout = toRuntimeError(timedOut) as TimeoutError;
  const mappedMalformed = toRuntimeError(malformed) as MalformedResponseError;

  assert.ok(mappedRateLimit instanceof ConnectorError);
  assert.equal(mappedRateLimit.status, 429);
  assert.equal(mappedRateLimit.retryAfterSeconds, 2);
  assert.equal(mappedRateLimit.code, "connector_error");
  assert.equal(mappedRateLimit.connector, "x");
  assert.equal(mappedRateLimit.operation, "create_post");
  assert.equal(mappedRateLimit.cause, rateLimited);
  assert.equal(mappedForbidden.code, "unauthorized");
  assert.ok(mappedTimeout instanceof TimeoutError);
  assert.equal(mappedTimeout.cause, timedOut);
  assert.ok(mappedMalformed instanceof MalformedResponseError);
  assert.equal(mappedMalformed.reason, "connector returned a malformed result");
  assert.equal(toRuntimeError(toolError), toolError);
  assert.equal(toRuntimeError(invalidInput), invalidInput);
  assert.equal(toRuntimeError(plainError), plainError);
});

// T37 (R27, R29): a malformed answer and a status outside retryOn are not retried.
test("read failures outside retryOn are not retried", async () => {
  const malformedClient = runNodeConnector("sheets", [{ operation: "read_rows", failure: { malformed: true }, repeat: true }]);
  const serverErrorClient = runNodeConnector("sheets", [{ operation: "read_rows", failure: { status: 503 }, repeat: true }]);
  const definition = runNodeFetchDefinition({ retryOn: ["429"], maxRetries: 3 });
  const malformedContext = runNodeContext("fetch", fixtureContextOptions(runNodeNewStateFolder(), { connectors: fixtureRegistry([malformedClient]) }));
  const serverErrorContext = runNodeContext("fetch", fixtureContextOptions(runNodeNewStateFolder(), { connectors: fixtureRegistry([serverErrorClient]) }));

  await assert.rejects(runActionNode(definition, malformedContext, {}), MalformedResponseError);
  await assert.rejects(runActionNode(definition, serverErrorContext, {}), (error: unknown) => error instanceof ConnectorError && error.status === 503);

  assert.equal(malformedClient.calls.length, 1);
  assert.equal(serverErrorClient.calls.length, 1);
});

// T38 (R28): in simulate mode a write goes through the gate into the ledger once; a second run of the node
// with the same key is skipped and returns the stored outcome.
test("write composes retry, idempotency and gate in simulate mode and never double-posts", async () => {
  const stateFolder = runNodeNewStateFolder();
  const definition = runNodePublishDefinition();
  const context = runNodeContext("publish", fixtureContextOptions(stateFolder), runNodeOutputs());

  const firstResult = await runActionNode(definition, context, { text: "hello" });
  const secondResult = await runActionNode(definition, context, { text: "hello" });

  const ledger = readLedger(join(stateFolder, "ledger.jsonl"));
  assert.equal(ledger.length, 1);
  assert.equal(ledger[0].node_id, "publish");
  assert.equal(ledger[0].connector, "x");
  assert.equal(ledger[0].operation, "create_post");
  assert.deepEqual(ledger[0].payload, { text: "hello" });
  assert.equal(ledger[0].idempotency_key, idempotencyKeyFor(definition, context));
  assert.deepEqual(secondResult, firstResult);
});

// T38 (R28, R29, S27 R12): a live 4xx refusal is a ConnectorError and releases the key, with one connector call.
test("write releases the key when the connector refuses with 4xx", async () => {
  const stateFolder = runNodeNewStateFolder();
  const client = runNodeConnector("x", [{ operation: "create_post", failure: { status: 400 }, repeat: true }]);
  const options = runNodeLiveOptions(stateFolder, client, new VirtualClock(fixtureStart));
  const definition = runNodePublishDefinition();
  const context = runNodeContext("publish", options, runNodeOutputs());

  await assert.rejects(runActionNode(definition, context, { text: "hello" }), (error: unknown) => error instanceof ConnectorError && error.status === 400 && error.code === "connector_error");

  assert.equal(client.calls.length, 1);
  assert.equal(options.idempotencyStore.lookup(idempotencyKeyFor(definition, context)).state, "released");
});

// T38 (R28, D09, E39): a live 5xx on an unsafe write leaves the key begun; the retry stops with
// IdempotencyError unresolved and never posts a second time.
test("write never double-posts after a 5xx on an unsafe external write", async () => {
  const stateFolder = runNodeNewStateFolder();
  const client = runNodeConnector("x", [{ operation: "create_post", failure: { status: 503 }, repeat: true }]);
  const options = runNodeLiveOptions(stateFolder, client, new VirtualClock(fixtureStart));
  const definition = runNodePublishDefinition();
  const context = runNodeContext("publish", options, runNodeOutputs());

  await assert.rejects(runActionNode(definition, context, { text: "hello" }), (error: unknown) => error instanceof IdempotencyError && error.reason === "unresolved");

  assert.equal(client.calls.length, 1);
  assert.equal(options.idempotencyStore.lookup(idempotencyKeyFor(definition, context)).state, "begun");
});

// T38 (R28): a live write sends the key to the connector and returns the connector's result.
test("write returns the connector result and passes the key", async () => {
  const stateFolder = runNodeNewStateFolder();
  const client = runNodeConnector("x", [{ operation: "create_post", result: { post_id: "p1" } }]);
  const options = runNodeLiveOptions(stateFolder, client, new VirtualClock(fixtureStart));
  const definition = runNodePublishDefinition();
  const context = runNodeContext("publish", options, runNodeOutputs());

  const result = await performWrite(definition, context, { text: "hello" });

  assert.deepEqual(result, { post_id: "p1" });
  assert.equal(client.calls.length, 1);
  assert.equal(client.calls[0].idempotencyKey, idempotencyKeyFor(definition, context));
});

// T39 (R28, S27 Q09): the key is the bare lowercase hex SHA-256 of the canonical JSON list of the key part values.
test("idempotency key is sha256 of canonical key parts", () => {
  const stateFolder = runNodeNewStateFolder();
  const fieldDefinition = runNodePublishDefinition();
  const runIdDefinition = fixtureDefinition("publish", "action", {
    effects: "external_write",
    connector: "x",
    operation: "create_post",
    idempotency_key: [{ run_id: true }, { node: "next_post" }],
  });
  const context = runNodeContext("publish", fixtureContextOptions(stateFolder), runNodeOutputs());
  const otherRunContext = runNodeContext("publish", fixtureContextOptions(stateFolder, { runId: fixtureOtherRunId, seedBase: fixtureOtherRunId }), runNodeOutputs());

  const fieldKey = idempotencyKeyFor(fieldDefinition, context);
  const sameFieldKey = idempotencyKeyFor(fieldDefinition, context);
  const runIdKey = idempotencyKeyFor(runIdDefinition, context);
  const otherRunKey = idempotencyKeyFor(runIdDefinition, otherRunContext);

  assert.match(fieldKey, /^[0-9a-f]{64}$/);
  assert.ok(!fieldKey.startsWith("sha256:"));
  assert.equal(fieldKey, runNodeSha256(canonicalJson(["r1"])));
  assert.equal(sameFieldKey, fieldKey);
  assert.equal(runIdKey, runNodeSha256(canonicalJson([fixtureRunId, { row_id: "r1", text: "hello" }])));
  assert.notEqual(otherRunKey, runIdKey);
  assert.equal(idempotencyKeyFor(fieldDefinition, otherRunContext), fieldKey);
});
