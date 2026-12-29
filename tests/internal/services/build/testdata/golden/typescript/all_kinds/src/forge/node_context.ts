// node_context.ts describes one node of a generated workflow and everything a node may use while it runs
// (spec S34 §4.6). Go writes each node's NodeDefinition as JSON; the logic that reads it lives in run_node.ts.

import type { Clock } from "../runtime/clock.ts";
import type { ConnectorClient } from "../runtime/connector_client.ts";
import type { EffectGate } from "../runtime/effect_gate.ts";
import type { IdempotencyStore, ReplayPolicy } from "../runtime/idempotency_store.ts";
import type { LlmClient, RuntimeMode } from "../runtime/llm_client.ts";
import type { RetryPolicy } from "../runtime/retry.ts";
import type { ApprovalDecision, ApprovalQuestion, NodeFailure } from "../runtime/sim/simulation_types.ts";
import type { TriggerSchedule } from "../runtime/trigger_window.ts";

// NodeKind is one of the 11 node kinds of a workflow spec.
export type NodeKind = "trigger" | "action" | "llm" | "agent" | "transform" | "check" | "branch" | "map" | "wait" | "human" | "store";

// InputBinding names the node whose output feeds an input, and optionally one field of that output.
export interface InputBinding {
  node: string;
  field?: string;
  // optional is a binding that ends in "?": it gives null when the output has no such field.
  optional?: boolean;
}

// KeyPart is one part of an idempotency key: an earlier node's output (or one field of it), or the run id.
export type KeyPart = InputBinding | { run_id: true } | { literal: string };

// NodeDefinition is the canonical JSON Go writes into every node.ts.
export interface NodeDefinition {
  id: string;
  kind: NodeKind;
  block?: string;
  settings?: unknown;
  effects: "none" | "read" | "write" | "external_write";
  connector?: string;
  operation?: string;
  inputs: Record<string, InputBinding>;
  idempotency_key?: KeyPart[];
  replay: ReplayPolicy;
  retry: RetryPolicy;
  timeout_ms?: number;
  model?: string;
  prompt_file?: string;
  output_schema?: string;
  human?: { channel: string; timeout_ms: number; when?: string; message?: string };
  tools?: string[];
  step_cap?: number;
  on_fail?: string;
  rules?: string[];
  covers?: string[];
  data_egress?: string[];
}

// ConnectorRegistry hands out connector clients by name. A missing one is WorkflowError connector_not_configured.
export interface ConnectorRegistry {
  get(name: string): Promise<ConnectorClient>;
}

// NodeContext is everything one node may use while it runs.
export interface NodeContext {
  readonly runId: string;
  readonly nodeId: string;
  readonly mode: RuntimeMode;
  readonly clock: Clock;
  readonly stateDirectory: string;
  readonly projectDirectory: string;
  // liveFiles is true only for the real run-once path: only then file.write writes its real path.
  readonly liveFiles?: boolean;
  readonly version: string;
  readonly llm: LlmClient;
  readonly connectors: ConnectorRegistry;
  readonly effectGate: EffectGate;
  readonly idempotencyStore: IdempotencyStore;
  readonly outputs: Map<string, unknown>;
  readonly seedBase: string;
  readonly traceFile: string;
  // Set only in simulate mode (S35): a human node asks this instead of the approvals file.
  readonly decideApproval?: (question: ApprovalQuestion) => Promise<ApprovalDecision>;
  // The fields below are what the run knows about a step; a test that runs one step alone leaves them out.
  readonly surroundings: StepSurroundings;
  // secrets names environment variables whose values are hidden in failure and agent records.
  readonly secrets?: string[];
  // fetchText and resolveHost are the network seam used by proof runs and by tests.
  readonly fetchText?: (url: string, options: { timeoutSeconds: number; maxBytes: number; method?: string; headers?: Record<string, string> }) => Promise<any>;
  readonly resolveHost?: (hostname: string) => Promise<string[]> | string[];
  // Set only in a simulation: reads of the same address happen once for all virtual runs.
  readonly readOnce?: <T>(key: string, read: () => Promise<T>) => Promise<T>;
}

// StepSurroundings is what a step needs to know about its run and about the steps around it.
export interface StepSurroundings {
  // trigger and firedAt are for the trigger step: the schedule, and when the run first started.
  trigger?: TriggerSchedule;
  firedAt?: Date;
  // nextWrites is for a human step: the external writes that run because of its approval.
  nextWrites?: NodeDefinition[];
  // approvers is for an external write: the human steps whose approval covers it.
  approvers?: NodeDefinition[];
}

// NodeContextOptions are the parts of a NodeContext that are the same for every node of one run.
export interface NodeContextOptions {
  runId: string;
  mode: RuntimeMode;
  clock: Clock;
  stateDirectory: string;
  projectDirectory: string;
  // Set to true only by the real run-once path; every other run keeps file.write in the sandbox.
  liveFiles?: boolean;
  version: string;
  llm: LlmClient;
  connectors: ConnectorRegistry;
  effectGate: EffectGate;
  idempotencyStore: IdempotencyStore;
  seedBase: string;
  traceFile: string;
  decideApproval?: (question: ApprovalQuestion) => Promise<ApprovalDecision>;
  // Set only by simulation_adapter.ts: a node error that is not a WorkflowError is thrown again after the
  // run record is written, so S35 can tell retry_exhausted and unresolved from workflow_failed.
  rethrowRuntimeErrors?: boolean;
  // Set only by simulation_adapter.ts: told which node runs next, so a simulation can tie a fault to its step.
  reportNodeStart?: (nodeId: string) => void;
  // Set only by simulation_adapter.ts: told which node failed and why, so a simulation can name the step.
  reportNodeFailure?: (failure: NodeFailure) => void;
  // secrets names the workflow's environment variables whose values are hidden in records.
  secrets?: string[];
  fetchText?: (url: string, options: { timeoutSeconds: number; maxBytes: number; method?: string; headers?: Record<string, string> }) => Promise<any>;
  resolveHost?: (hostname: string) => Promise<string[]> | string[];
  // Set only by simulation_adapter.ts: reads of the same address happen once for all virtual runs.
  readOnce?: <T>(key: string, read: () => Promise<T>) => Promise<T>;
}

// createNodeContext builds the context of one node from the run's options.
export function createNodeContext(options: NodeContextOptions, nodeId: string, outputs: Map<string, unknown>, surroundings: StepSurroundings = {}): NodeContext {
  return {
    runId: options.runId,
    nodeId,
    mode: options.mode,
    clock: options.clock,
    stateDirectory: options.stateDirectory,
    projectDirectory: options.projectDirectory,
    liveFiles: options.liveFiles === true,
    version: options.version,
    llm: options.llm,
    connectors: options.connectors,
    effectGate: options.effectGate,
    idempotencyStore: options.idempotencyStore,
    outputs,
    seedBase: options.seedBase,
    traceFile: options.traceFile,
    decideApproval: options.decideApproval,
    surroundings,
    secrets: options.secrets ?? [],
    fetchText: options.fetchText,
    resolveHost: options.resolveHost,
    readOnce: options.readOnce,
  };
}
