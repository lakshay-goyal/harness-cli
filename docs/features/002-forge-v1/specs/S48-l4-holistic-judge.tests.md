# S48 test manifest · L4 holistic judge

The Go rows are unit tests in `internal/services` and `internal/repositories`. In Go a missing type stops the whole
test package from compiling, so every written row is "red: compile". Below is the first undefined name the compiler
reports for each file. I also type-checked every test against throwaway stubs with the §4 signatures, in a scratch
copy outside the repo, and `go vet` was clean. Against those do-nothing stubs all 26 tests fail on assertions, none
panics, and no fixture helper fails. A separate scratch check confirmed that the fixtures read back through the real
S04 intent service, the S06 research repository and the S44 `SimulationOutputReader`. So the only reason a row is red
is the missing production code.

The in-file fakes and fixtures are in `internal/services/holistic_judge_service_test.go`. Spec §5 names them; they
carry the `holistic` prefix so they cannot clash in a parallel merge (see the decisions below):
`holisticRecordingJudgeAdapter` (queued answers, keeps every `JudgeRequest`, can cancel the context),
`holisticFixedLabelSource`, `holisticReadRecordingStore` (records every read, exists check and listing),
`holisticWriteFailingStore`, `holisticReadFailingStore`, `holisticWriteSimulationFixture` (the S35 files read back
through the real `repositories.NewSimulationOutputReader`) and `newHolisticTestIntent()` (SC1 deterministic, SC2 judge).

First compile error per file:
- `internal/repositories/holistic_judge_repository_test.go`: undefined: NewHolisticJudgeRepository
- `internal/services/holistic_judge_service_test.go`: undefined: HumanLabel
- `internal/services/holistic_judge_service_verdict_test.go`: undefined: HumanLabel (also ParseHolisticVerdict, assets.HolisticVerdictSchemaJSON)
- `internal/services/judge_materials_test.go`: undefined: selectLedgerLines (also ledgerOutput, transcriptExcerpt)

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R02, R05, R22 | TestJudgeSimulationReadsOutputsOnlyThroughTheSimulationOutputReader | internal/services/holistic_judge_service_test.go | red: compile (undefined: HumanLabel, NewHolisticJudgeService) |
| T02 | R22 | TestSaveVerdictRecordWritesTheGivenBytes | internal/repositories/holistic_judge_repository_test.go | red: compile (undefined: NewHolisticJudgeRepository, HolisticJudgeRecordDirectory) |
| T03 | R01 | TestJudgeSimulationRejectsBadRunIdentifiersBeforeReading | internal/services/holistic_judge_service_test.go | red: compile (undefined: HolisticJudgeService) |
| T04 | R04, R05, R06 | TestJudgeSimulationReportsMissingCorruptAndIncompleteSimulations | internal/services/holistic_judge_service_test.go | red: compile (undefined: apperrors.ErrSimulationNotCompleted, apperrors.ErrSimulationOutputNotFound, apperrors.ErrLoadingSimulationOutput) |
| T05 | R03 | TestJudgeSimulationWithoutCriteriaIsUnknownAndCallsNoJudge | internal/services/holistic_judge_service_test.go | red: compile (undefined: HolisticJudgeService) |
| T06 | R07, R05 | TestBuildJudgeMaterialsHoldsIntentAdoptedGapsAndSimulationOnly | internal/services/judge_materials_test.go | red: compile (undefined: HolisticJudgeService via the shared rig) |
| T07 | R08 | TestSelectLedgerLinesKeepsLabelledLinesAndSpreadsTheRest | internal/services/judge_materials_test.go | red: compile (undefined: selectLedgerLines) |
| T08 | R09 | TestLedgerOutputTruncatesLargeEntriesOnARuneBoundary | internal/services/judge_materials_test.go | red: compile (undefined: ledgerOutput) |
| T09 | R10 | TestTranscriptExcerptKeepsFaultsAndFailuresOnly | internal/services/judge_materials_test.go | red: compile (undefined: transcriptExcerpt) |
| T10 | R12 | TestParseHolisticVerdictEnforcesTheStrictShape | internal/services/holistic_judge_service_verdict_test.go | red: compile (undefined: ParseHolisticVerdict, HolisticCriterionVerdict, UnstatedExpectationRisk, HolisticOutputRating) |
| T11 | R12 | TestHolisticVerdictSchemaIsStrict | internal/services/holistic_judge_service_verdict_test.go | red: compile (undefined: assets.HolisticVerdictSchemaJSON, assets.HolisticJudgeRubric) |
| T12 | R02, R07, R11 | TestJudgeSimulationNeverShowsTheJudgeBuilderSessionsOrLabels | internal/services/holistic_judge_service_test.go | red: compile (undefined: HumanLabel, assets.HolisticJudgeRubric) |
| T13 | R13, R14 | TestJudgeSimulationRetriesInfraFailuresThenReportsErrorInfra | internal/services/holistic_judge_service_test.go | red: compile (undefined: HolisticJudgeService) |
| T14 | R15 | TestJudgeSimulationReturnsOtherErrorsAndCancellation | internal/services/holistic_judge_service_test.go | red: compile (undefined: HolisticJudgeService) |
| T15 | R16, R18 | TestJudgeSimulationMapsTheVerdictToTheL4Layer | internal/services/holistic_judge_service_verdict_test.go | red: compile (undefined: HolisticJudgeService via the shared rig) |
| T16 | R17 | TestJudgeHumanAgreementCountsOnlyComparedLabels | internal/services/holistic_judge_service_verdict_test.go | red: compile (undefined: HumanLabel) |
| T17 | R19 | TestJudgeSimulationSavesARecordForEveryAttemptedRun | internal/services/holistic_judge_service_test.go | red: compile (undefined: assets.HolisticJudgeRubric, NewHolisticJudgeService) |
| T18 | R19 | TestJudgeSimulationReturnsSavingErrorWhenTheRecordCannotBeWritten | internal/services/holistic_judge_service_test.go | red: compile (undefined: apperrors.ErrSavingHolisticJudgeRecord) |
| T19 | R20 | TestJudgeWorkflowReturnsTheOutcomeLayer | internal/services/holistic_judge_service_test.go | red: compile (undefined: apperrors.ErrSimulationNotCompleted) |
| T20 | R21 | TestJudgeSimulationLogsOneSummaryLineWithoutMaterials | internal/services/holistic_judge_service_test.go | red: compile (undefined: HumanLabel) |
| T21 | R02, R06 | TestJudgeSimulationPassesIntentAndGapErrorsThrough | internal/services/holistic_judge_service_test.go | red: compile (undefined: HolisticJudgeService) |
| T22 | R11, R18 | forge verify runs the holistic judge on the scripted judge and marks a fallback | tests/e2e/wave_07_e2e_test.go (S61) | not written here: e2e (handed to wire-wave-7) |
| T23 | R05, R07 | TestJudgeSimulationWithAnEmptyGapListRecordsGapsWithoutTheMissingNote | internal/services/holistic_judge_service_test.go | red: compile (undefined: HolisticJudgeService) |
| T24 | R08, §4.6 note 3 | TestJudgeSimulationShowsLabelledLedgerLinesFirstWhenTheLedgerIsLarge | internal/services/holistic_judge_service_test.go | red: compile (undefined: HumanLabel) |
| T25 | R12, §4.4 | TestJudgeSimulationListsOnlyTheFirstFiftyFailures | internal/services/holistic_judge_service_test.go | red: compile (undefined: HolisticJudgeService) |
| T26 | R19, D08 | TestJudgeSimulationTwiceOverwritesTheRecordOfThatSimulation | internal/services/holistic_judge_service_test.go | red: compile (undefined: HolisticJudgeService) |
| T27 | R15, R19 | TestJudgeSimulationKeepsTheJudgeErrorWhenTheRecordSaveAlsoFails | internal/services/holistic_judge_service_test.go | red: compile (undefined: apperrors.ErrSavingHolisticJudgeRecord) |

No row is green-before.

## New rows (not in spec section 7)

| row | source | proves |
|---|---|---|
| T23 | finder E09 | a `gaps.json` with no gaps, or only pending, rejected or deferred gaps, gives `"gaps_recorded": true`, `adopted_gaps: []` and no §4.6 note 4 |
| T24 | spec E09 (service level), finder E16 | 1 500 entries: `ledger_total` 1500, `ledger_shown` 200, labelled `ledger:7` and `ledger:1400` are shown, the selection starts `1 7 8 16 23 31`, and it is the same on a second call. `ledger:0`, `ledger:9999`, `ledger:x`, `failure:…` and `nonsense` labels do not change it. Note `the judge saw 200 of 1500 ledger entries` |
| T25 | finder E20, E26 | of 51 summary failures, only the first 50 (`failure:fire-01` … `failure:fire-50`) reach the materials. A verdict that rates `failure:fire-51` is invalid and is retried |
| T26 | finder E31 | judging the same simulation twice leaves one file in `judge/holistic/`, holding the second run's `judge_run_id` |
| T27 | finder E33 | when the judge returned an R15 error, or the context was cancelled, and the record save also fails, the original error is returned (not `ErrSavingHolisticJudgeRecord`) and the failed save is logged at error level |

## Edge-case decisions (finder cases not in section 7)

- E01 `""`, `../x`, `run-1`, path separator: covered by T03.
- E02 long, unicode, NUL and upper-case-hex run ids: covered by T03 (cases added: "very long", "unicode", "NUL byte", "upper-case hex", "backslash", "folder prefix").
- E03 blank status and unknown status `running`: covered by T04 (cases "blank status" and "unknown status running", both exit 5).
- E04 summary `run_id` differs and `schema_version` 2: covered by T04. The mismatch error is pinned field by field (`File: sim/<id>/summary.json, Line: 0, Reason: run_id is …`). The version error is the reader's own `summary.json` error, unchanged.
- E05 summary missing versus ledger or transcript missing: covered by T04 ("summary missing", exit 3), T01 (missing ledger, `ledger_total` 0, judge called) and T06 (missing transcript).
- E06 non-NotExist read error such as a permission error: covered by T04 (case "unreadable ledger file": `ErrLoadingSimulationOutput`, exit 1, `errors.Is(err, fs.ErrPermission)`, file under `sim/<id>/`).
- E07 `[1]`, blank line, truncated last line, corrupt transcript: covered by T04 (cases added "truncated last ledger line" and "corrupt transcript line 1", each with its 1-based line).
- E08 corrupt or newer `gaps.json`, raw gap error: covered by T21 (cases "gaps corrupt", "gaps from a newer forge", "gaps unreadable").
- E09 `gaps.json` present with no adopted gaps: new row T23. The missing-file case is covered by T06 and T15.
- E10 undecided, rejected and skipped gaps mixed with adopted ones: covered by T06 (fixture G1 pending, G2 adopted, G3 rejected; only G2 is in the exact materials) and T23 (deferred).
- E11 intent missing, corrupt or old: covered by T21 (cases "intent missing", exit 3, and "intent malformed"). The judge is not called.
- E12 no criteria; load order of `FindOutputs` against the R03 check: covered by T05. The load order is deliberately not pinned: T05 uses a complete simulation, so either order passes (see the decisions below).
- E13 duplicate criterion ids in the intent: out of scope. The spec defines no behaviour, and no S04 rule rejects duplicates today. The current outcome is `error_infra` after 3 attempts, which is honest (never pass, never fail, PRD §10.5). Adding a uniqueness rule belongs to S04's intent rules, not to S48.
- E14 0 ledger entries and 0 failures: covered by T06 (case "no ledger entries and no failures give empty lists") and T10 ("all pass with no outputs" is a valid verdict).
- E15 exactly 200, 201 and under 200 entries: covered by T07 (cases "exactly 200", "201 entries keep the first 200", "201 entries with line 201 labelled", "fewer than 200").
- E16 duplicate, out-of-range, more than 200 and malformed labels: covered by T07 (order, duplicates, `0`, `-3`, `9999`, `1501`, 300 labels capped to the lowest 200) and new row T24 (malformed label strings at service level).
- E17 entries of exactly 4096 and 4097 bytes: covered by T08 (cases added).
- E18 a rune split at the cut: covered by T08 (日 across bytes 4094–4096 gives a 4094-byte prefix that is valid UTF-8).
- E19 exactly 100 and 101 events, `fire_finished` without a status, malformed data: covered by T09 (cases added: `{}`, `{bad`, a string; none panics, none is kept).
- E20 more than 50 failures: new row T25. Blank or very long failure messages are out of scope: §4.4 passes the message as written, and the judge adapter bounds its input (S18).
- E21 `<`, `>`, `&`, `</data>` in the materials: covered by T06 (case "markup is not HTML-escaped": raw bytes keep the markup and hold no `<` or `&`). The `<data>` wrapper itself is S18's (D04).
- E22 builder files in the store: covered by T12 (`sessions/`, `events.jsonl`, `profiles/` and `acceptance/` planted; marker absent; never read).
- E23 label reason or verdict in the materials: covered by T12 (no marker, no `"accepted"` key) and T20 (log).
- E24 wrong types, `null`, array, trailing garbage, empty: covered by T10 (cases added: verdict as a number, acceptable as a string, criterion not an object, `criteria: null`, `null`, `[]`, empty text, trailing text, two objects).
- E25 duplicate or unknown output id, over 1000 runes, over 20 risks, blank risk: covered by T10 (multi-byte runes: exactly 1000 accepted, 1001 rejected).
- E26 `failure:<id>` ratings beyond the first 50: new row T25.
- E27 `ErrPreparingJudge`, `ErrJudgeUnavailable`, the 200-rune cap: covered by T13 (cases "preparing the judge failed then a valid verdict", "judge unavailable is not retried", and the subtest "the error text in the notes is at most 200 runes" with 300 × 日).
- E28 a wrapped exit-9 error: covered by T13 (case "wrapped timeout three times", `fmt.Errorf("…: %w", ErrJudgeTimedOut)`).
- E29 a plain error from the judge: covered by T14 (case "a plain error from the judge is returned unchanged", exit 1).
- E30 cancel between attempts: covered by T14 (case "cancelled between attempts stops before attempt 2"). A cancel that arrives after a valid verdict is not pinned (R15 names only "before or between attempts").
- E31 the same call twice: new row T26.
- E32 the save fails after a successful judge, or after `error_infra`: covered by T18 (both cases).
- E33 which error wins when the save also fails on an error path: new row T27.
- E34 the record folder does not exist: covered by T02 (subtest "local store creates judge/holistic" on `t.TempDir()`).
- E35 relative or spaced `FORGE_DIR`: out of scope. S48 builds only store-relative paths (`sim/<id>/…`, `judge/holistic/<id>.json`), and resolving `FORGE_DIR` belongs to `LocalFileStore` and its own tests.
- E36 a clock in a non-UTC zone: covered by T17 (subtest "a clock in another zone still gives UTC ids and times": IST clock, `run-20261128T090000-…` and `judged_at` `2026-11-28T09:00:00Z`).
- E37 `crypto/rand` fails: out of scope. §4.3 injects no random source, so the failure cannot be faked, and on Go 1.24 (`go.mod`) `crypto/rand.Read` does not return an error.
- E38 rounding boundary: covered by T16 (cases 1/3 → 0.33, 2/3 → 0.67, 57/200 = 0.285 → 0.29).
- E39 evidence of 300 and 301 runes: covered by T15 (cases added, with multi-byte `é`).
- E40 an `unknown` criterion together with a risk: covered by T15 (case "unknown outranks the warn of a risk", the S21 order fail > error_infra > unknown > warn > pass).
- E41 logs: covered by T20 (one info line, the six attributes, no marker text) and T13 (warn lines on retry).
- E42 `FellBack` with an empty `ModelFamily`: out of scope. The S18 core judge always sets `ModelFamilyAnthropic` (`internal/adapters/core_judge_adapter.go:54`), so this pair cannot come from the real adapter.

## Decisions taken while writing the tests (D?? until merged)

- D?? · 2026-12-09 · S48 test fakes and fixtures carry the `holistic` prefix (`holisticRecordingJudgeAdapter`, `holisticFixedLabelSource`, `holisticReadRecordingStore`, `holisticWriteFailingStore`, `holisticWriteSimulationFixture`) instead of the spec §5 names, so parallel wave-6 merges cannot clash. `writeFailingFileStore` already exists in `internal/repositories/research_repository_test.go:23` · source: default (wave merge rule) · by: feature-tdd
- D?? · 2026-12-09 · S48 T06 checks the materials through `JudgeSimulation` (the bytes sent in `JudgeRequest.MaterialsJSON`), not by calling `buildJudgeMaterials(judgeInputs)`, because §4.3 does not define the fields of `judgeInputs` or `judgedGap`. `selectLedgerLines`, `ledgerOutput` and `transcriptExcerpt` are tested directly with their §4.3 signatures · source: default (spec §4.3) · by: feature-tdd
- D?? · 2026-12-09 · S48: when the judge path already ended with an error (R15 error or a done context) and the record save also fails, the service logs the save failure at error level and returns the original error. `ErrSavingHolisticJudgeRecord` replaces only a result that would otherwise succeed (judged, or R14 `error_infra` with a nil error). This way a save failure never hides why the judge stopped · source: default (finder E33; T27) · by: feature-tdd
- D?? · 2026-12-09 · S48: judging the same simulation run again overwrites `judge/holistic/<simulation run id>.json` (the §4.7 path is keyed by the simulation run id). The record always holds the newest judge run · source: spec §4.7, D08 (finder E31; T26) · by: feature-tdd
- D?? · 2026-12-09 · S48: judge–human agreement rounds half away from zero on the exact share, so 57/200 = 0.285 gives 0.29. Computing `math.Round(0.285*100)` on the float would give 0.28 · source: default (R17 "rounded to 2 decimals"; finder E38; T16) · by: feature-tdd
- D?? · 2026-12-09 · S48: the R09 truncated form replaces the whole output object: `{"output_id","truncated":true,"entry_bytes","entry_prefix"}` with no `entry` key. `entry_bytes` is the length of the `json.Marshal` bytes, without a trailing newline · source: spec R09 (T08) · by: feature-tdd
- D?? · 2026-12-09 · S48: the 300-rune cut of R16 keeps the note at most 300 runes including the `…` (299 runes + `…`). Evidence of exactly 300 runes is kept whole · source: spec R16 "at most 300 runes, cut with …" (T15) · by: feature-tdd
- D?? · 2026-12-09 · S48 T01 allows reads of `intent.yaml` (through `IntentService.GetIntent`, R02), `research/gaps.json` and the three `sim/<id>/` files, and nothing else · source: spec R02 · by: feature-tdd
- D?? · 2026-12-09 · S48 T04 pins only that `ErrLoadingSimulationOutput.File` lies under `sim/<id>/` for a raw read error. The S44 reader returns the raw store error without naming the file · source: `internal/repositories/simulation_repository.go:198` · by: feature-tdd
- D?? · 2026-12-09 · S48 tests do not pin the R02 load order against the R03 "no criteria" check (finder E12), and for R13 they need only at least attempts − 1 warning lines (a warning on the final failed attempt is allowed). For R14 they pin `Notes[0]` and every criterion note · source: default · by: feature-tdd
