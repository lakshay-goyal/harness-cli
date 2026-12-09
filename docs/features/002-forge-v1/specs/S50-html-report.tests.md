# S50 html-report: test manifest

All Go rows are red because the package does not compile yet: `ReportRenderService`, `NewReportRenderService`, `ReportRenderOptions`, `RenderedReportFile`, `reportPageView` (and friends), `buildReportPageView`, `assets.ReportPageTemplate`, `apperrors.ErrSavingReportPage` and `newReportCommand` are all undefined. No row is green-before.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01 | TestReportPageTemplateParses | internal/services/report_render_service_test.go | red: compile (undefined: ReportRenderService; assets.ReportPageTemplate) |
| T02 | R01, R15 | TestRenderHTMLMatchesTheGoldenPage | internal/services/report_render_service_test.go | red: compile (undefined: NewReportRenderService) |
| T03 | R15 | TestRenderHTMLIsByteIdenticalForTheSameReport | internal/services/report_render_service_test.go | red: compile |
| T04 | R02 | TestRenderHTMLWithNilReportReturnsInvalidInput | internal/services/report_render_service_test.go | red: compile |
| T05 | R03, R04 | TestRenderHTMLEscapesInjectedReportText | internal/services/report_render_service_test.go | red: compile |
| T06 | R04 | TestRenderHTMLIsSelfContainedWithAStrictPolicy | internal/services/report_render_service_test.go | red: compile |
| T07 | R05 | TestRenderHTMLRedactsSecretsAndStripsControlCharacters | internal/services/report_render_service_test.go | red: compile |
| T08 | R06, R14 | TestBuildReportPageViewFormatsHeaderAndCosts | internal/services/report_render_service_test.go | red: compile (undefined: buildReportPageView) |
| T09 | R07 | TestBuildReportPageViewShowsABannerForNonPassingVerdicts | internal/services/report_render_service_test.go | red: compile (undefined: reportPageView) |
| T10 | R08 | TestRenderHTMLShowsJudgeFallbackWarningOnlyWhenFellBack | internal/services/report_render_service_test.go | red: compile |
| T11 | R09 | TestBuildReportPageViewListsEverythingThatNeedsAttention; TestBuildReportPageViewAttentionForVerdictsWithoutItems; TestBuildReportPageViewListsSimulationFailures | internal/services/report_render_service_test.go | red: compile (undefined: attentionItemView) |
| T12 | R10 | TestBuildReportPageViewAlwaysHasSixLadderRows | internal/services/report_render_service_test.go | red: compile |
| T13 | R11 | TestBuildReportPageViewBuildsLayerSections; TestBuildReportPageViewHandlesMissingDetails | internal/services/report_render_service_test.go | red: compile (undefined: layerSectionView) |
| T14 | R12 | TestStatusViewGivesASymbolAndWordForEveryStatus | internal/services/report_render_service_test.go | red: compile |
| T15 | R13 | TestRenderHTMLTablesHaveCaptionsAndScopedHeaders | internal/services/report_render_service_test.go | red: compile |
| T16 | R16, R20, R21 | TestRenderReportFileWritesTheLatestReportNextToTheReports | internal/services/report_render_service_test.go | red: compile |
| T17 | R17, R20 | TestRenderReportFileWritesAGivenReportAsASiblingPage | internal/services/report_render_service_test.go | red: compile |
| T18 | R20 | TestRenderReportFileWritesToTheOutPath | internal/services/report_render_service_test.go | red: compile |
| T19 | R19 | TestRenderReportFileRejectsBadPaths | internal/services/report_render_service_test.go | red: compile |
| T20 | R16, R17 | TestRenderReportFileWithoutAReportReturnsNotFound | internal/services/report_render_service_test.go | red: compile |
| T21 | R18 | TestRenderReportFileMapsLoadErrors | internal/services/report_render_service_test.go | red: compile |
| T22 | R21 | TestRenderReportFileReturnsSavingErrorWhenWriteFails | internal/services/report_render_service_test.go | red: compile (undefined: apperrors.ErrSavingReportPage) |
| T23 | R22 | TestReportCommandPrintsWhereThePageWasWritten; TestReportCommandWithoutFlagsPassesNothingGiven | internal/cli/report_command_test.go | red: compile (undefined: services.RenderedReportFile, newReportCommand) |
| T24 | R22, R19 | TestReportCommandWithEmptyFileFlagExitsWithInvalidInput | internal/cli/report_command_test.go | red: compile |
| T25 | R22, R16 | TestReportCommandWithoutReportsExitsNotFound | internal/cli/report_command_test.go | red: compile |
| T26 | R22 | TestReportCommandRejectsArguments | internal/cli/report_command_test.go | red: compile |
| T27 | R16, R20, R22 | (handed to wire-wave-6, tests/e2e/wave_06_e2e_test.go) | tests/e2e/wave_06_e2e_test.go | not written here (owned by wire-wave-6) |
| T28 | R16 | (handed to wire-wave-6, tests/e2e/wave_06_e2e_test.go) | tests/e2e/wave_06_e2e_test.go | not written here (owned by wire-wave-6) |
| T29 | R10 (E-A05, E-A06) | TestBuildReportPageViewIgnoresLayerIdsOutsideTheLadder | internal/services/report_render_service_test.go | red: compile |
| T30 | R11 (E-A09) | TestBuildReportPageViewFormatsAgreementWithTwoDecimals | internal/services/report_render_service_test.go | red: compile |
| T31 | R05 (E-B03) | TestBuildReportPageViewStripsEveryControlCharacter | internal/services/report_render_service_test.go | red: compile |
| T32 | R05 (E-B02, E-B05) | TestRenderHTMLRedactsEveryReportField | internal/services/report_render_service_test.go | red: compile |
| T33 | R21 (E-B08, E-G01) | TestRenderReportFileRedactsTheVerdict | internal/services/report_render_service_test.go | red: compile |
| T34 | R14 (E-A11) | TestBuildReportPageViewFormatsLargeCosts | internal/services/report_render_service_test.go | red: compile |
| T35 | R06 (E-C03) | TestBuildReportPageViewShowsAZeroCreatedAtInUTC | internal/services/report_render_service_test.go | red: compile |
| T36 | R20 (E-E02, E-E03) | TestRenderReportFileSiblingPageKeepsOddPaths | internal/services/report_render_service_test.go | red: compile |
| T37 | R18 (E-F04) | TestRenderReportFileWithNullJSONReturnsAnError | internal/services/report_render_service_test.go | red: compile |
| T38 | R18 (E-F05) | TestRenderReportFileNeverFallsBackToAnOlderReport | internal/services/report_render_service_test.go | red: compile |

## Edge-case decisions (step 2)

| edge case | decision |
|---|---|
| E-A01, E-A02, E-A03 | covered by T11, T12, T14 |
| E-A04 blank verdict | added to T09 (blank case) |
| E-A05, E-A06 | new row T29 |
| E-A07 | covered by T13 (second test) |
| E-A08 | covered by T13 second test (nil metrics, failures, simulation) |
| E-A09 | new row T30 (0.875, 0, 1; zero is not nil) |
| E-A10 | covered by T13 |
| E-A11 | new row T34 (large cost); NaN and Inf out of scope: JSON cannot carry them |
| E-B01 | covered by T05 |
| E-B02 | new row T32 (every field, fake scanner) |
| E-B03 | new row T31 (DEL, C1, CR) |
| E-B04 U+200E, U+200F, U+061C, U+2028, U+2029 | out of scope: R05 lists an exact bidi set; extending it needs a spec change. Raise as an open question |
| E-B05 | in T32 (scanner must see the raw control character) |
| E-B06, E-B07 | covered by T07 (unicode); 10 000-char message is E11, covered by T13 text form and the cell wrap is CSS only |
| E-B08 | new row T33 |
| E-B09 | added to T05 (template tag stays literal) |
| E-C01, E-C04 | covered by T03 |
| E-C02 | covered by T18 (existing page replaced) |
| E-C03 | UTC-5 offset in T03; zero time new row T35 |
| E-D01 | covered by T22 |
| E-D02 | out of scope: parent-folder creation is the FileStore's behaviour (S02), not S50's |
| E-D03 | out of scope: no seam to break the fixed embedded template; R02 is checked in review |
| E-E01, E-E07 | covered by T19, T24 |
| E-E02, E-E03 | T19 (uppercase .JSON, blank-only) plus new row T36 (x.json.json, ./x.json, spaces). Backslash and bare `.json` paths left to the implementer: the spec does not define them |
| E-E04 | covered by T17 |
| E-E05 | covered by T18 |
| E-E06 relative root | out of scope: DisplayPath is a plain Join, shown in T16 |
| E-E08 | added to T26 (unknown flag, `--file` without value) |
| E-F01 | missing reports folder added to T20 |
| E-F02, E-F03 | covered by T20, T21 |
| E-F04 | empty file added to T21; JSON null new row T37 |
| E-F05 | new row T38 |
| E-F06 | covered by E20/Q02 behaviour in T16 name rule; no extra test |
| E-G01 | T16, T22 and new row T33 (log holds no unredacted verdict) |

## Choices

- `buildReportPageView(report)` takes one argument (spec section 4.3); view tests therefore use the real scanner, and redaction tests go through `RenderHTML` with a fake scanner.
- No helper name for a single status view is assumed: T14 reads the status through node rows.
- Attention subjects are matched by substring (layer id plus node, edge or criterion id); only the missing-layer text and the no-evidence message are matched exactly.
