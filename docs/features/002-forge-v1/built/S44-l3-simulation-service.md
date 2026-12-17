# S44 built: L3 simulation service (`forge simulate`, ledger assertions, fault plans)

`forge simulate` runs the built project's S35 harness (`node src/main.ts --simulate …`) on a virtual clock, reads the
three files it writes, and checks them with Go: every planned run worked except those an injected fault itself caused to fail (same step, the injected error; a simulation in which no run worked always fails; a default window with no planned run starts just before the next one), no duplicate effects,
no lost fires, every failure notified, and
the ledger rules found in simulated-clock success criteria, intent constraints and `ledger:` verify entries. The
command, service, repository and mapper exist and are tested, but they are **not wired** yet: `internal/app/app.go`
and `internal/cli/root_command.go` belong to wire-wave-5 (S45), which builds the service with the §8 wiring, registers
`newSimulateCommand(simulationService)` and adds the e2e rows T32–T34.

## Command
| command | flags | output | exit codes |
|---|---|---|---|
| `forge simulate` (no arguments) | `--window` (default `7d`, `<n>h`/`<n>d`, 1h–90d), `--faults`, `--seed` (default 1, 0–4294967295), `--json` | the forecast text below, or one `SimulationDTO` | 0 pass/warn · 1 prepare, save, load or unreadable · 2 bad window/seed/flag, settings, time zone · 3 spec or intent missing · 5 phase out of order, not built · 6 an assertion failed · 7 inconclusive · 9 node missing/old/unreadable, harness could not finish · 10 cancelled |

```
Simulation run-20261128T090000-0a1b2c · window 7d · zone Europe/London · seed 1 · faults off
15 fires: 15 succeeded, 0 failed · 15 ledger entries · 0 duplicates · 0 on weekends
On Mon 30 Nov 09:00 it would call x.posts.create (node publish): {"text":"Shipping notes for week 49"}
…  (at most 50 lines, then "… and <k> more in .forge/sim/<run-id>/ledger.jsonl")
Ledger assertions:
  pass  runs_succeed          15 of 15 runs worked
  pass  no_duplicate_effects  0 duplicate keys
  pass  no_lost_items         15/15 fires finished
  pass  failures_notified     0/0
  pass  SC1                   max 3 per weekday
  pass  SC2                   15 on weekdays; 0 on weekends
L3 simulation: pass · files in .forge/sim/run-20261128T090000-0a1b2c/
Next: review the outputs, then run "forge accept"
```
A non-zero exit code of the generated project prints as `The generated project ended with exit code 4`.
A failed or unknown assertion prints its message below it, indented four spaces; notes after the first (the reason
for `error_infra` or `unknown`) print as `Note: …`; the `Next:` line appears only for pass or warn. When the service
returns a run together with an error, the run is printed first and then the single `Error:` line.

## Files, by layer
| layer | file | what |
|---|---|---|
| model | `internal/models/simulation.go` | §4.1 constants and structs (`LedgerEntry`, `TranscriptEvent`, `SimulationSummary`, `FaultPlan`, `SimulationRun`, `LatestSimulation` …). The effect classes are reused from `tool_call.go` |
| errors | `internal/apperrors/simulation_errors.go` | the 11 errors of §4.7 |
| repository | `internal/repositories/simulation_repository.go` | `SimulationOutputReader` (`FindOutputs`, `FindRun`, `FindLatestRun`) for S48/S49, and `SimulationRepository` (+ `CompiledEntryExists`, `SaveFaultPlan`, `SaveRun`); JSONL split on `\n`, no `bufio.Scanner` |
| request | `internal/requests/simulate_request.go` | `SimulateRequest.Validate`, `WindowDuration`, `ValidateSimulationRunID` |
| service | `internal/services/fault_plan.go` | `BuildFaultPlan(seed, plannedFires)` (pure) |
| service | `internal/services/ledger_assertions.go` | `ParseLedgerRules`, `EvaluateLedgerRules` (the §4.3 grammar), built-in assertions, criterion/constraint/verify assertions, metrics |
| service | `internal/services/simulation_service.go`, `simulation_service_guards.go` | `Simulate` (for S54), `SimulatePhase` (the command), `FindLatestSimulation`; the story is `runSimulation` |
| dto | `internal/dtos/simulation_dto.go` | `SimulationDTO`, `SimulationAssertionDTO` |
| mapper | `internal/mappers/simulation_mapper.go` | `ToSimulationDTO`, `ToTimelineLine` (control characters → `?`) |
| command | `internal/cli/simulate_command.go` | `newSimulateCommand(simulationService)` |

## Rules worth knowing
- Order of a run: validate → settings (`FORGE_DIR` must be `<project>/.forge` after `filepath.Clean`, random source
  set) → spec, intent → `src/main.ts` exists (no compile, D09) → `node --version` ≥ 22.18.0 → zone (spec `tz`, intent
  `owner_timezone`, `UTC`) → run id `run-<UTC yyyymmddThhmmss>-<6 hex>` and start (clock in UTC, cut to the minute)
  → fault plan when `--faults` → one `node` run (10 min) → judge → save `result.json` then `latest.json`.
- Since feature 012 (slice 3), exit 4 means the harness ran to the end but runs failed. It is not a harness problem:
  `runs_succeed` fails with "Failed: 0 of 24 runs worked. First problem: step `fetch_news`: <code>: <text>.", and equal
  failures are counted together. The check reads the counts and the failures, not the status. A status that does not fit
  the exit code is `error_infra`.
- `runs_succeed` fails when no run worked ("0 of 0" included) or when a run failed for a reason of its own (D34). Forge
  does not trust `fault_injected` alone: a failure is excused only when its `fault` names the failed step and the
  failure's text contains the fault's text. After a kill the rule is stricter (D41): the killed call was a write with
  `replay: unsafe`, and the run stopped at that step with reason `unresolved` and an `IdempotencyError` that names the
  same key. An injected timeout at such a write ends in the same stop and is excused the same way (D57). The stop must be
  the `IdempotencyError` itself, not an error that wraps it. A step that wrapped an injected 429 or timeout keeps the
  fault's text first in its message ("<fault text>; wrapped by: <the step's message>"), so Forge can check it and a cut at the end stays at the end. Excused runs are counted in "An injected
  fault made 3 more runs fail." The result carries the step of the first problem, so the fix loop knows what to fix.
- With faults off nothing was injected, so no failure is excused, whatever its `fault_injected` label says.
- `no_lost_items` also compares `summary.json` with the transcript (runs that worked and runs that failed) and, for a
  schedule, the planned count with the fire times the schedule has in the window. A webhook or manual trigger is not
  compared.
- A default window (no `--window`, no window from the agent) that holds no planned run starts one minute before the next
  planned run, up to 9 years ahead, and keeps its length (D58). The run's `window` then reads "7d from 2026-12-15 08:59"
  in the workflow's zone, and a note says why. A window the user chose stays as given; its "0 of 0 runs" message says to
  use a longer window.
- `.env` values are hidden with two helpers. `build.RedactSecretValues` hides whole values only and is used for complete
  texts: step, connector and operation names, error codes, keys, run ids and the probe's JSON report. `build.HideSecrets`
  is used for text that may have been cut (messages, errors, payloads, records, stderr, deploy output): first the start
  of a value that a cut left at the end of a text, line or JSON string (6 or more characters), then the whole values.
  A start of lower-case letters only and at most 12 long is an ordinary word and stays (D72, D79). A key is hidden
  whole before it is shortened for a message. Rare gaps: a cut right after a backslash, inside an emoji, or a
  different Unicode form.
- `BuildFaultPlan` keeps the first of two or more runs free of faults (`from_fire: 2`; a kill aimed at run 1 moves to
  run 2). A window with exactly one run gets only the kill, because a 429 or a timeout is retried only when its step has
  a `retry` block. That kill has `skip_unsafe_writes`, because a run killed at a write with `replay: unsafe` (the
  default) stops on purpose and no other run could show that the workflow works. The output and `result.json`
  (`untried_faults`) say that 429 and timeout were not tried, and the kill too when no safe call was left for it.
- A project built before this change refuses `from_fire` or, with one run, `skip_unsafe_writes`. The layer is then
  `unknown`, and the note and the error line say to run `forge build` again.
- `.env` values are hidden in every text of a failure, in the summary's error, in the timeline and in the assertions,
  before anything is printed or saved by Forge. The harness's own `summary.json`, `ledger.jsonl` and `transcript.jsonl`
  are not changed and can hold a value; they are inside `.forge/sim/<run-id>/`, which Forge does not add to `.gitignore`.
  The holistic judge and acceptance read them through `NewSecretHidingReader`, which hides the values in every text, and
  the agent's `read_project_file` and `grep_project` hide them in every file under `.forge/`.
- Harness problems are layer statuses, never errors: a runner error, exit 1, another non-zero code, a missing or
  unreadable output, a summary of another run or an aborted summary is `error_infra`; exit 2 is `unknown`. Then no
  assertion runs. Only a cancel by the caller (exit 10) skips saving.
- A key on two ledger entries fails `no_duplicate_effects` even for a `replay: safe` node (D05); a blank key fails too.
- An unrecognised simulated-clock criterion or `ledger:` entry is `unknown` (never pass); an unrecognised constraint
  adds nothing.
- Days, weekends and times of day use each entry's `at` in the workflow zone; "exactly per day/weekday" checks only
  whole local days and holds partial days to "at most".
- `SimulatePhase`: fail → `BlockPhase("L3 simulation failed: <n> assertion(s)")` (plus the failed runs), exit 6; unknown → block with the
  first explaining note, exit 7; `error_infra` → exit 9, phase not blocked; pass/warn → no error, phase stays running
  for `forge accept`.

## Data on disk (under `.forge/`)
| path | writer |
|---|---|
| `sim/<run-id>/summary.json`, `ledger.jsonl`, `transcript.jsonl` | the S35 harness |
| `sim/fault-plans/<run-id>.json` | `forge simulate --faults` (before the harness starts) |
| `sim/<run-id>/result.json` | `forge simulate` and verify's L3 (`SimulationRun`) |
| `sim/latest.json` | the same, after `result.json` (`LatestSimulation`) |

## How to try it (after S45 wires it)
```bash
forge build                      # S46: compiles src/main.ts and writes the node bodies (not `forge compile`:
                                 # a compile-only project would simulate template stubs, D09)
forge simulate                   # 7 days, seed 1, no faults
forge simulate --faults --seed 42 --json
```

## Tests
43 of 46 manifest rows are green (50 Go tests in `internal/requests`, `repositories`, `services`, `mappers`, `cli`).
T32–T34 are e2e rows handed to wire-wave-5 (`tests/e2e/wave_05_e2e_test.go`); they were not written here.

## Checks (`make verify`, after the review fixes)
| check | result |
|---|---|
| fmt-check | passed |
| vet | passed |
| build | passed |
| test | passed |
| test-race | passed |
| test-e2e | passed (existing e2e suite only) |
| test-sidecars | passed (TypeScript and Python) |
| test-runtime | passed |
| cover | passed (91.5%, minimum 60%) |
| lint | NOT RUN (golangci-lint is not installed) |
| e2e T32–T34 | NOT RUN (handed to S45, wire-wave-5) |
