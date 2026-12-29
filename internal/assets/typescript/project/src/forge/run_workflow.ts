// run_workflow.ts runs every node of a generated workflow once, in run order (spec S34 §4.9, R31, R35).
// It writes the run record, one span per node, follows branch, check and failure routing, stops at approvals,
// saves every finished step's output on disk and resumes from those outputs.

import { createHash } from "node:crypto";
import fs from "node:fs";
import { join } from "node:path";

import { canonicalJson, isJsonObject, writeTextFileAtomically } from "../runtime/ledger.ts";
import { createCountingLlmClient } from "../runtime/llm_client.ts";
import type { CountingLlmClient } from "../runtime/llm_client.ts";
import { appendSpan, finishSpan, readRunRecord, runRecordPath, startSpan, writeRunRecord } from "../runtime/tracing.ts";
import type { ModelCall, RunFailure, RunRecord, SpanCostSource } from "../runtime/tracing.ts";
import type { TriggerSchedule } from "../runtime/trigger_window.ts";
import { approversOf, nextWritesOf } from "./approval_payload.ts";
import { appendFailureLine, failureLogPath, hideSecrets, secretValuesOf } from "./failure_log.ts";
import { failureRouteOf, routeTargetOf } from "./failure_route.ts";
import { resolveInputs } from "./input_bindings.ts";
import { createNodeContext } from "./node_context.ts";
import type { NodeContext, NodeContextOptions, NodeDefinition, StepSurroundings } from "./node_context.ts";
import { requireOutputShape } from "./output_shape.ts";
import { loadStepOutputs, saveStepOutput } from "./step_outputs.ts";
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
  // notifyTarget is where a failed run is reported, "<connector>:<target>" such as "slack:#ops", or "log:".
  notifyTarget?: string;
  // secrets names environment variables whose values are hidden in a failure log line.
  secrets?: string[];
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

// failureLogBlock is the block of a design's own failure log step.
const failureLogBlock = "log.write";

// maxNotifyMessageLength keeps the error message in a failure notice short.
const maxNotifyMessageLength = 500;

// NodeOutcome is how one node ended: with an output, or with an error.
type NodeOutcome = { ok: true; output: unknown } | { ok: false; error: unknown };

// stateIgnoreLines keeps the runtime's run records and failure log out of git when the state folder is in a repo.
const stateIgnoreLines = ["runs/", "logs/"];

// ensureStateIgnored adds the runs/ and logs/ lines to <stateDirectory>/.gitignore when they are not there yet.
function ensureStateIgnored(stateDirectory: string): void {
  const path = join(stateDirectory, ".gitignore");
  let text = "";
  if (fs.existsSync(path)) {
    text = fs.readFileSync(path, "utf8");
  }
  const lines = text.split("\n").map((line) => line.trim());
  const missing = stateIgnoreLines.filter((line) => !lines.includes(line));
  if (missing.length === 0) {
    return;
  }
  const prefix = text !== "" && !text.endsWith("\n") ? `${text}\n` : text;
  writeTextFileAtomically(path, `${prefix}${missing.join("\n")}\n`);
}

// runWorkflowOnce runs the workflow once and returns its summary.
export async function runWorkflowOnce(workflow: WorkflowModule, options: NodeContextOptions): Promise<RunSummary> {
  // 1. Load what an earlier process left of this run, refusing an output file that was changed.
  const now = (): Date => options.clock.now();
  const recordPath = runRecordPath(options.stateDirectory, options.runId);
  const existingRecord = readRunRecord(recordPath);
  const outputHashes: Record<string, string> = { ...(existingRecord?.output_hashes ?? {}) };
  const savedOutputs = loadStepOutputs(options.stateDirectory, options.runId, outputHashes);
  const firedAtText = existingRecord?.fired_at ?? now().toISOString();
  const firedAt = new Date(firedAtText);
  ensureStateIgnored(options.stateDirectory);
  // 2. Record that this process started the run; a resumed run keeps its first fired_at.
  const record: RunRecord = {
    schema_version: 1,
    run_id: options.runId,
    version: workflow.version,
    spec_hash: workflow.specHash,
    mode: options.mode,
    status: "running",
    started_at: now().toISOString(),
    fired_at: firedAtText,
    output_hashes: outputHashes,
  };
  if (existingRecord?.failures !== undefined) {
    record.failures = existingRecord.failures;
  }
  writeRunRecord(recordPath, record);
  // 3. Load finished steps and open their edges; a routed failure keeps its failure state and opens only its route.
  const summary: RunSummary = { run_id: options.runId, status: "succeeded", nodes_run: 0, nodes_skipped: 0 };
  const savedFailures = existingRecord?.failures ?? [];
  const failureByNode = new Map<string, RunFailure>();
  for (const failure of savedFailures) {
    failureByNode.set(failure.failed_node, failure);
  }
  let firstFailure: { nodeId: string; error: unknown } | undefined;
  if (savedFailures.length > 0) {
    const firstFailureRecord = savedFailures[0];
    const restoredError = Object.assign(new Error(firstFailureRecord.message), firstFailureRecord.error_code === undefined ? {} : { code: firstFailureRecord.error_code });
    firstFailure = { nodeId: firstFailureRecord.failed_node, error: restoredError };
    summary.status = "failed";
    summary.failed_node = firstFailureRecord.failed_node;
    if (firstFailureRecord.error_code !== undefined) {
      summary.error_code = firstFailureRecord.error_code;
    }
  }
  const outputs = new Map<string, unknown>();
  const activeEdges = new Set<string>();
  for (const nodeId of workflow.order) {
    const saved = savedOutputs.get(nodeId);
    if (saved === undefined) {
      continue;
    }
    outputs.set(nodeId, saved.output);
    if (failureByNode.has(nodeId)) {
      const routeTarget = routeTargetOf(workflow.nodes[nodeId].definition);
      if (routeTarget !== undefined) {
        activeEdges.add(edgeKey(nodeId, routeTarget));
      }
      continue;
    }
    activateOutgoingEdges(workflow, nodeId, saved.output, activeEdges);
  }
  // 4. Run each remaining node in order; a failure with route(x) opens only the edge to x and the run goes on.
  for (const nodeId of workflow.order) {
    if (savedOutputs.has(nodeId)) {
      continue;
    }
    if (isSkipped(workflow, nodeId, activeEdges)) {
      recordSkippedNode(workflow, nodeId, options);
      summary.nodes_skipped += 1;
      continue;
    }
    summary.nodes_run += 1;
    options.reportNodeStart?.(nodeId);
    const outcome = await runOneNode(workflow, nodeId, options, outputs, firedAt);
    if (outcome.ok) {
      const saved = saveStepOutput(options.stateDirectory, options.runId, nodeId, outcome.output);
      outputHashes[nodeId] = saved.hash;
      writeRunRecord(recordPath, record);
      outputs.set(nodeId, saved.output);
      activateOutgoingEdges(workflow, nodeId, saved.output, activeEdges);
      continue;
    }
    const error = outcome.error;
    const errorCode = errorCodeOf(error);
    options.reportNodeFailure?.({ nodeId, errorCode, message: messageOf(error) });
    if (firstFailure === undefined) {
      firstFailure = { nodeId, error };
      markStopped(summary, nodeId, error);
    }
    if (summary.status === "waiting_approval") {
      break;
    }
    const routeTarget = failureRouteOf(workflow.nodes[nodeId].definition, errorCode);
    if (routeTarget !== undefined) {
      const errorOutput = { error_code: errorCode ?? "workflow_failed", message: messageOf(error), failed_node: nodeId };
      const savedError = saveStepOutput(options.stateDirectory, options.runId, nodeId, errorOutput);
      outputHashes[nodeId] = savedError.hash;
      record.failures = [...(record.failures ?? []), { failed_node: nodeId, error_code: errorCode, message: messageOf(error) }];
      writeRunRecord(recordPath, record);
      outputs.set(nodeId, savedError.output);
      activeEdges.add(edgeKey(nodeId, routeTarget));
      continue;
    }
    break;
  }
  // 5. Write the final run record, report a failed run to the notify target, then hand runtime errors back to a
  // simulation (D20).
  writeRunRecord(recordPath, { ...record, status: summary.status, finished_at: now().toISOString() });
  if (summary.status === "failed") {
    const loggedByStep = failureLoggedByStep(workflow, record, outputs, activeEdges);
    await notifyFailure(workflow, options, summary, firstFailure?.error, loggedByStep);
  }
  if (options.rethrowRuntimeErrors === true && firstFailure !== undefined && !(firstFailure.error instanceof WorkflowError)) {
    throw firstFailure.error;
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

// surroundingsFor gives a node what it knows about the run and the steps around it.
function surroundingsFor(workflow: WorkflowModule, definition: NodeDefinition, firedAt: Date): StepSurroundings {
  if (definition.kind === "trigger") {
    const trigger: TriggerSchedule = { cron: workflow.trigger.cron, every: workflow.trigger.every, time_zone: workflow.trigger.time_zone };
    return { trigger, firedAt };
  }
  if (definition.kind === "human") {
    return { nextWrites: nextWritesOf(workflow, definition.id) };
  }
  if (definition.effects === "external_write") {
    return { approvers: approversOf(workflow, definition.id) };
  }
  return {};
}

// runOneNode runs one node between startSpan and finishSpan and appends its span.
async function runOneNode(
  workflow: WorkflowModule,
  nodeId: string,
  options: NodeContextOptions,
  outputs: Map<string, unknown>,
  firedAt: Date,
): Promise<NodeOutcome> {
  const now = (): Date => options.clock.now();
  const node = workflow.nodes[nodeId];
  const open = startSpan({ run_id: options.runId, node_id: nodeId, version: workflow.version, inputs: inputsForSpan(node.definition, outputs) }, now);
  const countingClient = createCountingLlmClient(options.llm);
  try {
    const inputs = resolveInputs(node.definition, outputs);
    const context = createNodeContext({ ...options, llm: countingClient, secrets: workflow.secrets ?? [] }, nodeId, outputs, surroundingsFor(workflow, node.definition, firedAt));
    const output = await node.run(context, inputs);
    requireOutputShape(node.definition, context, output);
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

// activateOutgoingEdges marks the edges a finished node opens.
function activateOutgoingEdges(workflow: WorkflowModule, nodeId: string, output: unknown, activeEdges: Set<string>): void {
  const definition = workflow.nodes[nodeId].definition;
  const opened = openedSuccessors(workflow, definition, output);
  for (const successor of opened) {
    activeEdges.add(edgeKey(nodeId, successor));
  }
}

// openedSuccessors returns the successors a finished node lets run: a branch opens the nodes it takes, a failed
// check opens only its route(<id>) node, and on success the failure edge stays closed unless it is the only edge.
function openedSuccessors(workflow: WorkflowModule, definition: NodeDefinition, output: unknown): string[] {
  const successors = successorsOf(workflow, definition.id);
  const routeTarget = routeTargetOf(definition);
  if (definition.kind === "branch" && isJsonObject(output) && Array.isArray(output.take)) {
    const taken = successors.filter((successor) => (output.take as unknown[]).includes(successor));
    return withoutFailureRoute(taken, routeTarget);
  }
  if (definition.kind === "check" && isJsonObject(output) && output.passed === false) {
    return successors.filter((successor) => successor === routeTarget);
  }
  return withoutFailureRoute(successors, routeTarget);
}

// withoutFailureRoute removes the failure route target when another successor is opened, so a route that is the
// only normal successor still runs on success (a step reachable by its normal edge always runs).
function withoutFailureRoute(successors: string[], routeTarget: string | undefined): string[] {
  if (routeTarget === undefined) {
    return successors;
  }
  const withoutRoute = successors.filter((successor) => successor !== routeTarget);
  return withoutRoute.length > 0 ? withoutRoute : successors;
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

// failureLoggedByStep reports whether a log.write step on a failure route already wrote the line of this failed run.
// A failure step is entered only through route(x) edges and other failure steps, so a step the normal path also enters
// ends the route. A failure step counts when a failed step led to it; a check that did not pass is not a failure of the
// run. Only the saved outputs and open edges are read, so a resumed run gives the same answer. One pass is enough,
// because the run order lists a step after the steps it follows.
function failureLoggedByStep(workflow: WorkflowModule, record: RunRecord, outputs: Map<string, unknown>, activeEdges: Set<string>): boolean {
  const failedNodes = new Set((record.failures ?? []).map((failure) => failure.failed_node));
  const failureSteps = new Set<string>();
  const stepsAfterFailure = new Set<string>();
  for (const nodeId of workflow.order) {
    const previousNodes = workflow.edges.filter((edge) => edge[1] === nodeId).map((edge) => edge[0]);
    const isFailureStep = previousNodes.every((from) => failureSteps.has(from) || routeTargetOf(workflow.nodes[from].definition) === nodeId);
    if (previousNodes.length === 0 || !isFailureStep) {
      continue;
    }
    failureSteps.add(nodeId);
    const openedBy = previousNodes.filter((from) => activeEdges.has(edgeKey(from, nodeId)));
    const isAfterFailure = openedBy.some((from) => failedNodes.has(from) || stepsAfterFailure.has(from));
    if (!isAfterFailure || !outputs.has(nodeId)) {
      continue;
    }
    stepsAfterFailure.add(nodeId);
    if (workflow.nodes[nodeId].definition.block === failureLogBlock && !failedNodes.has(nodeId)) {
      return true;
    }
  }
  return false;
}

// notifyFailure reports a failed run: to the built-in log target ("log:") as one line in logs/failures.log, unless a
// step already logged the failure, or to a connector through the effect gate. The key comes from the run id, so a
// replayed run never notifies twice.
async function notifyFailure(workflow: WorkflowModule, options: NodeContextOptions, summary: RunSummary, failure: unknown, loggedByStep: boolean): Promise<void> {
  const target = workflow.notifyTarget ?? "";
  const key = createHash("sha256").update(canonicalJson([notifyKeyPrefix, options.runId]), "utf8").digest("hex");
  if (target.trim().startsWith("log:")) {
    if (loggedByStep) {
      return;
    }
    const safeMessage = hideSecrets(messageOf(failure), secretValuesOf(workflow.secrets ?? [], process.env, options.stateDirectory));
    const failureRecord: RunFailure = { failed_node: summary.failed_node ?? "-", error_code: summary.error_code, message: safeMessage };
    const appendLine = async (): Promise<unknown> => {
      appendFailureLine(failureLogPath(options.stateDirectory), options.clock.now(), options.runId, failureRecord);
      return null;
    };
    try {
      await options.idempotencyStore.performOnce({ run_id: options.runId, node_id: notifyNodeId, key, replay: "unsafe" }, appendLine);
    } catch (error) {
      process.stderr.write(`could not write the failure log of run ${options.runId}: ${messageOf(error)}\n`);
    }
    return;
  }
  const separatorIndex = target.indexOf(":");
  const connector = target.slice(0, separatorIndex).trim();
  if (separatorIndex < 0 || !notifyConnectorPattern.test(connector)) {
    return;
  }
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
