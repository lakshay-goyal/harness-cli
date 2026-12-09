# S57 n8n-target: test manifest

All rows are red now: `go test ./internal/services/ -run N8n` fails to build (`undefined: NewN8nTarget`, `models.N8nWorkflow`,
`models.N8nCompileReport`, `models.CompileTargetN8n`, `apperrors.ErrN8nConstructsUnsupported`, `apperrors.ErrN8nNodeTypesInvalid`,
`assets.N8nNodeTypesJSON`, `n8nReportPath`, `n8nWorkflowPath`, `n8nMockWorkflowPath`). Golden files under
`internal/services/testdata/golden/n8n/` do not exist yet; the builder writes them with `-update` and reviews them.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01 | TestNewN8nTargetLoadsTheEmbeddedCatalog | internal/services/n8n_target_test.go | red: compile (undefined: NewN8nTarget) |
| T02 | R01, E15-E17, E19, E20 | TestNewN8nTargetRejectsBrokenCatalog | internal/services/n8n_target_test.go | red: compile (undefined: apperrors.ErrN8nNodeTypesInvalid) |
| T03 | R02, E01, E03, E23 | TestN8nCompileRefusesUnsupportedConstructsAndWritesNothing | internal/services/n8n_target_test.go | red: compile (undefined: apperrors.ErrN8nConstructsUnsupported) |
| T03 | R02, E02 | TestN8nCompileTruncatesTheProblemMessageAfterTen | internal/services/n8n_target_test.go | red: compile |
| T04 | R07, R08 | TestN8nTriggerFollowsTheTopLevelTrigger | internal/services/n8n_node_mapping_test.go | red: compile (undefined: models.N8nWorkflow) |
| T04 | E04 | TestN8nTriggerKindNodeIsTheTriggerNode | internal/services/n8n_node_mapping_test.go | red: compile |
| T04 | R08, E05, E06 | TestN8nTimeZoneComesFromSpecThenIntent | internal/services/n8n_node_mapping_test.go | red: compile |
| T05 | R09-R11, E07-E09 | TestN8nActionUsesConnectorNodeOrHTTPRequest | internal/services/n8n_node_mapping_test.go | red: compile |
| T06 | R09, R11, R12, E13 | TestN8nLLMNodeGetsChainAndModelSubNode | internal/services/n8n_node_mapping_test.go | red: compile |
| T07 | R16, R17, E10 | TestN8nCodeStubEmbedsRulesAsJSONAndThrows | internal/services/n8n_node_mapping_test.go | red: compile |
| T08 | R18, R09, E11, E12, E14 | TestN8nWaitAndHumanNodes | internal/services/n8n_node_mapping_test.go | red: compile |
| T09 | R16, E22 | TestN8nReportCarriesNotCarriedGuaranteesAndSecrets | internal/services/n8n_node_mapping_test.go | red: compile |
| T10 | R12, R13 | TestN8nConnectionsAndPositionsFollowTheGraph | internal/services/n8n_node_mapping_test.go | red: compile |
| T10 | E17 | TestN8nRootsAndEmptySpecs | internal/services/n8n_node_mapping_test.go | red: compile |
| T11 | R14 | TestN8nNodeIDsAreStableUUIDShapedHashes | internal/services/n8n_node_mapping_test.go | red: compile |
| T12 | R15, E15, E16 | TestN8nMockWorkflowPinsSampleDataForEveryStep | internal/services/n8n_node_mapping_test.go | red: compile |
| T12 | R15 | TestN8nPinnedSampleWrapsTopLevelNonObjects | internal/services/n8n_node_mapping_test.go | red: compile |
| T13 | R03, R04 | TestN8nCompileWritesThreeFilesAndReturnsResult | internal/services/n8n_target_test.go | red: compile |
| T14 | R05, E18 | TestN8nCompileReturnsHashAndWriteErrors | internal/services/n8n_target_test.go | red: compile |
| T15 | R19, E21 | TestN8nCompileIsDeterministic | internal/services/n8n_target_test.go | red: compile |
| T16 | R20, R06 | TestN8nTargetMatchesGoldenXPosting | internal/services/n8n_target_golden_test.go | red: compile (goldens also missing) |
| T17 | R20, R06 | TestN8nTargetMatchesGoldenSupportedKinds | internal/services/n8n_target_golden_test.go | red: compile (goldens also missing) |
| T18 | R03, R04 | TestCompileToN8nWritesImportableFiles | tests/e2e/wave_07_e2e_test.go | not written here: handed to wire-wave-7 (S61) per spec section 8 |
| T19 | E03, E04, E05, E07, E09 (finder) | TestN8nCompileReportsCyclesAndTriggerProblemsInOrder | internal/services/n8n_target_test.go | red: compile |
| T20 | E08, E10 (finder) | TestN8nCompileRefusesMalformedUsesAndPaddedEqualsText | internal/services/n8n_target_test.go | red: compile |
| T21 | E17, E18 (finder) | TestN8nTargetRefusesNilHashFunctionAndNilSpec | internal/services/n8n_target_test.go | red: compile |
| T22 | E40, E41 (finder), R01, D01 | TestCompileServiceSkipsNodeForTheN8nTarget, TestCompileServicePassesTheN8nUnsupportedErrorThrough | internal/services/n8n_target_test.go | red: compile |

## Decisions on the edge-case finder's list (step 2)

| finder id | decision |
|---|---|
| E01, E02, E06, E13, E19, E23 | covered by spec rows T03, T05, T02, T14, T15 |
| E03 self-edge, E04 downstream/two cycles, E05 cycle before positions | new T19 (list only cycle members; cycle check before layout; test must not hang) |
| E07 both/neither cron and every | new T19 (every wins; neither must not panic) |
| E08 leading space before `=` | new T20 and T03 (checked after TrimSpace) |
| E09 two trigger problems | new T19 (order: poll, every, then `=`) |
| E10 malformed uses | new T20 (exactly two non-blank parts after `mcp:`; case-sensitive prefix) |
| E11 connector case, E12 unknown effects | folded into T05 (exact match else HTTP; unknown effects POST) |
| E14 shared anthropic credential | folded into T06 |
| E15, E16, E17 catalog and nil hashSpec | folded into T02 and T21 |
| E18 nil spec | new T21 (any error, no panic) |
| E20, E21 first and third write fail | folded into T14 |
| E22 reuse of one store | folded into T15 (stale files kept, outputs overwritten) |
| E24 root with spaces | folded into T15 |
| E25 HTML escaping | not pinned: tests decode JSON and only require no raw `</script>`; builder default json.MarshalIndent |
| E26 rules edge cases | folded into T07 |
| E27 wait timeouts | folded into T08 (0s, negative, 500ms, abc, 30d need setup; 1.5h is 90 minutes) |
| E28 human nil, E29 llm no prompt | folded into T08, T06 |
| E30 notes edge cases | folded into T09 (blank idempotency key adds no note) |
| E31 secrets | folded into T09 (one note per unique name) |
| E32 invalid or blank zone | folded into T04 (blank is absent; unknown name written as is) |
| E33 zero nodes | folded into T10 (second test) |
| E34 trigger-kind with incoming edges or two trigger nodes | out of scope: S05 rejects it; not pinned |
| E35 diamond, duplicate edge | folded into T10; edge to or from the trigger node out of scope (S05) |
| E36 sub-node collision | folded into T10 |
| E37 sample edge cases | folded into T12 |
| E38 store/human pinned | folded into T12 |
| E39 | covered by T11 |
| E40, E41 | new T22 |
| E42 | out of scope (S34/S61) |

## Assumptions the tests pin (record as decisions)
- Id format: first 32 hex chars of SHA-256, cut 8-4-4-4-12.
- Sample depth: root object is depth 0; values deeper than 8 are null (`[[[[[[[[null]]]]]]]]` for ten nested arrays).
- Code stub: the three lines joined by newline, no trailing newline.
- Goldens reuse the S34 flag `typeScriptGoldenUpdate`.
