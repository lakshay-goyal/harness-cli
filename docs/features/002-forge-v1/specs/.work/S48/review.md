# S48 review (fresh context)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §2 R02/R04–R06/R22, §4.2, §4.8 | REVIEW FLAG + CROSS-SPEC (S44/S48/S49 one reader): S48 had its own raw JSONL reader of S35's files (`FindSimulationLedger`, `SimulationFileError`, own file-name consts) beside S44's exported `SimulationOutputReader`. That makes a second decoder with different rules (S44: missing ledger → empty; S48: missing ledger → exit 3). | S48 now reads only through S44 `repositories.SimulationOutputReader.FindOutputs` (new constructor parameter `simulationOutputReader`). `HolisticJudgeRepository` keeps only `SaveVerdictRecord`. S44's `ErrSimulationOutputUnreadable` is passed through unchanged; `ErrSimulationOutputCorrupt` removed. A missing ledger is no entries. Depends on S44 (wave 5) added. R09/R10 use `models.LedgerEntry` / `FireFinishedData`. E03/E04/E07, T01, §4.4 time format, §5, §8 updated. |
| F02 | major (cross-spec) | §8 wiring | S53 calls `NewHolisticJudgeService(intent, research, holisticJudgeRepository, labels, judge, logger, clock)`, which is the old signature. | cross-spec: S53 must pass the S45 simulation repository (or `repositories.NewSimulationOutputReader(forgeFileStore)`) as the third argument, `simulationOutputReader`. |
| F03 | info | D11 | Known flag: output ids `ledger:<1-based line>` / `failure:<fire_run_id>` match S49 R23, D15 and §4 (`ledger:<LedgerIndex+1>`), and S44's `Ledger[i]` = line i+1. | Confirmed; no change. |
| F04 | minor | R11, R19 | The judge's `Usage` is kept in the record and outcome, but nothing says who adds the judge cost to the build cost (S18 D16 leaves it to the caller). | Left for S54 (it receives `HolisticJudgeOutcome.Usage`). |
| F05 | minor | §9 Q01 | Repository and apperrors files are outside the Owns cell. | Allowed as D16 implicit and Owns extension; no change. |
| F06 | major | §2 R01, §4.3 | Coordinator: user-given run ids must be checked with S44's `requests.ValidateSimulationRunID`; S48 had its own pattern constant and field `simulation_run_id`. | R01 now calls `ValidateSimulationRunID` and passes its `ErrInvalidInput{run_id}` through; pattern constant removed; E01 updated. |

Checked: S07 `JudgeRequest`/`JudgeResult` fields; S18 errors and `ModelFamily*`; S21 `CriterionResult`, `JudgeHumanAgreement`; isolation (no core/session/profile dependency, labels never in materials, untrusted text inside materials data); S47 reads `Criteria` notes as §4.4 rule 1 expects.

VERDICT: pass
