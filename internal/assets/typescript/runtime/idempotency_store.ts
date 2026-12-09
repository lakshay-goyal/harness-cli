// idempotency_store.ts makes sure a write node never posts twice (spec S27 §4.2).
// It keeps an append-only JSONL log: "begun" (intent) is fsynced before the effect runs, "committed" (outcome)
// after it, and "released" when the connector refused the request so nothing happened (D01, D03).
// The latest record for a key decides what a later run may do.

import { join } from "node:path";
import {
  appendJsonLine,
  isJsonObject,
  readNow,
  readVersionedJsonLines,
  requireNodeId,
  requireRunId,
  RuntimeFileError,
  runtimeSchemaVersion,
} from "./ledger.ts";

// IdempotencyState is the latest state of a key; "absent" means the log has no record for it.
export type IdempotencyState = "absent" | "begun" | "committed" | "released";

// ReplayPolicy says whether a node's effect may run again after a crash left its key begun.
export type ReplayPolicy = "safe" | "unsafe";

// IdempotencyRecord is one line of the idempotency log.
export interface IdempotencyRecord {
  schema_version: 1;
  key: string;
  state: "begun" | "committed" | "released";
  at: string;
  run_id: string;
  node_id: string;
  outcome?: unknown;
}

// IdempotencyLookup is a key's latest state and the record that set it.
export interface IdempotencyLookup {
  state: IdempotencyState;
  record: IdempotencyRecord | undefined;
}

// IdempotencyContext names the run and node that write a record.
export interface IdempotencyContext {
  run_id: string;
  node_id: string;
}

// PerformOnceRequest is everything performOnce needs to know about one effect.
export interface PerformOnceRequest extends IdempotencyContext {
  key: string;
  replay: ReplayPolicy;
}

// PerformOnceResult says whether the effect ran, ran again, or was skipped, and its outcome.
export interface PerformOnceResult {
  status: "performed" | "replayed" | "skipped";
  outcome: unknown;
}

// IdempotencyReason says why the store refused a call.
export type IdempotencyReason =
  | "invalid_key"
  | "invalid_replay"
  | "not_begun"
  | "already_begun"
  | "already_committed"
  | "unresolved"
  | "outcome_not_json";

// IdempotencyErrorDetails is what an IdempotencyError is built from.
export interface IdempotencyErrorDetails {
  key: string;
  reason: IdempotencyReason;
  earlierRunId?: string;
  earlierNodeId?: string;
}

// IdempotencyError is thrown when the store refuses a key, a replay policy or an outcome.
export class IdempotencyError extends Error {
  readonly code = "idempotency_error";
  readonly key: string;
  readonly reason: IdempotencyReason;
  readonly earlierRunId: string | undefined;
  readonly earlierNodeId: string | undefined;

  constructor(details: IdempotencyErrorDetails) {
    super(idempotencyErrorMessage(details));
    this.name = "IdempotencyError";
    this.key = details.key;
    this.reason = details.reason;
    this.earlierRunId = details.earlierRunId;
    this.earlierNodeId = details.earlierNodeId;
  }
}

// idempotencyErrorMessage builds the one-line message of an IdempotencyError.
function idempotencyErrorMessage(details: IdempotencyErrorDetails): string {
  const quotedKey = JSON.stringify(details.key);
  if (details.reason === "unresolved") {
    return `effect for key ${quotedKey} in node ${details.earlierNodeId} (run ${details.earlierRunId}) may already have happened; replay is unsafe, so a human must resolve it`;
  }
  if (details.reason === "invalid_key") {
    return `an idempotency key must be a string of 1 to ${idempotencyKeyMaxBytes} UTF-8 bytes`;
  }
  if (details.reason === "invalid_replay") {
    return `replay for key ${quotedKey} must be "safe" or "unsafe"`;
  }
  if (details.reason === "outcome_not_json") {
    return `the outcome for key ${quotedKey} cannot be stored as JSON; the key stays begun`;
  }
  return `idempotency key ${quotedKey}: ${details.reason.replaceAll("_", " ")}`;
}

// idempotencyKeyMaxBytes is the longest key the store accepts, counted in UTF-8 bytes.
export const idempotencyKeyMaxBytes = 1024;

// lowestRefusalStatus and highestRefusalStatus bound the statuses that prove the connector refused the request.
const lowestRefusalStatus = 400;
const highestRefusalStatus = 499;

// IdempotencyStore reads one idempotency log and appends to it. It keeps the latest record of every key in memory.
export class IdempotencyStore {
  private readonly filePath: string;
  private readonly now: () => Date;
  private readonly latestRecords: Map<string, IdempotencyRecord>;
  // keysInFlight holds the keys whose effect is running in this process, so a second attempt is refused.
  private readonly keysInFlight: Set<string>;

  // The constructor reads the log once; a corrupt line or an unknown schema_version throws RuntimeFileError.
  constructor(filePath: string, now: () => Date) {
    this.filePath = filePath;
    this.now = now;
    this.latestRecords = loadLatestRecords(filePath);
    this.keysInFlight = new Set();
  }

  // lookup returns the key's latest state and record.
  lookup(key: string): IdempotencyLookup {
    requireValidKey(key);
    const record = this.latestRecords.get(key);
    if (record === undefined) {
      return { state: "absent", record: undefined };
    }
    return { state: record.state, record };
  }

  // begin durably records the intent to run an effect for an absent or released key (R06).
  begin(key: string, context: IdempotencyContext): void {
    requireValidKey(key);
    requireValidContext(context);
    const state = this.lookup(key).state;
    if (state === "begun") {
      throw new IdempotencyError({ key, reason: "already_begun" });
    }
    if (state === "committed") {
      throw new IdempotencyError({ key, reason: "already_committed" });
    }
    this.appendRecord(key, "begun", context, undefined);
  }

  // commit durably records the outcome of a begun key (R07).
  commit(key: string, outcome: unknown): void {
    requireValidKey(key);
    const begunRecord = this.latestRecords.get(key);
    if (begunRecord === undefined || begunRecord.state !== "begun") {
      throw new IdempotencyError({ key, reason: "not_begun" });
    }
    const storedOutcome = toStoredOutcome(key, outcome);
    this.appendRecord(key, "committed", begunRecord, storedOutcome);
  }

  // performOnce runs an effect at most once per key: skip it when committed, refuse an unsafe replay,
  // otherwise record intent, run it, and record the outcome (R09–R12).
  async performOnce(request: PerformOnceRequest, effect: () => Promise<unknown>): Promise<PerformOnceResult> {
    // 1. Check the request before anything is read or written.
    requireValidPerformOnceRequest(request);
    // 2. Refuse a second attempt while this process is still running the effect for the key.
    if (this.keysInFlight.has(request.key)) {
      throw new IdempotencyError({ key: request.key, reason: "already_begun" });
    }
    this.keysInFlight.add(request.key);
    try {
      // 3. A committed key already happened: return its stored outcome without running the effect.
      const { state, record } = this.lookup(request.key);
      if (state === "committed") {
        return { status: "skipped", outcome: record?.outcome };
      }
      // 4. A begun key may already have happened (a crash before commit): only a safe effect may run again.
      if (state === "begun" && request.replay === "unsafe") {
        throw unresolvedError(request.key, record);
      }
      // 5. Record the intent durably. A safe replay appends its own begun record, because begin refuses a begun key.
      if (state === "begun") {
        this.appendRecord(request.key, "begun", request, undefined);
      } else {
        this.begin(request.key, request);
      }
      // 6. Run the effect; a refused request (status 400–499) releases the key.
      const outcome = await this.runEffect(request, effect);
      // 7. Record the outcome, so a later run skips the effect.
      this.commit(request.key, outcome);
      if (state === "begun") {
        return { status: "replayed", outcome };
      }
      return { status: "performed", outcome };
    } finally {
      this.keysInFlight.delete(request.key);
    }
  }

  // runEffect calls the effect. When it fails with a 4xx status the key is released; any other failure keeps it begun.
  private async runEffect(request: PerformOnceRequest, effect: () => Promise<unknown>): Promise<unknown> {
    try {
      return await effect();
    } catch (effectError) {
      if (isRefusedRequest(effectError)) {
        this.releaseAfterRefusal(request, effectError as object);
      }
      throw effectError;
    }
  }

  // releaseAfterRefusal appends a released record. If that write fails the key stays begun, which is the safe side,
  // and the connector error is what the caller must see, so the write error is not thrown. It is kept on the
  // connector error as releaseWriteError instead, so a later "unresolved" can be traced back to the disk fault.
  private releaseAfterRefusal(request: PerformOnceRequest, refusalError: object): void {
    try {
      this.appendRecord(request.key, "released", request, undefined);
    } catch (releaseWriteError) {
      // The key stays begun: an unsafe node then stops with "unresolved" instead of posting twice.
      attachReleaseWriteError(refusalError, releaseWriteError);
    }
  }

  // appendRecord appends one record and only then updates the in-memory map.
  private appendRecord(key: string, state: IdempotencyRecord["state"], context: IdempotencyContext, outcome: unknown): void {
    const record: IdempotencyRecord = {
      schema_version: runtimeSchemaVersion,
      key,
      state,
      at: readNow(this.now).toISOString(),
      run_id: context.run_id,
      node_id: context.node_id,
    };
    if (outcome !== undefined) {
      record.outcome = outcome;
    }
    appendJsonLine(this.filePath, record);
    this.latestRecords.set(key, record);
  }
}

// loadLatestRecords reads the log and keeps the last record of every key.
function loadLatestRecords(filePath: string): Map<string, IdempotencyRecord> {
  const latestRecords = new Map<string, IdempotencyRecord>();
  const records = readVersionedJsonLines(filePath);
  for (let index = 0; index < records.length; index += 1) {
    const record = requireStoredRecord(filePath, records[index], index + 1);
    latestRecords.set(record.key, record);
  }
  return latestRecords;
}

// requireStoredRecord throws corrupt_line unless a log line has a string key and a known state.
function requireStoredRecord(filePath: string, record: object, lineNumber: number): IdempotencyRecord {
  const fields = record as Record<string, unknown>;
  const hasKnownState = fields.state === "begun" || fields.state === "committed" || fields.state === "released";
  if (typeof fields.key !== "string" || !hasKnownState) {
    throw new RuntimeFileError({ path: filePath, reason: "corrupt_line", line: lineNumber });
  }
  return record as IdempotencyRecord;
}

// requireValidKey throws invalid_key unless key is a string of 1 to 1024 UTF-8 bytes.
function requireValidKey(key: string): void {
  if (typeof key !== "string") {
    throw new IdempotencyError({ key: String(key), reason: "invalid_key" });
  }
  const byteCount = Buffer.byteLength(key, "utf8");
  if (byteCount < 1 || byteCount > idempotencyKeyMaxBytes) {
    throw new IdempotencyError({ key, reason: "invalid_key" });
  }
}

// requireValidContext throws RuntimeFileError unless the run and node ids have their shapes.
function requireValidContext(context: IdempotencyContext): void {
  requireRunId(context.run_id);
  requireNodeId(context.node_id);
}

// requireValidPerformOnceRequest checks the key, the replay policy and the ids of a performOnce request.
function requireValidPerformOnceRequest(request: PerformOnceRequest): void {
  requireValidKey(request.key);
  if (request.replay !== "safe" && request.replay !== "unsafe") {
    throw new IdempotencyError({ key: request.key, reason: "invalid_replay" });
  }
  requireValidContext(request);
}

// unresolvedError builds the error for a begun key whose effect may not run again.
function unresolvedError(key: string, begunRecord: IdempotencyRecord | undefined): IdempotencyError {
  return new IdempotencyError({ key, reason: "unresolved", earlierRunId: begunRecord?.run_id, earlierNodeId: begunRecord?.node_id });
}

// toStoredOutcome returns the outcome as it will read back from JSON, or throws outcome_not_json.
// An undefined outcome is stored as no outcome at all.
function toStoredOutcome(key: string, outcome: unknown): unknown {
  let text: string | undefined;
  try {
    text = JSON.stringify(outcome);
  } catch {
    throw new IdempotencyError({ key, reason: "outcome_not_json" });
  }
  if (text === undefined) {
    return undefined;
  }
  return JSON.parse(text);
}

// isRefusedRequest reports whether a thrown value carries an integer status from 400 to 499:
// the connector answered "no", so nothing happened and the key may be released (D03).
function isRefusedRequest(thrown: unknown): boolean {
  if (!isJsonObject(thrown)) {
    return false;
  }
  const status = thrown.status;
  return Number.isInteger(status) && (status as number) >= lowestRefusalStatus && (status as number) <= highestRefusalStatus;
}

// attachReleaseWriteError adds the failed release write to the connector error as a non-enumerable
// releaseWriteError property. The connector error stays the same object, so it is still the one rethrown (R12).
// An error that cannot take a new property is left as it is, because the connector error must never be replaced.
function attachReleaseWriteError(refusalError: object, releaseWriteError: unknown): void {
  if (!Object.isExtensible(refusalError) || Object.hasOwn(refusalError, "releaseWriteError")) {
    return;
  }
  Object.defineProperty(refusalError, "releaseWriteError", { value: releaseWriteError, enumerable: false, writable: true, configurable: true });
}

// idempotencyStorePath returns <stateDirectory>/idempotency.jsonl, the log live runs share (D10).
export function idempotencyStorePath(stateDirectory: string): string {
  return join(stateDirectory, "idempotency.jsonl");
}

// simulationIdempotencyStorePath returns <stateDirectory>/sim/<runId>/idempotency.jsonl, so a simulation never
// marks a live key as done (D10).
export function simulationIdempotencyStorePath(stateDirectory: string, runId: string): string {
  requireRunId(runId);
  return join(stateDirectory, "sim", runId, "idempotency.jsonl");
}
