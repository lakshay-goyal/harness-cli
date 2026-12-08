# S27 · TypeScript runtime effects (idempotency, effect gate, ledger, tracing, connectors, approvals)

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 3 · **Depends on:** S02
- **Requirements covered:** REQ-F06, REQ-SAFE04
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
A generated workflow (`06-contracts.md` §7) must never post twice, must never write to the outside world during
simulation, and must leave a trace of every node. The PRD's durable-execution lesson says to "commit intent before an
effect and the outcome after; replay only tools marked replay-safe" (00-prd.md:119). §8.3 says that "write nodes pass
through an idempotency check, so a retry can never post twice" and "each node writes a trace span" (00-prd.md:466).
§10.3 needs "exactly one effect in the stub ledger" after a fault injected after the effect (00-prd.md:613). REQ-SAFE04
and 05-architecture.md §8.4 say that in simulate mode "the effect gate writes to the ledger instead". None of this exists
today: `internal/` has no `assets/` folder (`06-context.md`, "Build and checks"), and no runtime file is written.

S27 builds the effect half of the TypeScript runtime: six modules under `internal/assets/typescript/runtime/`, each with a
`node --test` suite that needs no npm package. S26 builds the pure half in the same wave. S27 never imports an S26
module; anything that needs time takes `now: () => Date` (08-workflow.md:50).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN a runtime module appends a record to a JSONL file THE SYSTEM SHALL create missing parent folders, write the record as one JSON line ending in `\n` with a single write, and `fsync` the file before returning. |
| R02 | WHEN a runtime module reads a JSONL file THE SYSTEM SHALL return the records in file order, return no records for a missing file, and skip a final line that has no `\n` (a write torn by a kill). IF any other line is not a JSON object THEN it SHALL throw a `RuntimeFileError` naming the file and the line number. |
| R03 | WHEN a runtime module writes a whole JSON file THE SYSTEM SHALL write it to `<file>.<pid>.<random hex>.tmp` in the same folder, `fsync` it, and rename it over the target, so a reader sees the old or the new file, never a mix. |
| R04 | IF a run id does not match `^run-[0-9]{8}T[0-9]{6}-[0-9a-f]{6}$` or a node id does not match `^[a-z][a-z0-9_]*$` THEN every function that takes one SHALL throw a `RuntimeFileError` with reason `invalid_run_id` or `invalid_node_id` before touching any file. `newRunId(now)` SHALL build a valid id from the UTC time and 3 random bytes. |
| R05 | IF `now()` returns an invalid `Date` THEN the function that called it SHALL throw a `RangeError` and write nothing. |
| R06 | WHEN `IdempotencyStore.begin(key, context)` is called for a key that is absent or released THE SYSTEM SHALL durably append a `begun` record (key, run id, node id, time) before returning. |
| R07 | WHEN `IdempotencyStore.commit(key, outcome)` is called for a begun key THE SYSTEM SHALL durably append a `committed` record holding the JSON outcome. IF the key is not begun THEN it SHALL throw `IdempotencyError` with reason `not_begun`. |
| R08 | WHEN `IdempotencyStore.lookup(key)` is called THE SYSTEM SHALL return the key's latest state, `absent`, `begun`, `committed` or `released`, with the latest record. A new store built on the same file SHALL return the same states (crash and restart). |
| R09 | WHEN `performOnce(request, effect)` finds the key `committed` THE SYSTEM SHALL not call `effect` and SHALL return status `skipped` with the stored outcome. |
| R10 | WHEN `performOnce` finds the key `absent` or `released` THE SYSTEM SHALL call `begin`, then `effect`, then `commit` with the effect's result, and return status `performed`. |
| R11 | WHEN `performOnce` finds the key `begun` (a crash between intent and outcome) and the request's `replay` is `safe` THE SYSTEM SHALL append a new `begun` record, call `effect` again, commit, and return status `replayed`. IF `replay` is `unsafe` THEN it SHALL not call `effect` and SHALL throw `IdempotencyError` with reason `unresolved`, naming the key, node and run of the earlier `begun` record. |
| R12 | IF `effect` throws an error with a numeric `status` from 400 to 499 THEN `performOnce` SHALL append a `released` record (the connector refused the request, so nothing happened) and rethrow the same error. IF it throws any other error (5xx, timeout, unknown) THEN it SHALL leave the key `begun` and rethrow the same error. |
| R13 | IF a key is not a string of 1 to 1024 UTF-8 bytes, `replay` is not `safe` or `unsafe`, or the store file has a corrupt line THEN the store SHALL throw `IdempotencyError` (reason `invalid_key`, `invalid_replay`) or `RuntimeFileError` and SHALL not call `effect`. IF the effect's outcome is not JSON-serializable THEN `commit` SHALL throw `IdempotencyError` reason `outcome_not_json` and leave the key `begun`, because the effect already ran. |
| R14 | WHEN an `EffectGate` is built THE SYSTEM SHALL accept only mode `live` with a `ConnectorClient`, or mode `simulate` with a ledger path. IF the mode is anything else, or its required part is missing THEN it SHALL throw `EffectGateError` with reason `unknown_mode`, `missing_connector` or `missing_ledger`. |
| R15 | WHEN `EffectGate.perform(request)` runs in `simulate` mode THE SYSTEM SHALL append one `LedgerEntry` (§4.3) to the ledger and return status `captured`, and SHALL never call any connector, even when one was given. |
| R16 | WHEN `EffectGate.perform(request)` runs in `live` mode THE SYSTEM SHALL call `connector.call(operation, payload, { idempotencyKey })` exactly once and return status `performed` with the connector's result. It SHALL rethrow a connector error unchanged. |
| R17 | IF a request's `effects` is not `write` or `external_write`, or its run id, node id, connector, operation or idempotency key is invalid or blank, or its payload is not JSON-serializable THEN `perform` SHALL throw `EffectGateError` (reason `not_a_write`, `invalid_request`) and neither write the ledger nor call a connector. |
| R18 | WHEN `appendLedger(path, entry)` is called THE SYSTEM SHALL validate the entry, add `schema_version: 1`, and append it (R01). `readLedger(path)` SHALL return the entries (R02) and throw `RuntimeFileError` for an entry with an unknown `schema_version`. |
| R19 | WHEN `simulationLedgerPath(stateDirectory, runId)` is called THE SYSTEM SHALL return `<stateDirectory>/sim/<runId>/ledger.jsonl`, the path in 06-contracts.md §2. |
| R20 | WHEN `startSpan` and then `finishSpan` are called THE SYSTEM SHALL build a `Span` (§4.4) with `started_at` from `now()` at start, `latency_ms` = the whole milliseconds between the two `now()` readings (never negative), `inputs_hash` = `hashInputs(inputs)`, and the given output, cost, version and status. |
| R21 | WHEN `hashInputs(value)` is called THE SYSTEM SHALL return the SHA-256 of the canonical JSON of the value (object keys sorted at every level, no spaces) as 64 lowercase hex characters, so two inputs that differ only in key order hash the same. |
| R22 | IF a span's output is not JSON-serializable or its JSON is larger than 65536 bytes THEN `finishSpan` SHALL store `{ "truncated": true, "bytes": <n>, "sha256": "<hex>" }` (or `{ "unserializable": true }`) instead, so a trace line stays small. IF `cost_usd` is negative or not finite, or `status` is not `ok`, `error` or `skipped` THEN it SHALL throw `TraceError`. |
| R23 | WHEN `appendSpan(path, span)` is called THE SYSTEM SHALL append the span (R01) to `runs/<run-id>/trace.jsonl` (`runTracePath`). `readTrace(path)` SHALL return the spans (R02). |
| R24 | WHEN `writeRunRecord(path, record)` is called THE SYSTEM SHALL validate the `RunRecord` (§4.4) and write `runs/<run-id>/run.json` atomically (R03). `readRunRecord(path)` SHALL return it, or `undefined` for a missing file. |
| R25 | WHEN `createFixtureConnectorClient(fixtureFile)` is used THE SYSTEM SHALL answer each `call(operation, input)` with the next unused fixture for that operation (a fixture with `repeat: true` is never used up), record every call, and return the fixture's `result`. |
| R26 | WHEN the chosen fixture has a `failure` THE SYSTEM SHALL throw `ConnectorCallError` with kind `status` (and `status`, `retryAfterSeconds`), `timeout` or `malformed`, as the fixture says. |
| R27 | IF no fixture is left for an operation, or a fixture's `input` is given and does not equal the call input (canonical JSON), or the fixture file has `schema_version` other than 1 or an unknown failure form THEN the fixture client SHALL throw `ConnectorFixtureError` with reason `exhausted`, `input_mismatch`, `unsupported_version` or `invalid_fixture`. |
| R28 | WHEN `createMcpConnectorClient(options)` is called with mode `live` THE SYSTEM SHALL load the MCP client package only at that moment (dynamic `import`), start the server with `StdioClientTransport({ command, args })`, connect a `Client({ name, version })`, and return a `ConnectorClient` whose `call(operation, input)` is `client.callTool({ name: operation, arguments: input })` and whose `close()` closes the client. |
| R29 | IF the mode is not `live` THEN `createMcpConnectorClient` SHALL throw `ConnectorConfigurationError` with reason `not_live` without loading anything. IF the package cannot be loaded THEN reason `sdk_missing` with the install hint and the cause. IF the command is blank THEN reason `invalid_command`. |
| R30 | IF a tool result has `isError: true` THEN the MCP client SHALL throw `ConnectorCallError` with kind `tool_error`. IF the call input is not a plain JSON object THEN it SHALL throw `ConnectorCallError` with kind `invalid_input` without calling the server. |
| R31 | WHEN `requestApproval(path, request, now)` is called for a node with no entry in `approvals/<run-id>.json` THE SYSTEM SHALL add a `pending` entry with `requested_at`, `timeout_at` = requested time + `timeoutMilliseconds`, channel, summary and payload, and write the file atomically. IF an entry for that node already exists THEN it SHALL return that entry unchanged (a re-run never asks twice). |
| R32 | WHEN `checkApproval(path, nodeId, now)` finds a `pending` entry whose `timeout_at` is not after `now()` THE SYSTEM SHALL change it to `timed_out` (atomic write) and return it. Otherwise it SHALL return the entry as stored, or `undefined` when there is none. |
| R33 | WHEN `isApproved(entry)` is called THE SYSTEM SHALL return true only for status `approved`. `pending`, `rejected`, `timed_out` and a missing entry SHALL all count as not approved (fail closed). |
| R34 | WHEN `decideApproval(path, nodeId, decision, now)` is called for a `pending` entry THE SYSTEM SHALL set status `approved` or `rejected`, `decided_at`, `decided_by` and `reason`, and write atomically. IF the entry is missing or not pending THEN it SHALL throw `ApprovalError` with reason `not_found` or `already_decided` and change nothing. |
| R35 | IF an approval request has a blank channel or summary, a `timeoutMilliseconds` that is not a positive integer, or a payload that is not JSON-serializable, or the file has `schema_version` other than 1 THEN the approvals module SHALL throw `ApprovalError` (reason `invalid_request`) or `RuntimeFileError` and write nothing. |
| R36 | WHEN `approvalFilePath(stateDirectory, runId)` is called THE SYSTEM SHALL return `<stateDirectory>/approvals/<runId>.json`, the path in 06-contracts.md §2. |
| R37 | THE SYSTEM SHALL not import, statically or dynamically, any S26 module (`clock.ts`, `cron.ts`, `retry.ts`, `errors.ts`, `llm_client.ts`) or any npm package statically, from any S27 module. |
| R38 | THE SYSTEM SHALL keep every S27 module runnable by Node ≥ 22.18 type stripping: only erasable syntax, `.ts` import specifiers, `import type`, and only `node:` built-ins (`node:fs`, `node:path`, `node:crypto`, `node:util`, `node:os`, `node:child_process` in tests). |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Idempotency is an append-only JSONL log with three record states: `begun` (intent), `committed` (outcome) and `released` (the effect was refused). The latest record for a key decides. Each record is `fsync`ed before the effect starts, so a crash can never lose an intent whose effect ran. | PRD §5 (00-prd.md:119, "commit intent before an effect and the outcome after"); research.md #1 (recovery point committed before the foreign call); 05-architecture.md §7 (JSONL appended) |
| D02 | A key found `begun` means "the effect may have happened". `replay: safe` runs it again; `replay: unsafe` stops with `unresolved` and never guesses. | PRD §5 (00-prd.md:119, "replay only tools marked replay-safe"); SPEC-NOTES S27; 05-architecture.md §8.1 (fail closed) |
| D03 | An error with status 400–499 releases the key, because the connector answered "no" and nothing happened. That lets a 429 retry go ahead for an `unsafe` node. 5xx and timeouts leave the key `begun`, so an `unsafe` node never posts twice after a timeout. | PRD §7.2 (`contract_tests: [success, 401_reauth, 429_backoff, timeout_no_double_post]`, S05 spec :191); research.md #1; Q04 |
| D04 | `performOnce` is the only way a node wrapper should use the store. It is a method, not a generic helper: the outcome is stored as JSON, so it is `unknown`. | 06-contracts.md §7 (`begin`, `commit`, `lookup`); simple-code.md (no generics without a reason) |
| D05 | The effect gate decides by mode only. `simulate` appends to the ledger and returns a simulated result; it holds no code path that calls a connector. `live` calls the connector once. Any other mode, or a missing connector or ledger, throws when the gate is built. | REQ-SAFE04; 05-architecture.md §8.1, §8.4; SPEC-NOTES S27 ("unknown mode refuse") |
| D06 | The gate accepts `write` and `external_write` requests and refuses `read` and `none`. Reads go to the connector or fixtures directly. Treating `write` like `external_write` is the safe side. | S05 spec :84 (effect values); 05-architecture.md §8.1; Q03 |
| D07 | The gate does not retry and does not check idempotency. S34's node wrapper composes them in this order: `withRetry` (S26) → `store.performOnce` → `gate.perform` → connector. | 06-contracts.md §7 (`node.ts` = retry, idempotency, tracing, effect gate); 08-workflow.md:50 (never imports S26) |
| D08 | Every stored record carries `schema_version: 1`, and times are `Date.toISOString()` (UTC, milliseconds, `Z`), which Go reads as RFC 3339. | 05-architecture.md §7 ("every stored format has schema_version") |
| D09 | Run and node ids are checked against the 06-contracts §8 patterns before any path is built, so an id can never point outside `.forge/`. | 06-contracts.md §8; 05-architecture.md §8.2 (model-produced text is data) |
| D10 | Paths follow 06-contracts §2: `sim/<run-id>/ledger.jsonl`, `runs/<run-id>/trace.jsonl`, `runs/<run-id>/run.json`, `approvals/<run-id>.json`. The idempotency log is new: `idempotency.jsonl` for live runs and `sim/<run-id>/idempotency.jsonl` for a simulation, so a simulation never marks a live key as done. | 06-contracts.md §2; Q01 |
| D11 | Shared file helpers (`appendJsonLine`, `readJsonLines`, `writeJsonFileAtomically`, id checks, `RuntimeFileError`) live in `ledger.ts`, the lowest S27 module, because S27 owns no separate helper file. Temp files end in `.tmp`, which S02's Go `ListFiles` hides. | 08-workflow.md:50 (Owns); REFINEMENTS S02 (`ListFiles` hides `*.tmp`) |
| D12 | `inputs_hash` is SHA-256 over canonical JSON as bare 64-character lowercase hex, the S05 spec-hash form. | REFINEMENTS S05 (hash = sha256 canonical JSON, 64 lowercase hex, no prefix); Q09 |
| D13 | A span's output above 64 KiB is replaced by a truncation marker with its size and hash. | REFINEMENTS S07 (event data cap 64 KiB); Q08 |
| D14 | The MCP client uses the v2 split package `@modelcontextprotocol/client` (`Client`) and `@modelcontextprotocol/client/stdio` (`StdioClientTransport`), loaded by dynamic `import` through an injectable `loadSdk`. It is built only in live mode. Tests inject a fake module. | research.md #2; decisions.md D07 |
| D15 | A tool result with `isError: true` becomes `ConnectorCallError` kind `tool_error`, which has no status and is therefore not retried and does not release an idempotency key. | research.md #2 (`isError: true` on failure); D03 |
| D16 | S27 defines `ConnectorCallError` instead of importing S26's `ConnectorError`. S34's node wrapper maps kind `status` to `ConnectorError{status, retryAfterSeconds}` and kind `timeout` to `TimeoutError` before `withRetry` sees it. | 08-workflow.md:50 (never imports S26); S26 spec §4.1 |
| D17 | Approvals are one JSON file per run holding one entry per human node. A request is idempotent per node, a timeout turns `pending` into `timed_out`, and only `approved` lets the node go on. | 06-contracts.md §2 (`approvals/<run-id>.json`, S51 + S27); PRD §6 (00-prd.md:221, "timeout behavior; a reject path exists"); 05-architecture.md §8.1; Q07 |
| D18 | Before changing an approval, the module re-reads the file and changes only a `pending` entry. S51's Go `forge approve` follows the same rule, so a decision is never overwritten by a timeout written later. | 06-contracts.md §2 (two writers); 05-architecture.md §7 (atomic writes) |

## 4. Contracts
All files live in `internal/assets/typescript/runtime/`. They are embedded by S26's folder embed
(`assets.TypeScriptRuntimeFiles`, S26 spec §4.6) and copied into `<project>/src/runtime/` by S34. The names below refine
06-contracts.md §7 without renaming anything there.

### 4.1 `ledger.ts`: shared file helpers, ids and the ledger
```ts
export const runtimeSchemaVersion = 1;
export const runIdPattern = /^run-[0-9]{8}T[0-9]{6}-[0-9a-f]{6}$/;
export const nodeIdPattern = /^[a-z][a-z0-9_]*$/;

export type RuntimeFileReason = "invalid_run_id" | "invalid_node_id" | "corrupt_line" | "unsupported_version" | "write_failed";
export class RuntimeFileError extends Error {          // code "runtime_file_error"
  readonly path: string; readonly reason: RuntimeFileReason; readonly line: number | undefined;
  constructor(details: { path: string; reason: RuntimeFileReason; line?: number; cause?: unknown });
}   // message: `.forge/runs/…/trace.jsonl: line 7 is not a JSON object`

export function requireRunId(runId: string): void;     // RuntimeFileError invalid_run_id (path "")
export function requireNodeId(nodeId: string): void;   // RuntimeFileError invalid_node_id
export function readNow(now: () => Date): Date;        // RangeError on an invalid Date
export function newRunId(now: () => Date): string;     // run-20261128T090000-3fa9c1 (UTC, crypto.randomBytes(3))
export function appendJsonLine(path: string, value: object): void;            // R01
export function readJsonLines(path: string): object[];                         // R02
export function writeJsonFileAtomically(path: string, value: object): void;   // R03
export function readJsonFile(path: string): object | undefined;                // missing → undefined; bad JSON → RuntimeFileError corrupt_line (line 1)
export function canonicalJson(value: unknown): string;                         // sorted keys, no spaces; TypeError if not serializable

export interface LedgerEntry {
  schema_version: 1;
  at: string;               // ISO time from now()
  run_id: string;
  node_id: string;
  connector: string;
  operation: string;
  effects: "write" | "external_write";
  payload: unknown;         // JSON value, as the node would have sent it
  idempotency_key: string;
}
export function appendLedger(path: string, entry: Omit<LedgerEntry, "schema_version">): LedgerEntry;
export function readLedger(path: string): LedgerEntry[];
export function simulationLedgerPath(stateDirectory: string, runId: string): string;   // <state>/sim/<runId>/ledger.jsonl
```
Ledger line example (`.forge/sim/run-20261128T090000-3fa9c1/ledger.jsonl`):
```json
{"schema_version":1,"at":"2026-12-01T18:00:00.000Z","run_id":"run-20261128T090000-3fa9c1","node_id":"publish","connector":"x","operation":"create_post","effects":"external_write","payload":{"text":"Shipping notes for week 49"},"idempotency_key":"5f0c…e2"}
```
`appendJsonLine` opens with flag `a`, writes `JSON.stringify(value) + "\n"` in one `fs.writeSync`, then `fs.fsyncSync`
and `fs.closeSync` (in a `finally`). A failure becomes `RuntimeFileError` reason `write_failed` with the cause.

### 4.2 `idempotency_store.ts`
```ts
// imports appendJsonLine, readJsonLines, canonicalJson, readNow, requireRunId, requireNodeId from "./ledger.ts"
export type IdempotencyState = "absent" | "begun" | "committed" | "released";
export type ReplayPolicy = "safe" | "unsafe";
export interface IdempotencyRecord {
  schema_version: 1;
  key: string;
  state: "begun" | "committed" | "released";
  at: string;
  run_id: string;
  node_id: string;
  outcome?: unknown;        // only on committed
}
export interface IdempotencyLookup { state: IdempotencyState; record: IdempotencyRecord | undefined }
export interface IdempotencyContext { run_id: string; node_id: string }
export interface PerformOnceRequest extends IdempotencyContext { key: string; replay: ReplayPolicy }
export interface PerformOnceResult { status: "performed" | "replayed" | "skipped"; outcome: unknown }

export type IdempotencyReason = "invalid_key" | "invalid_replay" | "not_begun" | "already_begun" | "already_committed" | "unresolved" | "outcome_not_json";
export class IdempotencyError extends Error {           // code "idempotency_error"
  readonly key: string; readonly reason: IdempotencyReason;
  readonly earlierRunId: string | undefined; readonly earlierNodeId: string | undefined;
  constructor(details: { key: string; reason: IdempotencyReason; earlierRunId?: string; earlierNodeId?: string });
}   // unresolved message: `effect for key "…" in node publish (run run-…) may already have happened; replay is unsafe, so a human must resolve it`

export const idempotencyKeyMaxBytes = 1024;
export class IdempotencyStore {
  constructor(filePath: string, now: () => Date);      // reads the file once (R02); RuntimeFileError on a corrupt line
  lookup(key: string): IdempotencyLookup;
  begin(key: string, context: IdempotencyContext): void;   // absent/released → begun; begun → already_begun; committed → already_committed
  commit(key: string, outcome: unknown): void;             // begun → committed; otherwise not_begun
  performOnce(request: PerformOnceRequest, effect: () => Promise<unknown>): Promise<PerformOnceResult>;
}
export function idempotencyStorePath(stateDirectory: string): string;                           // <state>/idempotency.jsonl
export function simulationIdempotencyStorePath(stateDirectory: string, runId: string): string;  // <state>/sim/<runId>/idempotency.jsonl
```
The store keeps a `Map<string, IdempotencyRecord>` of latest records, loaded at construction and updated after each
successful append. `performOnce` order: validate request → lookup → `committed`: return `skipped` · `begun` + `unsafe`:
throw `unresolved` · `begun` + `safe`: append `begun`, run, commit, `replayed` · `absent`/`released`: begin, run, commit,
`performed`. The `safe` replay path appends its `begun` record directly (not through `begin`, which refuses `begun`).
A failing effect: numeric `status` 400–499 → append `released`, rethrow; anything else → rethrow, key stays `begun`.

Example log after a 429 and a successful retry, then a skipped second run:
```json
{"schema_version":1,"key":"5f0c…e2","state":"begun","at":"2026-12-01T18:00:00.000Z","run_id":"run-20261201T180000-0a1b2c","node_id":"publish"}
{"schema_version":1,"key":"5f0c…e2","state":"released","at":"2026-12-01T18:00:00.120Z","run_id":"run-20261201T180000-0a1b2c","node_id":"publish"}
{"schema_version":1,"key":"5f0c…e2","state":"begun","at":"2026-12-01T18:00:02.130Z","run_id":"run-20261201T180000-0a1b2c","node_id":"publish"}
{"schema_version":1,"key":"5f0c…e2","state":"committed","at":"2026-12-01T18:00:02.410Z","run_id":"run-20261201T180000-0a1b2c","node_id":"publish","outcome":{"post_id":"p-991"}}
```

### 4.3 `effect_gate.ts`
```ts
import type { ConnectorClient } from "./connector_client.ts";
export type EffectMode = "live" | "simulate";
export interface EffectRequest {
  run_id: string; node_id: string;
  connector: string; operation: string;
  effects: string;               // must be "write" or "external_write"
  payload: unknown;
  idempotency_key: string;
}
export interface EffectResult {
  mode: EffectMode;
  status: "performed" | "captured";
  result: unknown;               // live: the connector result; simulate: simulateResult(request) or { simulated: true }
  ledger_entry: LedgerEntry | undefined;   // simulate only
}
export interface EffectGateOptions {
  mode: string;                                  // checked, so a typo from config is refused
  now: () => Date;
  connector?: ConnectorClient;                   // required in live
  ledgerPath?: string;                           // required in simulate
  simulateResult?: (request: EffectRequest) => unknown;   // S35 may return a fake post id
}
export type EffectGateReason = "unknown_mode" | "missing_connector" | "missing_ledger" | "not_a_write" | "invalid_request" | "connector_mismatch";
export class EffectGateError extends Error {    // code "effect_gate_refused"
  readonly reason: EffectGateReason;
  constructor(reason: EffectGateReason, message: string);
}
export class EffectGate {
  readonly mode: EffectMode;
  constructor(options: EffectGateOptions);
  perform(request: EffectRequest): Promise<EffectResult>;
}
```
In live mode, `request.connector` must equal `connector.name`, else `connector_mismatch` (a node cannot write through a
connector it did not declare). The live call is `connector.call(request.operation, request.payload, { idempotencyKey: request.idempotency_key })`.

### 4.4 `tracing.ts`
```ts
export type SpanStatus = "ok" | "error" | "skipped";
export interface Span {
  schema_version: 1;
  run_id: string; node_id: string;
  started_at: string;          // ISO
  latency_ms: number;          // integer ≥ 0
  inputs_hash: string;         // 64 lowercase hex
  output: unknown;             // or a truncation marker (R22)
  cost_usd: number;            // ≥ 0
  version: string;             // the deployed version, e.g. "v1.2.0"
  status: SpanStatus;
  error_code?: string;         // the error's `code` or `name` when status is "error"; never its message
}
export interface OpenSpan { run_id: string; node_id: string; version: string; inputs_hash: string; started_at: string; startedAtMilliseconds: number }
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
export const spanOutputMaxBytes = 65536;
export class TraceError extends Error {        // code "trace_error"; field + reason
  readonly field: string; readonly reason: string;
  constructor(field: string, reason: string);
}
export function hashInputs(value: unknown): string;
export function startSpan(details: { run_id: string; node_id: string; version: string; inputs: unknown }, now: () => Date): OpenSpan;
export function finishSpan(open: OpenSpan, result: { status: SpanStatus; output: unknown; cost_usd: number; error_code?: string }, now: () => Date): Span;
export function appendSpan(path: string, span: Span): void;
export function readTrace(path: string): Span[];
export function writeRunRecord(path: string, record: RunRecord): void;
export function readRunRecord(path: string): RunRecord | undefined;
export function runTracePath(stateDirectory: string, runId: string): string;   // <state>/runs/<runId>/trace.jsonl
export function runRecordPath(stateDirectory: string, runId: string): string;  // <state>/runs/<runId>/run.json
```
Span line example:
```json
{"schema_version":1,"run_id":"run-20261201T180000-0a1b2c","node_id":"draft","started_at":"2026-12-01T18:00:00.000Z","latency_ms":1840,"inputs_hash":"9b1e…4c","output":{"text":"Shipping notes for week 49"},"cost_usd":0.0123,"version":"v1.2.0","status":"ok"}
```
`run.json` example:
```json
{"schema_version":1,"run_id":"run-20261201T180000-0a1b2c","version":"v1.2.0","spec_hash":"9f2c…","mode":"live","status":"waiting_approval","started_at":"2026-12-01T18:00:00.000Z"}
```

### 4.5 `connector_client.ts`
```ts
export interface ConnectorCallOptions { idempotencyKey?: string }
export interface ConnectorClient {
  readonly name: string;
  call(operation: string, input: unknown, options?: ConnectorCallOptions): Promise<unknown>;
  close(): Promise<void>;
}
export type ConnectorCallKind = "status" | "timeout" | "malformed" | "tool_error" | "invalid_input";
export class ConnectorCallError extends Error {       // code "connector_call_failed"
  readonly connector: string; readonly operation: string; readonly kind: ConnectorCallKind;
  readonly status: number | undefined; readonly retryAfterSeconds: number | undefined;
  constructor(details: { connector: string; operation: string; kind: ConnectorCallKind; status?: number; retryAfterSeconds?: number; cause?: unknown });
}   // message: `x.create_post failed: status 429` (never the response body or tool text)
export type ConnectorConfigurationReason = "not_live" | "sdk_missing" | "invalid_command";
export class ConnectorConfigurationError extends Error {   // code "connector_not_configured"
  readonly reason: ConnectorConfigurationReason;
  constructor(reason: ConnectorConfigurationReason, message: string, cause?: unknown);
}
export type ConnectorFixtureReason = "exhausted" | "input_mismatch" | "unsupported_version" | "invalid_fixture";
export class ConnectorFixtureError extends Error {        // code "connector_fixture_error"
  readonly connector: string; readonly operation: string; readonly reason: ConnectorFixtureReason;
  constructor(details: { connector: string; operation: string; reason: ConnectorFixtureReason });
}

// Fixture file (JSON). S39 decides where fixture files live; this module only reads the parsed object.
export interface ConnectorFixture {
  operation: string;
  input?: unknown;                     // when set, the call input must equal it (canonical JSON)
  result?: unknown;
  failure?: { status: number; retry_after_seconds?: number } | { timeout: true } | { malformed: true };
  repeat?: boolean;                    // true: never used up
}
export interface ConnectorFixtureFile { schema_version: 1; connector: string; calls: ConnectorFixture[] }
export interface FixtureConnectorClient extends ConnectorClient {
  readonly calls: Array<{ operation: string; input: unknown; idempotencyKey: string | undefined }>;
}
export function createFixtureConnectorClient(fixtureFile: ConnectorFixtureFile): FixtureConnectorClient;

export const mcpClientPackage = "@modelcontextprotocol/client";
export const mcpStdioTransportPackage = "@modelcontextprotocol/client/stdio";
export interface McpSdkModules {
  Client: new (info: { name: string; version: string }) => {
    connect(transport: unknown): Promise<void>;
    callTool(request: { name: string; arguments: Record<string, unknown> }): Promise<{ content?: unknown[]; isError?: boolean }>;
    close(): Promise<void>;
  };
  StdioClientTransport: new (options: { command: string; args: string[] }) => unknown;
}
export interface McpConnectorOptions {
  name: string;                 // connector name from the spec's `uses`
  mode: string;                 // must be "live"
  command: string; args: string[];
  clientVersion: string;        // the workflow version
  loadSdk?: () => Promise<McpSdkModules>;   // default: import both packages and take Client and StdioClientTransport
}
export async function createMcpConnectorClient(options: McpConnectorOptions): Promise<ConnectorClient>;
```
Fixture file example:
```json
{ "schema_version": 1, "connector": "x",
  "calls": [
    { "operation": "create_post", "failure": { "status": 429, "retry_after_seconds": 2 } },
    { "operation": "create_post", "input": { "text": "hello" }, "result": { "post_id": "p-1" } },
    { "operation": "list_posts", "result": { "posts": [] }, "repeat": true } ] }
```
The MCP client name passed to `Client` is `forge-workflow-<name>`. The `sdk_missing` message is
`live mode needs the npm package @modelcontextprotocol/client in the generated project; run npm install`.

### 4.6 `approvals.ts`
```ts
export type ApprovalStatus = "pending" | "approved" | "rejected" | "timed_out";
export interface ApprovalEntry {
  node_id: string;
  status: ApprovalStatus;
  channel: string;                 // from the spec's human.channel
  summary: string;                 // one line saying exactly what will happen
  payload: unknown;                // what the node will send if approved
  requested_at: string;
  timeout_at: string;
  decided_at?: string;
  decided_by?: string;             // "cli", "timeout", or a user name given by S51
  reason?: string;
}
export interface ApprovalFile { schema_version: 1; run_id: string; entries: ApprovalEntry[] }   // entries sorted by node_id
export interface ApprovalRequest { run_id: string; node_id: string; channel: string; summary: string; payload: unknown; timeoutMilliseconds: number }
export interface ApprovalDecision { run_id: string; decision: "approved" | "rejected"; decided_by: string; reason?: string }
export type ApprovalReason = "invalid_request" | "not_found" | "already_decided";
export class ApprovalError extends Error {     // code "approval_error"
  readonly nodeId: string; readonly reason: ApprovalReason;
  constructor(nodeId: string, reason: ApprovalReason, message: string);
}
export function approvalFilePath(stateDirectory: string, runId: string): string;   // <state>/approvals/<runId>.json
export function requestApproval(path: string, request: ApprovalRequest, now: () => Date): ApprovalEntry;
export function checkApproval(path: string, nodeId: string, now: () => Date): ApprovalEntry | undefined;
export function decideApproval(path: string, nodeId: string, decision: ApprovalDecision, now: () => Date): ApprovalEntry;
export function isApproved(entry: ApprovalEntry | undefined): boolean;
```
`approvals/run-20261201T180000-0a1b2c.json` example:
```json
{ "schema_version": 1, "run_id": "run-20261201T180000-0a1b2c",
  "entries": [ { "node_id": "approve", "status": "pending", "channel": "cli",
    "summary": "would post to x: \"Shipping notes for week 49\"",
    "payload": { "text": "Shipping notes for week 49" },
    "requested_at": "2026-12-01T18:00:03.000Z", "timeout_at": "2026-12-02T18:00:03.000Z" } ] }
```
A timeout writes `status: "timed_out"`, `decided_at` = now, `decided_by: "timeout"`.

No command, flag, exit code or environment variable is added. Every error class has a fixed `code` string so S34's
`main.ts` can map runtime failures to its process exit code.

## 5. Changes in build order
All paths are in the Owns cell (`internal/assets/typescript/runtime/{idempotency_store,effect_gate,ledger,tracing,connector_client,approvals}*.ts`).

| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/assets/typescript/runtime/ledger.ts | new | runtime | §4.1 helpers, ids, ledger | `internal/storage/local_file_store.go` (atomic write), S02 `AppendFile` rules |
| 2 | internal/assets/typescript/runtime/ledger.test.ts | new | test | T01–T08 | — |
| 3 | internal/assets/typescript/runtime/idempotency_store.ts | new | runtime | §4.2 | — |
| 4 | internal/assets/typescript/runtime/idempotency_store.test.ts | new | test | T09–T18 | — |
| 5 | internal/assets/typescript/runtime/idempotency_store_crash.test.ts | new | test | T19 (child process killed after the effect) | — |
| 6 | internal/assets/typescript/runtime/connector_client.ts | new | runtime | §4.5 | — |
| 7 | internal/assets/typescript/runtime/connector_client.test.ts | new | test | T20–T27, fake MCP modules in the test file | — |
| 8 | internal/assets/typescript/runtime/effect_gate.ts | new | runtime | §4.3 | — |
| 9 | internal/assets/typescript/runtime/effect_gate.test.ts | new | test | T28–T34 | — |
| 10 | internal/assets/typescript/runtime/tracing.ts | new | runtime | §4.4 | — |
| 11 | internal/assets/typescript/runtime/tracing.test.ts | new | test | T35–T40 | — |
| 12 | internal/assets/typescript/runtime/approvals.ts | new | runtime | §4.6 | — |
| 13 | internal/assets/typescript/runtime/approvals.test.ts | new | test | T41–T47 | — |
| 14 | internal/assets/typescript/runtime/effect_gate_boundaries.test.ts | new | test | T48–T49 (import scan, type-stripping load) | — |
| 15 | docs/features/002-forge-v1/built/S27-ts-runtime-effects.md | new | docs | what was built, test counts, NOT RUN lines | — |

Import graph: `ledger.ts` ← `idempotency_store.ts`, `effect_gate.ts`, `tracing.ts`, `approvals.ts`;
`connector_client.ts` → `ledger.ts` (`canonicalJson`); `effect_gate.ts` → `connector_client.ts` (type only). No cycle,
no S26 module. Tests create a temporary folder with `fs.mkdtempSync(path.join(os.tmpdir(), "forge-runtime-"))` and remove
it in `after`. Every test passes a fixed `now` (`() => new Date("2026-12-01T18:00:00.000Z")`) or a stepping fake.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | JSONL file whose last line lacks `\n` (`{"schema_ver`) | that line is skipped; earlier records are returned |
| E02 | a middle line is `not json` or `[1]` | `RuntimeFileError` `corrupt_line`, `line` = its 1-based number |
| E03 | appending into a folder that does not exist | folders are created; the line is written |
| E04 | the target folder is a file / not writable | `RuntimeFileError` `write_failed` with the cause; no partial line |
| E05 | atomic write fails at rename | the old file is unchanged; the `.tmp` file is removed |
| E06 | run id `../../etc`, `run-1`, `RUN-20261128T090000-3fa9c1`; node id `Publish`, `9x`, `a/b` | `invalid_run_id` / `invalid_node_id`; no file touched |
| E07 | `now` returns `new Date("x")` | `RangeError`; nothing written |
| E08 | committed key, `performOnce` again (second run, same input) | `skipped`, effect call count 0, stored outcome returned |
| E09 | process restarted after `begun` (no commit), `replay: unsafe` | `IdempotencyError` `unresolved` naming the earlier run and node; effect not called |
| E10 | same as E09 with `replay: safe` | effect called once more; status `replayed`; log has a second `begun` then `committed` |
| E11 | effect throws `{ status: 429 }` | `released` appended; the same error rethrown; the next `performOnce` performs the effect |
| E12 | effect throws `{ status: 503 }`, a timeout error, or `new Error("x")` | key stays `begun`; error rethrown; an `unsafe` retry then gets `unresolved` (timeout_no_double_post) |
| E13 | `commit` on an absent key; `begin` on a begun or committed key | `not_begun`; `already_begun`; `already_committed` |
| E14 | key `""`, a 1025-byte key | `invalid_key`; nothing written |
| E15 | outcome `{ n: 1n }` (BigInt) or a circular object | `outcome_not_json`; key stays `begun` (the effect already ran, so the key must not be released) |
| E16 | two stores on one file in one process | the second store, built after the first wrote, sees the first's records |
| E17 | gate mode `"Live"`, `""`, `"deploy"` | `EffectGateError` `unknown_mode` at construction |
| E18 | simulate gate built with a connector whose `call` throws if used | `perform` captures to the ledger; the connector call count is 0 |
| E19 | live gate without a connector; simulate gate without a ledger path | `missing_connector`; `missing_ledger` |
| E20 | request `effects: "read"` or `"none"` | `not_a_write`; no ledger line; no call |
| E21 | live request whose `connector` differs from `connector.name` | `connector_mismatch`; no call |
| E22 | live connector throws `ConnectorCallError` status 500 | rethrown unchanged; no ledger line |
| E23 | span `cost_usd` `-1`, `NaN`; status `"done"` | `TraceError`; nothing appended |
| E24 | span output of 70000 bytes; output with a BigInt | truncation marker with `bytes` and `sha256`; `{ "unserializable": true }` |
| E25 | `now` goes backwards between start and finish | `latency_ms` 0 |
| E26 | `hashInputs({b:1,a:[{d:2,c:3}]})` vs `hashInputs({a:[{c:3,d:2}],b:1})` | equal 64-hex strings |
| E27 | fixture 429 with `retry_after_seconds: 2` | `ConnectorCallError` kind `status`, status 429, `retryAfterSeconds` 2 |
| E28 | fixture used up; input differs; `schema_version: 2`; failure `{ "boom": true }` | `exhausted`; `input_mismatch`; `unsupported_version`; `invalid_fixture` |
| E29 | `repeat: true` fixture called 1000 times | the same result each time |
| E30 | MCP client with mode `simulate` | `not_live`; `loadSdk` call count 0 |
| E31 | `loadSdk` rejects | `sdk_missing`, install hint, cause kept |
| E32 | tool result `{ isError: true, content: [{ type: "text", text: "secret-ish detail" }] }` | `ConnectorCallError` `tool_error`; message does not contain the tool text |
| E33 | MCP `call` with input `[1,2]` or `"x"` | `invalid_input`; `callTool` not called |
| E34 | `requestApproval` twice for the same node | the second returns the first entry; the file has one entry |
| E35 | `checkApproval` at exactly `timeout_at` | `timed_out`, `decided_by: "timeout"`; `isApproved` false |
| E36 | `decideApproval` on a `timed_out` or `approved` entry | `already_decided`; file unchanged |
| E37 | `decideApproval` for a node with no entry | `not_found` |
| E38 | approval with blank summary, `timeoutMilliseconds` 0 or 1.5 | `invalid_request`; no file written |
| E39 | approval file with `schema_version: 2` | `RuntimeFileError` `unsupported_version` |
| E40 | a child process begins, performs the effect (ledger line), and is killed before commit | one ledger line; a new store sees `begun`; `unsafe` → `unresolved`; `safe` → second ledger line and `replayed` |

## 7. Test plan (TDD order)
TS tests use `node:test` and `node:assert/strict`, run by `node --test` in the runtime folder (S02 `make test-runtime`).
The test name column is the `test(...)` title.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01 | unit (TS) | appendJsonLine writes one fsynced line and creates folders | internal/assets/typescript/runtime/ledger.test.ts | E03; content ends with `\n` |
| T02 | R01 | unit (TS) | appendJsonLine reports a write failure without a partial line | internal/assets/typescript/runtime/ledger.test.ts | E04 |
| T03 | R02 | unit (TS) | readJsonLines skips a torn last line and rejects a corrupt middle line | internal/assets/typescript/runtime/ledger.test.ts | E01, E02, missing file → `[]` |
| T04 | R03 | unit (TS) | writeJsonFileAtomically replaces the file and leaves no temp file | internal/assets/typescript/runtime/ledger.test.ts | E05; no `*.tmp` left after success or failure |
| T05 | R04 | unit (TS) | run and node ids are checked before any path is built | internal/assets/typescript/runtime/ledger.test.ts | E06; `newRunId` matches the pattern and uses UTC |
| T06 | R05 | unit (TS) | an invalid now value stops the write | internal/assets/typescript/runtime/ledger.test.ts | E07 for `appendLedger` |
| T07 | R18 | unit (TS) | appendLedger stores a versioned entry and readLedger returns it | internal/assets/typescript/runtime/ledger.test.ts | §4.1 example round-trip; unknown version rejected |
| T08 | R19 | unit (TS) | simulationLedgerPath follows the contracts layout | internal/assets/typescript/runtime/ledger.test.ts | `<state>/sim/<run>/ledger.jsonl` |
| T09 | R06 | unit (TS) | begin records intent durably before returning | internal/assets/typescript/runtime/idempotency_store.test.ts | the line is in the file when `begin` returns |
| T10 | R07 | unit (TS) | commit records the outcome and requires begin | internal/assets/typescript/runtime/idempotency_store.test.ts | E13 |
| T11 | R08 | unit (TS) | lookup returns the latest state and survives a restart | internal/assets/typescript/runtime/idempotency_store.test.ts | four states; E16 |
| T12 | R09 | unit (TS) | performOnce skips an effect that was already committed | internal/assets/typescript/runtime/idempotency_store.test.ts | E08 |
| T13 | R10 | unit (TS) | performOnce begins runs and commits a new effect | internal/assets/typescript/runtime/idempotency_store.test.ts | log order begun → committed |
| T14 | R11 | unit (TS) | performOnce refuses to replay an unsafe effect after a crash | internal/assets/typescript/runtime/idempotency_store.test.ts | E09 |
| T15 | R11 | unit (TS) | performOnce replays a safe effect after a crash | internal/assets/typescript/runtime/idempotency_store.test.ts | E10 |
| T16 | R12 | unit (TS) | a refused request releases the key so a retry can run | internal/assets/typescript/runtime/idempotency_store.test.ts | E11 (§4.2 log example) |
| T17 | R12 | unit (TS) | an ambiguous failure keeps the key begun so an unsafe retry cannot double post | internal/assets/typescript/runtime/idempotency_store.test.ts | E12 |
| T18 | R13 | unit (TS) | invalid keys replay policies outcomes and files are refused | internal/assets/typescript/runtime/idempotency_store.test.ts | E14, E15, `replay: "maybe"`, corrupt file |
| T19 | R11, R15 | unit (TS) | a process killed after the effect leaves one ledger entry and replays only when safe | internal/assets/typescript/runtime/idempotency_store_crash.test.ts | E40, with `child_process.spawnSync(process.execPath, [script])` and `process.exit(137)` before commit |
| T20 | R25 | unit (TS) | the fixture client returns results in order and records calls | internal/assets/typescript/runtime/connector_client.test.ts | per-operation queues; `idempotencyKey` recorded |
| T21 | R25 | unit (TS) | a repeat fixture is never used up | internal/assets/typescript/runtime/connector_client.test.ts | E29 |
| T22 | R26 | unit (TS) | fixture failures become connector call errors | internal/assets/typescript/runtime/connector_client.test.ts | E27, timeout, malformed |
| T23 | R27 | unit (TS) | the fixture client fails closed on missing or mismatched fixtures | internal/assets/typescript/runtime/connector_client.test.ts | E28 |
| T24 | R28 | unit (TS) | the MCP client loads the SDK in live mode and calls tools by name | internal/assets/typescript/runtime/connector_client.test.ts | fake modules: transport options `{ command, args }`, `Client` info, `callTool({ name, arguments })`, `close` |
| T25 | R29 | unit (TS) | the MCP client refuses to start outside live mode or without a command | internal/assets/typescript/runtime/connector_client.test.ts | E30, blank command |
| T26 | R29 | unit (TS) | a missing MCP package gives an install hint | internal/assets/typescript/runtime/connector_client.test.ts | E31 |
| T27 | R30 | unit (TS) | MCP tool errors and bad inputs fail without leaking tool text | internal/assets/typescript/runtime/connector_client.test.ts | E32, E33 |
| T28 | R14 | unit (TS) | the effect gate refuses unknown modes and missing parts | internal/assets/typescript/runtime/effect_gate.test.ts | E17, E19 |
| T29 | R15 | unit (TS) | simulate mode captures the write in the ledger and never calls the connector | internal/assets/typescript/runtime/effect_gate.test.ts | E18; ledger line equals the request; `simulateResult` used when given |
| T30 | R16 | unit (TS) | live mode calls the connector once with the idempotency key | internal/assets/typescript/runtime/effect_gate.test.ts | fixture client `calls` length 1; key passed; no ledger file |
| T31 | R16 | unit (TS) | live mode rethrows connector errors unchanged | internal/assets/typescript/runtime/effect_gate.test.ts | E22 |
| T32 | R17 | unit (TS) | the gate refuses reads and invalid requests | internal/assets/typescript/runtime/effect_gate.test.ts | E20, E21, blank key, BigInt payload |
| T33 | R15, R12 | unit (TS) | a simulated double run with a fault after the effect leaves one ledger entry | internal/assets/typescript/runtime/effect_gate.test.ts | PRD §10.3 (00-prd.md:613): `performOnce` + simulate gate on an `unsafe` node: (a) fault thrown after capture, before commit → rerun throws `unresolved`; (b) fault after commit → rerun is `skipped`; ledger length 1 in both |
| T34 | R15 | unit (TS) | a simulation and a live run keep separate idempotency logs | internal/assets/typescript/runtime/effect_gate.test.ts | `simulationIdempotencyStorePath` ≠ `idempotencyStorePath`; a sim commit does not skip a live key |
| T35 | R20 | unit (TS) | a span records start time latency hash and result | internal/assets/typescript/runtime/tracing.test.ts | stepping `now`; E25 |
| T36 | R21 | unit (TS) | inputs hash ignores key order | internal/assets/typescript/runtime/tracing.test.ts | E26; known hash of `{}` = SHA-256 of `{}` |
| T37 | R22 | unit (TS) | large or unserializable outputs are replaced by a marker | internal/assets/typescript/runtime/tracing.test.ts | E24 |
| T38 | R22 | unit (TS) | invalid cost or status is refused | internal/assets/typescript/runtime/tracing.test.ts | E23 |
| T39 | R23 | unit (TS) | spans append to the run trace and read back | internal/assets/typescript/runtime/tracing.test.ts | `runTracePath`; §4.4 example |
| T40 | R24 | unit (TS) | the run record is written atomically and read back | internal/assets/typescript/runtime/tracing.test.ts | `runRecordPath`; missing → undefined; bad status → `TraceError` |
| T41 | R31 | unit (TS) | requesting approval writes one pending entry | internal/assets/typescript/runtime/approvals.test.ts | §4.6 example; `timeout_at` math |
| T42 | R31 | unit (TS) | requesting approval twice keeps the first entry | internal/assets/typescript/runtime/approvals.test.ts | E34 |
| T43 | R32 | unit (TS) | a pending approval times out at its deadline | internal/assets/typescript/runtime/approvals.test.ts | E35; before the deadline stays pending |
| T44 | R33 | unit (TS) | only an approved entry lets the node go on | internal/assets/typescript/runtime/approvals.test.ts | table over the four states and `undefined` |
| T45 | R34 | unit (TS) | a decision changes only a pending entry | internal/assets/typescript/runtime/approvals.test.ts | approve, reject, E36, E37 |
| T46 | R35 | unit (TS) | invalid approval requests and files are refused | internal/assets/typescript/runtime/approvals.test.ts | E38, E39, run id checked |
| T47 | R36 | unit (TS) | approvalFilePath follows the contracts layout | internal/assets/typescript/runtime/approvals.test.ts | `<state>/approvals/<run>.json` |
| T48 | R37 | unit (TS) | effect modules never import the core runtime modules or npm packages statically | internal/assets/typescript/runtime/effect_gate_boundaries.test.ts | scans the six S27 files: no `./clock.ts`, `./cron.ts`, `./retry.ts`, `./errors.ts`, `./llm_client.ts`; no static `from "@…"` or bare package |
| T49 | R38 | unit (TS) | every effect module loads under type stripping | internal/assets/typescript/runtime/effect_gate_boundaries.test.ts | dynamic `import()` of each S27 module on Node ≥ 22.18 |
| T50 | R15, R31 | e2e (handed to wire-wave-5, S45, which wires S44 `forge simulate`) | a simulated run of a compiled workflow writes the ledger and no live call | tests/e2e/wave_05_e2e_test.go (S45) | real binary: `forge simulate` on the x-posting fixture → `.forge/sim/<run>/ledger.jsonl` has the posts; no connector process started |

## 8. Out of scope
- Retry, backoff, clocks, cron and the LLM client (S26). S27 does not import them (R37).
- Composing the node wrapper (`withRetry` → `performOnce` → `EffectGate.perform`, mapping `ConnectorCallError` to S26's
  `ConnectorError`/`TimeoutError`, writing spans and `run.json`), choosing the mode from `--run-once`/`--simulate`, and
  adding `@modelcontextprotocol/client` to the generated `package.json` (S34).
- The simulation driver, fault plans and kill/restart loop (S35); the Go side of approvals, runs and logs (`forge approvals`,
  `approve`, `reject`, `runs`, `logs`) and the rule that only one live run runs at a time (S51).
- Passing environment variables or secrets to an MCP server process (Q06), HTTP MCP transports, and connector auth.
- Compacting or expiring old idempotency records (Q05). Redacting secrets in trace outputs: Go's S13 redactor runs when
  Forge reads traces (S51, S55).
- Wiring: S27 has no command and no service. Wire-wave-3 (S28) registers nothing for it; the T50 binary scenario belongs to
  wire-wave-5 (S45), which wires `forge simulate` (S44).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Where does the idempotency log live? 06-contracts §2 lists no file for it. | `.forge/idempotency.jsonl` for live runs (it must outlive one run, so a later run skips a done key) and `.forge/sim/<run-id>/idempotency.jsonl` for a simulation. 06-contracts §2 now lists both rows (writer S27 runtime; readers S35, S44, S51), so this is settled. |
| Q02 | Should the store lock its file against two processes? | No lock. S51 must never start a live run while another runs; recorded for S51. |
| Q03 | Do `write` (not external) effects pass through the gate? | Yes, the same as `external_write` (safe side). |
| Q04 | Which failures prove that an effect did not happen? | Only status 400–499 (the service refused the request). 5xx, timeouts, tool errors and unknown errors leave the key `begun`. |
| Q05 | Should old idempotency records expire? | No expiry or compaction in v1; the file grows by two lines per write. |
| Q06 | Should the MCP transport pass `env` (for example API tokens) to the server? The doc page read does not show an `env` option. | Not passed. S34/S51 decide with the docs of the pinned package version. |
| Q07 | What does an approval timeout mean? | Not approved: `timed_out` counts as a rejection (fail closed). |
| Q08 | How large may a trace output be? | 64 KiB, the S07 event data cap; larger outputs become a marker with size and hash. |
| Q09 | Hash format: bare hex (S04/S05) or `sha256:<hex>` (S14)? REFINEMENTS flags the split. | Bare 64-character lowercase hex, like S04, S05 and S14 after review (settled feature-wide: never `sha256:`-prefixed). |

## 10. Verification
```bash
(cd internal/assets/typescript/runtime && node --test)
make test-runtime        # prints "typescript-runtime: NOT RUN (<reason>)" when node ≥ 22.18 is missing
go build ./...           # S26's folder embed picks up the new files with no Go change
make verify
```
S27's tests run without S26's files present: no S27 test imports an S26 module. The built note lists every TS test
count and says NOT RUN for any suite that did not run.

## 11. Research notes
- Durable intent before the effect, outcome after, refuse a second in-flight attempt, pass the key to the connector (research.md #1).
- MCP v2 client names (`Client`, `StdioClientTransport`, `callTool({ name, arguments })`, `isError`, `close`) taken from the SDK's first-client guide (research.md #2).
- Erasable TypeScript only, `.ts` specifiers (research.md #3).
- See `.work/S27/research.md`.
