// workflow_fixture.ts builds small hand-made workflows and run options for the harness tests of a generated
// project (spec S34 T37–T41, T45, T46). It is copied into every compiled project as tests/forge/fixtures/.

import { join } from "node:path";

import { VirtualClock } from "../../../src/runtime/clock.ts";
import type { ConnectorClient } from "../../../src/runtime/connector_client.ts";
import { EffectGate } from "../../../src/runtime/effect_gate.ts";
import { IdempotencyStore } from "../../../src/runtime/idempotency_store.ts";
import { createFixtureLlmClient } from "../../../src/runtime/llm_client.ts";
import type { RetryPolicy } from "../../../src/runtime/retry.ts";
import { runTracePath } from "../../../src/runtime/tracing.ts";
import type { ConnectorRegistry, NodeContext, NodeContextOptions, NodeDefinition, NodeKind } from "../../../src/forge/node_context.ts";
import type { WorkflowModule } from "../../../src/forge/run_workflow.ts";

// The run, hash, version and start time every fixture uses.
export const fixtureRunId = "run-20261209T090000-0a1b2c";
export const fixtureOtherRunId = "run-20261209T100000-0a1b2d";
export const fixtureSpecHash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";
export const fixtureVersion = "spec-0123456789ab";
export const fixtureStart = new Date(Date.UTC(2026, 11, 9, 9, 0, 0));

// fixtureRetryPolicy returns the policy of a node without retry (S34 R19), with any fields replaced.
export function fixtureRetryPolicy(overrides: Partial<RetryPolicy> = {}): RetryPolicy {
  return {
    retryOn: ["429", "5xx", "timeout"],
    maxRetries: 0,
    backoff: "exponential",
    respectRetryAfter: false,
    baseDelayMilliseconds: 1000,
    maxDelayMilliseconds: 60000,
    maxRetryAfterSeconds: 300,
    seed: 0,
    ...overrides,
  };
}

// fixtureDefinition returns a node definition with the defaults of §4.6 (effects none, replay unsafe, no retry).
export function fixtureDefinition(id: string, kind: NodeKind, overrides: Partial<NodeDefinition> = {}): NodeDefinition {
  return { id, kind, effects: "none", inputs: {}, replay: "unsafe", retry: fixtureRetryPolicy(), ...overrides };
}

// FixtureRun is the run function of one node in a fixture workflow.
export type FixtureRun = (context: NodeContext, inputs: Record<string, unknown>) => Promise<unknown>;

// FixtureNode is one node of a fixture workflow.
export interface FixtureNode {
  definition: NodeDefinition;
  run: FixtureRun;
}

// fixtureWorkflow builds a WorkflowModule; the order is the node order unless one is given.
export function fixtureWorkflow(nodes: FixtureNode[], edges: [string, string][], order?: string[]): WorkflowModule {
  const table: Record<string, FixtureNode> = {};
  const nodeOrder: string[] = [];
  for (const node of nodes) {
    table[node.definition.id] = node;
    nodeOrder.push(node.definition.id);
  }
  return {
    specHash: fixtureSpecHash,
    version: fixtureVersion,
    trigger: { type: "schedule", cron: "0 9 * * 1-5", time_zone: "Europe/London" },
    order: order ?? nodeOrder,
    edges,
    nodes: table,
  } as WorkflowModule;
}

// fixtureRegistry returns a ConnectorRegistry that hands out the given clients by name.
export function fixtureRegistry(clients: ConnectorClient[]): ConnectorRegistry {
  return {
    get: async (name: string): Promise<ConnectorClient> => {
      for (const client of clients) {
        if (client.name === name) {
          return client;
        }
      }
      throw new Error(`the fixture has no connector ${name}`);
    },
  };
}

// fixtureContextOptions returns simulate-mode options on a virtual clock, with every file under stateDirectory.
// Spans go to runs/<run id>/trace.jsonl, which is both the live path (§4.9) and the traceFile option.
export function fixtureContextOptions(stateDirectory: string, overrides: Partial<NodeContextOptions> = {}): NodeContextOptions {
  const clock = overrides.clock ?? new VirtualClock(fixtureStart);
  const now = (): Date => clock.now();
  return {
    runId: fixtureRunId,
    mode: "simulate",
    clock,
    stateDirectory,
    projectDirectory: stateDirectory,
    version: fixtureVersion,
    llm: createFixtureLlmClient([]),
    connectors: fixtureRegistry([]),
    effectGate: new EffectGate({ mode: "simulate", now, ledgerPath: join(stateDirectory, "ledger.jsonl") }),
    idempotencyStore: new IdempotencyStore(join(stateDirectory, "idempotency.jsonl"), now),
    seedBase: fixtureRunId,
    traceFile: runTracePath(stateDirectory, overrides.runId ?? fixtureRunId),
    ...overrides,
  };
}
