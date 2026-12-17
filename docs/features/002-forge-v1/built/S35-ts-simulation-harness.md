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
| `node src/main.ts --simulate` (S34 wires it) | `--window <n>h\|<n>d` (required, ≤ 90d), `--start <RFC 3339>`, `--run-id <id>`, `--faults <file>`, `--seed <0…4294967295>`, `--project <dir>` | one stdout line; files in `.forge/sim/<run-id>/` | 0 completed (a failed fire is excused only when the injected fault itself caused it: the same step, the injected error; a kill or timeout at a write with replay `unsafe` that ends in the retried or resumed run's deliberate stop at that write counts too; a run in which no fire worked is never `completed`) · 1 aborted · 2 refused input · 4 ran to the end, but fires without an injected fault failed (feature 012, slice 3) |

stdout on success: `simulation run-20261130T000000-a1b2c3 completed: 5 fires, 5 succeeded, 0 failed, 5 ledger entries in .forge/sim/run-20261130T000000-a1b2c3`.
Every refusal or abort prints one `simulation: <message>` line to stderr and nothing to stdout. A failed run (exit 4) prints
the stdout line with `failed` instead of `completed`, and its first problem as a `simulation: …` line on stderr.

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
  `runOnce` returned; a third kill fails the fire as `restart_limit`. The injector keeps every started call with its
  own number, so a kill stays bound to its call when calls overlap (`Promise.all`); `afterCall` takes the newest
  started call at the same site, so a call whose inner method failed never takes the kill. Two overlapping calls to
  the same connector and operation cannot be told apart (the §4.4 `afterCall(site)` signature carries no call
  number); S34 runs nodes one at a time. A call that finishes after the kill throws the kill too.
- Fire outcomes: `succeeded`; `workflow_failed` (runOnce returned failed); `retry_exhausted` / `unresolved` (thrown
  error named `RetryExhaustedError` / `IdempotencyError`); `uncaught_error` (anything else, odd results and
  non-Error values included). Messages are `<name>: <message>` cut to 300 characters.
- Since feature 012 (slice 3, D34) `status` is `failed` in `summary.json` and in `simulation_finished`, and the exit code
  is 4, when no fire succeeded (0 planned fires included) or when a fire failed for a reason of its own. Each entry of `failures` has `fault_injected`, plus `node_id` and
  `error_code` when the workflow reported the failed step (`context.reportNodeFailure`). `fires.waiting_approval` counts
  the failed fires whose approval timed out.
- `fault_injected` is true when the injected 429 or timeout itself ended the fire: the thrown error (or the last
  error of `RetryExhaustedError`) is the injected error object, and the failed step is the step that got the fault
  (`context.reportNodeStart` names the running step). Such an entry also has `fault` (`node_id`, `kind`, `connector`,
  `operation`, `message`). A fault the step recovered from excuses nothing.
- A kill excuses one thing only (D41): it hit a write with `replay: "unsafe"`, and the restarted fire stopped at that
  same step and key with the `unresolved` `IdempotencyError`, so that nothing is sent twice. `fault` then also has
  `replay` and `idempotency_key`. Any other failure after a kill is a real failure.
- A kill rule may have `skip_unsafe_writes: true`. It then hits the first call from its `call` on that is not a write
  with `replay: "unsafe"`; when there is none, no kill happens.
- Any fault rule may have `from_fire` (whole number, 1 or more): the rule hits no fire before that one. A rule without it
  behaves as before.
- A failed transcript write, a failed ledger read or a failed summary write aborts the run (exit 1) and tries once to
  write `summary.json` with `status: "aborted"`; no `.tmp` file is left behind. A failed transcript write the
  workflow catches still aborts the run (the driver keeps it as the run's output error). A failed S27 write to a file
  in the run folder (`RuntimeFileError` `write_failed` on `ledger.jsonl` or `idempotency.jsonl`, matched by name)
  that reaches the driver also aborts the run as `cannot write <file>: …`, instead of failing every later fire.
- A workflow export that misses part of the seam (no `trigger`, blank `name` or `version`, `runOnce` not a function)
  is refused as `invalid_workflow` (exit 2) before anything is written.
- Order at the end of a run follows spec §4.3: ledger stats → `simulation_finished` → `summary.json`. If the summary
  write then fails, the transcript's last line says `completed` while the run aborts (exit 1, `summary.json` attempt
  with `status: "aborted"`); readers (S44, S48, S49) trust the exit code and `summary.json`, not the transcript's last
  line. A fault is counted in `faults_injected` only after its `fault_injected` event is written.
- `summary.json` is written by the driver's own atomic writer, not S27's `writeJsonFileAtomically`: the S27 helper
  writes compact JSON and §4.6 needs two-space JSON plus `\n`. The temp file `summary.json.tmp` is opened with `wx`
  (never over an existing file), fsynced and renamed.
- The sample workflow of spec §5 row 14 is not a separate `sample_workflow_fixture.ts`: it is `runSampleWorkflow`
  inside `run_simulation.test.ts`, because every non-test `sim/*.ts` file is copied into generated projects.
- `run_simulation.test.ts` imports `node:child_process` (beyond spec D16's list) for T57 only: running the suite in a
  child Node with another `TZ` is the only way to prove outputs do not depend on the local time zone.
- Shared constants come from one place: `nodeIdPattern` from S27 `ledger.ts`, `maxSeed` from `fault_plan.ts`.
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
`node --test` in `internal/assets/typescript/runtime/`: 6 sim test files, 194 test cases, all passing on Node 24.22
(manifest rows T01–T38 and T41–T62 green, plus review rows T63–T69; T39 and T40 are e2e rows handed to
wire-wave-5, S45). The whole runtime suite has 615 passing tests, from the runtime folder and from `/`. TypeScript type checking (`tsc`) did not run: no
TypeScript compiler is installed and the runtime folder has no `package.json` (NOT RUN).

## How to try it
```bash
cd internal/assets/typescript/runtime
node --test sim/*.test.ts     # 194 tests
cd - && make test-runtime     # prints "typescript-runtime: passed", or NOT RUN when node < 22.18
```
