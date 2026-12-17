// Wrappers that put the fault injector around the runtime objects a workflow gets (spec S35 §4.7, D06).
// Each wrapper has the same methods as the object it wraps, so the workflow cannot tell them apart.
// A call-making method runs injector.beforeCall, then the real method, then injector.afterCall.
// If the real method throws, its error goes back unchanged and afterCall is skipped (a pending kill is dropped).
import type { ConnectorCallOptions, ConnectorClient } from "../connector_client.ts";
import type { EffectGate, EffectRequest, EffectResult } from "../effect_gate.ts";
import type { IdempotencyContext, IdempotencyLookup, IdempotencyStore, PerformOnceRequest, PerformOnceResult } from "../idempotency_store.ts";
import { anthropicConnectorName, anthropicOperationName } from "../llm_client.ts";
import type { LlmClient, LlmRequest, LlmResponse } from "../llm_client.ts";
import type { CallSite, FaultInjector } from "./fault_injector.ts";
import type { SimulationRuntime } from "./simulation_types.ts";

// llmCallSite is the call site of every LLM call (R32).
const llmCallSite: CallSite = { connector: anthropicConnectorName, operation: anthropicOperationName };

/** Returns the runtime with every object wrapped for faults; the trace file stays the same. */
export function wrapRuntimeForFaults(runtime: SimulationRuntime, injector: FaultInjector): SimulationRuntime {
  // The store learns which keys belong to unsafe writes, and the gate reads it when the write is sent.
  const unsafeWriteKeys = new Set<string>();
  return {
    effectGate: createFaultingEffectGate(runtime.effectGate, injector, unsafeWriteKeys),
    idempotencyStore: createKillAwareIdempotencyStore(runtime.idempotencyStore, injector, unsafeWriteKeys),
    connectorClient: createFaultingConnectorClient(runtime.connectorClient, injector),
    llm: createFaultingLlmClient(runtime.llm, injector),
    traceFile: runtime.traceFile,
  };
}

/** Wraps an LLM client: every complete() is the call site anthropic / messages.create. */
export function createFaultingLlmClient(llm: LlmClient, injector: FaultInjector): LlmClient {
  return {
    async complete(request: LlmRequest): Promise<LlmResponse> {
      injector.beforeCall(llmCallSite);
      const response = await llm.complete(request);
      injector.afterCall(llmCallSite);
      return response;
    },
  };
}

/** Wraps a connector client: every call() is the call site <client name> / <operation>; close() passes through. */
export function createFaultingConnectorClient(client: ConnectorClient, injector: FaultInjector): ConnectorClient {
  return {
    name: client.name,
    async call(operation: string, input: unknown, options?: ConnectorCallOptions): Promise<unknown> {
      const site: CallSite = { connector: client.name, operation };
      injector.beforeCall(site);
      const result = await client.call(operation, input, options);
      injector.afterCall(site);
      return result;
    },
    async close(): Promise<void> {
      await client.close();
    },
  };
}

/** Wraps an effect gate: every perform() is the call site of its request; the mode stays the gate's. A write whose key
 * is in unsafeWriteKeys is marked, because a restarted fire refuses to send it again. */
export function createFaultingEffectGate(gate: EffectGate, injector: FaultInjector, unsafeWriteKeys: Set<string> = new Set()): EffectGate {
  const faultingGate = {
    mode: gate.mode,
    async perform(request: EffectRequest): Promise<EffectResult> {
      const site: CallSite = { connector: request.connector, operation: request.operation };
      if (unsafeWriteKeys.has(request.idempotency_key)) {
        site.unsafeWriteKey = request.idempotency_key;
      }
      injector.beforeCall(site);
      const result = await gate.perform(request);
      injector.afterCall(site);
      return result;
    },
  };
  // The gate is a class with private fields, so the plain wrapper object is cast to its type (EC40: no type checker runs).
  return faultingGate as unknown as EffectGate;
}

/** Wraps an idempotency store: begin, commit and performOnce throw SimulatedKillError after a kill; lookup passes
 * through. performOnce adds the key of a write with replay "unsafe" to unsafeWriteKeys. */
export function createKillAwareIdempotencyStore(store: IdempotencyStore, injector: FaultInjector, unsafeWriteKeys: Set<string> = new Set()): IdempotencyStore {
  const killAwareStore = {
    lookup(key: string): IdempotencyLookup {
      return store.lookup(key);
    },
    begin(key: string, context: IdempotencyContext): void {
      injector.requireAlive();
      store.begin(key, context);
    },
    commit(key: string, outcome: unknown): void {
      injector.requireAlive();
      store.commit(key, outcome);
    },
    async performOnce(request: PerformOnceRequest, effect: () => Promise<unknown>): Promise<PerformOnceResult> {
      injector.requireAlive();
      if (request.replay === "unsafe") {
        unsafeWriteKeys.add(request.key);
      }
      return store.performOnce(request, effect);
    },
  };
  // The store is a class with private fields, so the plain wrapper object is cast to its type (EC40: no type checker runs).
  return killAwareStore as unknown as IdempotencyStore;
}
