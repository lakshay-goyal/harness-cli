# S44 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §4.5, R29, T08, T35 | S44 owns the only Go types for S35's harness files (`summary.json`, `ledger.jsonl`, `transcript.jsonl`; S35 and S27 define no Go types) and for its own `result.json`/`latest.json`. Its reader sat inside the S44-only `SimulationRepository`, so S48 and S49 had written their own duplicate decoders. There was no read-by-id method, and no line-number rule that S48's `ledger:<line>` ids could rely on. | Exported a narrow reader: `repositories.SimulationOutputReader{FindOutputs(runID) (*models.SimulationOutputs, error); FindRun(runID) (*models.SimulationRun, error); FindLatestRun() (*models.SimulationRun, error)}` and `NewSimulationOutputReader(forgeFileStore storage.FileStore) SimulationOutputReader`. `SimulationRepository` embeds it. The JSONL rule is stated: the empty piece after the final `\n` is ignored, any other blank or bad line is `ErrSimulationOutputUnreadable{File, Line}`, and `Ledger[i]` = line `i+1`. The run id shape check lives in `requests.ValidateSimulationRunID` (repositories do not validate). T08 is extended and T35 added. |
| F02 | major | §2 R06, T21 | After S34 R7, `CheckVersion` returns `apperrors.ErrNodeVersionUnreadable`. R06 wrapped every `CheckVersion` failure as `ErrNodeNotInstalled`, which hides that typed error. | R06 now returns `ErrNodeVersionUnreadable` unchanged and `ErrNodeNotInstalled` (with the cause) otherwise. T21 covers all three S34 node errors. No `NodeCommandFailedError` is named. |
| F03 | minor | §3 D10 | After S34 R7, the runtime's state folder in simulation is the S35 run directory, never the live `.forge/`. | D10 now says this, and that S44 relies on S34's `rethrowRuntimeErrors` for the `retry_exhausted`/`unresolved` reasons. S44 reads only `.forge/sim/<run-id>/{summary.json,ledger.jsonl,transcript.jsonl}`, which still matches S35 D09. |
| F04 | info | §4.1, §4.5 | Checked against S35 (run directory, summary and transcript fields, `fire_finished` data, `--simulate` flags, run id regex, exit codes 0/1/2), S27 `LedgerEntry`, S10 `LoadZone`/`CountFireTimes`, S03 `StartPhase`/`BlockPhase`, S04 `GetIntent`, S05 `GetSpec`, S21 `LayerResult`/`CriterionResult`, S34 `guardNodeVersion`/node errors, and 06-contracts exit codes 5/6/7/9/10. All match. No goroutines, and no live writes (S35 simulate gate). §5 files are inside the Owns cell. | — |

Cross-spec (REVIEW FLAGs in REFINEMENTS, and the reader):
- cross-spec: S48 must read the simulation files only through `repositories.SimulationOutputReader` (`NewSimulationOutputReader(forgeFileStore)`) and `models.SimulationOutputs`/`LedgerEntry`/`TranscriptEvent`/`SimulationSummary`/`SimulationRun`. It must remove its own decoders, use `Ledger[i]` ↔ `ledger:<i+1>`, and call `requests.ValidateSimulationRunID` on user-given run ids.
- cross-spec: S49 must do the same. Its `AcceptanceLedgerEntry` and `AcceptanceTranscriptEvent` must become `models.LedgerEntry` and `models.TranscriptEvent` (or thin views built from them), read through `SimulationOutputReader`.
- cross-spec: S39 must skip `verify.assert` entries that start with `ledger:` (S44 R24, Q06). S39 supports only `out.<path> ==/!=`.
- cross-spec: S54 must map `Simulate`'s precondition errors (for example exit 9 when node is missing, or exit 5 when the project is not built) to L3 `error_infra` with `errors.As`. The S44 writer already told S54. I am recording it here so it gets checked.

No CROSS-SPEC.md lines are aimed at S44.

VERDICT: pass
