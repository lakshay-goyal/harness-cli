# S35 built: TypeScript simulation harness

No Forge command, flag, exit code or environment variable was added, and nothing is wired in `internal/app/app.go`
or `internal/cli/root_command.go` (spec §8: S35 adds no Go code). S26's folder embed (`assets.TypeScriptRuntimeFiles`)
picks the new `sim/` modules up with no Go change, and S34 copies them into `<project>/src/runtime/sim/`. The user
command `forge simulate` is S44's; the generated `main.ts --simulate` (S34) calls `runSimulationFromArguments`.

## What was built

Eight TypeScript modules in `internal/assets/typescript/runtime/sim/`, runnable by Node ≥ 22.18 with type stripping
(erasable syntax only, `.ts` specifiers, `import type`). They import only S26/S27 runtime modules, other `sim/`
modules and `node:` built-ins (`node:fs`, `node:path`, `node:crypto`). No sim module builds a live LLM client, a live
connector client or a `live` effect gate.

### The generated-project entry point
| entry | flags | output | exit codes |
|---|---|---|---|
| `node src/main.ts --simulate` (S34 wires it) | `--window <n>h\|<n>d` (required, ≤ 90d), `--start <RFC 3339>`, `--run-id <id>`, `--faults <file>`, `--seed <0…4294967295>`, `--project <dir>` | one stdout line; files in `.forge/sim/<run-id>/` | 0 completed (fires may have failed) · 1 aborted · 2 refused input |

stdout on success: `simulation run-20261130T000000-a1b2c3 completed: 5 fires, 5 succeeded, 0 failed, 5 ledger entries in .forge/sim/run-20261130T000000-a1b2c3`.
Every refusal or abort prints one `simulation: <message>` line to stderr and nothing to stdout.

### Files, by layer
| layer | file | what |
|---|---|---|
| errors | `simulation_errors.ts` | `SimulationError` (`reason`, `exitCode` 2, or 1 for `output_failed`), `SimulatedKillError` (`fire`, `attempt`, `call`), `quoteUserValue` (JSON-quoted, cut to 80 characters plus `…`), `messageOfFailure` |
| types (the seam) | `simulation_types.ts` | `SimulationWorkflow`, `SimulationTrigger`, `SimulationRunContext`, `SimulationRuntime`, `SimulationOptions`, `RuntimePaths`, `FaultPlan`/`FaultRule`, `TranscriptEvent`, `SimulationSummary`, `SimulationResult` |
| fault plan | `fault_plan.ts` | `parseFaultPlan`, `readFaultPlanFile` (rows P01–P11, one message per field naming the JSON path), `emptyFaultPlan`, limits |
| fault injection | `fault_injector.ts` | `drawFault` (pure: seed, fire, attempt, call, rule index), `createFaultInjector` (`beforeCall` → 429 / timeout, `afterCall` → kill, `requireAlive`, `isKilled`) |
| wrappers | `faulting_clients.ts` | `wrapRuntimeForFaults`, `createFaultingLlmClient` (site `anthropic`/`messages.create`), `createFaultingConnectorClient`, `createFaultingEffectGate`, `createKillAwareIdempotencyStore` |
| S27 binding | `simulation_runtime.ts` | `runtimePaths`, `createSimulationRuntime` (simulate gate → `ledger.jsonl`, store → `idempotency.jsonl`, fixture connector and LLM, every `now` = the virtual clock), `loadFixtureLlmClient` |
| transcript | `transcript.ts` | `createTranscriptWriter` (S27 `appendJsonLine`, `seq` from 1, virtual `at`) |
| driver | `run_simulation.ts` | `runSimulationFromArguments` (flags → options → run → one line), `runSimulation` (the feature story), `parseWindow`, `parseStart`, `planFireTimes`, `fireRunId`, `processIo`, limits |

## Rules worth knowing
- Every exit-2 refusal (flags, window, start, run id, seed, project, fault plan, trigger, no events, > 10 000 fires,
  existing run folder) happens before anything is written; only `run_exists` happens after `.forge/sim/` is made.
- Fires run one at a time in scheduled order on one `VirtualClock`. A fire due while the clock is already past it
  starts at once and records `late_by_ms`; the clock never goes back.
- Each attempt gets a fresh runtime (the idempotency store is read back from disk) wrapped for faults. Faults are
  drawn per call from `createSeededRandom(seedFromText("<seed>:<fire>:<attempt>:<call>:<rule index>"))`; exact
  `fire` + `call` rules hit attempt 1 only; the first matching rule wins.
- A 429 is S26 `ConnectorError` (with `retryAfterSeconds` when the rule has it); a timeout advances the clock by
  `timeout_seconds` (default 30) and throws S26 `TimeoutError`. Neither reaches the wrapped object.
- A kill lets the call finish, then throws `SimulatedKillError`; every later call, `begin`, `commit`, `performOnce`
  and `decideApproval` of that attempt throws it too. A killed attempt is restarted (same fire run id), whatever
  `runOnce` returned; a third kill fails the fire as `restart_limit`.
- Fire outcomes: `succeeded`; `workflow_failed` (runOnce returned failed); `retry_exhausted` / `unresolved` (thrown
  error named `RetryExhaustedError` / `IdempotencyError`); `uncaught_error` (anything else, odd results and
  non-Error values included). Messages are `<name>: <message>` cut to 300 characters.
- A failed transcript write, a failed ledger read or a failed summary write aborts the run (exit 1) and tries once to
  write `summary.json` with `status: "aborted"`; no `.tmp` file is left behind.
- Same workflow, fixtures, plan, seed, run id and start → byte-identical `transcript.jsonl`, `summary.json` and
  `ledger.jsonl`, under any local time zone.

## Data on disk (under the project)
| file | writer | how |
|---|---|---|
| `.forge/sim/<run-id>/transcript.jsonl` | driver | JSONL append, fsync (S27 helper) |
| `.forge/sim/<run-id>/summary.json` | driver | two-space JSON + `\n` to `summary.json.tmp`, fsync, rename |
| `.forge/sim/<run-id>/ledger.jsonl` | S27 simulate gate | JSONL append, fsync |
| `.forge/sim/<run-id>/idempotency.jsonl` | S27 store | JSONL append, fsync |
| `.forge/sim/<run-id>/trace.jsonl` | S34 node wrappers (path given in `runtime.traceFile`) | JSONL append |
| `tests/fixtures/llm_responses.json` (read) | user / S39 | JSON array of S26 `LlmResponse`; missing = no responses |
| `tests/fixtures/connector_responses.json` (read) | user / S39 | one S27 `ConnectorFixtureFile`; missing = no fixtures, every read fails closed |

## Tests
`node --test` in `internal/assets/typescript/runtime/`: 6 sim test files, 181 test cases, all passing on Node 24.22
(manifest rows T01–T38 and T41–T62 green; T39 and T40 are e2e rows handed to wire-wave-5, S45). The whole runtime
suite has 602 passing tests, from the runtime folder and from `/`. TypeScript type checking (`tsc`) did not run: no
TypeScript compiler is installed and the runtime folder has no `package.json` (NOT RUN).

## How to try it
```bash
cd internal/assets/typescript/runtime
node --test sim/*.test.ts     # 181 tests
cd - && make test-runtime     # prints "typescript-runtime: passed", or NOT RUN when node < 22.18
```
