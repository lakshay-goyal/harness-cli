# S27 built: TypeScript runtime effects (idempotency, effect gate, ledger, tracing, connectors, approvals)

No Forge command, flag, exit code or environment variable was added, and nothing is wired in `internal/app/app.go`
or `internal/cli/root_command.go` (spec §8). S26's folder embed (`assets.TypeScriptRuntimeFiles`) picks the six
modules up with no Go change once both specs are merged; S34 copies them into `<project>/src/runtime/` and composes
the node wrapper `withRetry` (S26) → `IdempotencyStore.performOnce` → `EffectGate.perform` → connector.

## What was built

Six TypeScript modules in `internal/assets/typescript/runtime/`, runnable by Node ≥ 22.18 with type stripping
(erasable syntax only, `.ts` specifiers, `import type`, only `node:fs`, `node:path`, `node:crypto`). No module imports
an S26 module or an npm package statically; the MCP SDK is loaded by dynamic `import()` in live mode only.

### Files, by layer
| layer | file | what |
|---|---|---|
| shared file helpers + ledger | `ledger.ts` | `RuntimeFileError`; id checks (`requireRunId`, `requireNodeId`, `newRunId`); `readNow`; `appendJsonLine` (one write, fsync, torn-tail cut, failed write cut back), `readJsonLines`, `readVersionedJsonLines`, `writeJsonFileAtomically` (`<file>.<pid>.<hex>.tmp` + fsync + rename), `readJsonFile`, `canonicalJson`, `isJsonValue`; `appendLedger`, `readLedger`, `simulationLedgerPath` |
| idempotency | `idempotency_store.ts` | `IdempotencyStore` (`lookup`, `begin`, `commit`, `performOnce`), `IdempotencyError`, `idempotencyStorePath`, `simulationIdempotencyStorePath` |
| connectors | `connector_client.ts` | `ConnectorClient`; `createFixtureConnectorClient` (per-operation queue, `repeat`, canonical input match, recorded call copies); `createMcpConnectorClient` (live only, `Client` + `StdioClientTransport`, `callTool({ name, arguments })`); `ConnectorCallError`, `ConnectorConfigurationError`, `ConnectorFixtureError` |
| effect gate | `effect_gate.ts` | `EffectGate` (`simulate` → ledger, `live` → one connector call), `EffectGateError` |
| tracing | `tracing.ts` | `hashInputs`, `startSpan`, `finishSpan`, `appendSpan`, `readTrace`, `writeRunRecord`, `readRunRecord`, `runTracePath`, `runRecordPath`, `TraceError` |
| approvals | `approvals.ts` | `requestApproval`, `checkApproval`, `decideApproval`, `isApproved`, `approvalFilePath`, `ApprovalError` |

## Rules worth knowing
- Intent before effect: `performOnce` fsyncs a `begun` record before calling the effect and a `committed` record after.
  A committed key is `skipped`; a begun key (crash before commit) is replayed only with `replay: "safe"`, else
  `IdempotencyError` `unresolved` naming the earlier run and node. A second in-flight attempt in one process is
  `already_begun`.
- Only an integer `status` from 400 to 499 releases a key (the connector said no). 5xx, timeouts, tool errors and
  anything else keep it `begun`, so an `unsafe` node never posts twice. A failed release write keeps the key begun and
  still rethrows the connector error.
- The gate accepts only modes `live` (with a connector) and `simulate` (with a ledger path), and only `write` /
  `external_write` requests. Simulate mode has no connector call at all. Live mode refuses a request for a connector
  other than the gate's (`connector_mismatch`).
- Every stored record carries `schema_version: 1`; readers refuse any other version. Run and node ids are checked
  against the 06-contracts §8 patterns before any path is built. Times are `Date.toISOString()`.
- Span outputs larger than 64 KiB (UTF-8 bytes of their JSON) become `{ truncated, bytes, sha256 }`; outputs that are
  not JSON become `{ unserializable: true }`.
- Approvals fail closed: only `approved` lets a node go on. A decision or timeout re-reads the file and changes only a
  `pending` entry.
- Every error class has a fixed `code` (`runtime_file_error`, `idempotency_error`, `effect_gate_refused`,
  `trace_error`, `connector_call_failed`, `connector_not_configured`, `connector_fixture_error`, `approval_error`);
  messages never hold a payload, a response body or tool text.

## Data on disk (under the project's `.forge/`)
| file | writer | how |
|---|---|---|
| `idempotency.jsonl` | live runs | JSONL append, fsync |
| `sim/<run-id>/idempotency.jsonl` | simulations | JSONL append, fsync |
| `sim/<run-id>/ledger.jsonl` | simulate gate | JSONL append, fsync |
| `runs/<run-id>/trace.jsonl` | node spans | JSONL append, fsync |
| `runs/<run-id>/run.json` | run record | atomic write |
| `approvals/<run-id>.json` | human nodes (and S51's Go side) | atomic write |

## Tests
`node --test` in `internal/assets/typescript/runtime/`: 8 test files, 292 test cases, all passing on Node 24.22
(manifest rows T01–T49 and T51–T84 green, plus T85 from review finding F01; T50 is an e2e row handed to wire-wave-5, S45). TypeScript type checking
(`tsc`) did not run: no TypeScript compiler is installed and the runtime folder has no `package.json` (NOT RUN).

## How to try it
```bash
cd internal/assets/typescript/runtime
node --test              # 292 tests
cd - && make test-runtime   # prints "typescript-runtime: passed", or NOT RUN when node < 22.18
```
