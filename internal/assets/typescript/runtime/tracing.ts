// tracing.ts leaves a trace of every node a run executes (spec S27 §4.4).
// Each node writes one span (start time, latency, hash of its inputs, output, cost, version, status) to
// runs/<run-id>/trace.jsonl, and the run itself is described by runs/<run-id>/run.json, written atomically.

import { createHash } from "node:crypto";
import { join } from "node:path";
import {
  appendJsonLine,
  canonicalJson,
  isBlankText,
  isIsoTime,
  readJsonFile,
  readNow,
  readVersionedJsonLines,
  requireNodeId,
  requireRunId,
  requireSchemaVersion,
  runtimeSchemaVersion,
  writeJsonFileAtomically,
} from "./ledger.ts";

// SpanStatus is how a node ended.
export type SpanStatus = "ok" | "error" | "skipped";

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
}

// OpenSpan is a span that started and has not finished yet.
export interface OpenSpan {
  run_id: string;
  node_id: string;
  version: string;
  inputs_hash: string;
  started_at: string;
  startedAtMilliseconds: number;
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
}

// spanOutputMaxBytes is the largest output JSON a span keeps; larger outputs become a marker (D13).
export const spanOutputMaxBytes = 65536;

// spanStatuses and runStatuses list the allowed status values.
const spanStatuses = ["ok", "error", "skipped"];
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
  };
}

// finishSpan checks how the node ended, reads the finish time and builds the span (R20, R22).
export function finishSpan(open: OpenSpan, result: SpanFinishDetails, now: () => Date): Span {
  requireSpanStatus(result.status);
  requireSpanCost(result.cost_usd);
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
  };
  // error_code describes a failure, so a span that did not fail never carries one (§4.4).
  if (result.status === "error" && result.error_code !== undefined) {
    span.error_code = result.error_code;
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

// appendSpan checks a span and appends it to the run's trace (R23).
export function appendSpan(path: string, span: Span): void {
  requireRunId(span.run_id);
  requireNodeId(span.node_id);
  requireSpanStatus(span.status);
  requireSpanCost(span.cost_usd);
  appendJsonLine(path, { ...span, schema_version: runtimeSchemaVersion });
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
