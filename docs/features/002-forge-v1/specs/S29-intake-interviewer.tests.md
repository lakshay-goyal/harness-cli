# S29 test manifest

Each package below fails to build until the production code exists, so every row is red with a compile error.
The compile reasons per package (from `go test -gcflags=-e`) are:

- **services** (`R-svc`): undefined `IntakeService`, `IntakeDependencies`, `IntakeSettings`, `NewIntakeService`, `newIntakeRunID`, `requests.IntakeRequest`, `requests.SignIntentRequest`, `requests.DefaultSignerName`, `assets.IntakeQuestionsSchemaJSON`, `assets.CriterionRewriteSchemaJSON`, `apperrors.ErrIntentAlreadySigned`, `apperrors.ErrIntakeDraftIncomplete`, `apperrors.ErrIntentNotSignable`, `apperrors.ErrIntakeAnswerRejected`, `apperrors.ErrIntakeCancelled`, `apperrors.ErrIntakeInternal`, `apperrors.NewErrIntakeInternal`
- **requests** (`R-req`): undefined `IntakeRequest`, `SignIntentRequest`, `DefaultSignerName`
- **mappers** (`R-map`): undefined `ToIntakeResultDTO`, `ToIntentSignedDTO`, `dtos.IntakeCriterionDTO`, `dtos.IntentSignedDTO`
- **cli** (`R-cli`): undefined `newIntakeCommand`, `newIntentSignCommand`, `requests.IntakeRequest`, `requests.SignIntentRequest`, `requests.DefaultSignerName`, `apperrors.NewErrIntakeDraftIncomplete`, `apperrors.NewErrIntentNotSignable`
- **apperrors** (`R-err`): undefined `NewErrIntentAlreadySigned`, `NewErrIntakeDraftIncomplete`, `NewErrIntentNotSignable`, `NewErrIntakeAnswerRejected`, `NewErrIntakeCancelled`, `NewErrIntakeInternal`, `ErrIntakeDraftIncomplete`, `ErrIntentNotSignable`

I also compiled and vetted the test code against throwaway stubs of the §4 contracts in a scratch copy (not this worktree). It
type-checks and has no panics. Every new test failed against the empty stubs except `TestDefaultSignerNameIsUser`, which
passed only because the stub already held the constant.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01 (E01, E02, E04, E-04, E-06) | TestIntakeRequestValidateRejectsBadShapes | internal/requests/intake_request_test.go | red: compile (R-req) |
| T02 | R01 (E32, E-13) | TestSignIntentRequestValidateRejectsBadSigner | internal/requests/intake_request_test.go | red: compile (R-req) |
| T02 | R28, Q01 | TestDefaultSignerNameIsUser | internal/requests/intake_request_test.go | red: compile (R-req) |
| T03 | R35 | TestIntakeSchemaAssetsAreDraft07WithClosedObjects | internal/services/intake_service_test.go | red: compile (R-svc) |
| T04 | R03 (E09) | TestRunIntakeWithoutProjectReturnsProjectNotFound | internal/services/intake_service_test.go | red: compile (R-svc) |
| T05 | R04 (E11) | TestRunIntakeWithSignedIntentReturnsAlreadySigned | internal/services/intake_service_test.go | red: compile (R-svc) |
| T06 | R05, R06 (E12, E-17) | TestRunIntakeRefusedGoalBlocksPhaseAndAsksNothing | internal/services/intake_service_test.go | red: compile (R-svc) |
| T07 | R07 (E13, E-18) | TestRunIntakeClassifierFailureStopsBeforeAnyQuestion | internal/services/intake_service_test.go | red: compile (R-svc) |
| T08 | R08, R09 | TestRunIntakeMatchedRecipeIsPinnedAndRecorded | internal/services/intake_service_test.go | red: compile (R-svc) |
| T09 | R08 (E14) | TestRunIntakeRecipeLockConflictReturnsConflict | internal/services/intake_service_test.go | red: compile (R-svc) |
| T10 | R11 | TestRunIntakeAsksHighLeverageSlotsFirstAndStopsAtAmbiguityZero | internal/services/intake_service_interview_test.go | red: compile (R-svc) |
| T11 | R11, R19 | TestRunIntakeNeverAsksMoreThanSixteenQuestions | internal/services/intake_service_interview_test.go | red: compile (R-svc) |
| T12 | R10, R19 | TestRunIntakeWithUseDefaultsAsksOnlyRequiredSlotsWithoutDefault | internal/services/intake_service_interview_test.go | red: compile (R-svc) |
| T13 | R12, R13 (E18, E35) | TestRunIntakeProposalCallUsesInterviewerProfileAndDataBlock | internal/services/intake_service_interview_test.go | red: compile (R-svc) |
| T14 | R14 (E15a, E15, E16, E-32) | TestRunIntakeAppliesOnlyEvidencedSafePrefills | internal/services/intake_service_interview_test.go | red: compile (R-svc) |
| T15 | R15 (E19, E-33, E-35) | TestRunIntakeRewordsQuestionTextOnly | internal/services/intake_service_interview_test.go | red: compile (R-svc) |
| T16 | R16 (E17, E25, E-34) | TestRunIntakeFallsBackToEngineQuestionsWhenInterviewerFails | internal/services/intake_service_interview_test.go | red: compile (R-svc) |
| T17 | R17 | TestRunIntakeEmitsQuestionAndAnswerEvents | internal/services/intake_service_interview_test.go | red: compile (R-svc) |
| T18 | R17 (E20, E21, E-28) | TestRunIntakeRejectsBadAnswerAfterThreeTries | internal/services/intake_service_interview_test.go | red: compile (R-svc) |
| T19 | R17 (E06, E07, E-27) | TestRunIntakeReturnsPrompterAndSinkErrorsUnchanged | internal/services/intake_service_interview_test.go | red: compile (R-svc) |
| T20 | R18 (E22, E-37) | TestRunIntakeAsksCanaryRunsWhenAutonomyIsL2 | internal/services/intake_service_interview_test.go | red: compile (R-svc) |
| T21 | R20 (E-47) | TestFillStructuredFieldsFromAssumptions | internal/services/intake_service_interview_test.go | red: compile (R-svc) |
| T22 | R21 (E23, E-39) | TestRunIntakeRegulatedGoalLeavesWithAutonomyAtMostL1 | internal/services/intake_service_interview_test.go | red: compile (R-svc) |
| T23 | R22 | TestRunIntakeDraftsCriteriaAndRenumbersThem | internal/services/intake_service_criteria_test.go | red: compile (R-svc) |
| T24 | R23 | TestRunIntakeRewritesVagueCriteriaUntilTestable | internal/services/intake_service_criteria_test.go | red: compile (R-svc) |
| T25 | R23, R27 (E24) | TestRunIntakeStillVagueAfterThreeRewritesReturnsDraftIncomplete | internal/services/intake_service_criteria_test.go | red: compile (R-svc) |
| T26 | R24 (E25) | TestRunIntakeCriteriaCallFailureKeepsCriteriaAndSavesDraft | internal/services/intake_service_criteria_test.go | red: compile (R-svc) |
| T27 | R25 (E08, E-26) | TestRunIntakeCancelledContextSavesNothing | internal/services/intake_service_test.go | red: compile (R-svc) |
| T28 | R26 (E26, E-24) | TestRunIntakeSaveFailureReturnsSavingIntent | internal/services/intake_service_test.go | red: compile (R-svc) |
| T29 | R27 | TestRunIntakeCompleteDraftReturnsIntent | internal/services/intake_service_test.go | red: compile (R-svc) |
| T30 | R36 (E-41) | TestNewIntakeRunIDHasTheContractFormat | internal/services/intake_service_test.go | red: compile (R-svc) |
| T31 | R29 (E27) | TestSignIntentWithoutIntentReturnsNotFound | internal/services/intake_service_sign_test.go | red: compile (R-svc) |
| T32 | R31 (E28) | TestSignIntentWithProblemsReturnsNotSignable | internal/services/intake_service_sign_test.go | red: compile (R-svc) |
| T33 | R32 (E33, E-26, E-44) | TestSignIntentRerunsUsePolicy | internal/services/intake_service_sign_test.go | red: compile (R-svc) |
| T34 | R33 (E35, E-41) | TestSignIntentRecordsHashAndPassesTheGate | internal/services/intake_service_sign_test.go | red: compile (R-svc) |
| T35 | R30 (E29) | TestSignIntentTwiceChangesNothing | internal/services/intake_service_sign_test.go | red: compile (R-svc) |
| T36 | R30, R34 (E31) | TestSignIntentRepairsGateAfterCrash | internal/services/intake_service_sign_test.go | red: compile (R-svc) |
| T37 | R34 | TestSignIntentSaveFailureRecordsNoGate | internal/services/intake_service_sign_test.go | red: compile (R-svc) |
| T38 | R33 (E30) | TestSignIntentAfterEditStartsIntakeAgain | internal/services/intake_service_sign_test.go | red: compile (R-svc) |
| T39 | R02 (E-48) | TestToIntakeResultDTOSplitsAnsweredAndAssumedSlots | internal/mappers/intake_mapper_test.go | red: compile (R-map) |
| T40 | R28 (E35, E-41) | TestToIntentSignedDTOFormatsTime | internal/mappers/intake_mapper_test.go | red: compile (R-map) |
| T41 | R02 | TestIntakeCommandPrintsDraftSummary | internal/cli/intake_command_test.go | red: compile (R-cli) |
| T42 | R02, R01 (E01, E03, E04, E05) | TestIntakeCommandRejectsBadArgsAndAnswerFiles | internal/cli/intake_command_test.go | red: compile (R-cli) |
| T43 | R02 | TestIntakeCommandUsesTerminalPrompterWithoutAnswersFlag | internal/cli/intake_command_test.go | red: compile (R-cli) |
| T44 | R28 | TestIntentSignCommandPrintsSignature | internal/cli/intent_sign_command_test.go | red: compile (R-cli) |
| T45 | R28 | TestIntentSignCommandReturnsServiceExitCodes | internal/cli/intent_sign_command_test.go | red: compile (R-cli) |
| T46 | R02, R27 | TestIntakeWithAnswerFileWritesDraft | tests/e2e/wave_04_e2e_test.go | not written here: handed to wire-wave-4 (S36) |
| T47 | R06 | TestIntakeRefusesSpamGoal | tests/e2e/wave_04_e2e_test.go | not written here: handed to wire-wave-4 (S36) |
| T48 | R33 | TestIntentSignPassesTheGate | tests/e2e/wave_04_e2e_test.go | not written here: handed to wire-wave-4 (S36) |
| T49 | R05, R09 (E-03) | TestRunIntakeUsesTheTrimmedGoalEverywhere | internal/services/intake_service_test.go | red: compile (R-svc) |
| T50 | R13 (E-05) | TestRunIntakeKeepsAnswerTextInsideTheDataBlock | internal/services/intake_service_interview_test.go | red: compile (R-svc) |
| T51 | R02 (E-07) | TestIntakeCommandReturnsAnswerFileErrorsUnchanged | internal/cli/intake_command_test.go | red: compile (R-cli) |
| T52 | R02, D05 (E34, E-11) | TestIntakeCommandWithUseDefaultsAndAnswersPassesBoth | internal/cli/intake_command_test.go | red: compile (R-cli) |
| T53 | R01, R28 (E32, E-12) | TestIntentSignCommandRejectsArgumentsAndBadSigner | internal/cli/intent_sign_command_test.go | red: compile (R-cli) |
| T54 | R29 (E-14) | TestSignIntentWithoutProjectWritesNothing | internal/services/intake_service_sign_test.go | red: compile (R-svc) |
| T55 | R06 (E-15, E-16) | TestRunIntakeAfterARefusalCanRunAgain | internal/services/intake_service_test.go | red: compile (R-svc) |
| T56 | R04, §4.2 step 3 (E-20) | TestRunIntakeReplacesAMalformedIntentFile | internal/services/intake_service_test.go | red: compile (R-svc) |
| T57 | R04 (E-21) | TestRunIntakeWithUnreadableIntentStopsBeforeAnyChange | internal/services/intake_service_test.go | red: compile (R-svc) |
| T58 | R04, R20 (E10, E-22, E-47) | TestRunIntakeTwiceReplacesTheUnsignedDraft | internal/services/intake_service_test.go | red: compile (R-svc) |
| T59 | R27, D10 (E-25) | TestIntakeCommandDraftIncompleteReturnsExitFive | internal/cli/intake_command_test.go | red: compile (R-cli) |
| T60 | §4.6 (E-29, E-30) | TestRunIntakeChecksBudgetAndTimezoneValues | internal/services/intake_service_interview_test.go | red: compile (R-svc) |
| T61 | R17, §4.6 (E-31) | TestRunIntakeRejectsABadRecipeDefault | internal/services/intake_service_interview_test.go | red: compile (R-svc) |
| T63 | §4.7 (E-40) | TestRunIntakeDropsCriteriaWithBadRubricOrCheck | internal/services/intake_service_criteria_test.go | red: compile (R-svc) |
| T65 | §4.3 (E-42) | TestIntakeErrorsKeepTheirContract | internal/apperrors/intake_errors_test.go | red: compile (R-err) |
| T65 | §4.3 | TestIntakeErrorsCopyTheProblemList | internal/apperrors/intake_errors_test.go | red: compile (R-err) |
| T66 | §4.4 (E-42) | TestSignIntentReturnsRecipeErrorsUnchanged | internal/services/intake_service_sign_test.go | red: compile (R-svc) |
| T67 | R30 (E-43) | TestSignIntentRepairsGateWhenPhaseIsPendingOrBlocked | internal/services/intake_service_sign_test.go | red: compile (R-svc) |
| T68 | R34, D12 (E-43) | TestSignIntentPhaseFailureAfterSaveIsRepairedLater | internal/services/intake_service_sign_test.go | red: compile (R-svc) |
| T69 | R30, R33 (E-46) | TestSignIntentWithAWrongHashSignsAgain | internal/services/intake_service_sign_test.go | red: compile (R-svc) |
| T70 | §4.10 (E-49) | TestRunIntakeLogsNoGoalAnswerOrCriterionText | internal/services/intake_service_test.go | red: compile (R-svc) |

Row ids T62 and T64 are not used. I folded them into existing rows while planning: the recipe `canary_runs` clash is a
subtest of T20, and the non-UTC signing clock is part of T34. Fakes for every dependency are in
`internal/services/intake_service_fakes_test.go` (D18). Every new package-level test name starts with `intake`, `intent_sign` or
`writeIntake`, so parallel wave-4 specs cannot clash with it.

## Edge-case decisions

| edge case | decision |
|---|---|
| E-01 | covered by T01, T42 |
| E-02 (500/501 runes) | covered by T01 |
| E-02 (control characters or newlines in the goal) | out of scope: R01 lists only blank and length; the goal reaches prompts JSON-escaped (R13, tested by T13). A new input rule needs a spec change |
| E-03 | new T49 (decision: the policy, the recipe match and the saved goal all use the trimmed goal) |
| E-04 | covered by T01 (added case: 250 emoji + 250 Hebrew runes pass) and T15 (only control characters are removed) |
| E-05 (goal) | covered by T13 |
| E-05 (answer, slot or criterion text) | new T50 (answer in the draft_criteria data block) |
| E-06 (empty and blank `--answers`) | covered by T01, T42 |
| E-06 (path over 4096 runes) | covered by T01 (added cases at 4096 and 4097) |
| E-07 (corrupt or unreadable answer file, directory path) | new T51 |
| E-07 (path with spaces) | covered by T52 |
| E-07 (relative path versus `FORGE_DIR`) | out of scope: S19 reads the path relative to the working directory; the command passes it on unchanged (T52) |
| E-08 | covered by T42 |
| E-09 | covered by T19 |
| E-10 | covered by T42 |
| E-11 | new T52 (command level); the service side of `--use-defaults` is covered by T12 |
| E-12 | new T53 (decision: exit 2 through the parent's `requireNoIntentArguments`) |
| E-13 | covered by T02 (added unicode, space and ESC cases) and T53 at command level |
| E-14 (intake) | covered by T04 |
| E-14 (sign) | new T54 |
| E-15 | new T55 (blocked after a refusal → runs again). A `passed` intake with a signed intent is stopped by T05. A `passed` intake whose intent.yaml was deleted is S03 restart behaviour: out of scope |
| E-16 | covered by T55 |
| E-17 | covered by T06 |
| E-18 | covered by T07 |
| E-19 | covered by T05 |
| E-20 (corrupt file) | new T56 |
| E-20 (old `schema_version`) | out of scope: the S04 repository decodes it; signed means `ErrIntentAlreadySigned` (T05), unsigned means replaced (T56/T58). No new rule |
| E-21 | new T57 (decision: return S04 `ErrLoadingIntent`, exit 1, before any phase change) |
| E-22 | new T58 |
| E-23 | covered by T19, T27 |
| E-24 | covered by T28 |
| E-25 (service returns the intent with the error) | covered by T25 |
| E-25 (what the command prints) | new T59 (decision: return the error; stdout empty) |
| E-26 (during an interviewer call) | covered by T27 |
| E-26 (during SignIntent) | covered by T33 (added "cancelled" case) |
| E-26 (cancel between save and the problem check) | out of scope: R25 names no cancellation point after the atomic save, and the saved draft is valid |
| E-27 | covered by T19 |
| E-28 | covered by T18 (added unknown autonomy option `L9` case) |
| E-29 | new T60 (NaN, Inf, 1e400, -5, 0 rejected; `20 USD`, `15 usd`, `12.5/month` accepted). `$ 20` is not pinned: §4.6 does not say whether the text is trimmed again after the `$` |
| E-30 (other invalid names) | covered by T60 (`Mars/Olympus_Mons`) |
| E-30 (host without tzdata) | out of scope: depends on the machine, and Go tests never need host files |
| E-31 | new T61 |
| E-32 (case and whitespace folding, evidence under 3 runes) | covered by T14 (added cases) |
| E-33 (300 accepted, 301 rejected) | covered by T15 (added 300-rune case) |
| E-34 (trailing data) | covered by T16 (added case) |
| E-35 | covered by T15 (added "reword for a slot not asked" case) |
| E-36 (16 limit) | covered by T11 |
| E-36 (duplicate or empty recipe slot ids) | out of scope: S25 `mergeRecipeSlots` drops them, tested by S25 T08 |
| E-37 (nil match, lock conflict, GetRecipe error) | covered by T08, T09, T66 (sign time) |
| E-37 (recipe slot named `canary_runs`) | covered by T20 (added subtest: never asked twice) |
| E-38 (L2 changed later) | out of scope: autonomy is never pre-filled (D03), and a slot is answered once per run, so it cannot change during one interview |
| E-39 | covered by T22 |
| E-40 (rubric path, check, text length) | new T63 |
| E-40 (duplicate ids) | out of scope: draft_criteria renumbers SC1…SCn, so duplicates cannot reach the intent |
| E-40 (vague-term boundary) | covered by S25 tests; T24 and T25 cover the rewrite loop |
| E-41 | covered by T13, T30 (non-UTC zone), T34 (non-UTC clock → UTC `signed_at`), T40 |
| E-42 (`…` after 5 problems) | new T65 |
| E-42 (GetRecipe error at sign) | new T66 |
| E-42 (dedupe rule) | out of scope: S04 problems are `<path>: …` (for example `success_criteria[0].rubric: …`) and S25 problems are `success_criteria SC1: …`, so exact-text duplicates cannot come from the current rule texts |
| E-42 (old `schema_version` at sign) | covered by T32: S04 V01 becomes a step-1 problem (rule already tested in S04) |
| E-43 (phase pending or blocked) | new T67 |
| E-43 (RecordGate fails during repair) | new T68 |
| E-44 | covered by T33 (added "cancelled" case) |
| E-45 (signed save fails) | covered by T37 |
| E-45 (`IntentHash` error) | out of scope: an intent decoded from YAML always hashes; S04 tests `IntentHash` errors (NaN settings) and cannot reach SignIntent through a file |
| E-46 | new T69 |
| E-47 (`payload` contains `pay`) | covered by T21 (added case: marked financial, fail closed as §4.6 and Q04 say) |
| E-47 (rerun idempotency) | covered by T58 (same bytes after a rerun) |
| E-48 | covered by T39 (path is always `.forge/intent.yaml`) |
| E-49 | new T70 |
| E-50 (sink error) | covered by T19 |
| E-50 (marshal error) | out of scope: `json.Marshal` of a struct of two strings cannot fail |
| E-50 (nil EventSink) | out of scope: §4.2 makes every dependency required; wiring (S36) supplies it |

## Contract choices the tests pin (see the decisions in the S29 result)

- `requests.IntakeRequest` gains `AnswersFlagGiven bool`, so `Validate` can tell an absent `--answers` from a blank one (§4.1, "the command marks flag given").
- `newIntakeRunID(now time.Time) (string, error)`: the error carries R36's `crypto/rand` failure.
- `fillStructuredFields` and `checkSlotValue` are tested through `RunIntake`, because §4.2 does not give their signatures.
- `ToIntakeResultDTO` returns non-nil empty lists, matching the repo's DTO convention (`internal/dtos/intent_dto.go:3`).
