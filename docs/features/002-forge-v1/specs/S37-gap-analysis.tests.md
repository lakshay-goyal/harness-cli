# S37 test manifest · Gap analysis

Unit and command tests in four packages: `apperrors`, `services`, `mappers` and `cli`. Today each of the four packages
fails to compile because the S37 names do not exist yet, so every row is red for a compile reason. The only compile
errors are names the spec defines in §4. No other name is missing, which was checked with `go test -gcflags=-e`.
Command: `go test -count=1 ./internal/apperrors/ ./internal/services/ ./internal/mappers/ ./internal/cli/ -run 'Gap|Gaps|RenderGapBrief|EscapeGapBriefText|SanitizeGapText|RefreshOver'`.
Rows marked `(new)` come from the edge-case review below. Rows T35 and T36 are e2e rows handed to wire-wave-5 (S45).
Where a row has more than one test function, each one is listed on its own line.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R03, R06, R08, R22, R24 | TestGapErrorsHaveTheirExitCodesAndMessages | internal/apperrors/gap_errors_test.go | red: compile (undefined: NewErrNoVerifiedClaims, NewErrGapAnalysisFailed, NewErrGapOutputInvalid, NewErrMustGapRejected, NewErrGapsAlreadyDecided) |
| T01 | R03, R06, R08, R22, R24 | TestGapAnalysisFailedKeepsTheInnerExitCode | internal/apperrors/gap_errors_test.go | red: compile (undefined: NewErrNoVerifiedClaims, NewErrGapAnalysisFailed, NewErrGapOutputInvalid, NewErrMustGapRejected, NewErrGapsAlreadyDecided) |
| T01 | R03, R06, R08, R22, R24 | TestGapOutputInvalidUnwrapsToItsCause | internal/apperrors/gap_errors_test.go | red: compile (undefined: NewErrNoVerifiedClaims, NewErrGapAnalysisFailed, NewErrGapOutputInvalid, NewErrMustGapRejected, NewErrGapsAlreadyDecided) |
| T02 | R26 | TestRenderGapBriefMatchesTheDocumentedLayout | internal/services/brief_renderer_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T02 | R26 | TestRenderGapBriefWritesEveryDecisionCell | internal/services/brief_renderer_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T03 | R26 | TestRenderGapBriefEscapesUntrustedText | internal/services/brief_renderer_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T03 | R26 | TestEscapeGapBriefTextCleansOneText | internal/services/brief_renderer_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T04 | R02, R03 | TestAnalyzeGapsWithNoVerifiedClaimsBlocksResearchWithoutCallingTheAgent | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T05 | R02, R04, R05 | TestAnalyzeGapsSendsOnlyVerifiedClaimsAsDataWithNoTools | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T06 | R05 | TestAnalyzeGapsPromptCannotBeClosedByClaimText | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T07 | R06 | TestAnalyzeGapsWhenTheAdapterFailsKeepsTheInnerExitCode | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T08 | R07 | TestAnalyzeGapsWhenTheRunDidNotCompleteReturnsAnalysisFailed | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T09 | R08 | TestAnalyzeGapsWithInvalidOutputReturnsTheFirstBrokenPath | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T10 | R09 | TestAnalyzeGapsKeepsOnlyVerifiedCitationsAndRenumbers | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T11 | R10 | TestAnalyzeGapsWithNoStepLeftReturnsOutputInvalid | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T12 | R11 | TestAnalyzeGapsSavesReferenceBriefThenGaps | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T13 | R11 | TestAnalyzeGapsWhenBriefSaveFailsLeavesNoGapsFile | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T14 | R12 | TestRefreshOverDecidedGapsAppendsAuditEntry | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T15 | R01, R13 | TestLoadOrAnalyzeGapsUsesSavedGapsUnlessRefreshIsSet | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T16 | R01 | TestAnalyzeGapsBeforeIntakePassedReturnsPhaseOutOfOrder | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T17 | R15 | TestDecideGapsWithoutGapsFileReturnsNotFound | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T18 | R15, R17 | TestDecideGapsAsksMustGapsFirstWithTheRightOptions | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T19 | R16 | TestDecideGapsAdoptAllAdoptsEveryGap | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T20 | R18 | TestDecideGapsRejectStoresTheReasonAndRefusesBlankOnes | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T21 | R19, R23 | TestDecideGapsMustOverrideWritesAuditAndPasses | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T22 | R22 | TestDecideGapsRejectedMustWithoutOverrideReturnsMustGapRejected | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T23 | R15, R22 | TestDecideGapsAgainAfterBlockAsksOnlyOpenGaps | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T24 | R20, R21 | TestDecideGapsKeepsEarlierDecisionsWhenThePrompterFails | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T25 | R21 | TestDecideGapsWithAnswerOutsideTheOptionsReturnsInvalidInput | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T26 | R20 | TestDecideGapsWhenSavingFailsRecordsNoGate | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T27 | R23 | TestDecideGapsWithNothingLeftToAskRecordsTheGate | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T28 | R24 | TestDecideGapsAfterResearchPassedReturnsAlreadyDecided | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T29 | R14 | TestToGapAnalysisDTOCountsAndSanitises | internal/mappers/gap_mapper_test.go | red: compile (undefined: ToGapAnalysisDTO, sanitizeGapText, dtos.GapDTO, dtos.ReferenceStepDTO, dtos.GapCountsDTO) |
| T29 | R14 | TestToGapAnalysisDTOWithNothingGivesEmptySlices | internal/mappers/gap_mapper_test.go | red: compile (undefined: ToGapAnalysisDTO, sanitizeGapText, dtos.GapDTO, dtos.ReferenceStepDTO, dtos.GapCountsDTO) |
| T29 | R14 | TestSanitizeGapTextDropsControlCharacters | internal/mappers/gap_mapper_test.go | red: compile (undefined: ToGapAnalysisDTO, sanitizeGapText, dtos.GapDTO, dtos.ReferenceStepDTO, dtos.GapCountsDTO) |
| T30 | R14 | TestGapsCommandPrintsReferenceAndGaps | internal/cli/gaps_command_test.go | red: compile (undefined: newGapsCommand, services.GapAnalysis, dtos.GapAnalysisDTO, mappers.ToGapAnalysisDTO, apperrors.NewErrMustGapRejected) |
| T31 | R14 | TestGapsCommandWithJSONPrintsTheDTO | internal/cli/gaps_command_test.go | red: compile (undefined: newGapsCommand, services.GapAnalysis, dtos.GapAnalysisDTO, mappers.ToGapAnalysisDTO, apperrors.NewErrMustGapRejected) |
| T32 | R01, R13 | TestGapsCommandPassesRefreshToTheService | internal/cli/gaps_command_test.go | red: compile (undefined: newGapsCommand, services.GapAnalysis, dtos.GapAnalysisDTO, mappers.ToGapAnalysisDTO, apperrors.NewErrMustGapRejected) |
| T33 | R25, R27 | TestGapsDecideCommandUsesTheAnswerFileAndPrintsTheSummary | internal/cli/gaps_command_test.go | red: compile (undefined: newGapsCommand, services.GapAnalysis, dtos.GapAnalysisDTO, mappers.ToGapAnalysisDTO, apperrors.NewErrMustGapRejected) |
| T34 | R22, R27 | TestGapsDecideCommandReturnsExitSevenForRejectedMust | internal/cli/gaps_command_test.go | red: compile (undefined: newGapsCommand, services.GapAnalysis, dtos.GapAnalysisDTO, mappers.ToGapAnalysisDTO, apperrors.NewErrMustGapRejected) |
| T35 | R01, R11, R23 | e2e (handed to wire-wave-5) | tests/e2e/ (owned by the wiring spec) | not written here: handed to wire-wave-5 |
| T36 | R22 | e2e (handed to wire-wave-5) | tests/e2e/ (owned by the wiring spec) | not written here: handed to wire-wave-5 |
| T37 (new) | R12 (E04, E34, E35) | TestRefreshOverPendingGapsWritesNoRefreshAudit | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T38 (new) | R01, D11, D12 (E07, E08) | TestAnalyzeGapsPassesIntentAndProfileErrorsThrough | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T39 (new) | R04, D15 (E09) | TestAnalyzeGapsRunsTheCallUnderTheTimeout | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T40 (new) | R08, §4.3, D15 (E13) | TestAnalyzeGapsAcceptsOutputAtEveryLimit | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T41 (new) | R27, §4.7 (E36) | TestGapsDecideCommandRejectsBadArgumentsAndAnswerFiles | internal/cli/gaps_command_test.go | red: compile (undefined: newGapsCommand, services.GapAnalysis, dtos.GapAnalysisDTO, mappers.ToGapAnalysisDTO, apperrors.NewErrMustGapRejected) |
| T42 (new) | R19 (E25) | TestDecideGapsWhenOverrideAuditFailsDoesNotSaveTheOverride | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T43 (new) | R15, R24 (E28) | TestDecideGapsAfterResearchPassedWithPendingGapsAsksAndRestarts | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T44 (new) | R15 (E29) | TestDecideGapsWithoutProjectReturnsTheStateError | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T45 (new) | R15, §4.2 (E30) | TestGapsWithCorruptGapsFileReturnsALoadingError | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T46 (new) | R13, §4.1 (E31) | TestLoadOrAnalyzeGapsWithoutReferenceFileReturnsNotFound | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T47 (new) | R11, D09 (E32) | TestAnalyzeGapsWhenReferenceOrGapsSaveFailsReturnsSavingResearch | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |
| T48 (new) | R14 (E23, E26) | TestGapsCommandStripsControlCharactersFromTheText | internal/cli/gaps_command_test.go | red: compile (undefined: newGapsCommand, services.GapAnalysis, dtos.GapAnalysisDTO, mappers.ToGapAnalysisDTO, apperrors.NewErrMustGapRejected) |
| T49 (new) | D14 (E40) | TestAnalyzeGapsRunIDIsUTCFromTheClock | internal/services/gap_service_test.go | red: compile (undefined: GapService, NewGapService, GapDependencies, GapSettings, renderGapBrief, escapeGapBriefText, assets.ReferenceAndGapsSchemaJSON, apperrors.ErrNoVerifiedClaims …) |

## Edge case decisions (edge-case-finder E01–E40; these ids differ from the ids in spec §6)

- E01, E02: covered by T04 (missing file, each status that is not verified, stale). E03 (StartPhase before BlockPhase): covered by T04,
  which asserts research `blocked` with the reason, and a block only works on a started phase.
- E04: covered by T14 (decided gaps) and new T37 (refresh over a passed phase with no decisions still marks design stale).
- E05: covered by T15 (state.json and audit.jsonl byte-identical, loading twice). E06: covered by T16.
- E07, E08: new T38 (intent, profile and system-prompt errors pass through unchanged; no agent call; nothing saved).
- E09: new T39 (10-minute default deadline, configured deadline); cancellation exit 10 is covered by T07.
- E10: covered by T07 ("error next to a valid result").
- E11: covered by T08 (empty output and whitespace-only output give ErrGapAnalysisFailed) and T09 (JSON `null`; see decision 1).
- E12: covered by T09 (not JSON, trailing `{}` after the object, top-level array).
- E13: covered by T09 (0 and 31 steps, 501 runes, 21 ids, 31 gaps) and new T40 (exactly 30 steps, 500 multibyte runes, 20 ids, 30 gaps accepted).
- E14, E15: covered by T09 (tab/space-only text; `X9`, `c1`, `C0`, `C01`, `C-1`, `G1`).
- E16, E17, E18: covered by T10 (C9 unverified and C99 unknown dropped, C2 before C10, Step B dropped and Step C renumbered to 2,
  equal-severity gaps keep their file order).
- E19: covered by T19 (one gap is asked with no adopt_all; with two gaps but only one open, adopt_all is not asked).
- E20: covered by T18 (adopt_all "no", then per-gap questions; a must gap offers only adopt or reject).
- E21: covered by T23 (only open gaps are asked again; the deferred gap stays deferred) and T27 (a must gap rejected with an
  override is not asked again).
- E22: covered by T20 (trimmed reason, exactly 500 runes passes, 501 fails, both multibyte).
- E23: the brief is covered by T03 (the reason holding `|` and `\n`), the terminal by T29 and new T48. The audit `detail` is out of
  scope: S03 `AppendAudit` writes JSON lines, and that encoding escapes `\n` and ESC (an S03 concern, tested there).
- E24: covered by T22. E25: new T42 (the gap_override audit append fails, so no saved `override: true` and no gate).
- E26: covered by T23 (decide after a block restarts research and then records the gate) and T27 (research blocked).
- E27: covered by T27 (research pending, running or blocked; nothing asked; gate recorded from saved decisions).
- E28: new T43 (research passed with a pending gap: decide asks it, restarts research, marks design stale, passes again).
- E29: new T44 (no project: CurrentState error unchanged, nothing asked).
- E30: new T45 (corrupt JSON, schema_version 0, schema_version 2: exit 1 naming research/gaps.json, never "not found").
- E31: new T46 (gaps.json without reference.json: ErrResearchArtifactNotFound for research/reference.json, exit 3).
- E32: covered by T13 (brief fails) and new T47 (reference fails: no files at all; gaps fails: reference and brief kept, no gaps.json).
- E33: covered by T26. E34: covered by T15 (two loads, no agent call), T28 (decide after a pass: exit 4) and new T37 (two refreshes over pending gaps).
- E35: new T37 (refresh over all-pending gaps writes no gaps_refreshed entry).
- E36: covered by T32 (`forge gaps extra`) and new T41 (`decide extra`, `decide --json`, a missing answer file gives exit 3,
  an invalid one exit 2, and `--answers ""` fails before the service runs).
- E37: a path containing a space is covered by T33. Resolving a relative `--answers` path is out of scope: S19
  `NewAnswerFilePrompter` resolves it against the working directory, and S19 owns and tests that. Making `GapSettings.WorkingDirectory`
  absolute is out of scope because wiring (S45) sets it.
- E38: covered by T01 (inner 9, wrapped twice still 9, cancelled 10, plain cause 1, no cause 1).
- E39: covered by T24 (ErrPromptInputClosed and ErrAnswerMissing returned unchanged; earlier decisions saved; no gate).
- E40: new T49 (run id in UTC from a clock in another time zone). That the brief holds no timestamps is covered by T02 (same input gives the same bytes).

## Test-design decisions (also returned to the orchestrator as D?? entries)

1. A structured output of JSON `null` decodes to an empty proposal and fails as ErrGapOutputInvalid `steps: must have 1 to 30 items`.
   Only zero-length or whitespace-only output counts as "empty" under R07 (ErrGapAnalysisFailed).
2. Trailing data after the object, a non-object top level, and text that is not JSON are ErrGapOutputInvalid with a reason that
   starts `cannot decode`. The path is not checked.
3. `sanitizeGapText` drops `\r` like any other control character, and only `\n` and `\t` become a space, so CRLF becomes one space.
4. `forge gaps decide` prints the R25 line from the saved gaps. The fake supplies them only through
   `LoadOrAnalyzeGaps(ctx, false)`, because `DecideGaps` returns only an error (06-contracts §5). This call happens after a
   successful decide, when gaps.json exists, so it never runs an analysis (T33 asserts refresh is never true and AnalyzeGaps is never called).
5. `--json` is a local flag of `forge gaps`, so `forge gaps decide --json` is an unknown flag. `--answers ""` goes to the
   answer-file prompter and fails. It never falls back to the terminal.
6. The `Research passed.` last line of `forge gaps` is not pinned by a command test. `GapAnalysis` carries no phase status, so
   T30 pins only the pending case (`Next: forge gaps decide`). feature-execute must choose how the command learns the phase is passed.
7. When the gap_override audit append fails, S03's ErrSavingAudit is returned unchanged (exit 1) (T42).
8. The service fakes and the harness live in `internal/services/gap_service_fakes_test.go`, which is inside the Owns glob
   `gap_service*`. Spec §5 #11 puts them in `gap_service_test.go`. The split only keeps that file readable.
