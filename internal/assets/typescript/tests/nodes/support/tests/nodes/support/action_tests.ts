// action_tests.ts is the L1 suite of an action node (spec S39 R09–R13, §4.7): a contract test, one error-path test
// per failure, a test per recorded fixture, and for writes two idempotency tests. Every test runs the real node
// wrapper (retry → idempotency → effect gate → connector) against S27 fixture clients only (D04, D05).

import assert from "node:assert/strict";
import { test } from "node:test";
import { isDeepStrictEqual } from "node:util";

import { VirtualClock } from "../../../src/runtime/clock.ts";
import { createFixtureConnectorClient } from "../../../src/runtime/connector_client.ts";
import type { ConnectorFixture, ConnectorFixtureFile, FixtureConnectorClient } from "../../../src/runtime/connector_client.ts";
import { EffectGate } from "../../../src/runtime/effect_gate.ts";
import type { EffectRequest, EffectResult } from "../../../src/runtime/effect_gate.ts";
import { ConnectorError, MalformedResponseError, TimeoutError } from "../../../src/runtime/errors.ts";
import { readLedger, simulationLedgerPath } from "../../../src/runtime/ledger.ts";
import type { LedgerEntry } from "../../../src/runtime/ledger.ts";
import { isRetryableError } from "../../../src/runtime/retry.ts";
import type { NodeDefinition } from "../../../src/forge/node_context.ts";
import { WorkflowError } from "../../../src/forge/workflow_errors.ts";
import { resolveSettings } from "../../../src/runtime/blocks.ts";
import { describeActionBlockNode } from "./action_block_tests.ts";
import {
  createTemporaryStateDirectory,
  createTestContext,
  describeError,
  expectAssertsHold,
  readJsonFixture,
  sampleFromSchema,
  testProjectDirectory,
  testRunId,
  testStartInstant,
  unsupportedAssertMessages,
  validateAgainstSchema,
} from "./node_test_kit.ts";
import type { NodeModule, NodeTestPlan, PlanFixture, TestContext } from "./node_test_kit.ts";

// FailureName is one failure an error-path test injects before a success.
export type FailureName = "401" | "403" | "404" | "429" | "503" | "timeout" | "malformed";

// ExpectedOutcome is what the wrapper must do after one failure (§4.7).
export interface ExpectedOutcome {
  resolves: boolean;
  errorName?: string;
  status?: number;
  idempotencyReason?: string;
  lastErrorName?: string;
  lastErrorStatus?: number;
  calls: number;
  minimumAdvanceMilliseconds: number;
}

// failureNames are the seven error paths, in test order.
const failureNames: FailureName[] = ["401", "403", "404", "429", "503", "timeout", "malformed"];

// retryAfterSeconds is the Retry-After every 429 fixture carries.
const retryAfterSeconds = 2;

// millisecondsInSecond turns Retry-After seconds into the clock advance the test expects.
const millisecondsInSecond = 1000;

// hexKeyPattern is S34's idempotency key: 64 lowercase hex characters, no prefix.
const hexKeyPattern = /^[0-9a-f]{64}$/;

// sampleErrorFor builds the runtime error a failure becomes after the wrapper maps it (S34 R29).
function sampleErrorFor(failure: FailureName): Error {
  const where = { connector: "fixture", operation: "fixture" };
  if (failure === "timeout") {
    return new TimeoutError(where);
  }
  if (failure === "malformed") {
    return new MalformedResponseError({ ...where, reason: "malformed" });
  }
  return new ConnectorError({ ...where, status: Number(failure), retryAfterSeconds: failure === "429" ? retryAfterSeconds : undefined });
}

// isWrite reports whether a node writes (effects write or external_write).
function isWrite(definition: NodeDefinition): boolean {
  return definition.effects === "write" || definition.effects === "external_write";
}

// expectedErrorPathOutcome is the §4.7 table: what one failure followed by a success must lead to.
export function expectedErrorPathOutcome(definition: NodeDefinition, failure: FailureName): ExpectedOutcome {
  if (!isRetryableError(sampleErrorFor(failure), definition.retry.retryOn)) {
    return rejectionWithoutRetry(failure);
  }
  // With retry.max 0, S26 withRetry gives up on a retryable failure at once and wraps it (E16).
  if (definition.retry.maxRetries === 0) {
    return retryExhaustedAfterOneCall(failure);
  }
  // 5xx and timeouts leave the key begun, so an unsafe write is never sent again (S27 R10–R12).
  if (isWrite(definition) && definition.replay === "unsafe" && failure !== "429") {
    return { resolves: false, errorName: "IdempotencyError", idempotencyReason: "unresolved", calls: 1, minimumAdvanceMilliseconds: 0 };
  }
  const honoursRetryAfter = failure === "429" && definition.retry.respectRetryAfter;
  return { resolves: true, calls: 2, minimumAdvanceMilliseconds: honoursRetryAfter ? retryAfterSeconds * millisecondsInSecond : 0 };
}

// rejectionWithoutRetry is the "not retryable" column: the mapped error after one call.
function rejectionWithoutRetry(failure: FailureName): ExpectedOutcome {
  if (failure === "timeout") {
    return { resolves: false, errorName: "TimeoutError", calls: 1, minimumAdvanceMilliseconds: 0 };
  }
  if (failure === "malformed") {
    return { resolves: false, errorName: "MalformedResponseError", calls: 1, minimumAdvanceMilliseconds: 0 };
  }
  return { resolves: false, errorName: "ConnectorError", status: Number(failure), calls: 1, minimumAdvanceMilliseconds: 0 };
}

// retryExhaustedAfterOneCall is a retryable failure under retry.max 0: S26 withRetry throws RetryExhaustedError
// whose lastError is the mapped error of the "not retryable" column.
function retryExhaustedAfterOneCall(failure: FailureName): ExpectedOutcome {
  const lastError = rejectionWithoutRetry(failure);
  return { resolves: false, errorName: "RetryExhaustedError", lastErrorName: lastError.errorName, lastErrorStatus: lastError.status, calls: 1, minimumAdvanceMilliseconds: 0 };
}

// failureFixture is the fixture that answers one call with the failure.
function failureFixture(operation: string, failure: FailureName): ConnectorFixture {
  if (failure === "timeout") {
    return { operation, failure: { timeout: true } };
  }
  if (failure === "malformed") {
    return { operation, failure: { malformed: true } };
  }
  if (failure === "429") {
    return { operation, failure: { status: 429, retry_after_seconds: retryAfterSeconds } };
  }
  return { operation, failure: { status: Number(failure) } };
}

// FaultAfterEffectGate records the effect like its parent, then throws a TimeoutError once, as if the connection
// dropped after the post went out (R13).
export class FaultAfterEffectGate extends EffectGate {
  private faultThrown = false;

  async perform(request: EffectRequest): Promise<EffectResult> {
    const result = await super.perform(request);
    if (!this.faultThrown) {
      this.faultThrown = true;
      throw new TimeoutError({ connector: request.connector, operation: request.operation });
    }
    return result;
  }
}

// RunOutcome is how one node run ended.
interface RunOutcome {
  resolved: boolean;
  value: unknown;
  error: unknown;
}

// engineErrorOf is the error of the runtime itself: a block step wraps it in a WorkflowError and keeps it as the cause.
function engineErrorOf(error: unknown): unknown {
  return error instanceof WorkflowError && error.cause instanceof Error ? error.cause : error;
}

// runAndCapture awaits a run and records whether it resolved or threw.
async function runAndCapture(run: () => Promise<unknown>): Promise<RunOutcome> {
  try {
    return { resolved: true, value: await run(), error: undefined };
  } catch (error) {
    return { resolved: false, value: undefined, error: engineErrorOf(error) };
  }
}

// ExpectedCall is what one good call of a node's connector looks like.
interface ExpectedCall {
  answer: unknown; // what the connector answers
  payloadOf(testContext: TestContext): unknown; // what a write sends
  outputOf(testContext: TestContext): unknown; // what the node gives
}

// connectorCall is the call of a node that uses a connector itself: it sends its inputs and gives the answer on.
function connectorCall(outputSchema: Record<string, unknown> | undefined): ExpectedCall {
  const answer = sampleFromSchema(outputSchema);
  return { answer, payloadOf: (testContext) => testContext.inputs, outputOf: () => answer };
}

// emailCall is the call of an email.send block: it sends its settings and says what it sent.
function emailCall(definition: NodeDefinition): ExpectedCall {
  const settingsOf = (testContext: TestContext): Record<string, unknown> => resolveSettings(definition.settings ?? {}, testContext.context) as Record<string, unknown>;
  return {
    answer: { message_id: "sample-message" },
    payloadOf: settingsOf,
    outputOf: (testContext) => {
      const { to, subject } = settingsOf(testContext);
      return { sent: true, to, subject, message_id: "sample-message" };
    },
  };
}

// connectorDefinitionOf names the connector an email.send block sends with; any other definition names its own.
function connectorDefinitionOf(definition: NodeDefinition): NodeDefinition {
  if (definition.block !== "email.send") {
    return definition;
  }
  return { ...definition, connector: definition.connector ?? "gmail", operation: definition.operation ?? "send", effects: "external_write" };
}

// describeActionNode registers every test of one action node.
export function describeActionNode(plan: NodeTestPlan, nodeModule: NodeModule, schemas: Record<string, Record<string, unknown>>): void {
  const definition = connectorDefinitionOf(nodeModule.definition);
  const outputSchema = definition.output_schema === undefined ? undefined : schemas[definition.output_schema];
  describeUnsupportedActionAsserts(plan);
  if (definition.block !== undefined && definition.block !== "email.send") {
    describeActionBlockNode(plan, nodeModule, outputSchema);
    return;
  }
  // S34 always compiles uses into connector and operation, so a definition without them is broken: fail closed.
  if (definition.connector === undefined || definition.operation === undefined) {
    const message = `action node ${definition.id} has no connector or operation`;
    test(message, () => {
      assert.fail(message);
    });
    return;
  }
  const expectedCall = definition.block === "email.send" ? emailCall(definition) : connectorCall(outputSchema);
  describeContract(plan, definition, nodeModule, outputSchema, expectedCall);
  for (const failure of failureNames) {
    test(`error path: ${failure}`, async () => {
      await checkErrorPath(definition, nodeModule, expectedCall, failure);
    });
  }
  describeRecordings(plan, definition, nodeModule);
  if (isWrite(definition)) {
    describeIdempotency(definition, nodeModule);
  }
}

// describeUnsupportedActionAsserts adds one failing test per assert outside the grammar (R08).
function describeUnsupportedActionAsserts(plan: NodeTestPlan): void {
  for (const message of unsupportedAssertMessages(plan.asserts)) {
    test(`assert: ${message}`, () => {
      assert.fail(message);
    });
  }
}

// newFixtureClient returns a fixture client of the node's connector answering these calls.
function newFixtureClient(definition: NodeDefinition, calls: ConnectorFixture[]): FixtureConnectorClient {
  return createFixtureConnectorClient({ schema_version: 1, connector: definition.connector ?? "", calls });
}

// callsOf counts the calls a client received for the node's operation.
function callsOf(client: FixtureConnectorClient, definition: NodeDefinition): number {
  return client.calls.filter((call) => call.operation === definition.operation).length;
}

// describeContract checks the request and response of one good call (R10).
function describeContract(plan: NodeTestPlan, definition: NodeDefinition, nodeModule: NodeModule, outputSchema: Record<string, unknown> | undefined, expectedCall: ExpectedCall): void {
  test(`contract: ${definition.operation} request and response`, async () => {
    const client = newFixtureClient(definition, [{ operation: definition.operation ?? "", result: expectedCall.answer, repeat: true }]);
    const testContext = createTestContext(definition, { mode: "live", connector: client });

    const output = await nodeModule.run(testContext.context, testContext.inputs);

    assert.equal(client.calls.length, 1, `expected one call, got ${client.calls.length}`);
    assert.equal(client.calls[0].operation, definition.operation);
    assert.deepEqual(output, expectedCall.outputOf(testContext), "the node output must come from the connector's answer");
    if (outputSchema !== undefined) {
      assert.deepEqual(validateAgainstSchema(output, outputSchema, definition.block !== undefined), [], `the output must match ${definition.output_schema}`);
    }
    if (isWrite(definition)) {
      assert.deepEqual(client.calls[0].input, expectedCall.payloadOf(testContext), "a write sends its resolved values as the payload");
      assert.match(client.calls[0].idempotencyKey ?? "", hexKeyPattern, "a write sends a 64-character lowercase hex idempotency key");
    }
    if (definition.block !== undefined) {
      expectAssertsHold(supportedAsserts(plan), output, "the step's test run");
    }
  });
}

// checkErrorPath injects one failure before a success and compares the run with the §4.7 table (R11).
async function checkErrorPath(definition: NodeDefinition, nodeModule: NodeModule, expectedCall: ExpectedCall, failure: FailureName): Promise<void> {
  const expected = expectedErrorPathOutcome(definition, failure);
  const client = newFixtureClient(definition, [failureFixture(definition.operation ?? "", failure), { operation: definition.operation ?? "", result: expectedCall.answer }]);
  const testContext = createTestContext(definition, { mode: "live", connector: client });

  const outcome = await runAndCapture(() => nodeModule.run(testContext.context, testContext.inputs));

  expectOutcome(expected, outcome, failure, expectedCall.outputOf(testContext));
  assert.equal(callsOf(client, definition), expected.calls, `error path ${failure}: expected ${expected.calls} connector call(s), got ${callsOf(client, definition)}`);
  const advance = testContext.clock.now().getTime() - new Date(testStartInstant).getTime();
  assert.ok(advance >= expected.minimumAdvanceMilliseconds, `error path ${failure}: expected the clock to wait at least ${expected.minimumAdvanceMilliseconds} ms (Retry-After), it waited ${advance} ms`);
}

// expectOutcome fails when the run resolved but had to reject (a silent skip), or rejected with the wrong error.
function expectOutcome(expected: ExpectedOutcome, outcome: RunOutcome, failure: FailureName, expectedOutput: unknown): void {
  if (expected.resolves) {
    assert.ok(outcome.resolved, `error path ${failure}: expected the retry to succeed, got ${describeError(outcome.error)}`);
    assert.deepEqual(outcome.value, expectedOutput, `error path ${failure}: expected the success fixture's answer`);
    return;
  }
  if (outcome.resolved) {
    assert.fail(`error path ${failure}: expected a rejection (${expected.errorName}), but the node resolved with ${JSON.stringify(outcome.value)}`);
  }
  const error = outcome.error as { name?: string; status?: number; reason?: string };
  assert.equal(error.name, expected.errorName, `error path ${failure}: expected ${expected.errorName}, got ${describeError(outcome.error)}`);
  if (expected.status !== undefined) {
    assert.equal(error.status, expected.status, `error path ${failure}: expected status ${expected.status}`);
  }
  if (expected.idempotencyReason !== undefined) {
    assert.equal(error.reason, expected.idempotencyReason, `error path ${failure}: expected reason ${expected.idempotencyReason}`);
  }
  if (expected.lastErrorName !== undefined) {
    expectLastError(expected, outcome.error, failure);
  }
}

// expectLastError checks the error a RetryExhaustedError gave up on: its class and, for a ConnectorError, its status.
function expectLastError(expected: ExpectedOutcome, error: unknown, failure: FailureName): void {
  const lastError = (error as { lastError?: { name?: string; status?: number } }).lastError;
  assert.equal(lastError?.name, expected.lastErrorName, `error path ${failure}: expected the retry to give up on ${expected.lastErrorName}, got ${describeError(lastError)}`);
  if (expected.lastErrorStatus !== undefined) {
    assert.equal(lastError?.status, expected.lastErrorStatus, `error path ${failure}: expected the retry to give up on status ${expected.lastErrorStatus}`);
  }
}

// supportedAsserts are the asserts a test can check.
function supportedAsserts(plan: NodeTestPlan): NodeTestPlan["asserts"] {
  return plan.asserts.filter((planAssert) => planAssert.problem === "");
}

// describeRecordings runs the node once per recorded fixture and checks the asserts on the output (R08).
// Asserts without any recording fail: there is no output to check them on (E27). The output of a block does not come
// from the connector, so its contract test checks the asserts.
function describeRecordings(plan: NodeTestPlan, definition: NodeDefinition, nodeModule: NodeModule): void {
  const checkedAsserts = supportedAsserts(plan);
  if (checkedAsserts.length > 0 && plan.fixtures.length === 0 && definition.block === undefined) {
    test("asserts: need a recorded fixture", () => {
      assert.fail(checkedAsserts.map((planAssert) => `assert needs a recorded fixture: ${planAssert.text}`).join("; "));
    });
  }
  for (const fixture of plan.fixtures) {
    test(`recording: ${fixture.name}`, async () => {
      const client = loadRecording(fixture);
      const testContext = createTestContext(definition, { mode: "live", connector: client });

      const output = await nodeModule.run(testContext.context, testContext.inputs);

      expectAssertsHold(checkedAsserts, output, fixture.path);
    });
  }
}

// loadRecording reads an S27 ConnectorFixtureFile and builds its client, naming the path in every failure.
function loadRecording(fixture: PlanFixture): FixtureConnectorClient {
  if (fixture.problem !== "") {
    throw new Error(fixture.problem);
  }
  const parsed = readJsonFixture(testProjectDirectory, fixture.path);
  try {
    return createFixtureConnectorClient(parsed as ConnectorFixtureFile);
  } catch (error) {
    throw new Error(`fixture ${fixture.path} is not a connector recording: ${describeError(error)}`);
  }
}

// ledgerEntriesOf reads the simulation ledger of the test run and keeps the node's entries.
function ledgerEntriesOf(stateDirectory: string, nodeId: string): LedgerEntry[] {
  return readLedger(simulationLedgerPath(stateDirectory, testRunId)).filter((entry) => entry.node_id === nodeId);
}

// describeIdempotency adds the two write tests: two runs give one effect, and a fault after the effect never
// posts twice (unsafe) or replays under the same key (safe) (R12, R13).
function describeIdempotency(definition: NodeDefinition, nodeModule: NodeModule): void {
  test("idempotency: two runs, one effect", async () => {
    const first = createTestContext(definition, { mode: "simulate" });
    await nodeModule.run(first.context, first.inputs);
    const second = createTestContext(definition, { mode: "simulate", stateDirectory: first.stateDirectory });
    await nodeModule.run(second.context, second.inputs);

    const entries = ledgerEntriesOf(first.stateDirectory, definition.id);

    assert.equal(entries.length, 1, `two runs with the same inputs and run id must write one ledger entry, got ${entries.length}`);
  });

  test("idempotency: fault after effect", async () => {
    const stateDirectory = createTemporaryStateDirectory();
    const clock = new VirtualClock(new Date(testStartInstant));
    const effectGate = new FaultAfterEffectGate({ mode: "simulate", now: () => clock.now(), ledgerPath: simulationLedgerPath(stateDirectory, testRunId) });
    const options = { mode: "simulate" as const, stateDirectory, clock, effectGate };
    const first = createTestContext(definition, options);
    await runAndCapture(() => nodeModule.run(first.context, first.inputs));
    const second = createTestContext(definition, options);
    const secondOutcome = await runAndCapture(() => nodeModule.run(second.context, second.inputs));

    const entries = ledgerEntriesOf(stateDirectory, definition.id);

    if (definition.replay === "unsafe") {
      assert.equal(entries.length, 1, `an unsafe write must reach the ledger once after a fault, got ${entries.length}`);
      const error = secondOutcome.error as { name?: string; reason?: string } | undefined;
      assert.ok(!secondOutcome.resolved && error?.name === "IdempotencyError" && error.reason === "unresolved",
        `the run after the fault must stop with IdempotencyError unresolved, got ${secondOutcome.resolved ? "a result" : describeError(secondOutcome.error)}`);
      return;
    }
    assert.ok(entries.length >= 1, "the write must reach the ledger");
    assert.ok(entries.every((entry) => isDeepStrictEqual(entry.idempotency_key, entries[0].idempotency_key)), "a safe replay must reuse the same idempotency key");
  });
}
