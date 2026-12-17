// ledger.ts is the lowest module of the effect runtime (spec S27 §4.1, D11).
// It holds the file helpers every other effect module shares (append a JSON line, read JSON lines,
// write a JSON file atomically), the run and node id checks, and the simulation ledger itself.
// A simulated write never reaches the outside world: the effect gate appends it here instead.

import fs from "node:fs";
import { dirname, join } from "node:path";
import { randomBytes } from "node:crypto";

// runtimeSchemaVersion is the schema_version every stored runtime record carries (D08).
export const runtimeSchemaVersion = 1;

// runIdPattern is the shape of a run id: run-<UTC date>T<UTC time>-<6 hex characters>.
export const runIdPattern = /^run-[0-9]{8}T[0-9]{6}-[0-9a-f]{6}$/;

// nodeIdPattern is the shape of a node id from the workflow spec.
export const nodeIdPattern = /^[a-z][a-z0-9_]*$/;

// runIdRandomByteCount is how many random bytes end a run id (6 hex characters).
const runIdRandomByteCount = 3;

// temporaryNameRandomByteCount is how many random bytes make a temp file name unique.
const temporaryNameRandomByteCount = 4;

// newlineByte is "\n" as a byte.
const newlineByte = 0x0a;

// RuntimeFileReason says why a runtime file could not be read or written.
export type RuntimeFileReason = "invalid_run_id" | "invalid_node_id" | "corrupt_line" | "unsupported_version" | "write_failed";

// RuntimeFileErrorDetails is what a RuntimeFileError is built from.
export interface RuntimeFileErrorDetails {
  path: string;
  reason: RuntimeFileReason;
  line?: number;
  cause?: unknown;
}

// RuntimeFileError is thrown when a runtime file or an id is not what the runtime expects.
export class RuntimeFileError extends Error {
  readonly code = "runtime_file_error";
  readonly path: string;
  readonly reason: RuntimeFileReason;
  readonly line: number | undefined;

  constructor(details: RuntimeFileErrorDetails) {
    super(runtimeFileErrorMessage(details), errorOptions(details.cause));
    this.name = "RuntimeFileError";
    this.path = details.path;
    this.reason = details.reason;
    this.line = details.line;
  }
}

// runtimeFileErrorMessage builds the one-line message of a RuntimeFileError.
function runtimeFileErrorMessage(details: RuntimeFileErrorDetails): string {
  if (details.reason === "invalid_run_id") {
    return `run id does not match ${runIdPattern.source}`;
  }
  if (details.reason === "invalid_node_id") {
    return `node id does not match ${nodeIdPattern.source}`;
  }
  if (details.reason === "corrupt_line") {
    return `${details.path}: line ${details.line} is not a JSON object`;
  }
  if (details.reason === "unsupported_version") {
    return `${details.path}: line ${details.line ?? 1} has a schema_version other than ${runtimeSchemaVersion}`;
  }
  return `${details.path}: the write failed`;
}

// errorOptions keeps a cause on an error only when there is one.
export function errorOptions(cause: unknown): { cause: unknown } | undefined {
  if (cause === undefined) {
    return undefined;
  }
  return { cause };
}

// requireRunId throws invalid_run_id unless runId has the run id shape, so it can never point outside .forge/ (D09).
export function requireRunId(runId: string): void {
  if (typeof runId !== "string" || !runIdPattern.test(runId)) {
    throw new RuntimeFileError({ path: "", reason: "invalid_run_id" });
  }
}

// requireNodeId throws invalid_node_id unless nodeId has the node id shape.
export function requireNodeId(nodeId: string): void {
  if (typeof nodeId !== "string" || !nodeIdPattern.test(nodeId)) {
    throw new RuntimeFileError({ path: "", reason: "invalid_node_id" });
  }
}

// readNow calls now() and throws a RangeError when it does not give a valid Date.
export function readNow(now: () => Date): Date {
  const reading = now();
  if (!(reading instanceof Date) || Number.isNaN(reading.getTime())) {
    throw new RangeError("now() returned an invalid Date");
  }
  return reading;
}

// newRunId builds a run id from the UTC time and 3 random bytes, for example run-20261128T090000-3fa9c1.
export function newRunId(now: () => Date): string {
  const isoTime = readNow(now).toISOString();
  // "2026-11-28T09:00:00.000Z" → "20261128T090000"
  const compactTime = isoTime.slice(0, 19).replaceAll("-", "").replaceAll(":", "");
  const randomHex = randomBytes(runIdRandomByteCount).toString("hex");
  return `run-${compactTime}-${randomHex}`;
}

// isJsonObject reports whether a value is a JSON object: not null, not an array.
export function isJsonObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

// isBlankText reports whether a value is not a string, or only white space.
export function isBlankText(value: unknown): boolean {
  return typeof value !== "string" || value.trim() === "";
}

// isJsonValue reports whether a value can be written as JSON (canonicalJson does not throw for it).
export function isJsonValue(value: unknown): boolean {
  try {
    canonicalJson(value);
    return true;
  } catch {
    return false;
  }
}

// isIsoTime reports whether a value is a time string that Date can read.
export function isIsoTime(value: unknown): boolean {
  return typeof value === "string" && !Number.isNaN(Date.parse(value));
}

// appendJsonLine appends value as one JSON line to a JSONL file and fsyncs it before returning (R01).
// Missing folders are created. A line torn by an earlier kill is cut off first, and a failed write
// is cut back, so the file only ever holds whole lines. Every failure, the close included, becomes write_failed.
export function appendJsonLine(path: string, value: object): void {
  const line = `${JSON.stringify(value)}\n`;
  let fileDescriptor: number | undefined;
  try {
    fs.mkdirSync(dirname(path), { recursive: true });
    fileDescriptor = fs.openSync(path, "a+");
    writeWholeLine(path, fileDescriptor, line);
    // The descriptor is forgotten before the close, so a failed close is never followed by a second close.
    const writtenFileDescriptor = fileDescriptor;
    fileDescriptor = undefined;
    fs.closeSync(writtenFileDescriptor);
  } catch (cause) {
    closeWithoutThrowing(fileDescriptor);
    throw new RuntimeFileError({ path, reason: "write_failed", cause });
  }
}

// closeWithoutThrowing closes a descriptor after a failed write. The write error is the one the caller needs,
// so a second failure while closing is not thrown over it.
function closeWithoutThrowing(fileDescriptor: number | undefined): void {
  if (fileDescriptor === undefined) {
    return;
  }
  try {
    fs.closeSync(fileDescriptor);
  } catch {
    // The write error is rethrown by the caller; the close error adds nothing the user can act on.
  }
}

// writeWholeLine writes one line with a single write and fsyncs it; on any failure the file is cut back to its old size.
function writeWholeLine(path: string, fileDescriptor: number, line: string): void {
  const sizeBefore = cutTornLastLine(path, fileDescriptor);
  const bytes = Buffer.from(line, "utf8");
  try {
    const writtenByteCount = fs.writeSync(fileDescriptor, bytes, 0, bytes.length);
    if (writtenByteCount !== bytes.length) {
      throw new Error(`short write: ${writtenByteCount} of ${bytes.length} bytes`);
    }
    fs.fsyncSync(fileDescriptor);
  } catch (writeError) {
    cutBackWithoutThrowing(fileDescriptor, sizeBefore);
    throw writeError;
  }
}

// cutBackWithoutThrowing cuts the file back to its size before a failed write. If even that fails, the write error
// is still the one rethrown; a torn last line left behind is skipped by readJsonLines and cut by the next append.
function cutBackWithoutThrowing(fileDescriptor: number, sizeBefore: number): void {
  try {
    fs.ftruncateSync(fileDescriptor, sizeBefore);
  } catch {
    // The write error says what went wrong; the cut-back error would hide it.
  }
}

// cutTornLastLine removes any bytes after the last "\n" (a write torn by a kill) and returns the new file size.
function cutTornLastLine(path: string, fileDescriptor: number): number {
  const size = fs.fstatSync(fileDescriptor).size;
  if (size === 0) {
    return 0;
  }
  const lastByte = Buffer.alloc(1);
  fs.readSync(fileDescriptor, lastByte, 0, 1, size - 1);
  if (lastByte[0] === newlineByte) {
    return size;
  }
  // A torn line is rare, so reading the whole file here is fine.
  const content = fs.readFileSync(path);
  const sizeWithoutTornLine = content.lastIndexOf(newlineByte) + 1;
  fs.ftruncateSync(fileDescriptor, sizeWithoutTornLine);
  return sizeWithoutTornLine;
}

// readJsonLines returns the JSON objects of a JSONL file in file order (R02).
// A missing file has no records. A last line without "\n" was torn by a kill and is skipped.
// Any other line that is not a JSON object throws corrupt_line with its 1-based number.
export function readJsonLines(path: string): object[] {
  const content = readTextIfPresent(path);
  if (content === undefined) {
    return [];
  }
  const lines = content.split("\n");
  // The piece after the last "\n" is "" for a clean file, or a torn line: either way it is dropped.
  lines.pop();
  const records: object[] = [];
  for (let index = 0; index < lines.length; index += 1) {
    records.push(parseJsonObject(path, lines[index], index + 1));
  }
  return records;
}

// readTextIfPresent reads a file as UTF-8 text, or returns undefined when it does not exist.
function readTextIfPresent(path: string): string | undefined {
  try {
    return fs.readFileSync(path, "utf8");
  } catch (readError) {
    if (isMissingFileError(readError)) {
      return undefined;
    }
    throw readError;
  }
}

// isMissingFileError reports whether an fs error means "no such file".
function isMissingFileError(error: unknown): boolean {
  return isJsonObject(error) && error.code === "ENOENT";
}

// parseJsonObject parses one line, or throws corrupt_line when it is not a JSON object.
function parseJsonObject(path: string, text: string, lineNumber: number): object {
  let parsed: unknown;
  try {
    parsed = JSON.parse(text);
  } catch (cause) {
    throw new RuntimeFileError({ path, reason: "corrupt_line", line: lineNumber, cause });
  }
  if (!isJsonObject(parsed)) {
    throw new RuntimeFileError({ path, reason: "corrupt_line", line: lineNumber });
  }
  return parsed;
}

// requireSchemaVersion throws unsupported_version unless a stored record carries schema_version 1 (D08).
export function requireSchemaVersion(path: string, record: object, lineNumber: number): void {
  if ((record as Record<string, unknown>).schema_version !== runtimeSchemaVersion) {
    throw new RuntimeFileError({ path, reason: "unsupported_version", line: lineNumber });
  }
}

// readVersionedJsonLines reads a JSONL file and checks that every record carries schema_version 1.
export function readVersionedJsonLines(path: string): object[] {
  const records = readJsonLines(path);
  for (let index = 0; index < records.length; index += 1) {
    requireSchemaVersion(path, records[index], index + 1);
  }
  return records;
}

// writeJsonFileAtomically writes value to <path>.<pid>.<random hex>.tmp, fsyncs it and renames it over path (R03),
// so a reader sees the old file or the new one, never a mix. On failure the temp file is removed.
export function writeJsonFileAtomically(path: string, value: object): void {
  writeTextFileAtomically(path, JSON.stringify(value));
}

// writeTextFileAtomically writes content the same way; a step output uses it, because it may be any JSON value.
export function writeTextFileAtomically(path: string, content: string): void {
  const temporaryPath = `${path}.${process.pid}.${randomBytes(temporaryNameRandomByteCount).toString("hex")}.tmp`;
  try {
    fs.mkdirSync(dirname(path), { recursive: true });
    writeAndSyncNewFile(temporaryPath, content);
    fs.renameSync(temporaryPath, path);
  } catch (cause) {
    fs.rmSync(temporaryPath, { force: true });
    throw new RuntimeFileError({ path, reason: "write_failed", cause });
  }
}

// writeAndSyncNewFile creates a new file, writes content to it and fsyncs it.
function writeAndSyncNewFile(path: string, content: string): void {
  const fileDescriptor = fs.openSync(path, "wx");
  try {
    const bytes = Buffer.from(content, "utf8");
    const writtenByteCount = fs.writeSync(fileDescriptor, bytes, 0, bytes.length);
    if (writtenByteCount !== bytes.length) {
      throw new Error(`short write: ${writtenByteCount} of ${bytes.length} bytes`);
    }
    fs.fsyncSync(fileDescriptor);
  } finally {
    fs.closeSync(fileDescriptor);
  }
}

// readJsonFile reads a whole JSON file. A missing file is undefined; anything but a JSON object is corrupt_line 1.
export function readJsonFile(path: string): object | undefined {
  const content = readTextIfPresent(path);
  if (content === undefined) {
    return undefined;
  }
  return parseJsonObject(path, content, 1);
}

// canonicalJson writes a value as JSON with object keys sorted at every level and no spaces.
// It follows JSON.stringify for odd values (toJSON, NaN → null, undefined dropped) and throws a TypeError
// when the value cannot be written as JSON at all (undefined, a BigInt, a circular object).
export function canonicalJson(value: unknown): string {
  return canonicalJsonOfPlainValue(toPlainJsonValue(value));
}

// toPlainJsonValue turns a value into the plain JSON tree JSON.stringify would write, or throws a TypeError.
function toPlainJsonValue(value: unknown): unknown {
  let text: string | undefined;
  try {
    text = JSON.stringify(value);
  } catch (cause) {
    throw new TypeError("the value cannot be written as JSON", { cause });
  }
  if (text === undefined) {
    throw new TypeError("the value cannot be written as JSON");
  }
  return JSON.parse(text);
}

// canonicalJsonOfPlainValue writes a plain JSON tree with sorted keys. Building the text by hand keeps a
// "__proto__" key as plain data.
function canonicalJsonOfPlainValue(value: unknown): string {
  if (Array.isArray(value)) {
    const items: string[] = [];
    for (const item of value) {
      items.push(canonicalJsonOfPlainValue(item));
    }
    return `[${items.join(",")}]`;
  }
  if (!isJsonObject(value)) {
    return JSON.stringify(value);
  }
  const members: string[] = [];
  for (const key of Object.keys(value).sort()) {
    members.push(`${JSON.stringify(key)}:${canonicalJsonOfPlainValue(value[key])}`);
  }
  return `{${members.join(",")}}`;
}

// LedgerEntry is one simulated write in sim/<run-id>/ledger.jsonl.
export interface LedgerEntry {
  schema_version: 1;
  at: string;
  run_id: string;
  node_id: string;
  connector: string;
  operation: string;
  effects: "write" | "external_write";
  payload: unknown;
  idempotency_key: string;
}

// LedgerEntryInput is a ledger entry before the schema_version is added.
export type LedgerEntryInput = Omit<LedgerEntry, "schema_version">;

// appendLedger checks an entry, adds schema_version 1 and appends it to the ledger (R18).
// A bad run or node id is a RuntimeFileError (R04). Any other bad field (time, blank text, effects, payload) is a
// TypeError on purpose, like canonicalJson: it is a programming error of the caller, because EffectGate checks
// every request before it gets here and turns a bad one into EffectGateError invalid_request.
export function appendLedger(path: string, entry: LedgerEntryInput): LedgerEntry {
  requireValidLedgerEntry(entry);
  const storedEntry: LedgerEntry = {
    schema_version: runtimeSchemaVersion,
    at: entry.at,
    run_id: entry.run_id,
    node_id: entry.node_id,
    connector: entry.connector,
    operation: entry.operation,
    effects: entry.effects,
    payload: entry.payload,
    idempotency_key: entry.idempotency_key,
  };
  appendJsonLine(path, storedEntry);
  return storedEntry;
}

// requireValidLedgerEntry throws when an entry has a bad id, time, text field, effects value or payload.
function requireValidLedgerEntry(entry: LedgerEntryInput): void {
  requireRunId(entry.run_id);
  requireNodeId(entry.node_id);
  if (!isIsoTime(entry.at)) {
    throw new TypeError("ledger entry at must be an ISO time");
  }
  if (isBlankText(entry.connector) || isBlankText(entry.operation) || isBlankText(entry.idempotency_key)) {
    throw new TypeError("ledger entry connector, operation and idempotency_key must not be blank");
  }
  if (entry.effects !== "write" && entry.effects !== "external_write") {
    throw new TypeError("ledger entry effects must be write or external_write");
  }
  // canonicalJson throws a TypeError when the payload cannot be stored as JSON.
  canonicalJson(entry.payload);
}

// readLedger returns the ledger's entries in file order; an unknown schema_version is refused (R18).
export function readLedger(path: string): LedgerEntry[] {
  return readVersionedJsonLines(path) as LedgerEntry[];
}

// simulationLedgerPath returns <stateDirectory>/sim/<runId>/ledger.jsonl (R19).
export function simulationLedgerPath(stateDirectory: string, runId: string): string {
  requireRunId(runId);
  return join(stateDirectory, "sim", runId, "ledger.jsonl");
}
