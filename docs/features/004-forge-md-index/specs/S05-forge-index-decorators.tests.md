# S05 · forge-index-decorators · test manifest

Written by `feature-tdd` on 2026-12-11 in worktree `../harness_cli-worktrees/004-S05` (branch `feature/004-S05-forge-index-decorators`).
Every row is red now: `internal/services/shared` fails to compile because `NewForgeIndexingPhaseService`,
`NewForgeIndexProfileService`, `phaseDecoratorIndexFailedLog` and `profileDecoratorReadFailedLog` do not exist yet
(`go test -gcflags=-e` lists only these four undefined names). Tests use the real merged S02 repository and S03
`ForgeIndexService`; T19 runs the S02→S03→S05 chain on a real `LocalFileStore` in `t.TempDir()`.

Test fakes and helpers carry the prefixes `phaseDecoratorTest…`, `profileDecoratorTest…` and `forgeDecoratorTest…`
so they cannot clash with S04's test helpers in package `shared` (OQ9, D70). The expected prompts of T07 are string
literals; the data line in T12–T14 is a test-local copy of the text, not the production constant.

## Edge cases added by edge-case-finder (verified into the plan)
| id | case | disposition |
|---|---|---|
| X01 | a run of invalid bytes (`\xff\xfe`) | folded into T13: one U+FFFD per run (`strings.ToValidUTF8`, as `neutraliseGoalTags`) |
| X02 | an invalid byte inside a tag name | folded into T13: repaired to U+FFFD first, so the tag no longer matches and stays (repair before matching) |
| X03 | an invalid byte right before a tag | folded into T13: `�[tag removed]>` |
| X04, X05 | a full or partial prefix at the very end of the text | folded into T12: a full prefix is replaced, a partial one is kept; the `"\n"` before the close tag stops fusion |
| X06 | open prefix directly followed by close prefix | folded into T12: two `[tag removed]` in a row |
| X07, X08 | text that `strings.TrimSpace` does not see as blank (zero-width space, a lone `\xff`) | folded into T09: inlined (blank means `TrimSpace` on the raw text, R09.1) |
| X09 | text that is only `</project_index>` | folded into T12 |
| X13 | `ReadForgeIndexText` returns text together with an error | folded into T10: the text reaches neither prompt nor log |
| X17 | FORGE.md is a link to a directory | folded into T19 as a third link kind |
| X24 | dotless `ı` inside the name | folded into T12's E05 pin: not neutralised (ASCII-only matching, D71) |
| X10 | the inner (override) prompt itself holds a `project_index` tag | out of scope: the inner prompt is trusted (R08.4); the one-open/one-close guarantee is about the inlined text only. Recorded for the human with D71 |
| X11, X12 | a caller passes a judge's file under a builder-side name; a future judge caller of `GetSystemPrompt` on the wired instance | out of scope: S05 keys on `profile.Name` by spec (R08.2, D22); no judge calls `GetSystemPrompt` (spec section 3 last row); wiring is S06 |
| X14 | an error cause in the warn line echoes FORGE.md text | out of scope: the repository returns only OS errors (path) or `storage.ErrSymbolicLink` and has no parser error (`internal/repositories/sharedrepositories/forge_index_repository.go:74-99`); T18 and T19 check no file text reaches the log |
| X15 | nil logger, inner or forge index service | out of scope: S06 is the only caller, and the copied decorator (`versioned_deploy_service.go:33-37`) has no nil check either |
| X16, X22, X23 | phase without points; 1 MiB cost; data line inside FORGE.md | covered by E23 / T14 / E06 |
| X18–X21 | `FORGE.md.tmp`; half-written file on disk; `FORGE_DIR` variants; clock | out of scope: S02 (D29, atomic write) and S03 own them; the decorators use no clock |

## Rows
| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R12.1, R12.3 | TestForgeIndexingPhaseServiceAddsIndexPointsAfterThePhasePasses | internal/services/shared/forge_index_phase_service_test.go | red: compile (undefined `NewForgeIndexingPhaseService`) |
| T02 | R12.2, E19 | TestForgeIndexingPhaseServiceReturnsTheInnerErrorAndAddsNothing | internal/services/shared/forge_index_phase_service_test.go | red: compile (undefined `NewForgeIndexingPhaseService`) |
| T03 | R12.4, E21 | TestForgeIndexingPhaseServiceLogsAWarningWhenTheIndexFails | internal/services/shared/forge_index_phase_service_test.go | red: compile (undefined `NewForgeIndexingPhaseService`, `phaseDecoratorIndexFailedLog`) |
| T04 | R12.5 | TestForgeIndexingPhaseServicePassesOtherMethodsThrough | internal/services/shared/forge_index_phase_service_test.go | red: compile (undefined `NewForgeIndexingPhaseService`) |
| T05 | R12.6, E22 | TestForgeIndexingPhaseServiceWithRealServicesGrowsForgeIndex | internal/services/shared/forge_index_phase_service_test.go | red: compile (undefined `NewForgeIndexingPhaseService`) |
| T06 | R12.7, E21 | TestForgeIndexingPhaseServiceKeepsThePhasePassedWhenForgeIndexCannotBeWritten | internal/services/shared/forge_index_phase_service_test.go | red: compile (undefined `NewForgeIndexingPhaseService`, `phaseDecoratorIndexFailedLog`) |
| T07 | R08.2, R09.3, E18, E25 | TestForgeIndexProfileServiceInlinesForgeIndexForBuilderSideProfiles | internal/services/shared/forge_index_profile_service_test.go | red: compile (undefined `NewForgeIndexProfileService`) |
| T08 | R08.3, E14 | TestForgeIndexProfileServiceLeavesOtherProfilesUnchanged | internal/services/shared/forge_index_profile_service_test.go | red: compile (undefined `NewForgeIndexProfileService`) |
| T09 | R09.1, E09, E10, X07, X08 | TestForgeIndexProfileServiceLeavesThePromptUnchangedWithoutForgeIndex | internal/services/shared/forge_index_profile_service_test.go | red: compile (undefined `NewForgeIndexProfileService`) |
| T10 | R09.2, E11, X13 | TestForgeIndexProfileServiceLogsAWarningWhenForgeIndexCannotBeRead | internal/services/shared/forge_index_profile_service_test.go | red: compile (undefined `NewForgeIndexProfileService`, `profileDecoratorReadFailedLog`) |
| T11 | R08.1, E15 | TestForgeIndexProfileServiceReturnsTheInnerErrorWithoutReadingForgeIndex | internal/services/shared/forge_index_profile_service_test.go | red: compile (undefined `NewForgeIndexProfileService`) |
| T12 | R08.4, E01–E06, D71, X04, X06, X09, X24 | TestForgeIndexProfileServiceNeutralisesProjectIndexTags | internal/services/shared/forge_index_profile_service_test.go | red: compile (undefined `NewForgeIndexProfileService`) |
| T13 | R08.4, E07, E08, E13, X01–X03 | TestForgeIndexProfileServiceKeepsOtherBytesAndRepairsInvalidUTF8 | internal/services/shared/forge_index_profile_service_test.go | red: compile (undefined `NewForgeIndexProfileService`) |
| T14 | R07.1, E12 | TestForgeIndexProfileServiceInlinesALongFileWhole | internal/services/shared/forge_index_profile_service_test.go | red: compile (undefined `NewForgeIndexProfileService`) |
| T15 | R08.5 | TestForgeIndexProfileServicePassesOtherMethodsThrough | internal/services/shared/forge_index_profile_service_test.go | red: compile (undefined `NewForgeIndexProfileService`) |
| T16 | R08.6, E16 | TestForgeIndexProfileServiceReadsForgeIndexOnEveryCall | internal/services/shared/forge_index_profile_service_test.go | red: compile (undefined `NewForgeIndexProfileService`) |
| T17 | R08.7, R09.1, R09.3 | TestForgeIndexProfileServiceWithRealServicesInlinesTheProjectFile | internal/services/shared/forge_index_profile_service_test.go | red: compile (undefined `NewForgeIndexProfileService`) |
| T18 | R09.3, R12.4 | TestForgeIndexingPhaseServiceNeverLogsForgeIndexText | internal/services/shared/forge_index_phase_service_test.go | red: compile (undefined `NewForgeIndexingPhaseService`, `phaseDecoratorIndexFailedLog`) |
| T19 | R09.4, R12.8, R09.3, E17, X17 | TestForgeIndexDecoratorsWithRealServicesIgnoreALinkedForgeIndex | internal/services/shared/forge_index_profile_service_test.go | red: compile (undefined `NewForgeIndexProfileService`, `NewForgeIndexingPhaseService`, both log constants) |
| T20 | R08 | handed to S06 (e2e) | tests/e2e/forge_md_e2e_test.go | not written here (wire-wave-3) |
| T21 | R12 | handed to S06 (e2e) | tests/e2e/forge_md_e2e_test.go | not written here (wire-wave-3) |
