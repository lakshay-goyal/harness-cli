# S35 test manifest

All rows are TypeScript `node:test` tests in `internal/assets/typescript/runtime/sim/`, run by `make test-runtime` (`node --test` in `internal/assets/typescript/runtime`, Node >= 22.18). If a test file imports a missing module, the whole file fails to load. That is the TypeScript form of "red: compile". Each test has its row id in a comment above it (`// T07 · R06 · E08`). Rows T39 and T40 are e2e rows handed to wire-wave-5 (S45). This stage does not write them.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01 | parseWindow reads hours and days up to 90 days | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T02 | R02 | parseStart needs a full RFC 3339 instant and defaults to the whole minute | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T03 | R03 | run id is checked or made from the clock and random hex | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T04 | R04 | unknown flags missing values and bad seeds are refused | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T05 | R05, R30 | an existing run directory is refused and left unchanged | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T06 | R06 | parseFaultPlan reads every rule field | internal/assets/typescript/runtime/sim/fault_plan.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T07 | R06 | parseFaultPlan refuses root and size problems with the JSON path | internal/assets/typescript/runtime/sim/fault_plan.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T08 | R06 | parseFaultPlan refuses bad rules and approvals | internal/assets/typescript/runtime/sim/fault_plan.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T09 | R07 | seed comes from the flag then the plan then 1 | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T10 | R08 | drawFault is a pure function of seed fire attempt call and rule | internal/assets/typescript/runtime/sim/fault_injector.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_injector.ts) |
| T11 | R08 | exact rules hit only their call on the first attempt and the first match wins | internal/assets/typescript/runtime/sim/fault_injector.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_injector.ts) |
| T12 | R16, R18 | injected 429 throws ConnectorError with Retry-After and records it | internal/assets/typescript/runtime/sim/fault_injector.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_injector.ts) |
| T13 | R17, R18 | injected timeout advances the virtual clock then throws TimeoutError | internal/assets/typescript/runtime/sim/fault_injector.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_injector.ts) |
| T14 | R19 | a kill rule lets the call finish then throws SimulatedKillError | internal/assets/typescript/runtime/sim/fault_injector.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_injector.ts) |
| T15 | R20 | after a kill every call and requireAlive throw | internal/assets/typescript/runtime/sim/fault_injector.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_injector.ts) |
| T16 | R20 | the kill-aware store refuses begin commit and performOnce after a kill | internal/assets/typescript/runtime/sim/faulting_clients.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_injector.ts) |
| T17 | R32 | the faulting LLM client injects faults on anthropic messages.create | internal/assets/typescript/runtime/sim/faulting_clients.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_injector.ts) |
| T18 | R19, R20 | the faulting gate and connector call the inner object between before and after; wrapRuntimeForFaults routes every runtime object through the injector | internal/assets/typescript/runtime/sim/faulting_clients.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_injector.ts) |
| T19 | R09 | planFireTimes lists weekday nine o'clock fires in a London week | internal/assets/typescript/runtime/sim/fire_plan.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T20 | R09 | webhook events are filtered to the window and sorted | internal/assets/typescript/runtime/sim/fire_plan.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T21 | R10 | planFireTimes refuses bad schedules empty events and too many fires | internal/assets/typescript/runtime/sim/fire_plan.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T22 | R11 | fire run ids follow the run id pattern and are stable | internal/assets/typescript/runtime/sim/fire_plan.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T23 | R12, R14 | fires run in order on one virtual clock in milliseconds of real time | internal/assets/typescript/runtime/sim/run_simulation.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T24 | R12 | a fire due while the clock is past it runs late | internal/assets/typescript/runtime/sim/run_simulation.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T25 | R13, R15 | each attempt gets a fresh runtime with virtual now and the fire seed | internal/assets/typescript/runtime/sim/run_simulation.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T26 | R24, R25 | fire outcomes are classified from the result or the error name | internal/assets/typescript/runtime/sim/run_simulation.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T27 | R16, R25 | a 429 storm fails each fire and the simulation still completes | internal/assets/typescript/runtime/sim/run_simulation.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T28 | R19, R21 | a kill after the effect restarts the fire from the idempotency file | internal/assets/typescript/runtime/sim/run_simulation.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T29 | R21 | an unsafe replay after a kill leaves one ledger entry and an unresolved failure | internal/assets/typescript/runtime/sim/run_simulation.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T30 | R21, R22 | a workflow that ignores the kill is still restarted and stops at three attempts | internal/assets/typescript/runtime/sim/run_simulation.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T31 | R23 | approvals come from the plan and default to approved | internal/assets/typescript/runtime/sim/run_simulation.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T32 | R26, R27 | transcript and summary match the documented formats | internal/assets/typescript/runtime/sim/run_simulation.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T33 | R13, R31 | the real S27 binding writes effects to the sim ledger and never goes live | internal/assets/typescript/runtime/sim/run_simulation.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T34 | R29 | the same inputs give byte-identical outputs | internal/assets/typescript/runtime/sim/run_simulation.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T35 | R28 | an output write failure aborts with exit code 1 and an aborted summary attempt | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T36 | R30 | refused input prints to stderr only and creates nothing | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T37 | R31, R33 | sim modules import only runtime modules and node built-ins | internal/assets/typescript/runtime/sim/run_simulation.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts); once it loads it also checks that the eight sim modules exist |
| T38 | R32 | the sample workflow's LLM call goes through the fault wrapper | internal/assets/typescript/runtime/sim/run_simulation.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T39 | R01, R27 | — | tests/e2e/ (wire-wave-5, S45) | handed to wire-wave-5: not written in this stage |
| T40 | R19, R21 | — | tests/e2e/ (wire-wave-5, S45) | handed to wire-wave-5: not written in this stage |
| T41 | R01, §4.1 | errors quote user values and cut them to 80 characters | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T42 | R04 | a repeated flag or a flag used as a value is refused | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T43 | R02 | impossible start instants are refused | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T44 | R02, R29 | a start with an offset is normalised to UTC | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T45 | R04, R30 | --project must name an existing folder | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T46 | R05, R28 | an unusable .forge/sim folder is an output failure | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T47 | R06 | readFaultPlanFile refuses missing unreadable and badly encoded files | internal/assets/typescript/runtime/sim/fault_plan.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T48 | R06 | parseFaultPlan accepts its limits and refuses a non-object root and __proto__ | internal/assets/typescript/runtime/sim/fault_plan.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T49 | R06 | parseFaultPlan checks the shape of every number | internal/assets/typescript/runtime/sim/fault_plan.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T50 | R08 | call numbers restart at one on every attempt | internal/assets/typescript/runtime/sim/fault_injector.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_injector.ts) |
| T51 | R19 | a kill rule on a call that never happens never fires | internal/assets/typescript/runtime/sim/fault_injector.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_injector.ts) |
| T52 | R19 | a failed inner call skips afterCall and the kill | internal/assets/typescript/runtime/sim/faulting_clients.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_injector.ts) |
| T53 | R24, R25 | odd runOnce results and thrown non-errors become uncaught_error | internal/assets/typescript/runtime/sim/run_simulation.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T54 | R20, R23 | decideApproval after a kill throws and records nothing | internal/assets/typescript/runtime/sim/run_simulation.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T55 | R09, R10 | webhook events must be valid instants and duplicates stay separate fires | internal/assets/typescript/runtime/sim/fire_plan.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T56 | R10 | planFireTimes accepts exactly ten thousand fires and refuses one more | internal/assets/typescript/runtime/sim/fire_plan.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T57 | R29 | outputs are the same under any local time zone | internal/assets/typescript/runtime/sim/run_simulation.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T58 | R28 | a failed abort summary still returns exit code 1 and leaves no temp file | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T59 | R28 | a corrupt ledger aborts with exit code 1 instead of a stack trace | internal/assets/typescript/runtime/sim/simulation_arguments.test.ts | red: load (ERR_MODULE_NOT_FOUND ./run_simulation.ts) |
| T60 | R27 | ledger stats treat missing and empty keys alike and sort duplicates | internal/assets/typescript/runtime/sim/run_simulation.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T61 | R31 | a corrupt llm_responses.json is refused with the file name | internal/assets/typescript/runtime/sim/run_simulation.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |
| T62 | R25 | connector fixture errors fail the fire and the run goes on | internal/assets/typescript/runtime/sim/run_simulation.test.ts | red: load (ERR_MODULE_NOT_FOUND ./fault_plan.ts) |

## New rows (not in spec section 7)

The edge-case finder numbered its cases E01–E40, and those ids clash with the spec's section 6 ids. In this manifest they are named EC01–EC40.

| row | edge case | source |
|---|---|---|
| T41 | EC01: empty, full-width (`７d`) and 10 000-character windows; the echo is cut to 80 characters plus `…`; §4.1 error fields | R01, §4.1 |
| T42 | EC02: `--window` given twice, a flag value that is another flag | R04 |
| T43 | EC03, EC05: `2026-02-30`, `T24:00`, `23:60`, leap second `:60`, offset `+25:00`, extended year `+275760` | R02 |
| T44 | EC04: an offset start (`+05:30`) and a pre-1970 start are normalised to UTC in parseStart, summary and transcript | R02, R29 |
| T45 | EC07: `--project` missing, a file, relative with a space | R04, R30, §4.2 |
| T46 | EC08, EC09: `.forge/sim` is a file or read-only, so the result is `output_failed` (exit 1), never the `run_exists` message | R05, R28 |
| T47 | EC11: plan file missing, a directory, not UTF-8, with a BOM | R06, P11 |
| T48 | EC12, EC14, EC15: exactly 1 MiB accepted; 100 rules, 100-character filters, `retry_after_seconds` 0 and 3600, `timeout_seconds` 1 and 600, seeds 0 and 4294967295 accepted; root null/array/number/string; `__proto__` in approvals | R06, P01–P11 |
| T49 | EC13: seed, fire, call and probability as strings, fractions, `-0`, above 2^53; `1e3` and `2.0` accepted | R06, P03, P06 |
| T50 | EC18: the call counter restarts at 1 on each attempt | R08, §4.4 |
| T51 | EC19: a kill on call 99 never fires | R19 |
| T52 | EC20: the inner call throws, so its error is passed on unchanged, afterCall does not run and no kill lands | R19, §4.7 |
| T53 | EC22, EC23: `runOnce` returns `undefined` or `{status:"weird"}`, or throws a string, `null` or `{}` | R24, R25 |
| T54 | EC26: `decideApproval` after the kill | R20, R23 |
| T55 | EC30: events that are not RFC 3339 instants, an unknown zone on a webhook, duplicate events | R09, R10 |
| T56 | EC31: exactly 10 000 fires accepted, 10 001 refused | R10, D12 |
| T57 | EC34: the same run under `TZ=UTC`, `America/Los_Angeles` and `Asia/Kolkata` gives byte-identical files | R29 |
| T58 | EC35: the aborted summary cannot be written either, so the exit code is still 1 and no `.tmp` file is left | R28, R27 |
| T59 | EC36: a corrupt ledger line, so the run aborts with exit 1 instead of crashing | R28 |
| T60 | EC37: missing and empty keys, keys that differ only in case, unicode keys, `duplicate_keys` order | R27, §4.6 |
| T61 | EC38: `llm_responses.json` is invalid JSON or not an array, or is missing | R31, §4.7 |
| T62 | EC39: the connector fixture is exhausted or has an input mismatch | R25, S27 `ConnectorFixtureError` |

## Edge-case decisions (cases not in section 7)

- EC01: new row T41.
- EC02: new row T42. Decision: a repeated flag, or a flag whose value starts with `--`, is `invalid_arguments` naming the flag.
- EC03: new row T43. Decision: `--start` must be a real calendar instant with a 4-digit year. There is no roll-over and no leap second. The offset is at most 23:59. Fractional seconds are allowed.
- EC04: new row T44.
- EC05: covered by T43. An RFC 3339 year has 4 digits, so start + 90 d can never leave the Date range. An extended year is refused as `invalid_start`.
- EC06: covered by T03, whose table now includes uppercase hex. An impossible date inside a well-shaped run id is out of scope: a run id is an opaque name checked by S27's `runIdPattern`, and a stricter check would disagree with S27.
- EC07: new row T45. Decision: `--project` is resolved against the working folder. If it is not an existing folder, the result is `invalid_arguments` naming `--project` (exit 2).
- EC08, EC09: covered by T05 (the run folder exists as a folder, empty or not, or as a file: `run_exists`) and by new row T46. Decision: if `.forge/sim` cannot be created, or the leaf `mkdir` fails with anything but EEXIST, the result is `output_failed` (exit 1) and no summary is written, because the run folder does not exist.
- EC10: out of scope. Two processes racing on one run id are decided by the `mkdir` (`recursive: false`) that T05 already tests. A concurrent test would depend on timing.
- EC11: new row T47. Decision: if the plan file cannot be read as UTF-8 (missing, a directory, bad bytes), the path is `file`. A BOM is refused.
- EC12: new row T48. Decision: if the root is not an object, the path is `root`. Duplicate JSON keys are out of scope: `JSON.parse` keeps the last value, and refusing them would need a hand-written parser.
- EC13: new row T49. Decision: `fire` and `call` must be safe integers.
- EC14: covered by T08 (blank, white-space and 101-character filters) and T48 (100 characters accepted).
- EC15: covered by T08 (3601, -1, 1.5, 0, 601 refused), T48 (0, 3600, 1, 600 accepted) and T12 (`retry_after_seconds` 0 is kept on the error and in the event; when absent it is left out).
- EC16: covered by T11 (a probability rule listed before an exact kill wins).
- EC17: covered by T10 (probability 1 hits all 1000 calls; the draw is compared with `<`).
- EC18: new row T50.
- EC19: new row T51.
- EC20: new row T52. Decision: if the real call throws, the wrapper passes its error on unchanged and skips `afterCall`. A kill pending on that call is dropped.
- EC21: covered by T30 (three attempts, then `restart_limit`).
- EC22, EC23: new row T53. Decision: any other result, or a thrown value that is not an Error, is `uncaught_error`. A `runOnce` that hangs is out of scope: the driver has no timers (D08), and S44 owns process timeouts.
- EC24: covered by T26 (an emoji at the 300-character cut; the message must stay well-formed and at most 300 code points).
- EC25: covered by T30.
- EC26: new row T54. Decision: `decideApproval` after the kill throws `SimulatedKillError` and records nothing.
- EC27: covered by T31 (`constructor` and `toString` give `approved`; the lookup uses own properties only).
- EC28: covered by T31 (the driver returns and records the decision, nothing more).
- EC29: covered by T19 (a fire exactly at `start` is left out, one exactly at `end` is kept). DST gaps and overlaps are out of scope: `planFireTimes` hands schedules to S26 `nextFireTimes`, whose DST handling S26's `cron.test.ts` already tests.
- EC30: new row T55. Decision: events follow the `--start` instant rules. The zone is checked for every trigger type. Equal instants are separate fires, with different fire run ids (T22).
- EC31: new row T56. Stopping before the whole array is built is out of scope: 90 days of `every 1 minutes` is 129 600 dates, which is small.
- EC32: covered by T24 (a late fire, `late_by_ms`, a clock that never goes back) and T55 (equal instants).
- EC33: covered by T22.
- EC34: new row T57.
- EC35: covered by T35 (transcript write fails) and by new rows T58 (summary write fails during the abort) and T59 (reading the ledger fails).
- EC36: new row T59.
- EC37: new row T60. Decision: a missing key and an empty-string key both count as "without key". `duplicate_keys` uses the default code-unit sort.
- EC38: new row T61. Decision: `loadFixtureLlmClient` throws an error naming `llm_responses.json`. In the driver, if a runtime cannot be built, that fire fails as `uncaught_error` and the run goes on (the same as EC39 and spec E32).
- EC39: new row T62.
- EC40: out of scope for tests. No type checker runs (Node strips types, and there is no `tsc` and no npm). The wrappers and the test fakes cast to the S27 class types. The wrapping behaviour of `perform`, `performOnce` and `mode` is covered by T16 and T18.

## Status

No row is green-before. None of the eight sim modules exists yet, so all six test files fail to load (ERR_MODULE_NOT_FOUND). The rest of the runtime suite still passes: 421 tests pass and 6 files fail, and those 6 are exactly the six new sim test files. `make test-runtime` prints `typescript-runtime: FAILED` until feature-execute adds the modules. `go build ./...` still passes, because the embed only picks up the new files.

The tests were checked against a throwaway reference implementation kept only in the session scratchpad (never in the repo). All 181 test cases passed there, both from the runtime folder and from `/`. So every row can be satisfied, and the suite does not depend on the working folder (R33). `.claude/scripts/check_changed_paths.sh tests-only feature/002-forge-v1` prints `ok`.
