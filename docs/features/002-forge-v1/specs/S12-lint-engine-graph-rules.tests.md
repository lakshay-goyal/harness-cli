# S12 · Lint engine and graph rules: test manifest

Written by `feature-tdd` on 2026-12-09. Do not hand-edit this file; re-run the skill if the spec changes.

Red run: `go test ./internal/services/lintrules/... ./internal/services/ ./internal/mappers/ ./internal/cli/`, done on branch
`feature/002-S12-lint-engine-graph-rules` before any production code existed. All four packages fail to build:
- `internal/services/lintrules`: no non-test Go files, so `lintrules.Rule`, `LintInput`, `DisplayName`, `NewDAGRule`, `NewBindingsRule`, `DAGRuleID` and `BindingsRuleID` are undefined.
- `internal/services`: it imports `internal/services/lintrules`, which has no non-test Go files. `SpecLintService`, `NewSpecLintService`, `models.LintFinding` and `models.LintReport` are also undefined, as are `apperrors.ErrLint*`, `ErrLoadingLintInput` and `ErrLintRulesMisconfigured`.
- `internal/mappers`: undefined `models.LintReport`, `models.LintFinding`, `models.LintSeverity*`, `ToLintReportDTO` and `dtos.LintFindingDTO`.
- `internal/cli`: undefined `models.LintReport`, `models.LintFinding`, `newLintCommand`, `mappers.ToLintReportDTO`, `dtos.LintReportDTO` and `apperrors.ErrLint*`.

Self-check: the tests were also compiled and run against a throwaway implementation in a scratch copy outside the
repository, which has since been deleted. All 36 test functions passed there, including the exact S05 fixture
expectations of T22. So the expectations agree with each other and with the S05 test data. No production file was
written to the worktree.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R19 | TestDisplayNameQuotesAnythingThatIsNotASimpleName | internal/services/lintrules/rule_test.go | red: compile (no non-test Go files in lintrules; undefined: lintrules.DisplayName) |
| T02 | R10, R12, R13 | TestDAGRuleAcceptsAValidLinearSpecAndAMapLoop | internal/services/lintrules/dag_rule_test.go | red: compile (undefined: lintrules.NewDAGRule, DAGRuleID) |
| T03 | R10 | TestDAGRuleReportsStructuralGraphProblems | internal/services/lintrules/dag_rule_test.go | red: compile (undefined: lintrules.NewDAGRule, models.LintFinding) |
| T04 | R11 | TestDAGRuleChecksTheTriggerBlockAndTriggerNodes | internal/services/lintrules/dag_rule_test.go | red: compile (undefined: lintrules.NewDAGRule) |
| T05 | R12 | TestDAGRuleReportsDeadAndUnreachableNodes | internal/services/lintrules/dag_rule_test.go | red: compile (undefined: lintrules.NewDAGRule) |
| T06 | R13 | TestDAGRuleReportsCyclesThatSkipMapNodes | internal/services/lintrules/dag_rule_test.go | red: compile (undefined: lintrules.NewDAGRule) |
| T07 | R14, R15, R16 | TestBindingsRuleAcceptsBoundTypedRequiredFields | internal/services/lintrules/bindings_rule_test.go | red: compile (undefined: lintrules.NewBindingsRule, BindingsRuleID) |
| T08 | R14 | TestBindingsRuleRejectsBlankMalformedUnknownAndSelfBindings | internal/services/lintrules/bindings_rule_test.go | red: compile (undefined: lintrules.NewBindingsRule) |
| T09 | R15 | TestBindingsRuleRejectsProducersThatAreNotUpstream | internal/services/lintrules/bindings_rule_test.go | red: compile (undefined: lintrules.NewBindingsRule) |
| T10 | R16 | TestBindingsRuleRejectsMissingSchemasFieldsAndTypes, TestBindingsRuleRejectsAFieldStepInsideANonObject | internal/services/lintrules/bindings_rule_test.go | red: compile (undefined: lintrules.NewBindingsRule) |
| T11 | R17 | TestBindingsRuleWarnsWhenABoundFieldIsOptional | internal/services/lintrules/bindings_rule_test.go | red: compile (undefined: lintrules.NewBindingsRule, models.LintSeverityWarning) |
| T12 | R18 | TestGraphRulesNeverPanicOnPartialSpecs | internal/services/lintrules/rule_test.go | red: compile (undefined: lintrules.Rule, LintInput) |
| T13 | R18 | TestGraphRulesReturnTheSameFindingsEveryRun | internal/services/lintrules/rule_test.go | red: compile (undefined: lintrules.Rule, LintInput) |
| T14 | R03 | TestLintSpecWithNoRulesOrDuplicateRuleIDsReturnsMisconfigured | internal/services/spec_lint_service_test.go | red: compile (lintrules has no non-test Go files; undefined: NewSpecLintService, apperrors.ErrLintRulesMisconfigured) |
| T15 | R04 | TestLintSpecRejectsPathsOutsideTheProject | internal/services/spec_lint_service_test.go | red: compile (undefined: NewSpecLintService) |
| T16 | R05 | TestLintSpecWithoutASpecFileReturnsNotFound | internal/services/spec_lint_service_test.go | red: compile (undefined: apperrors.ErrLintSpecNotFound, ErrLoadingLintInput) |
| T17 | R06 | TestLintSpecClassifiesLoadFailures | internal/services/spec_lint_service_test.go | red: compile (undefined: apperrors.ErrLintInputMalformed, ErrLoadingLintInput) |
| T18 | R07, R08 | TestLintSpecBuildsTheRuleInputFromTheProject | internal/services/spec_lint_service_test.go | red: compile (undefined: lintrules.LintInput, NewSpecLintService) |
| T19 | R01, R09 | TestLintSpecRunsRulesInIDOrderAndSortsFindings | internal/services/spec_lint_service_test.go | red: compile (undefined: models.LintFinding, apperrors.ErrLintFailed) |
| T20 | R02 | TestLintSpecWithOnlyWarningsPasses | internal/services/spec_lint_service_test.go | red: compile (undefined: NewSpecLintService) |
| T21 | R02 | TestLintSpecWithAnErrorFindingReturnsReportAndLintFailed | internal/services/spec_lint_service_test.go | red: compile (undefined: apperrors.ErrLintFailed) |
| T22 | R01, R02, R12, R13, R15, R16, R17 | TestLintSpecOnTheXPostingExamplesPassesAndFailsCorrectly | internal/services/spec_lint_service_test.go | red: compile (undefined: lintrules.NewDAGRule, NewBindingsRule, NewSpecLintService) |
| T23 | R18 | TestLintSpecTwiceGivesIdenticalReports | internal/services/spec_lint_service_test.go | red: compile (undefined: NewSpecLintService) |
| T24 | R20 | TestToLintReportDTOCountsErrorsAndWarnings | internal/mappers/lint_mapper_test.go | red: compile (undefined: ToLintReportDTO, models.LintReport, dtos.LintFindingDTO) |
| T25 | R20 | TestLintCommandPrintsAPassingReportAndExitsZero | internal/cli/lint_command_test.go | red: compile (undefined: newLintCommand, models.LintReport) |
| T26 | R20 | TestLintCommandWithErrorFindingsPrintsReportAndExitsSix | internal/cli/lint_command_test.go | red: compile (undefined: newLintCommand, apperrors.ErrLintFailed) |
| T27 | R20 | TestLintCommandJSONOutputMatchesTheReport | internal/cli/lint_command_test.go | red: compile (undefined: newLintCommand, mappers.ToLintReportDTO, dtos.LintReportDTO) |
| T28 | R20 | TestLintCommandPassesTheFileFlagToTheService | internal/cli/lint_command_test.go | red: compile (undefined: newLintCommand) |
| T29 | R20 | TestLintCommandWithoutAReportPrintsOnlyTheError | internal/cli/lint_command_test.go | red: compile (undefined: newLintCommand, apperrors.ErrLintSpecNotFound, ErrLoadingLintInput, ErrLintInputMalformed, ErrLintRulesMisconfigured) |
| T30 | R20 | TestUserCanLintTheXPostingSpec | tests/e2e/wave_02_e2e_test.go | handed to wire-wave-2 (S20); not written here (testing.md: feature specs write no e2e tests) |
| T31 | R20 | TestLintOfACyclicSpecExitsWithCheckFailed | tests/e2e/wave_02_e2e_test.go | handed to wire-wave-2 (S20); not written here |
| T32 | R05 | TestLintWithoutASpecExitsNotFound | tests/e2e/wave_02_e2e_test.go | handed to wire-wave-2 (S20); not written here |
| T33 | R10, R13 (§4 `specGraph` dedupe; edge case E11) | TestGraphRulesTreatADuplicateEdgeAsOneEdge | internal/services/lintrules/rule_test.go | red: compile (undefined: lintrules.NewDAGRule, NewBindingsRule) |
| T34 | R14 (Q09; edge case E14) | TestBindingsRuleRejectsTriggerAndNonSimpleNodeBindings | internal/services/lintrules/bindings_rule_test.go | red: compile (undefined: lintrules.NewBindingsRule) |
| T35 | R15 (spec E09 "ignored by later checks"; edge case E16) | TestBindingsRuleIgnoresInvalidEdgesWhenCheckingUpstream | internal/services/lintrules/bindings_rule_test.go | red: compile (undefined: lintrules.NewBindingsRule) |
| T36 | R16, R17 (edge case E20) | TestBindingsRuleWarnsOnceForANestedOptionalPath | internal/services/lintrules/bindings_rule_test.go | red: compile (undefined: lintrules.NewBindingsRule) |
| T37 | R04 (edge case E32) | TestLintSpecAcceptsAPathWithSpaces | internal/services/spec_lint_service_test.go | red: compile (undefined: NewSpecLintService) |
| T38 | §4 command table "args: none", R04 (edge case E40) | TestLintCommandRejectsExtraArgumentsAndBadFlags | internal/cli/lint_command_test.go | red: compile (undefined: newLintCommand) |

Test helper (test path, Owns cell): `internal/testutil/lint_fakes.go` adds `LintLinearSpec()` and `LintMapLoopSpec()` (models only).

## Edge cases from step 1 that are not in spec §7: verdicts

The edge-case ids below are the edge-case-finder's (E01–E40), not the spec's §6 ids.

| edge case | verdict | where |
|---|---|---|
| E11 duplicate edges | new row | T33 |
| E12 edge tuple of the wrong length or nil | covered by existing rows | `Edges` is `[][2]string`. A short tuple either fails S05's strict decode (a `*SpecDecodeError`, so exit 2, T17) or decodes with a blank end ("edge k has a blank end", T03). S12 does not own the decode. |
| E14 node id the binding pattern cannot match (capitals, hyphen); `trigger.out…` | new row | T34 |
| E16 binding reachable only through an invalid edge | new row | T35 |
| E18 recursive or deep schema | out of scope | the subset has no `$ref` (Q02), so a schema cannot be recursive. The field walk is bounded by the binding's length. T10's deep-path case covers "only the first problem". |
| E20 nested path with optional parents | new row | T36 (exactly one warning per binding) |
| E22 very long ids or input names | out of scope | R19 asks only for quoting, which T01, T03 and T08 cover. No requirement truncates messages. |
| E24 thousands of nodes (performance) | out of scope | no requirement sets a time budget, and a timing test would be flaky. §4 `reachableFrom` keeps a BFS for each binding, which is linear in the graph size. |
| E29 a third-party rule panics or returns nil | out of scope | R18 makes "never panic" part of the rule contract. Simple-code.md forbids `panic`/`recover` plumbing. A nil return gives no findings, which needs no special path. The two built-in rules are covered by T12. |
| E32 path with spaces / backslashes | new row (spaces); out of scope (backslashes) | T37. Forge targets macOS and Linux, where a backslash is an ordinary name character with no `..` meaning. |
| E33 `FORGE_DIR` relative, absolute or with spaces | out of scope for S12 | the store root is built by config/app (wire-wave-2, S20). S12 only receives repositories on that store. The S20 e2e rows T30–T32 run in a tmp dir. |
| E37 old or newer spec version | covered by existing row | S05 decides whether a version is a decode error. S12 only classifies `*SpecDecodeError` as exit 2, which T17 covers. Version semantics are S05's `spec validate` (§8). |
| E40 extra args, unknown flags, `--json=maybe`, empty `--file` | new row | T38 |
| Wrong phase or state | out of scope | the spec has no phase guard, so lint runs in any state. A project with no spec gives exit 3 (T16, T32). |
| Time and timezone | out of scope | only `Now` is passed to rules (T18). Nothing printed depends on time. |
| Half-written files | out of scope | lint writes nothing (§8). S38 writes `lint.json`. |
| `--json` with nil findings prints `[]` | covered by existing rows | T24 and T27 ("passing report without findings") |
| Write error on stdout in text mode | out of scope | the spec does not specify it. Every repo command prints with `fmt.Fprintf` like `init_command.go`, and an in-memory buffer cannot fail. |
| E01–E10, E13, E15, E17, E19, E21, E23, E25–E28, E30, E31, E34–E36, E38, E39 | covered by existing rows | as the finder's table lists (T02–T29) |

## Choices the tests pin (spec left them open)

- Node-id field: findings about one node carry that node's id (the consumer for L0-02). Findings at `nodes`, `edges[k]`, `trigger` and `edges` (no entry) carry `""`. The cycle finding carries the first node of the cycle (§4).
- A node with a blank id, or a later duplicate of an id, gets only its structural error. Later checks (dead, unreachable, cycle) skip it.
- A self-loop uses the same template: `nodes a form a cycle that does not pass through a map node`.
- In L0-02 "has no field" messages, `S` is the producer's schema name. This is pinned for a top-level field only. For a step inside a non-object nested field, the test checks only the binding prefix, the field name and that there is a single finding.
- The `--json` output is compared with `json.MarshalIndent(ToLintReportDTO(report), "", "  ")`, ignoring trailing newlines.
- Extra arguments and bad flags must give a non-zero exit with nothing on stdout. The exact code is not pinned, the same as the status command's T76.
