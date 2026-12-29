// The seam between the simulation driver and a generated workflow, plus the shapes of the files the driver writes
// (spec S35 §4.2, §4.4–§4.6). This file holds types only.
import type { Clock } from "../clock.ts";
import type { ConnectorClient } from "../connector_client.ts";
import type { EffectGate } from "../effect_gate.ts";
import type { IdempotencyStore } from "../idempotency_store.ts";
import type { LlmClient } from "../llm_client.ts";

/** When a workflow fires: on a schedule, or at listed event instants. */
export type SimulationTrigger =
  | { type: "schedule" | "poll"; schedule: string; timeZone: string } // schedule: an S26 parseSchedule expression
  | { type: "webhook" | "manual"; events: string[]; timeZone: string }; // events: RFC 3339 instants

/** A generated workflow as the driver sees it. */
export interface SimulationWorkflow {
  name: string; // spec id, e.g. "x_posting"
  version: string; // S34 generates "spec-<12 hex>"; readers must not parse it as semver
  trigger: SimulationTrigger;
  runOnce(context: SimulationRunContext): Promise<FireOutcome>;
  hideSecrets?(text: string): string; // hides the workflow's secret values, before a failure message is written
}

/** What one run of the workflow returned. */
export type FireOutcome = { status: "succeeded" } | { status: "failed"; message: string };

/** The answer a human node gets in a simulation. */
export type ApprovalDecision = "approved" | "rejected" | "timed_out";

/** The question a human node asks in a simulation. */
export interface ApprovalQuestion {
  nodeId: string;
  summary: string;
}

/** The workflow step that stopped a run, and why. */
export interface NodeFailure {
  nodeId: string;
  errorCode?: string; // the error's own code, when it has one
  message: string;
}

/** The runtime objects one fire attempt uses; every one reads time from the virtual clock. */
export interface SimulationRuntime {
  effectGate: EffectGate; // S27, mode "simulate", ledger <run dir>/ledger.jsonl
  idempotencyStore: IdempotencyStore; // S27, file <run dir>/idempotency.jsonl
  connectorClient: ConnectorClient; // S27 fixture client
  llm: LlmClient; // S26 fixture client
  traceFile: string; // <run dir>/trace.jsonl, where node wrappers append S27 Span lines
}

/** The JSON Schema of each node's output, by node id; a node without a declared output schema is not listed. */
export type OutputSchemas = Record<string, Record<string, unknown>>;

/** What every fire attempt of one simulation shares (S53 integration fixes B and D): one fixture connector and one
 * fixture LLM client, so their recorded answers advance from fire to fire like the one VirtualClock (R12), and the
 * output schemas that shape the fake result of a simulated write. The effect gate and the idempotency store of a
 * SimulationRuntime stay fresh per attempt (R13). */
export interface SharedSimulationParts {
  connectorClient: ConnectorClient;
  llm: LlmClient;
  outputSchemas: OutputSchemas;
}

/** Everything a workflow gets for one fire attempt. */
export interface SimulationRunContext {
  mode: "simulate";
  simulationRunId: string; // run-20261130T000000-a1b2c3
  runId: string; // fire run id (R11)
  fire: number; // 1-based
  attempt: number; // 1-based; 2 after one kill
  scheduledAt: Date;
  clock: Clock; // the VirtualClock
  now: () => Date; // () => clock.now()
  seed: number; // per fire (R15)
  runtime: SimulationRuntime; // every object already wrapped for faults
  decideApproval(question: ApprovalQuestion): Promise<ApprovalDecision>;
  reportNodeStart?(nodeId: string): void; // names the step that runs now, so an injected fault can be tied to its step
  reportNodeFailure?(failure: NodeFailure): void; // names the failed step in summary.json; the outcome itself only has a text
}

/** The kinds of fault a plan can inject. */
export type FaultKind = "429" | "timeout" | "kill";

/** One rule of a fault plan: what to inject, and on which calls. */
export interface FaultRule {
  kind: FaultKind;
  probability?: number;
  fire?: number;
  call?: number;
  fromFire?: number; // the rule hits no fire before this one
  skipUnsafeWrites?: boolean; // kill only: take the first call from `call` on that is not a write with replay "unsafe"
  connector?: string;
  operation?: string;
  retryAfterSeconds?: number;
  timeoutSeconds?: number;
}

/** A parsed fault plan file (§4.4). */
export interface FaultPlan {
  seed?: number;
  faults: FaultRule[];
  approvals: Record<string, ApprovalDecision>;
}

/** Everything runSimulation needs; the flags are already checked. */
export interface SimulationOptions {
  workflow: SimulationWorkflow;
  projectDirectory: string; // absolute
  runId: string;
  start: Date;
  windowMilliseconds: number;
  windowText: string; // "7d", copied into outputs
  seed: number;
  faultPlan: FaultPlan;
  createRuntime?: (paths: RuntimePaths, clock: Clock, shared: SharedSimulationParts) => SimulationRuntime; // default: createSimulationRuntime; tests pass fakes
}

/** The files of one simulation run. */
export interface RuntimePaths {
  runDirectory: string;
  ledgerFile: string;
  idempotencyFile: string;
  traceFile: string;
  fixturesDirectory: string;
}

/** The types of transcript event. */
export type TranscriptEventType =
  | "simulation_started"
  | "fire_started"
  | "fault_injected"
  | "process_killed"
  | "process_restarted"
  | "approval_decided"
  | "fire_finished"
  | "simulation_finished";

/** A transcript event before the writer adds schema_version, seq and at. */
export interface TranscriptEventInput {
  type: TranscriptEventType;
  data: Record<string, unknown>;
}

/** One line of transcript.jsonl (§4.5). */
export interface TranscriptEvent extends TranscriptEventInput {
  schema_version: 1;
  seq: number;
  at: string;
}

/** Why a fire failed. */
export type FireFailureReason = "workflow_failed" | "retry_exhausted" | "unresolved" | "uncaught_error" | "restart_limit";

/** The injected fault that caused a failure: the step it hit, what it was, and the text of its error. */
export interface FailureFault {
  node_id?: string; // left out when the workflow does not report its steps
  kind: FaultKind;
  connector: string;
  operation: string;
  message: string;
  replay?: "unsafe"; // kill and timeout only: the write it hit, which the retried or restarted fire refused to send again
  idempotency_key?: string;
}

/** One failed fire in summary.json. */
export interface FireFailure {
  fire: number;
  fire_run_id: string;
  scheduled_at: string;
  reason: FireFailureReason;
  message: string;
  node_id?: string; // the failed step and its error code, when the workflow reported them
  error_code?: string;
  fault_injected: boolean; // true when the injected fault itself caused the failure, so it is allowed
  fault?: FailureFault; // that fault; left out when fault_injected is false
}

/** The ledger numbers in summary.json. */
export interface LedgerStats {
  entries: number;
  entries_without_key: number;
  duplicate_keys: string[];
}

/** summary.json (§4.6). */
export interface SimulationSummary {
  schema_version: 1;
  run_id: string;
  workflow: string;
  workflow_version: string;
  status: "completed" | "failed" | "aborted"; // failed: no fire worked, or one failed for a reason of its own
  window: string;
  start: string;
  end: string;
  time_zone: string;
  seed: number;
  fires: { planned: number; succeeded: number; failed: number; waiting_approval: number }; // waiting_approval is part of failed
  restarts: number;
  faults_injected: { "429": number; timeout: number; kill: number };
  ledger: LedgerStats;
  failures: FireFailure[];
  error: string;
}

/** What runSimulation returns. */
export interface SimulationResult {
  exitCode: number;
  summary: SimulationSummary;
  runDirectory: string;
}
