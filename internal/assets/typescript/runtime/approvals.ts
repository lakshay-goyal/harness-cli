// approvals.ts lets a human node wait for a person to approve or reject what it will send (spec S27 §4.6).
// One file per run, approvals/<run-id>.json, holds one entry per human node. A request is made once per node,
// a pending entry turns timed_out at its deadline, and only an approved entry lets the node go on (D17).
// Every change re-reads the file and changes only a pending entry, so a decision is never overwritten (D18).

import { createHash } from "node:crypto";
import { join } from "node:path";
import {
  canonicalJson,
  isBlankText,
  isJsonObject,
  isJsonValue,
  readJsonFile,
  readNow,
  requireNodeId,
  requireRunId,
  requireSchemaVersion,
  RuntimeFileError,
  runtimeSchemaVersion,
  writeJsonFileAtomically,
} from "./ledger.ts";

// ApprovalStatus is where an approval stands.
export type ApprovalStatus = "pending" | "approved" | "rejected" | "timed_out";

// ApprovalEntry is one human node's approval.
export interface ApprovalEntry {
  node_id: string;
  status: ApprovalStatus;
  channel: string;
  summary: string;
  payload: unknown;
  // payload_sha256 is the hash of the payload the person saw; an approval counts only for exactly that payload.
  payload_sha256?: string;
  // not_known_yet lists the inputs of the next write that a later step makes ("send.items").
  not_known_yet?: string[];
  requested_at: string;
  timeout_at: string;
  decided_at?: string;
  decided_by?: string;
  reason?: string;
}

// ApprovalFile is approvals/<run-id>.json; its entries are sorted by node_id.
export interface ApprovalFile {
  schema_version: 1;
  run_id: string;
  entries: ApprovalEntry[];
}

// ApprovalRequest is what a human node asks a person to approve.
export interface ApprovalRequest {
  run_id: string;
  node_id: string;
  channel: string;
  summary: string;
  payload: unknown;
  notKnownYet?: string[];
  timeoutMilliseconds: number;
}

// ApprovalDecision is a person's answer.
export interface ApprovalDecision {
  run_id: string;
  decision: "approved" | "rejected";
  decided_by: string;
  reason?: string;
}

// ApprovalReason says why the approvals module refused a call.
export type ApprovalReason = "invalid_request" | "not_found" | "already_decided";

// ApprovalError is thrown when an approval request or decision is refused. Its message never holds the payload.
export class ApprovalError extends Error {
  readonly code = "approval_error";
  readonly nodeId: string;
  readonly reason: ApprovalReason;

  constructor(nodeId: string, reason: ApprovalReason, message: string) {
    super(message);
    this.name = "ApprovalError";
    this.nodeId = nodeId;
    this.reason = reason;
  }
}

// timeoutDecider is the decided_by value of an entry that timed out.
const timeoutDecider = "timeout";

// approvalFilePath returns <stateDirectory>/approvals/<runId>.json (R36).
export function approvalFilePath(stateDirectory: string, runId: string): string {
  requireRunId(runId);
  return join(stateDirectory, "approvals", `${runId}.json`);
}

// requestApproval adds a pending entry for a node, or returns the node's existing entry unchanged (R31).
export function requestApproval(path: string, request: ApprovalRequest, now: () => Date): ApprovalEntry {
  // 1. Check the request before anything is read or written.
  requireValidApprovalRequest(request);
  // 2. Work out when the request times out.
  const requestedAt = readNow(now);
  const timeoutAt = deadlineAfter(request, requestedAt);
  // 3. Load the run's approvals, or start an empty file.
  const approvalFile = loadApprovalFile(path, request);
  // 4. A re-run never asks twice: an existing entry is returned as it is.
  const existingEntry = findEntry(approvalFile, request.node_id);
  if (existingEntry !== undefined) {
    return existingEntry;
  }
  // 5. Add the pending entry and save the file atomically.
  const pendingEntry: ApprovalEntry = {
    node_id: request.node_id,
    status: "pending",
    channel: request.channel,
    summary: request.summary,
    payload: request.payload,
    payload_sha256: approvalPayloadHash(request.payload),
    requested_at: requestedAt.toISOString(),
    timeout_at: timeoutAt.toISOString(),
  };
  if (request.notKnownYet !== undefined && request.notKnownYet.length > 0) {
    pendingEntry.not_known_yet = request.notKnownYet;
  }
  saveWithEntry(path, approvalFile, pendingEntry);
  return pendingEntry;
}

// checkApproval returns a node's entry, first turning a pending entry whose deadline has come into timed_out (R32).
export function checkApproval(path: string, nodeId: string, now: () => Date): ApprovalEntry | undefined {
  // 1. Check the node id and read the time.
  requireNodeId(nodeId);
  const checkedAt = readNow(now);
  // 2. Find the node's entry; no file or no entry means there is nothing to check.
  const approvalFile = readApprovalFile(path);
  if (approvalFile === undefined) {
    return undefined;
  }
  const entry = findEntry(approvalFile, nodeId);
  if (entry === undefined) {
    return undefined;
  }
  // 3. Only a pending entry whose deadline is not after now changes.
  if (entry.status !== "pending" || Date.parse(entry.timeout_at) > checkedAt.getTime()) {
    return entry;
  }
  // 4. Mark it timed out and save the file atomically.
  const timedOutEntry: ApprovalEntry = { ...entry, status: "timed_out", decided_at: checkedAt.toISOString(), decided_by: timeoutDecider };
  saveWithEntry(path, approvalFile, timedOutEntry);
  return timedOutEntry;
}

// decideApproval approves or rejects a pending entry (R34). A missing or already decided entry changes nothing.
export function decideApproval(path: string, nodeId: string, decision: ApprovalDecision, now: () => Date): ApprovalEntry {
  // 1. Check the node id and the decision, and read the time.
  requireNodeId(nodeId);
  requireValidDecision(nodeId, decision);
  const decidedAt = readNow(now);
  // 2. Re-read the file and find the node's entry.
  const approvalFile = readApprovalFile(path);
  if (approvalFile === undefined) {
    throw new ApprovalError(nodeId, "not_found", `no approval was requested for node ${nodeId}`);
  }
  requireSameRun(nodeId, approvalFile, decision.run_id);
  const entry = findEntry(approvalFile, nodeId);
  if (entry === undefined) {
    throw new ApprovalError(nodeId, "not_found", `no approval was requested for node ${nodeId}`);
  }
  // 3. Only a pending entry may be decided; a decision or a timeout is never overwritten.
  if (entry.status !== "pending") {
    throw new ApprovalError(nodeId, "already_decided", `the approval for node ${nodeId} is already ${entry.status}`);
  }
  // 4. Record the decision and save the file atomically.
  const decidedEntry: ApprovalEntry = { ...entry, status: decision.decision, decided_at: decidedAt.toISOString(), decided_by: decision.decided_by };
  if (decision.reason !== undefined) {
    decidedEntry.reason = decision.reason;
  }
  saveWithEntry(path, approvalFile, decidedEntry);
  return decidedEntry;
}

// approvalPayloadHash returns the SHA-256 of the canonical JSON of a payload (keys sorted, no spaces).
export function approvalPayloadHash(payload: unknown): string {
  return createHash("sha256").update(canonicalJson(payload), "utf8").digest("hex");
}

// isApproved is true only for an approved entry; pending, rejected, timed_out and a missing entry fail closed (R33).
export function isApproved(entry: ApprovalEntry | undefined): boolean {
  return entry !== undefined && entry.status === "approved";
}

// requireValidApprovalRequest checks the ids, then the channel, summary, timeout and payload (R35).
function requireValidApprovalRequest(request: ApprovalRequest): void {
  requireRunId(request.run_id);
  requireNodeId(request.node_id);
  if (isBlankText(request.channel)) {
    throw invalidRequest(request.node_id, "channel must not be blank");
  }
  if (isBlankText(request.summary)) {
    throw invalidRequest(request.node_id, "summary must not be blank");
  }
  const timeout = request.timeoutMilliseconds;
  if (typeof timeout !== "number" || !Number.isSafeInteger(timeout) || timeout <= 0) {
    throw invalidRequest(request.node_id, "timeoutMilliseconds must be a positive whole number");
  }
  if (!isJsonValue(request.payload)) {
    throw invalidRequest(request.node_id, "payload cannot be stored as JSON");
  }
}

// requireValidDecision checks the run id, the decision and who decided.
function requireValidDecision(nodeId: string, decision: ApprovalDecision): void {
  requireRunId(decision.run_id);
  if (decision.decision !== "approved" && decision.decision !== "rejected") {
    throw invalidRequest(nodeId, "decision must be approved or rejected");
  }
  if (isBlankText(decision.decided_by)) {
    throw invalidRequest(nodeId, "decided_by must not be blank");
  }
  if (decision.reason !== undefined && typeof decision.reason !== "string") {
    throw invalidRequest(nodeId, "reason must be text");
  }
}

// invalidRequest builds the invalid_request error for a node.
function invalidRequest(nodeId: string, problem: string): ApprovalError {
  return new ApprovalError(nodeId, "invalid_request", `approval for node ${nodeId}: ${problem}`);
}

// deadlineAfter returns requestedAt + timeoutMilliseconds, or throws invalid_request when that is past the last valid Date.
function deadlineAfter(request: ApprovalRequest, requestedAt: Date): Date {
  const deadline = new Date(requestedAt.getTime() + request.timeoutMilliseconds);
  if (Number.isNaN(deadline.getTime())) {
    throw invalidRequest(request.node_id, "timeoutMilliseconds puts the deadline past the last valid date");
  }
  return deadline;
}

// loadApprovalFile reads the run's approvals file, or returns an empty one when there is none yet.
function loadApprovalFile(path: string, request: ApprovalRequest): ApprovalFile {
  const approvalFile = readApprovalFile(path);
  if (approvalFile === undefined) {
    return { schema_version: runtimeSchemaVersion, run_id: request.run_id, entries: [] };
  }
  requireSameRun(request.node_id, approvalFile, request.run_id);
  return approvalFile;
}

// readApprovalFile reads and checks an approvals file, or returns undefined when it does not exist.
function readApprovalFile(path: string): ApprovalFile | undefined {
  const stored = readJsonFile(path);
  if (stored === undefined) {
    return undefined;
  }
  requireSchemaVersion(path, stored, 1);
  if (!isJsonObject(stored) || !Array.isArray(stored.entries)) {
    throw new RuntimeFileError({ path, reason: "corrupt_line", line: 1 });
  }
  return stored as unknown as ApprovalFile;
}

// requireSameRun throws invalid_request when a request or decision names another run than the file.
function requireSameRun(nodeId: string, approvalFile: ApprovalFile, runId: string): void {
  if (approvalFile.run_id !== runId) {
    throw invalidRequest(nodeId, `run ${runId} does not own this approvals file`);
  }
}

// findEntry returns the node's entry, or undefined.
function findEntry(approvalFile: ApprovalFile, nodeId: string): ApprovalEntry | undefined {
  for (const entry of approvalFile.entries) {
    if (entry.node_id === nodeId) {
      return entry;
    }
  }
  return undefined;
}

// saveWithEntry puts the entry in place of the node's old one, sorts the entries by node_id and writes the file atomically.
function saveWithEntry(path: string, approvalFile: ApprovalFile, newEntry: ApprovalEntry): void {
  const entries: ApprovalEntry[] = [];
  for (const entry of approvalFile.entries) {
    if (entry.node_id !== newEntry.node_id) {
      entries.push(entry);
    }
  }
  entries.push(newEntry);
  entries.sort(compareByNodeId);
  writeJsonFileAtomically(path, { schema_version: runtimeSchemaVersion, run_id: approvalFile.run_id, entries });
}

// compareByNodeId orders two entries by node_id.
function compareByNodeId(first: ApprovalEntry, second: ApprovalEntry): number {
  if (first.node_id < second.node_id) {
    return -1;
  }
  if (first.node_id > second.node_id) {
    return 1;
  }
  return 0;
}
