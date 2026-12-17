// run_workflow.ts runs every node of a generated workflow once, in run order (spec S34 §4.9, R31, R35).
// It writes the run record, one span per node, follows branch and check routing, and stops at approvals.

import { createHash } from "node:crypto";

import { canonicalJson, isJsonObject } from "../runtime/ledger.ts";
import { createCountingLlmClient } from "../runtime/llm_client.ts";
import type { CountingLlmClient } from "../runtime/llm_client.ts";
import { appendSpan, finishSpan, runRecordPath, startSpan, writeRunRecord } from "../runtime/tracing.ts";
import type { ModelCall, RunRecord, SpanCostSource } from "../runtime/tracing.ts";
import { createNodeContext } from "./node_context.ts";
import type { NodeContext, NodeContextOptions, NodeDefinition } from "./node_context.ts";
import { checkRouteTarget, resolveInputs } from "./run_node.ts";
import { WorkflowError } from "./workflow_errors.ts";

// NodeRunFunction is the run function every node.ts exports.
export type NodeRunFunction = (context: NodeContext, inputs: Record<string, unknown>) => Promise<unknown>;

// WorkflowTrigger is the spec's trigger: type, cron or every, and the time zone.
export interface WorkflowTrigger {
  type: string;
  cron?: string;
  every?: string;
  time_zone?: string;
}

// WorkflowModule is what src/workflow.ts exports as `workflow`.
export interface WorkflowModule {
  specHash: string;
  version: string;
  trigger: WorkflowTrigger;
  order: string[];
  edges: [string, string][];
  nodes: Record<string, { definition: NodeDefinition; run: NodeRunFunction }>;
  // notifyTarget is where a failed run is reported, "<connector>:<target>" such as "slack:#ops".
  notifyTarget?: string;
}

// RunSummary is the one JSON line `--run-once` prints.
export interface RunSummary {
  run_id: string;
  status: "succeeded" | "failed" | "waiting_approval";
  nodes_run: number;
  nodes_skipped: number;
  failed_node?: string;
  error_code?: string;
}

// notifyNodeId, notifyOperation and notifyKeyPrefix name the one failure notice a failed run sends (S53 decision F).
const notifyNodeId = "on_error";
const notifyOperation = "notify";
const notifyKeyPrefix = "notify_failure";

// notifyConnectorPattern is what the text before ":" of a notify target must look like to name a connector.
const notifyConnectorPattern = /^[a-z][a-z0-9_-]*$/;

// maxNotifyMessageLength keeps the error message in a failure notice short.
const maxNotifyMessageLength = 500;

// NodeOutcome is how one node ended: with an output, or with an error.
type NodeOutcome = { ok: true; output: unknown } | { ok: false; error: unknown };

// runWorkflowOnce runs the workflow once and returns its summary.
export async function runWorkflowOnce(workflow: WorkflowModule, options: NodeContextOptions): Promise<RunSummary> {
  // 1. Record that the run started.
  const now = (): Date => options.clock.now();
  const recordPath = runRecordPath(options.stateDirectory, options.runId);
  const record: RunRecord = {
    schema_version: 1,
    run_id: options.runId,
    version: workflow.version,
    spec_hash: workflow.specHash,
    mode: options.mode,
    status: "running",
    started_at: now().toISOString(),
  };
  writeRunRecord(recordPath, record);
  // 2. Run each node in order; skip a node none of whose incoming edges is active.
  const summary: RunSummary = { run_id: options.runId, status: "succeeded", nodes_run: 0, nodes_skipped: 0 };
  const outputs = new Map<string, unknown>();
  const activeEdges = new Set<string>();
  let failure: unknown = undefined;
  for (const nodeId of workflow.order) {
    if (isSkipped(workflow, nodeId, activeEdges)) {
      recordSkippedNode(workflow, nodeId, options);
      summary.nodes_skipped += 1;
      continue;
    }
    summary.nodes_run += 1;
    options.reportNodeStart?.(nodeId);
    const outcome = await runOneNode(workflow, nodeId, options, outputs);
    if (outcome.ok) {
      outputs.set(nodeId, outcome.output);
      activateOutgoingEdges(workflow, nodeId, outcome.output, activeEdges);
      continue;
    }
    // 3. A node that waits for approval pauses the run; any other error fails it at this node (R35).
    failure = outcome.error;
    markStopped(summary, nodeId, outcome.error);
    options.reportNodeFailure?.({ nodeId, errorCode: errorCodeOf(outcome.error), message: messageOf(outcome.error) });
    break;
  }
  // 4. Write the final run record, report a failed run to the notify target, then hand runtime errors back to a
  // simulation (D20).
  writeRunRecord(recordPath, { ...record, status: summary.status, finished_at: now().toISOString() });
  if (summary.status === "failed") {
    await notifyFailure(workflow, options, summary, failure);
  }
  if (options.rethrowRuntimeErrors === true && failure !== undefined && !(failure instanceof WorkflowError)) {
    throw failure;
  }
  return summary;
}

// edgeKey names one edge in the set of active edges.
function edgeKey(from: string, to: string): string {
  return `${from}->${to}`;
}

// isSkipped reports whether a node has incoming edges and none of them is active.
function isSkipped(workflow: WorkflowModule, nodeId: string, activeEdges: Set<string>): boolean {
  const incoming = workflow.edges.filter((edge) => edge[1] === nodeId);
  if (incoming.length === 0) {
    return false;
  }
  return incoming.every((edge) => !activeEdges.has(edgeKey(edge[0], edge[1])));
}

// recordSkippedNode appends a skipped span for a node that did not run.
function recordSkippedNode(workflow: WorkflowModule, nodeId: string, options: NodeContextOptions): void {
  const now = (): Date => options.clock.now();
  const open = startSpan({ run_id: options.runId, node_id: nodeId, version: workflow.version, inputs: {} }, now);
  appendSpan(options.traceFile, finishSpan(open, { status: "skipped", output: null, cost_usd: 0 }, now));
}

// runOneNode runs one node between startSpan and finishSpan and appends its span.
async function runOneNode(workflow: WorkflowModule, nodeId: string, options: NodeContextOptions, outputs: Map<string, unknown>): Promise<NodeOutcome> {
  const now = (): Date => options.clock.now();
  const node = workflow.nodes[nodeId];
  const open = startSpan({ run_id: options.runId, node_id: nodeId, version: workflow.version, inputs: inputsForSpan(node.definition, outputs) }, now);
  const countingClient = createCountingLlmClient(options.llm);
  try {
    const inputs = resolveInputs(node.definition, outputs);
    const output = await node.run(createNodeContext({ ...options, llm: countingClient }, nodeId, outputs), inputs);
    requireDirectSuccessors(workflow, node.definition, output);
    appendSpan(options.traceFile, finishSpan(open, { status: "ok", output, cost_usd: 0, ...modelCostOf(countingClient) }, now));
    return { ok: true, output };
  } catch (error) {
    appendSpan(options.traceFile, finishSpan(open, { status: "error", output: null, cost_usd: 0, error_code: errorCodeOf(error), ...modelCostOf(countingClient) }, now));
    return { ok: false, error };
  }
}

// modelCostOf says what a node's model calls cost: unknown, with their models and tokens, because a product has no
// price list; Forge prices them later. A node that called no model has no cost source.
function modelCostOf(countingClient: CountingLlmClient): { cost_source?: SpanCostSource; tokens?: number; model_calls?: ModelCall[] } {
  if (countingClient.calls === 0) {
    return {};
  }
  return { cost_source: "unknown", tokens: countingClient.tokens, model_calls: countingClient.modelCalls };
}

// inputsForSpan returns the node's inputs for the span's hash, or {} when they cannot be resolved.
function inputsForSpan(definition: NodeDefinition, outputs: Map<string, unknown>): Record<string, unknown> {
  try {
    return resolveInputs(definition, outputs);
  } catch {
    return {};
  }
}

// successorsOf returns the nodes a node has a direct edge to, in edge order.
function successorsOf(workflow: WorkflowModule, nodeId: string): string[] {
  return workflow.edges.filter((edge) => edge[0] === nodeId).map((edge) => edge[1]);
}

// requireDirectSuccessors throws bad_branch_result when a branch takes a node that is not a direct successor.
function requireDirectSuccessors(workflow: WorkflowModule, definition: NodeDefinition, output: unknown): void {
  if (definition.kind !== "branch" || !isJsonObject(output) || !Array.isArray(output.take)) {
    return;
  }
  const successors = successorsOf(workflow, definition.id);
  for (const taken of output.take) {
    if (!successors.includes(taken as string)) {
      throw new WorkflowError("bad_branch_result", definition.id, `branch ${definition.id} took ${String(taken)}, which is not a direct successor`);
    }
  }
}

// activateOutgoingEdges marks the edges a finished node opens: a branch opens the nodes it takes, a failed
// check opens only its route(<id>) node, every other node opens all its edges.
function activateOutgoingEdges(workflow: WorkflowModule, nodeId: string, output: unknown, activeEdges: Set<string>): void {
  const definition = workflow.nodes[nodeId].definition;
  const opened = openedSuccessors(workflow, definition, output);
  for (const successor of opened) {
    activeEdges.add(edgeKey(nodeId, successor));
  }
}

// openedSuccessors returns the successors a finished node lets run.
function openedSuccessors(workflow: WorkflowModule, definition: NodeDefinition, output: unknown): string[] {
  const successors = successorsOf(workflow, definition.id);
  if (definition.kind === "branch" && isJsonObject(output) && Array.isArray(output.take)) {
    return successors.filter((successor) => (output.take as unknown[]).includes(successor));
  }
  if (definition.kind === "check" && isJsonObject(output) && output.passed === false) {
    const routeTarget = checkRouteTarget(definition);
    return successors.filter((successor) => successor === routeTarget);
  }
  return successors;
}

// markStopped sets the summary of a run that stopped at a node: waiting for approval, or failed with its code.
function markStopped(summary: RunSummary, nodeId: string, error: unknown): void {
  if (error instanceof WorkflowError && error.code === "awaiting_approval") {
    summary.status = "waiting_approval";
    return;
  }
  summary.status = "failed";
  summary.failed_node = nodeId;
  const code = errorCodeOf(error);
  if (code !== undefined) {
    summary.error_code = code;
  }
}

// errorCodeOf returns an error's code, unchanged, when it has a text code (R35).
function errorCodeOf(error: unknown): string | undefined {
  if (isJsonObject(error) && typeof error.code === "string") {
    return error.code;
  }
  return undefined;
}

// notifyFailure sends one failure notice to the workflow's notify target through the effect gate, so a simulation
// captures it in the ledger and a live run sends it. The key comes from the run id, so a replayed run never notifies
// twice. A target without a "<connector>:" scheme sends nothing. A notice that cannot be sent is only logged: the
// run stays failed with its own error.
async function notifyFailure(workflow: WorkflowModule, options: NodeContextOptions, summary: RunSummary, failure: unknown): Promise<void> {
  const target = workflow.notifyTarget ?? "";
  const separatorIndex = target.indexOf(":");
  const connector = target.slice(0, separatorIndex).trim();
  if (separatorIndex < 0 || !notifyConnectorPattern.test(connector)) {
    return;
  }
  const key = createHash("sha256").update(canonicalJson([notifyKeyPrefix, options.runId]), "utf8").digest("hex");
  const payload = {
    run_id: options.runId,
    failed_node: summary.failed_node ?? null,
    error_code: summary.error_code ?? null,
    message: messageOf(failure).slice(0, maxNotifyMessageLength),
    target: target.slice(separatorIndex + 1).trim(),
  };
  const sendNotice = async (): Promise<unknown> => {
    const request = { run_id: options.runId, node_id: notifyNodeId, connector, operation: notifyOperation, effects: "external_write", payload, idempotency_key: key };
    return (await options.effectGate.perform(request)).result;
  };
  try {
    await options.idempotencyStore.performOnce({ run_id: options.runId, node_id: notifyNodeId, key, replay: "unsafe" }, sendNotice);
  } catch (error) {
    process.stderr.write(`could not send the failure notice of run ${options.runId} to ${connector}: ${messageOf(error)}\n`);
  }
}

// messageOf returns an error's message, or the thrown value as text.
function messageOf(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}
