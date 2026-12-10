# S78 spec diagram: test manifest

Written by feature-tdd. T36-T38 are e2e rows handed to wire-wave-12 (`tests/e2e/wave_12_e2e_test.go`) and are not written here.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01,R02,R04,R06,R10 | TestDrawSpecMatchesTheGoldenDiagram | internal/services/mermaid_renderer_test.go | red: compile (undefined: SpecDiagramService, NewSpecDiagramService, SpecDiagramNode, SpecDiagramConnection, apperrors.ErrDiagramSpecInvalid) |
| T02 | R10 | TestDrawSpecIsByteIdenticalForTheSameSpec | internal/services/mermaid_renderer_test.go | red: compile (undefined: SpecDiagramService, NewSpecDiagramService, SpecDiagramNode, SpecDiagramConnection, apperrors.ErrDiagramSpecInvalid) |
| T03 | R03 | TestDrawSpecNeverUsesSpecTextAsAnIdentifier | internal/services/mermaid_renderer_test.go | red: compile (undefined: SpecDiagramService, NewSpecDiagramService, SpecDiagramNode, SpecDiagramConnection, apperrors.ErrDiagramSpecInvalid) |
| T04 | R04 | TestDrawSpecUsesTheShapeOfEachKind | internal/services/mermaid_renderer_test.go | red: compile (undefined: SpecDiagramService, NewSpecDiagramService, SpecDiagramNode, SpecDiagramConnection, apperrors.ErrDiagramSpecInvalid) |
| T05 | R05 | TestDrawSpecMarksHumanGatesAndExternalWrites | internal/services/mermaid_renderer_test.go | red: compile (undefined: SpecDiagramService, NewSpecDiagramService, SpecDiagramNode, SpecDiagramConnection, apperrors.ErrDiagramSpecInvalid) |
| T06 | R02 | TestDrawSpecLinksTheTriggerToNodesWithoutIncomingEdges | internal/services/mermaid_renderer_test.go | red: compile (undefined: SpecDiagramService, NewSpecDiagramService, SpecDiagramNode, SpecDiagramConnection, apperrors.ErrDiagramSpecInvalid) |
| T07 | R02 | TestDrawSpecDescribesTheTrigger | internal/services/mermaid_renderer_test.go | red: compile (undefined: SpecDiagramService, NewSpecDiagramService, SpecDiagramNode, SpecDiagramConnection, apperrors.ErrDiagramSpecInvalid) |
| T08 | R07 | TestDrawSpecEscapesHostileLabels | internal/services/mermaid_renderer_test.go | red: compile (undefined: SpecDiagramService, NewSpecDiagramService, SpecDiagramNode, SpecDiagramConnection, apperrors.ErrDiagramSpecInvalid) |
| T09 | R07 | TestDrawSpecCleansControlCharactersAndCutsLongLabels | internal/services/mermaid_renderer_test.go | red: compile (undefined: SpecDiagramService, NewSpecDiagramService, SpecDiagramNode, SpecDiagramConnection, apperrors.ErrDiagramSpecInvalid) |
| T10 | R07,R14 | TestDrawSpecRedactsSecretsInLabels, TestDrawSpecWithNilScannerUsesTheDefaultScanner | internal/services/mermaid_renderer_test.go | red: compile (undefined: SpecDiagramService, NewSpecDiagramService, SpecDiagramNode, SpecDiagramConnection, apperrors.ErrDiagramSpecInvalid) |
| T11 | R08 | TestDrawSpecEmitsNoClickInitCommentHtmlOrStyleLines | internal/services/mermaid_renderer_test.go | red: compile (undefined: SpecDiagramService, NewSpecDiagramService, SpecDiagramNode, SpecDiagramConnection, apperrors.ErrDiagramSpecInvalid) |
| T12 | R09 | TestDrawSpecRejectsSpecsThatCannotBeDrawn | internal/services/mermaid_renderer_test.go | red: compile (undefined: SpecDiagramService, NewSpecDiagramService, SpecDiagramNode, SpecDiagramConnection, apperrors.ErrDiagramSpecInvalid) |
| T13 | R14 | TestDrawSpecListsNodesAndConnectionsForReview | internal/services/mermaid_renderer_test.go | red: compile (undefined: SpecDiagramService, NewSpecDiagramService, SpecDiagramNode, SpecDiagramConnection, apperrors.ErrDiagramSpecInvalid) |
| T14 | R12 | TestRenderDiagramRejectsABadVariantBeforeReading | internal/services/spec_diagram_service_test.go | red: compile (undefined: SpecDiagramService, SpecDiagramOptions, NewSpecDiagramService, apperrors.ErrSavingDiagram) |
| T15 | R15 | TestRenderDiagramRejectsBadOutputPaths | internal/services/spec_diagram_service_test.go | red: compile (undefined: SpecDiagramService, SpecDiagramOptions, NewSpecDiagramService, apperrors.ErrSavingDiagram) |
| T16 | R11,R14 | TestRenderDiagramReadsThePickedSpec | internal/services/spec_diagram_service_test.go | red: compile (undefined: SpecDiagramService, SpecDiagramOptions, NewSpecDiagramService, apperrors.ErrSavingDiagram) |
| T17 | R11 | TestRenderDiagramReadsTheNamedVariant | internal/services/spec_diagram_service_test.go | red: compile (undefined: SpecDiagramService, SpecDiagramOptions, NewSpecDiagramService, apperrors.ErrSavingDiagram) |
| T18 | R13 | TestRenderDiagramReturnsLoadErrorsUnchanged | internal/services/spec_diagram_service_test.go | red: compile (undefined: SpecDiagramService, SpecDiagramOptions, NewSpecDiagramService, apperrors.ErrSavingDiagram) |
| T19 | R14 | TestRenderDiagramReturnsHashErrors | internal/services/spec_diagram_service_test.go | red: compile (undefined: SpecDiagramService, SpecDiagramOptions, NewSpecDiagramService, apperrors.ErrSavingDiagram) |
| T20 | R16 | TestRenderDiagramWritesTheOutputFileAtomically | internal/services/spec_diagram_service_test.go | red: compile (undefined: SpecDiagramService, SpecDiagramOptions, NewSpecDiagramService, apperrors.ErrSavingDiagram) |
| T21 | R16 | TestRenderDiagramReturnsSavingErrorWhenWriteFails | internal/services/spec_diagram_service_test.go | red: compile (undefined: SpecDiagramService, SpecDiagramOptions, NewSpecDiagramService, apperrors.ErrSavingDiagram) |
| T22 | R18 | TestRenderDiagramWritesNothingElse | internal/services/spec_diagram_service_test.go | red: compile (undefined: SpecDiagramService, SpecDiagramOptions, NewSpecDiagramService, apperrors.ErrSavingDiagram) |
| T23 | R09 | TestRenderDiagramReturnsInvalidSpecError | internal/services/spec_diagram_service_test.go | red: compile (undefined: SpecDiagramService, SpecDiagramOptions, NewSpecDiagramService, apperrors.ErrSavingDiagram) |
| T24 | R19,R22 | TestReportWithDiagramMatchesTheGoldenPage | internal/services/report_render_service_diagram_test.go | red: compile (undefined: NewReportRenderServiceWithDiagram, NewSpecDiagramService) |
| T25 | R19 | TestReportDiagramSectionHasSourceAndTwoCaptionedTables | internal/services/report_render_service_diagram_test.go | red: compile (undefined: NewReportRenderServiceWithDiagram, NewSpecDiagramService) |
| T26 | R20 | TestReportShowsANoteWhenTheSpecHashDiffers | internal/services/report_render_service_diagram_test.go | red: compile (undefined: NewReportRenderServiceWithDiagram, NewSpecDiagramService) |
| T27 | R20 | TestReportShowsANoteWhenTheSpecCannotBeReadOrDrawn | internal/services/report_render_service_diagram_test.go | red: compile (undefined: NewReportRenderServiceWithDiagram, NewSpecDiagramService) |
| T28 | R21 | TestReportWithoutDiagramDependenciesIsUnchanged | internal/services/report_render_service_diagram_test.go | red: compile (undefined: NewReportRenderServiceWithDiagram, NewSpecDiagramService) |
| T29 | R22 | TestReportDiagramTextIsEscapedAndPageStaysSelfContained | internal/services/report_render_service_diagram_test.go | red: compile (undefined: NewReportRenderServiceWithDiagram, NewSpecDiagramService) |
| T30 | R10,R22 | TestReportWithDiagramIsByteIdenticalForTheSameInputs | internal/services/report_render_service_diagram_test.go | red: compile (undefined: NewReportRenderServiceWithDiagram, NewSpecDiagramService) |
| T31 | R23,R17 | TestDiagramCommandPrintsOnlyTheMermaidSource | internal/cli/diagram_command_test.go | red: compile (undefined: newDiagramCommand, services.SpecDiagramOptions, services.SpecDiagramResult) |
| T32 | R23,R17 | TestDiagramCommandWithOutPrintsWhereItWrote | internal/cli/diagram_command_test.go | red: compile (undefined: newDiagramCommand, services.SpecDiagramOptions, services.SpecDiagramResult) |
| T33 | R23,R12,R15 | TestDiagramCommandWithEmptyFlagsReachesTheServiceAsGiven | internal/cli/diagram_command_test.go | red: compile (undefined: newDiagramCommand, services.SpecDiagramOptions, services.SpecDiagramResult) |
| T34 | R23,R13 | TestDiagramCommandWithoutASpecExitsNotFound | internal/cli/diagram_command_test.go | red: compile (undefined: newDiagramCommand, services.SpecDiagramOptions, services.SpecDiagramResult) |
| T35 | R23 | TestDiagramCommandRejectsArguments | internal/cli/diagram_command_test.go | red: compile (undefined: newDiagramCommand, services.SpecDiagramOptions, services.SpecDiagramResult) |
| T39 | R15 (E31,E32) | TestRenderDiagramAcceptsNestedOutputPathsWithSpaces | internal/services/spec_diagram_service_test.go | red: compile (undefined: SpecDiagramService, SpecDiagramOptions, NewSpecDiagramService, apperrors.ErrSavingDiagram) |
| T40 | R12,R15 (E35) | TestRenderDiagramChecksVariantThenOutputBeforeReading | internal/services/spec_diagram_service_test.go | red: compile (undefined: SpecDiagramService, SpecDiagramOptions, NewSpecDiagramService, apperrors.ErrSavingDiagram) |
| T41 | R17 (E36) | TestDiagramCommandWithOutHandlesShortHashes | internal/cli/diagram_command_test.go | red: compile (undefined: newDiagramCommand, services.SpecDiagramOptions, services.SpecDiagramResult) |
| T42 | R07 (E37,E38) | TestDrawSpecCutsLabelsAtTheRuneBoundary | internal/services/mermaid_renderer_test.go | red: compile (undefined: SpecDiagramService, NewSpecDiagramService, SpecDiagramNode, SpecDiagramConnection, apperrors.ErrDiagramSpecInvalid) |
| T43 | R07 (E39) | TestDrawSpecRedactsBeforeCuttingLongLabels | internal/services/mermaid_renderer_test.go | red: compile (undefined: SpecDiagramService, NewSpecDiagramService, SpecDiagramNode, SpecDiagramConnection, apperrors.ErrDiagramSpecInvalid) |
| T44 | R20,R21 (E40) | TestReportServiceWithNilDiagramDependenciesDoesNotPanic | internal/services/report_render_service_diagram_test.go | red: compile (undefined: NewReportRenderServiceWithDiagram, NewSpecDiagramService) |

Every package that holds these tests fails to compile now, so each row is red for the missing production symbol. T24 additionally needs `report_render_service_diagram_golden.html` and T01 additionally compares with `mermaid_renderer_golden.mmd`; both files are created by the build stage with `FORGE_UPDATE_GOLDEN=1` (they are not test paths, so the tests-only guard would refuse them here). T01 also checks the output against the same text inline.

## Edge-case decisions (step 2)

- E01-E10, E12-E30: covered by the spec rows named in the table of edge cases (T03-T13, T14-T35).
- E11 (cycle, self edge): added to T06 (no row names it in the spec).
- E31 (blank, spaces, bare `.mmd`, `dir/.mmd`): added to T15; rule copied from S50's guard (D12): a name that is only the extension is refused.
- E32 (backslash, spaces in path): backslash cases in T15, accepted spaced nested path in new row T39. NUL byte: out of scope, S50's guard does not check it and the store rejects it.
- E33 (nested folder that does not exist): new row T39 on the memory store; real folder creation is the store's job (S02), out of scope here.
- E34 (display path): covered by T20 (`filepath.Join(RootDirectory(), OutputPath)`).
- E35 (variant with out, guard order): new row T40.
- E36 (short or blank hash printed): new row T41.
- E37, E38 (60 vs 61 characters, rune boundary, blank id): new row T42.
- E39 (redact before cut): new row T43.
- E40 (nil deps, report load error): new row T44.
- Escape of `-->` and `---`: added as cases in T08.
- Time or random value (R10): no clock needed; T02 covers map order with the reordered spec.
- T29 deviation: the spec says no `onerror=`; the escaped source legitimately holds the text `onerror=alert#40;1#41;` (`=` is allowed by R07), so the test forbids raw `<script`, `<img`, `<iframe` and raw quoted labels instead, and checks the S50 CSP line.
