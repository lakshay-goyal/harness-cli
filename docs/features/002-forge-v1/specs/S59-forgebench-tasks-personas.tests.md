# S59 · ForgeBench tasks and personas: test manifest

Written by `feature-tdd` on 2026-12-09 for branch `feature/002-S59-forgebench-tasks-personas` (base `feature/002-forge-v1`).
Only test paths changed (`check_changed_paths.sh tests-only feature/002-forge-v1` → `ok`). `go build ./...` still passes.

Before the tests were committed, each one was type-checked against throwaway stubs of the §4 signatures in a scratch copy
outside the worktree (`go vet` exit 0). That copy was then deleted. The same copy also confirmed that the YAML fixtures
decode strictly as the rows expect: the 1 MiB padded file loads, a string `schema_version` and unknown keys fail, and
`persona_file: task.yaml` fails on `field request`. The seed oracle rules of §4.4 were checked with `ParseLedgerRules`,
and all nine parse.

Red reasons (from `go test ./internal/apperrors/ ./internal/repositories/ ./internal/adapters/`):
- **A** `internal/apperrors`: red: compile (undefined: NewErrPersonaInvalid, NewErrBenchTaskFileInvalid, NewErrPersonaGateOverride, NewErrPersonaGateUnanswered, ErrBenchTaskFileInvalid, ErrPersonaInvalid, ErrPersonaGateOverride, ErrPersonaGateUnanswered)
- **R** `internal/repositories` (internal and `repositories_test`): red: compile (undefined: NewBenchTaskRepository, apperrors.ErrBenchTaskFileInvalid; the seed file also uses assets.BenchTaskFiles, assets.BenchTaskDirectory, models.BenchTask, models.Bench*/PersonaGate* constants, adapters.CheckPersona)
- **P** `internal/adapters` (`adapters_test`): red: compile (undefined: models.Persona, models.HiddenRequirement, models.PersonaRecall, adapters.PersonaPrompter, adapters.PersonaExchange, adapters.NewPersonaPrompter, adapters.CheckPersona, adapters.TouchedRequirements, adapters.NormalizePersonaText, adapters.GateForQuestion, adapters.IsOverrideQuestion, apperrors.ErrPersona*)

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R03 | TestListBenchTaskIDsReturnsFoldersInByteOrder | internal/repositories/bench_task_repository_test.go | red: compile (R) |
| T02 | R03 | TestListBenchTaskIDsRejectsBadFolders | internal/repositories/bench_task_repository_test.go | red: compile (R) |
| T03 | R04 | TestFindBenchTaskLoadsPersonaAndReferenceSpec | internal/repositories/bench_task_repository_test.go | red: compile (R) |
| T04 | R05 | TestFindBenchTaskRejectsUnsafeIDsAndReportsMissingTasks | internal/repositories/bench_task_repository_test.go | red: compile (R) |
| T05 | R06 | TestFindBenchTaskRejectsBrokenFiles | internal/repositories/bench_task_repository_test.go | red: compile (R) |
| T06 | R06 | TestFindBenchTaskDoesNotCheckEnums | internal/repositories/bench_task_repository_test.go | red: compile (R) |
| T07 | R07 | TestFindPersonaReadsOnePersonaFile | internal/repositories/bench_task_repository_test.go | red: compile (R) |
| T08 | R01, R02, R16 | TestSeedBenchTasksLoadAndAreConsistent | internal/repositories/bench_task_repository_seed_test.go | red: compile (R) |
| T09 | R17 | TestSeedBenchTasksCoverTheFiveCategoriesAndTheInfeasibleJobSearch | internal/repositories/bench_task_repository_seed_test.go | red: compile (R) |
| T10 | R17 | TestSeedSocialPostingReferenceIsTheS05Example | internal/repositories/bench_task_repository_seed_test.go | red: compile (R) |
| T11 | R08 | TestCheckPersonaRejectsEachBrokenRule | internal/adapters/persona_prompter_rules_test.go | red: compile (P) |
| T12 | R08 | TestNewPersonaPrompterRefusesAnInvalidPersona | internal/adapters/persona_prompter_test.go | red: compile (P) |
| T13 | R09 | TestTouchedRequirementsMatchSlotsAndWholeWordKeywords | internal/adapters/persona_prompter_rules_test.go | red: compile (P) |
| T14 | R10 | TestPersonaAnswersTouchedQuestionsByKind | internal/adapters/persona_prompter_test.go | red: compile (P) |
| T15 | R11 | TestPersonaAnswersUntouchedQuestionsWithoutRevealing | internal/adapters/persona_prompter_test.go | red: compile (P) |
| T16 | R12 | TestPersonaNeverAnswersHiddenTextOrBackground | internal/adapters/persona_prompter_test.go | red: compile (P) |
| T17 | R09 | TestPersonaPassesInvalidQuestionErrorsThrough | internal/adapters/persona_prompter_test.go | red: compile (P) |
| T18 | R13 | TestPersonaTranscriptAndRevealedIDs | internal/adapters/persona_prompter_test.go | red: compile (P) |
| T19 | R14 | TestPersonaEmitsQuestionAndAnswerEvents | internal/adapters/persona_prompter_test.go | red: compile (P) |
| T20 | R14 | TestPersonaReturnsTheSinkErrorAndRecordsNothing | internal/adapters/persona_prompter_test.go | red: compile (P) |
| T21 | R15 | TestPersonaIsDeterministic | internal/adapters/persona_prompter_test.go | red: compile (P) |
| T22 | R08, R10 | TestExecWithPersonaRevealsOnlyAskedRequirements | tests/e2e/wave_10_e2e_test.go | not written here: e2e row handed to the spec that wires `forge exec --persona` (S72/S73); feature specs write no e2e tests (`.claude/rules/testing.md`) |
| T23 | R06 | TestBenchRunRefusesABrokenTaskFolder | tests/e2e/wave_08_e2e_test.go | not written here: e2e row handed to the spec that wires `forge bench run` (S68) |
| T24 | R18 | TestCheckPersonaChecksTheGatesBlock | internal/adapters/persona_prompter_rules_test.go | red: compile (P) |
| T25 | R19 | TestPersonaAnswersGateQuestionsOnlyFromTheGatesBlock | internal/adapters/persona_prompter_test.go | red: compile (P) |
| T26 | R20 | TestPersonaAnswersOverrideConfirmsNo | internal/adapters/persona_prompter_test.go | red: compile (P) |
| T27 | R21 | TestPersonaRecordsGateApprovalsOnExchangesAndEvents | internal/adapters/persona_prompter_test.go | red: compile (P) |
| T28 | R22 | TestSeedPersonasListTheGatesNeededToReachSimulate | internal/repositories/bench_task_repository_seed_test.go | red: compile (R) |
| T29 | §4.7, §5 row 2 (new) | TestForgebenchTaskAndPersonaErrorsHaveTheDocumentedCodesAndMessages, TestForgebenchTaskFileErrorKeepsItsFieldsAndUnwrapsTheCause, TestForgebenchPersonaErrorsKeepTheirFields | internal/apperrors/forgebench_tasks_personas_errors_test.go | red: compile (A) |
| T30 | R03 (new, edge E02) | TestListBenchTaskIDsRejectsFolderNamesOutsideThePattern | internal/repositories/bench_task_repository_test.go | red: compile (R) |
| T31 | R06, R07, D10 (new, edge E03, E15, E16) | TestBenchTaskRepositoryRejectsAFolderWhereAFileIsExpected | internal/repositories/bench_task_repository_test.go | red: compile (R) |
| T32 | R05 (new, edge E04) | TestFindBenchTaskRejectsEveryIDOutsideTheFolderPattern | internal/repositories/bench_task_repository_test.go | red: compile (R) |
| T33 | R06 (new, edge E15) | TestFindBenchTaskAcceptsAFileOfExactlyTheSizeLimit | internal/repositories/bench_task_repository_test.go | red: compile (R) |
| T34 | R07, D10 (new, edge E17) | TestFindPersonaReportsAMissingFileAsNotExist | internal/repositories/bench_task_repository_test.go | red: compile (R) |
| T35 | R03, R04, R07, §8 (new, edge E18) | TestBenchTaskRepositoryReadsAnOSFolderWithRootDot | internal/repositories/bench_task_repository_test.go | red: compile (R) |
| T36 | R08 rule 6 (new, edge E22) | TestCheckPersonaCountsAnswerLengthInBytes | internal/adapters/persona_prompter_rules_test.go | red: compile (P) |
| T37 | §4.6 (new, edge E28) | TestNormalizePersonaTextFollowsTheFourSteps | internal/adapters/persona_prompter_rules_test.go | red: compile (P) |
| T38 | R10 (new, edge E32) | TestPersonaChoiceMatchedByLabelAnswersTheOptionValue | internal/adapters/persona_prompter_test.go | red: compile (P) |
| T39 | R14 (new, edge E39) | TestPersonaPrompterWithoutAClockUsesTheCurrentTime | internal/adapters/persona_prompter_test.go | red: compile (P) |
| T40 | R19 (new, edge E40) | TestPersonaDesignPickRecommendedWithoutARecommendationIsUnanswered | internal/adapters/persona_prompter_test.go | red: compile (P) |

Totals: 40 rows. 38 are written and red (compile). 2 are e2e rows handed to wire specs (T22, T23). 12 are new rows (T29–T40). None is green before the change.

## Edge cases verified into the plan (step 2)

Edge-case ids are the edge-case-finder's (E01–E40), not spec §6 ids.

| edge | decision |
|---|---|
| E01 | covered by T01 |
| E02 | covered by T02 (`My Task`) and the new row **T30** (`Task`, `-task`, `.git`, `_drafts`). A hidden folder such as `.git` in an `os.DirFS` root fails the listing, as R03 requires. |
| E03 | covered by T02 (no `task.yaml`). The new row **T31** covers a `task.yaml` that is a folder: `ErrBenchTaskFileInvalid`, never `fs.ErrNotExist`. |
| E04 | covered by T04 (`../secrets`, `""`). The new row **T32** covers `a/b`, `/etc`, capitals, unicode, a leading `-`, a leading space and `.`. Both assert that no file is opened. |
| E05 | covered by T04 (raw `fs.ErrNotExist`, not typed). Mapping it to an exit code is out of scope: S67 owns `bench_errors.go` (D10). |
| E06 | covered by T06 (an unknown category is added too) |
| E07 | covered by T05 (unknown key, empty, comment-only, two documents, syntax error) |
| E08 | out of scope: BOM, CRLF and anchor handling belong to S02's `decodeYAMLStrict` (`internal/repositories/yaml_codec.go:23`). The repository passes the bytes through unchanged. |
| E09 | covered by T05 with added table cases: missing `schema_version` gives `schema_version is 0, expected 1`, and a string gives `is not valid YAML: …`. T07 covers the persona's 2. |
| E10 | out of scope: R06 checks `schema_version` on the task and persona only. A bad reference spec `version` is caught by `CheckSpec` in T08 (seeds) and by S67's guards (user folders). |
| E11 | out of scope: no rule compares the persona `id` with its file or folder (§4.3), so there is nothing to test |
| E12 | covered by T05 with added table cases: absolute path, capitals, space, backslash, trailing space, plus `reference_spec_file: ../ref.yaml`. Files with those names exist, so the name rule refuses them, not a missing file. |
| E13 | covered by T05 with an added case: `persona_file: task.yaml` gives `is not valid YAML` with `field request not found` on the task.yaml path. Naming the same file for both is out of scope because it follows the same strict-decode path. |
| E14 | covered by T05: the default `persona.yaml` is missing, giving `references persona.yaml, which does not exist` |
| E15 | +1 byte covered by T05 for all three files. The new row **T33** covers exactly 1048576 bytes. A folder named `persona.yaml` is in **T31**. Symlinks are out of scope: `embed.FS` and `fstest.MapFS` have none, and `os.DirFS` follows them like a file. |
| E16 | covered by T07 with added cases `""` and a trailing slash. `.` and a task folder path are in **T31** (valid path, but a folder). |
| E17 | new row **T34**: `FindPersona` on a missing file returns a raw `fs.ErrNotExist` |
| E18 | new row **T35**: `os.DirFS` of a folder named `my tasks` with root `.` |
| E19 | out of scope: resolving `--tasks` is S67's job (§8). `os.DirFS` takes either form. |
| E20 | covered by T08: every seed folder must load all three files from the embedded FS, so a seed file that went missing fails the test. Seed files are plain names, so `all:` is not needed. |
| E21 | covered by T11 |
| E22 | new row **T36**: 65536 bytes pass and 65537 fail, counted in bytes with 2-byte runes |
| E23 | covered by T11 with an added whitespace-only keyword case. A punctuation-only slot is out of scope: rule 7 forbids only blank slots, so `!!` is allowed and simply never matches. |
| E24 | covered by T24 with added cases `SIGN_INTENT` and `Approve` |
| E25 | covered by T24 with added cases: a blank `design_pick` and `ab` |
| E26 | covered by T24 with added cases: `_override` alone gives `ErrPersonaGateOverride`. `Foo_OVERRIDE` is an unknown gate (`ErrPersonaInvalid`, exit 2) because the suffix check is case-sensitive, as §4.5 literally says. The override check also runs before an earlier broken gate in byte order. |
| E27 | covered by T13 |
| E28 | new row **T37**: `NormalizePersonaText` table. A combining accent and an emoji become spaces. Unicode NFC normalisation is out of scope because it needs `golang.org/x/text`, a new dependency without an ADR. |
| E29 | out of scope: no requirement bounds question size, and S19's `CheckQuestion` owns question limits. Matching is linear in keywords × text. |
| E30 | covered by T11 (rule 7 forbids a blank slot, so a blank question slot can never match one) |
| E31 | covered by T14 and T15 |
| E32 | new row **T38**: a choice that matches an option label (different case, extra spaces) answers with the option value. Multi-choice by label is also in T14 and T19. |
| E33 | covered by T15 with an added case: an untouched confirm with `Default: yes` gives `yes` with `UsedDefault` true (S19's default path) |
| E34 | out of scope: an untouched free-text answer is never blank (rule 3). Joined answers over 65536 bytes follow S19's `ResolveAnswerTexts` (R10), which returns `ErrInvalidAnswer`. Reaching that needs two answers near 32 KiB each, and the spec defines no other behaviour. |
| E35 | covered by T17 (also asserts that no event is emitted) |
| E36 | covered by T18 and T21 |
| E37 | covered by T20 with an added case: the sink fails on the `question` event, so Ask returns the error, records nothing and emits no answer event |
| E38 | covered by T20: when the `answer` event fails, the sink already holds the `question` event. The test pins this as documented behaviour. |
| E39 | new row **T39**: a nil clock falls back to `time.Now` (decision below). The fixed-clock `at` is asserted in T19. An empty `runID` is out of scope: callers (S67, S72) always pass one, and S07 does not forbid it. |
| E40 | covered by T25 (approve/reject, recommended, a letter that is not an option, not listed, a hidden keyword on a gate). The new row **T40** covers `recommended` with a blank `Recommended`. A `design_pick` question whose kind is not single choice is out of scope because S38 defines that question. |

## Decisions taken while writing the tests

- D?? · 2026-12-09 · T22 and T23 are e2e rows. They are not written in S59 because feature specs write no e2e tests. They are handed to the specs that wire `forge exec --persona` (S72/S73) and `forge bench run` (S68). · source: .claude/rules/testing.md; spec §7 T22/T23 · by: feature-tdd
- D?? · 2026-12-09 · `ErrBenchTaskFileInvalid.Path` is the slash path inside the `fs.FS`. A folder-level R03 error names the folder (`tasks/My Task`, `tasks/a-task`). A bad `persona_file` or `reference_spec_file` name, a missing referenced file or an id mismatch names that task's `task.yaml`. A size, YAML or version error names the file being read. For a bad id only the reason is pinned. · source: spec §4.3 (`<path>` is the slash path inside the `fs.FS`), R03 ("naming that path") · by: feature-tdd
- D?? · 2026-12-09 · A path that should be a file but is a folder (`task.yaml/`, `persona.yaml/`, `FindPersona(".")`) gives `ErrBenchTaskFileInvalid` (exit 2) and never `fs.ErrNotExist`. The reason is left to the implementation. · source: spec D10 ("a file that exists but cannot be used") · by: feature-tdd
- D?? · 2026-12-09 · FindTask checks the id pattern before opening any file, so a bad id opens nothing (T04, T32). · source: spec R05, E04 ("no read outside the root") · by: feature-tdd
- D?? · 2026-12-09 · The `_override` gate check is case-sensitive, as §4.5 says literally. `Foo_OVERRIDE` is refused as `gates has unknown gate "Foo_OVERRIDE"` (still exit 2). · source: spec §4.5 rule 10, R18 · by: feature-tdd
- D?? · 2026-12-09 · `NewPersonaPrompter` with a nil clock uses `time.Now` instead of panicking. This is the safest simple choice, and the spec does not cover it. · source: default (spec §4.5 silent; edge E39) · by: feature-tdd
- D?? · 2026-12-09 · `design_pick: recommended` on a question with a blank `Recommended` gives `ErrPersonaGateUnanswered` with reason `variant "" is not an option` (exit 5, no answer event, nothing recorded). · source: spec R19 ("the chosen value is not an option"), §4.7 reason form · by: feature-tdd
- D?? · 2026-12-09 · The R11 tests pin `UsedDefault` true only on S19's `DefaultAnswer` path. For the recommended-answer and neutral fallbacks of non-gate questions, the spec leaves `UsedDefault` open, so the tests do not pin it. The gate fail-closed `UsedDefault` true is pinned by R19. · source: spec R11, R19, E25 · by: feature-tdd
- D?? · 2026-12-09 · `Transcript()` returns a deep copy: changing a returned exchange's `Values` does not change the prompter's transcript (T18). · source: spec §4.5 ("a copy") · by: feature-tdd
- D?? · 2026-12-09 · `NormalizePersonaText` does no Unicode normalisation. A combining mark or an emoji is not a letter or digit, so it becomes a space (T37). · source: spec §4.6; ADR 0002 (no new dependency) · by: feature-tdd
