// tracing.ts leaves a trace of every node a run executes (spec S27 §4.4).
// Each node writes one span (start time, latency, hash of its inputs, output, cost, version, status) to
// runs/<run-id>/trace.jsonl, and the run itself is described by runs/<run-id>/run.json, written atomically.
// In simulate mode each node's input is also recorded in a judge-only file, so a user's acceptance label can later
// become an eval case of that node (spec S79 §4.1). The trace line itself never holds the input.

import { createHash } from "node:crypto";
import { basename, dirname, join } from "node:path";
import {
  appendJsonLine,
  canonicalJson,
  isBlankText,
  isIsoTime,
  readJsonFile,
  readNow,
  readVersionedJsonLines,
  requireNodeId,
  RuntimeFileError,
  runIdPattern,
  requireRunId,
  requireSchemaVersion,
  runtimeSchemaVersion,
  writeJsonFileAtomically,
} from "./ledger.ts";

// SpanStatus is how a node ended.
export type SpanStatus = "ok" | "error" | "skipped";

// SpanCostSource says where the cost of a span's model calls comes from.
export type SpanCostSource = "openrouter_list_price" | "claude_list_price" | "unknown";

// ModelCall is what one node used of one model. Forge prices it, because a product has no price list.
export interface ModelCall {
  model: string;
  input_tokens: number;
  output_tokens: number;
}

// Span is one line of runs/<run-id>/trace.jsonl.
export interface Span {
  schema_version: 1;
  run_id: string;
  node_id: string;
  started_at: string;
  latency_ms: number;
  inputs_hash: string;
  output: unknown;
  cost_usd: number;
  version: string;
  status: SpanStatus;
  error_code?: string;
  // cost_source, tokens and model_calls are there only when the node called a model.
  cost_source?: SpanCostSource;
  tokens?: number;
  model_calls?: ModelCall[];
  // inputs lives in memory only; appendSpan never writes it to trace.jsonl (S79 R02).
  inputs?: unknown;
}

// OpenSpan is a span that started and has not finished yet.
export interface OpenSpan {
  run_id: string;
  node_id: string;
  version: string;
  inputs_hash: string;
  started_at: string;
  startedAtMilliseconds: number;
  // inputs is details.inputs exactly as given to startSpan (S79 R01).
  inputs: unknown;
}

// RunRecord is runs/<run-id>/run.json.
export interface RunRecord {
  schema_version: 1;
  run_id: string;
  version: string;
  spec_hash: string;
  mode: "live" | "simulate";
  status: "running" | "succeeded" | "failed" | "waiting_approval";
  started_at: string;
  finished_at?: string;
  // fired_at is when the run first started; a resumed run keeps it, while started_at is the start of this process.
  fired_at?: string;
  // output_hashes holds, per finished step, the SHA-256 of the bytes of outputs/<node>.json.
  output_hashes?: Record<string, string>;
  // failures lists the failed steps whose failure step was opened, first failure first.
  failures?: RunFailure[];
}

// RunFailure says which step failed, with which code, and why.
export interface RunFailure {
  failed_node: string;
  error_code?: string;
  message: string;
}

// SpanStartDetails is what startSpan needs.
export interface SpanStartDetails {
  run_id: string;
  node_id: string;
  version: string;
  inputs: unknown;
}

// SpanFinishDetails is how the node ended.
export interface SpanFinishDetails {
  status: SpanStatus;
  output: unknown;
  cost_usd: number;
  error_code?: string;
  // cost_source is absent when the node called no model.
  cost_source?: SpanCostSource;
  // tokens is what the model calls used, so `forge monitor` can limit a cost nobody knows.
  tokens?: number;
  // model_calls is the same tokens per model, so Forge can price them.
  model_calls?: ModelCall[];
}

// NodeInputStatus says whether a node's input could be recorded.
export type NodeInputStatus = "recorded" | "truncated" | "unserializable";

// NodeInputRecord is one line of <forge>/judge/sim-inputs/<simulation-run-id>/<fire-run-id>/inputs.jsonl (S79 §4.1).
export interface NodeInputRecord {
  schema_version: 1;
  run_id: string;
  node_id: string;
  started_at: string;
  inputs_hash: string;
  inputs_status: NodeInputStatus;
  inputs?: unknown;
  inputs_bytes?: number;
}

// nodeInputMaxBytes is the largest input JSON a record keeps; the same limit as span outputs (S79 D05).
export const nodeInputMaxBytes = 65536;

// nodeInputsFileName is the name of the file that holds the recorded inputs of one fire.
const nodeInputsFileName = "inputs.jsonl";

// spanOutputMaxBytes is the largest output JSON a span keeps; larger outputs become a marker (D13).
export const spanOutputMaxBytes = 65536;

// spanStatuses and runStatuses list the allowed status values.
const spanStatuses = ["ok", "error", "skipped"];
const spanCostSources = ["openrouter_list_price", "claude_list_price", "unknown"];
const runStatuses = ["running", "succeeded", "failed", "waiting_approval"];

// TraceError is thrown when a span or run record field is not valid.
export class TraceError extends Error {
  readonly code = "trace_error";
  readonly field: string;
  readonly reason: string;

  constructor(field: string, reason: string) {
    super(`trace field ${field} ${reason}`);
    this.name = "TraceError";
    this.field = field;
    this.reason = reason;
  }
}

// hashInputs returns the SHA-256 of the canonical JSON of a value as 64 lowercase hex characters (R21, D12).
export function hashInputs(value: unknown): string {
  return sha256Hex(canonicalJson(value));
}

// sha256Hex returns the lowercase hex SHA-256 of a UTF-8 string.
function sha256Hex(text: string): string {
  return createHash("sha256").update(text, "utf8").digest("hex");
}

// startSpan checks the ids and version, reads the start time and hashes the inputs (R20).
export function startSpan(details: SpanStartDetails, now: () => Date): OpenSpan {
  requireRunId(details.run_id);
  requireNodeId(details.node_id);
  if (isBlankText(details.version)) {
    throw new TraceError("version", "must not be blank");
  }
  const startedAt = readNow(now);
  return {
    run_id: details.run_id,
    node_id: details.node_id,
    version: details.version,
    inputs_hash: hashInputs(details.inputs),
    started_at: startedAt.toISOString(),
    startedAtMilliseconds: startedAt.getTime(),
    inputs: details.inputs,
  };
}

// finishSpan checks how the node ended, reads the finish time and builds the span (R20, R22).
export function finishSpan(open: OpenSpan, result: SpanFinishDetails, now: () => Date): Span {
  requireSpanStatus(result.status);
  requireSpanCost(result.cost_usd);
  requireSpanCostSource(result.cost_source);
  const finishedAt = readNow(now);
  // A clock that went backwards gives latency 0, never a negative number.
  const latencyMilliseconds = Math.max(0, finishedAt.getTime() - open.startedAtMilliseconds);
  const span: Span = {
    schema_version: runtimeSchemaVersion,
    run_id: open.run_id,
    node_id: open.node_id,
    started_at: open.started_at,
    latency_ms: latencyMilliseconds,
    inputs_hash: open.inputs_hash,
    output: boundedSpanOutput(result.output),
    cost_usd: result.cost_usd,
    version: open.version,
    status: result.status,
    inputs: open.inputs,
  };
  // error_code describes a failure, so a span that did not fail never carries one (§4.4).
  if (result.status === "error" && result.error_code !== undefined) {
    span.error_code = result.error_code;
  }
  if (result.cost_source !== undefined) {
    span.cost_source = result.cost_source;
    span.tokens = result.tokens ?? 0;
    span.model_calls = result.model_calls ?? [];
  }
  return span;
}

// requireSpanStatus throws unless status is ok, error or skipped.
function requireSpanStatus(status: unknown): void {
  if (!spanStatuses.includes(status as string)) {
    throw new TraceError("status", "must be ok, error or skipped");
  }
}

// requireSpanCost throws unless cost is a finite number of at least 0.
function requireSpanCost(cost: unknown): void {
  if (typeof cost !== "number" || !Number.isFinite(cost) || cost < 0) {
    throw new TraceError("cost_usd", "must be a finite number of at least 0");
  }
}

// requireSpanCostSource throws unless cost_source is absent or one of the known sources.
function requireSpanCostSource(costSource: unknown): void {
  if (costSource !== undefined && !spanCostSources.includes(costSource as string)) {
    throw new TraceError("cost_source", "must be openrouter_list_price, claude_list_price or unknown");
  }
}

// boundedSpanOutput keeps an output whose JSON fits in 64 KiB. A larger output becomes a truncation marker
// with its size and hash, and one that is not JSON becomes { unserializable: true }, so a trace line stays small.
function boundedSpanOutput(output: unknown): unknown {
  let outputJson: string | undefined;
  try {
    outputJson = JSON.stringify(output);
  } catch {
    return { unserializable: true };
  }
  // undefined has no JSON form; it is stored as null so every span line has an output field.
  if (outputJson === undefined) {
    return null;
  }
  const byteCount = Buffer.byteLength(outputJson, "utf8");
  if (byteCount > spanOutputMaxBytes) {
    return { truncated: true, bytes: byteCount, sha256: sha256Hex(outputJson) };
  }
  return JSON.parse(outputJson);
}

// appendSpan checks a span and appends it to the run's trace (R23). In a simulation it then records the
// node's input in the judge-only inputs file (S79 R03). Errors are thrown, never swallowed.
// span.run_id names the fire: requireRunId checks it before it is used in a path.
export function appendSpan(path: string, span: Span): void {
  requireRunId(span.run_id);
  requireNodeId(span.node_id);
  requireSpanStatus(span.status);
  requireSpanCost(span.cost_usd);
  requireSpanCostSource(span.cost_source);
  // 1. Write the trace line exactly as S27 does: without the inputs.
  appendJsonLine(path, { ...spanWithoutInputs(span), schema_version: runtimeSchemaVersion });
  // 2. A skipped node ran nothing, so it has no input worth recording.
  if (span.status === "skipped") {
    return;
  }
  // 3. Record the input only when run.json says this is a simulation and the trace lies in a simulation folder.
  const inputsPath = simulatedNodeInputsPath(path, span.run_id);
  if (inputsPath === undefined) {
    return;
  }
  appendNodeInput(inputsPath, buildNodeInputRecord(span));
}

// simulatedNodeInputsPath returns where a simulated node's input goes, or undefined when the run is not a simulation
// or the trace lies anywhere else (fail closed, S79 D18). A simulation trace has one of two shapes:
//   - one trace per fire, <forge>/sim/<sim-run>/runs/<fire>/trace.jsonl, with run.json beside it;
//   - one trace shared by every fire, <forge>/sim/<sim-run>/trace.jsonl, with run.json in runs/<fire>/. This is the
//     shape S34's simulation_adapter.ts really writes (S79 review F01).
function simulatedNodeInputsPath(tracePath: string, fireRunId: string): string | undefined {
  const perFireInputsPath = nodeInputsPathForTrace(tracePath);
  if (perFireInputsPath !== undefined) {
    return inputsPathWhenSimulated(join(dirname(tracePath), "run.json"), perFireInputsPath);
  }
  const sharedInputsPath = nodeInputsPathForSharedTrace(tracePath, fireRunId);
  if (sharedInputsPath !== undefined) {
    return inputsPathWhenSimulated(runRecordPath(dirname(tracePath), fireRunId), sharedInputsPath);
  }
  return undefined;
}

// inputsPathWhenSimulated returns inputsPath when the run.json at recordPath says the run is a simulation.
function inputsPathWhenSimulated(recordPath: string, inputsPath: string): string | undefined {
  const runRecord = readRunRecord(recordPath);
  if (runRecord === undefined || runRecord.mode !== "simulate") {
    return undefined;
  }
  return inputsPath;
}

// spanWithoutInputs returns a copy of the span without its in-memory inputs key, keeping the key order.
function spanWithoutInputs(span: Span): Span {
  const copy: Span = { ...span };
  delete copy.inputs;
  return copy;
}

// nodeInputsPathForTrace maps <forge>/sim/<simulation-run-id>/runs/<fire-run-id>/trace.jsonl to
// <forge>/judge/sim-inputs/<simulation-run-id>/<fire-run-id>/inputs.jsonl. Any other shape gives undefined,
// so inputs are never written anywhere unexpected (S79 D18, fail closed).
export function nodeInputsPathForTrace(tracePath: string): string | undefined {
  const fireFolder = dirname(tracePath);
  const runsFolder = dirname(fireFolder);
  const simulationFolder = dirname(runsFolder);
  const simFolder = dirname(simulationFolder);
  const fireRunId = basename(fireFolder);
  const simulationRunId = basename(simulationFolder);
  if (basename(tracePath) !== "trace.jsonl" || basename(runsFolder) !== "runs" || basename(simFolder) !== "sim") {
    return undefined;
  }
  if (!runIdPattern.test(fireRunId) || !runIdPattern.test(simulationRunId)) {
    return undefined;
  }
  const forgeFolder = dirname(simFolder);
  return join(forgeFolder, "judge", "sim-inputs", simulationRunId, fireRunId, nodeInputsFileName);
}

// nodeInputsPathForSharedTrace maps the trace every fire of a simulation shares, <forge>/sim/<simulation-run-id>/trace.jsonl,
// and the fire's run id to <forge>/judge/sim-inputs/<simulation-run-id>/<fire-run-id>/inputs.jsonl. Any other shape
// gives undefined, so inputs are never written anywhere unexpected (S79 D18, fail closed).
export function nodeInputsPathForSharedTrace(tracePath: string, fireRunId: string): string | undefined {
  const simulationFolder = dirname(tracePath);
  const simFolder = dirname(simulationFolder);
  const simulationRunId = basename(simulationFolder);
  if (basename(tracePath) !== "trace.jsonl" || basename(simFolder) !== "sim") {
    return undefined;
  }
  if (!runIdPattern.test(fireRunId) || !runIdPattern.test(simulationRunId)) {
    return undefined;
  }
  const forgeFolder = dirname(simFolder);
  return join(forgeFolder, "judge", "sim-inputs", simulationRunId, fireRunId, nodeInputsFileName);
}

// buildNodeInputRecord copies the span's ids and hash and keeps its input when the input's JSON fits in
// nodeInputMaxBytes UTF-8 bytes. A larger input is marked truncated, one that is not JSON unserializable (S79 R04).
export function buildNodeInputRecord(span: Span): NodeInputRecord {
  const record: NodeInputRecord = {
    schema_version: runtimeSchemaVersion,
    run_id: span.run_id,
    node_id: span.node_id,
    started_at: span.started_at,
    inputs_hash: span.inputs_hash,
    inputs_status: "unserializable",
  };
  const inputsJson = inputsJsonOrUndefined(span.inputs);
  if (inputsJson === undefined) {
    return record;
  }
  const byteCount = Buffer.byteLength(inputsJson, "utf8");
  if (byteCount > nodeInputMaxBytes) {
    record.inputs_status = "truncated";
    record.inputs_bytes = byteCount;
    return record;
  }
  record.inputs_status = "recorded";
  record.inputs = JSON.parse(inputsJson);
  return record;
}

// inputsJsonOrUndefined returns the JSON text of the inputs, or undefined when they have no JSON form
// (undefined itself, a BigInt, a cycle).
function inputsJsonOrUndefined(inputs: unknown): string | undefined {
  try {
    return JSON.stringify(inputs);
  } catch {
    return undefined;
  }
}

// appendNodeInput appends one record to an inputs file, creating its folders (S79 §4.1).
export function appendNodeInput(path: string, record: NodeInputRecord): void {
  appendJsonLine(path, { ...record, schema_version: runtimeSchemaVersion });
}

// readNodeInputs returns the records of an inputs file in file order; a missing file has none.
// A line that is not a JSON object, or has a schema_version other than 1, is a TraceError (S79 R05).
export function readNodeInputs(path: string): NodeInputRecord[] {
  try {
    return readVersionedJsonLines(path) as NodeInputRecord[];
  } catch (readError) {
    if (readError instanceof RuntimeFileError) {
      throw new TraceError(`${nodeInputsFileName} line ${readError.line ?? 1}`, readError.message);
    }
    throw readError;
  }
}

// readTrace returns the spans of a trace in file order; an unknown schema_version is refused (R23).
export function readTrace(path: string): Span[] {
  return readVersionedJsonLines(path) as Span[];
}

// writeRunRecord checks a run record and writes run.json atomically (R24).
export function writeRunRecord(path: string, record: RunRecord): void {
  requireValidRunRecord(record);
  writeJsonFileAtomically(path, { ...record, schema_version: runtimeSchemaVersion });
}

// requireValidRunRecord throws unless every field of a run record is valid.
function requireValidRunRecord(record: RunRecord): void {
  requireRunId(record.run_id);
  if (isBlankText(record.version)) {
    throw new TraceError("version", "must not be blank");
  }
  if (isBlankText(record.spec_hash)) {
    throw new TraceError("spec_hash", "must not be blank");
  }
  if (record.mode !== "live" && record.mode !== "simulate") {
    throw new TraceError("mode", "must be live or simulate");
  }
  if (!runStatuses.includes(record.status)) {
    throw new TraceError("status", "must be running, succeeded, failed or waiting_approval");
  }
  if (!isIsoTime(record.started_at)) {
    throw new TraceError("started_at", "must be an ISO time");
  }
  requireValidFinishTime(record);
}

// requireValidFinishTime throws unless finished_at is absent, or an ISO time not before started_at.
function requireValidFinishTime(record: RunRecord): void {
  if (record.finished_at === undefined) {
    return;
  }
  if (!isIsoTime(record.finished_at) || Date.parse(record.finished_at) < Date.parse(record.started_at)) {
    throw new TraceError("finished_at", "must be an ISO time not before started_at");
  }
}

// readRunRecord returns run.json, or undefined when the run has none; an unknown schema_version is refused (R24).
export function readRunRecord(path: string): RunRecord | undefined {
  const record = readJsonFile(path);
  if (record === undefined) {
    return undefined;
  }
  requireSchemaVersion(path, record, 1);
  return record as RunRecord;
}

// runTracePath returns <stateDirectory>/runs/<runId>/trace.jsonl.
export function runTracePath(stateDirectory: string, runId: string): string {
  requireRunId(runId);
  return join(stateDirectory, "runs", runId, "trace.jsonl");
}

// runRecordPath returns <stateDirectory>/runs/<runId>/run.json.
export function runRecordPath(stateDirectory: string, runId: string): string {
  requireRunId(runId);
  return join(stateDirectory, "runs", runId, "run.json");
}

// runOutputPath returns <stateDirectory>/runs/<runId>/outputs/<nodeId>.json.
export function runOutputPath(stateDirectory: string, runId: string, nodeId: string): string {
  requireRunId(runId);
  requireNodeId(nodeId);
  return join(stateDirectory, "runs", runId, "outputs", `${nodeId}.json`);
}
