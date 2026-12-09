// Tests of the wrappers that put the fault injector around the runtime objects (spec S35 §4.7, R19, R20, R32).
import { test } from "node:test";
import assert from "node:assert/strict";

import { VirtualClock } from "../clock.ts";
import type { ConnectorClient } from "../connector_client.ts";
import type { EffectGate, EffectRequest, EffectResult } from "../effect_gate.ts";
import { ConnectorError } from "../errors.ts";
import type { IdempotencyStore } from "../idempotency_store.ts";
import { createFixtureLlmClient } from "../llm_client.ts";
import type { LlmClient, LlmResponse } from "../llm_client.ts";
import { createFaultInjector } from "./fault_injector.ts";
import type { CallSite, FaultInjector } from "./fault_injector.ts";
import type { FaultRule } from "./fault_plan.ts";
import {
  createFaultingConnectorClient,
  createFaultingEffectGate,
  createFaultingLlmClient,
  createKillAwareIdempotencyStore,
  wrapRuntimeForFaults,
} from "./faulting_clients.ts";
import { SimulatedKillError } from "./simulation_errors.ts";
import type { SimulationRuntime } from "./simulation_types.ts";

const faultingRunId = "run-20261130T090000-5f0c3e";

// faultingSiteText writes a call site as "connector/operation".
function faultingSiteText(site: CallSite): string {
  return `${site.connector}/${site.operation}`;
}

// FaultingRecordingInjector is a fake injector that logs every hook into a shared order list and can be killed by hand.
class FaultingRecordingInjector implements FaultInjector {
  readonly order: string[];
  killed: boolean;

  constructor(order: string[]) {
    this.order = order;
    this.killed = false;
  }

  beforeCall(site: CallSite): void {
    this.order.push(`before:${faultingSiteText(site)}`);
    this.requireAlive();
  }

  afterCall(site: CallSite): void {
    this.order.push(`after:${faultingSiteText(site)}`);
  }

  requireAlive(): void {
    if (this.killed) {
      throw new SimulatedKillError(1, 1, 1);
    }
  }

  isKilled(): boolean {
    return this.killed;
  }
}

// faultingRealInjector builds a real injector for fire 1, attempt 1 with the given rules.
function faultingRealInjector(rules: FaultRule[]): FaultInjector {
  return createFaultInjector({
    plan: { faults: rules, approvals: {} },
    seed: 42,
    fire: 1,
    attempt: 1,
    clock: new VirtualClock(new Date("2026-11-30T09:00:00.000Z")),
    record: () => {},
  });
}

// faultingEffectRequest is one write through the gate.
function faultingEffectRequest(): EffectRequest {
  return {
    run_id: faultingRunId,
    node_id: "publish",
    connector: "x",
    operation: "posts.create",
    effects: "external_write",
    payload: { text: "week 49 digest" },
    idempotency_key: "post-1",
  };
}

// faultingFakeGate is an in-memory gate in simulate mode that logs "inner" into the order list, or fails when told to.
function faultingFakeGate(order: string[], failure?: Error): EffectGate {
  const fakeGate = {
    mode: "simulate",
    perform: async (request: EffectRequest): Promise<EffectResult> => {
      order.push("inner");
      if (failure !== undefined) {
        throw failure;
      }
      return { mode: "simulate", status: "captured", result: { simulated: true, key: request.idempotency_key }, ledger_entry: undefined };
    },
  };
  return fakeGate as unknown as EffectGate;
}

// faultingFakeConnector is a connector named sheets that logs "inner" into the order list.
function faultingFakeConnector(order: string[]): ConnectorClient & { closed: boolean } {
  const fakeConnector = {
    name: "sheets",
    closed: false,
    call: async (operation: string): Promise<unknown> => {
      order.push("inner");
      return { operation, rows: [{ id: "r1" }] };
    },
    close: async (): Promise<void> => {
      fakeConnector.closed = true;
    },
  };
  return fakeConnector;
}

// FaultingFakeStore is an in-memory idempotency store that logs every method it receives.
class FaultingFakeStore {
  readonly received: string[] = [];

  lookup(key: string): { state: string; record: undefined } {
    this.received.push(`lookup:${key}`);
    return { state: "absent", record: undefined };
  }

  begin(key: string): void {
    this.received.push(`begin:${key}`);
  }

  commit(key: string): void {
    this.received.push(`commit:${key}`);
  }

  async performOnce(request: { key: string }, effect: () => Promise<unknown>): Promise<unknown> {
    this.received.push(`performOnce:${request.key}`);
    return { status: "performed", outcome: await effect() };
  }
}

// faultingLlmResponse is one recorded model answer.
function faultingLlmResponse(): LlmResponse {
  return { text: "digest text", json: undefined, model: "claude-opus-5-5", stopReason: "end_turn", inputTokens: 10, outputTokens: 5 };
}

// T16 · R20: after a kill, begin, commit and performOnce never reach the inner store; lookup still does.
test("the kill-aware store refuses begin commit and performOnce after a kill", async () => {
  const order: string[] = [];
  const injector = new FaultingRecordingInjector(order);
  const innerStore = new FaultingFakeStore();
  const store = createKillAwareIdempotencyStore(innerStore as unknown as IdempotencyStore, injector);
  const context = { run_id: faultingRunId, node_id: "publish" };
  store.begin("before-kill", context);
  let effectRuns = 0;

  injector.killed = true;
  const lookupResult = store.lookup("post-1");

  assert.deepEqual(lookupResult, { state: "absent", record: undefined });
  assert.throws(() => store.begin("post-1", context), (error: unknown) => error instanceof SimulatedKillError);
  assert.throws(() => store.commit("post-1", { id: 1 }), (error: unknown) => error instanceof SimulatedKillError);
  await assert.rejects(
    store.performOnce({ key: "post-1", replay: "safe", run_id: faultingRunId, node_id: "publish" }, async () => {
      effectRuns += 1;
      return "posted";
    }),
    (error: unknown) => error instanceof SimulatedKillError,
  );
  assert.equal(effectRuns, 0);
  assert.deepEqual(innerStore.received, ["begin:before-kill", "lookup:post-1"]);
});

// T17 · R32: every LLM call is the site anthropic/messages.create; a matching rule fails it, else the inner answer comes back.
test("the faulting LLM client injects faults on anthropic messages.create", async () => {
  const order: string[] = [];
  const recordingInjector = new FaultingRecordingInjector(order);
  const innerWithoutFault = createFixtureLlmClient([faultingLlmResponse()]);
  const innerWithFault = createFixtureLlmClient([faultingLlmResponse()]);
  const passingClient: LlmClient = createFaultingLlmClient(innerWithoutFault, recordingInjector);
  const faultingClient: LlmClient = createFaultingLlmClient(innerWithFault, faultingRealInjector([{ kind: "429", probability: 1, connector: "anthropic" }]));

  const answer = await passingClient.complete({ prompt: "Summarise", maxTokens: 100 });

  assert.deepEqual(answer, faultingLlmResponse());
  assert.deepEqual(order, ["before:anthropic/messages.create", "after:anthropic/messages.create"]);
  await assert.rejects(faultingClient.complete({ prompt: "Summarise", maxTokens: 100 }), (error: unknown) => {
    assert.ok(error instanceof ConnectorError);
    assert.equal(error.status, 429);
    assert.equal(error.connector, "anthropic");
    assert.equal(error.operation, "messages.create");
    return true;
  });
  assert.equal(innerWithFault.requests.length, 0);
});

// T18 · R19, R20: gate and connector run before → inner → after, a 429 never reaches the inner object, and mode stays simulate.
test("the faulting gate and connector call the inner object between before and after", async () => {
  const gateOrder: string[] = [];
  const connectorOrder: string[] = [];
  const blockedOrder: string[] = [];
  const gate = createFaultingEffectGate(faultingFakeGate(gateOrder), new FaultingRecordingInjector(gateOrder));
  const innerConnector = faultingFakeConnector(connectorOrder);
  const connector = createFaultingConnectorClient(innerConnector, new FaultingRecordingInjector(connectorOrder));
  const always429 = faultingRealInjector([{ kind: "429", probability: 1 }]);
  const blockedGate = createFaultingEffectGate(faultingFakeGate(blockedOrder), always429);
  const blockedConnector = createFaultingConnectorClient(faultingFakeConnector(blockedOrder), always429);

  const gateResult = await gate.perform(faultingEffectRequest());
  const connectorResult = await connector.call("rows.read", {});
  await connector.close();

  assert.equal(gate.mode, "simulate");
  assert.deepEqual(gateResult.result, { simulated: true, key: "post-1" });
  assert.deepEqual(gateOrder, ["before:x/posts.create", "inner", "after:x/posts.create"]);
  assert.deepEqual(connectorResult, { operation: "rows.read", rows: [{ id: "r1" }] });
  assert.deepEqual(connectorOrder, ["before:sheets/rows.read", "inner", "after:sheets/rows.read"]);
  assert.equal(connector.name, "sheets");
  assert.equal(innerConnector.closed, true);
  await assert.rejects(blockedGate.perform(faultingEffectRequest()), (error: unknown) => error instanceof ConnectorError && error.status === 429);
  await assert.rejects(blockedConnector.call("rows.read", {}), (error: unknown) => error instanceof ConnectorError && error.status === 429);
  assert.deepEqual(blockedOrder, []);
});

// T18 (continued) · R19, R20: wrapRuntimeForFaults wraps every object and keeps the trace file.
test("wrapRuntimeForFaults routes every runtime object through the injector", async () => {
  const order: string[] = [];
  const injector = new FaultingRecordingInjector(order);
  const innerStore = new FaultingFakeStore();
  const runtime: SimulationRuntime = {
    effectGate: faultingFakeGate(order),
    idempotencyStore: innerStore as unknown as IdempotencyStore,
    connectorClient: faultingFakeConnector(order),
    llm: createFixtureLlmClient([faultingLlmResponse()]),
    traceFile: "/tmp/forge-sim/trace.jsonl",
  };

  const wrapped = wrapRuntimeForFaults(runtime, injector);
  await wrapped.connectorClient.call("rows.read", {});
  await wrapped.llm.complete({ prompt: "Summarise", maxTokens: 100 });
  await wrapped.effectGate.perform(faultingEffectRequest());
  injector.killed = true;

  assert.equal(wrapped.traceFile, "/tmp/forge-sim/trace.jsonl");
  assert.equal(wrapped.effectGate.mode, "simulate");
  assert.deepEqual(order, [
    "before:sheets/rows.read",
    "inner",
    "after:sheets/rows.read",
    "before:anthropic/messages.create",
    "after:anthropic/messages.create",
    "before:x/posts.create",
    "inner",
    "after:x/posts.create",
  ]);
  assert.throws(() => wrapped.idempotencyStore.begin("post-1", { run_id: faultingRunId, node_id: "publish" }), (error: unknown) => error instanceof SimulatedKillError);
  assert.deepEqual(innerStore.received, []);
});

// T52 · R19 · E20: when the inner call fails, its error comes back unchanged, afterCall is skipped and the kill does not land.
test("a failed inner call skips afterCall and the kill", async () => {
  const recordingOrder: string[] = [];
  const diskFull = new Error("disk full");
  const recordingGate = createFaultingEffectGate(faultingFakeGate(recordingOrder, diskFull), new FaultingRecordingInjector(recordingOrder));
  const killInjector = faultingRealInjector([{ kind: "kill", fire: 1, call: 1 }]);
  const killGate = createFaultingEffectGate(faultingFakeGate([], new Error("refused")), killInjector);

  await assert.rejects(recordingGate.perform(faultingEffectRequest()), (error: unknown) => error === diskFull);
  await assert.rejects(killGate.perform(faultingEffectRequest()), (error: unknown) => error instanceof Error && error.message === "refused");

  assert.deepEqual(recordingOrder, ["before:x/posts.create", "inner"]);
  assert.equal(killInjector.isKilled(), false);
});
