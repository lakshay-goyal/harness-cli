# S52 · Spec diff, impact analysis and re-verify plan: test manifest

Written by `feature-tdd` on 2026-12-09. Run:
`go test ./internal/services/... -run 'Diff|Impact|Plan|NextVersion|EveryFieldPath|SpecDiffIsEmpty'`

Red proof: `go test` on `internal/services` fails to build, and every compile error is an undefined S52 contract symbol
(`models.SpecDiff`, `models.ImpactAnalysis`, `models.ReverifyPlan`, `models.LayerPlan`, `models.FieldChange`,
`models.NodeSummary`, `models.ChangeClass*`, `models.VersionBump*`, `models.Reaccept*`, `models.LayerScope*`,
`models.ExtraCheck*`, `models.CurrentSpecDiffSchemaVersion`, `NewSpecDiffService`, `SpecDiffIsEmpty`, `ChangeClassOrder`,
`nodeFieldValues`, `specFieldValues`, `classifyNodeField`). `go test -gcflags=-e` lists no other kind of error.
A second check ran in a throwaway copy under the session scratchpad, not in the worktree: with a do-nothing stub of the
§4.1/§4.2 contract, all 37 tests compiled, `go vet` passed, and every test failed on its assertions.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01, R03, R04 | TestDiffOfThePRDLinkedInChangeMatchesTheWorkedExample | internal/services/spec_diff_service_test.go | red: compile (undefined: NewSpecDiffService, models.SpecDiff …) |
| T02 | R02 | TestDiffIgnoresOrderOnlyChanges | internal/services/spec_diff_service_test.go | red: compile (undefined: NewSpecDiffService, SpecDiffIsEmpty) |
| T03 | R01 | TestDiffListsEveryChangedNodeFieldInContractOrder | internal/services/spec_diff_service_test.go | red: compile (undefined: models.FieldChange) |
| T04 | R01 | TestDiffListsSpecLevelAndSchemaChanges | internal/services/spec_diff_service_test.go | red: compile (undefined: models.FieldChange) |
| T05 | R03 | TestDiffTreatsARenameAsRemoveAndAdd | internal/services/spec_diff_service_test.go | red: compile (undefined: models.NodeSummary) |
| T06 | R04 | TestDiffParsesPromptVersions | internal/services/spec_diff_service_test.go | red: compile (undefined: models.PromptChange) |
| T07 | R05 | TestDiffRecordsModelAndConnectorChanges | internal/services/spec_diff_service_test.go | red: compile (undefined: models.ModelChange, models.ConnectorChange) |
| T08 | R06 | TestDiffTreatsNilSpecsAsEmpty | internal/services/spec_diff_service_test.go | red: compile (undefined: NewSpecDiffService) |
| T09 | R19 | TestDiffDoesNotChangeItsInputs | internal/services/spec_diff_service_test.go | red: compile (undefined: NewSpecDiffService) |
| T10 | R07, R09 | TestImpactOfThePRDChangeMarksChangedAndDownstreamNodes | internal/services/impact_analysis_test.go | red: compile (undefined: models.ChangedNode, models.ImpactAnalysis) |
| T11 | R07 | TestImpactMarksNodesForRemovedNodesEdgesSchemasAndClaims | internal/services/impact_analysis_test.go | red: compile (undefined: models.ImpactAnalysis) |
| T12 | R08 | TestImpactFollowsEdgesAndInputBindings | internal/services/impact_analysis_test.go | red: compile (undefined: models.ImpactAnalysis) |
| T13 | R08 | TestImpactStopsOnCycles | internal/services/impact_analysis_test.go | red: compile (undefined: models.ImpactAnalysis) |
| T14 | R09, R19 | TestImpactListsAreInSpecOrder | internal/services/impact_analysis_test.go | red: compile (undefined: models.ImpactAnalysis) |
| T15 | R10, R11, R14 | TestPlanForThePRDChangeIsMajorAndFull | internal/services/reverify_planner_test.go | red: compile (undefined: models.ReverifyPlan, models.LayerPlan) |
| T16 | R10, R14 | TestPlanClassifiesEachKindOfChange | internal/services/reverify_planner_test.go | red: compile (undefined: models.ChangeClass*, models.VersionBump*, models.Reaccept*) |
| T17 | R11, R12, R13 | TestPlanScopesLayersAndAddsExtraChecks | internal/services/reverify_planner_test.go | red: compile (undefined: models.LayerScope*, models.ExtraCheck*) |
| T18 | R13, R16 | TestPlanUsesCallerSetAutonomyAndClaims | internal/services/reverify_planner_test.go | red: compile (undefined: models.ValueChange, models.ChangeFinding) |
| T19 | R15 | TestPlanForAnEmptyDiffDoesNothing | internal/services/reverify_planner_test.go | red: compile (undefined: models.LayerScopeSkip) |
| T20 | R19 | TestPlanFindingsAreOrderedByClassNodeAndPath | internal/services/reverify_planner_test.go | red: compile (undefined: models.ReverifyPlan) |
| T21 | R17 | TestNextVersionAppliesSemverResets | internal/services/spec_diff_service_test.go | red: compile (undefined: NewSpecDiffService, models.VersionBump*) |
| T22 | R18 | TestNextVersionRejectsBadVersionsAndBumps | internal/services/spec_diff_service_test.go | red: compile (undefined: NewSpecDiffService) |
| T23 | R10 | TestEveryFieldPathHasAClass | internal/services/reverify_planner_test.go | red: compile (undefined: ChangeClassOrder, nodeFieldValues, specFieldValues, classifyNodeField) |
| T24 | R01, §4.2 (EC05, EC06, EC10) | TestDiffTreatsMissingOptionalBlocksAsAbsent | internal/services/spec_diff_service_test.go | red: compile (undefined: models.FieldChange) |
| T25 | R01, §4.3 effects row (EC11) | TestDiffTreatsBlankEffectsAsNone | internal/services/spec_diff_service_test.go | red: compile (undefined: models.FieldChange) |
| T26 | R01, R02, §4.3 retry/verify rows (EC07, EC08) | TestDiffKeepsListOrderInsideRetryAndVerify | internal/services/spec_diff_service_test.go | red: compile (undefined: models.FieldChange) |
| T27 | R10, §4.3 uses/effects rows (EC15) | TestPlanGivesOneFindingPerChangedField | internal/services/reverify_planner_test.go | red: compile (undefined: models.ReverifyPlan) |
| T28 | R04, R05 (EC19) | TestDiffAddsPromptModelAndConnectorChangesOnlyWhenThoseFieldsChange | internal/services/spec_diff_service_test.go | red: compile (undefined: NewSpecDiffService) |
| T29 | R12 (EC21) | TestPlanModelSwapListsEachNodeOnce | internal/services/reverify_planner_test.go | red: compile (undefined: models.LayerPlan) |
| T30 | R07 (EC22, EC26, EC27) | TestImpactIgnoresRemovedNodesBlankSchemasAndMalformedClaims | internal/services/impact_analysis_test.go | red: compile (undefined: models.ImpactAnalysis) |
| T31 | R08 (EC23, EC24, EC25 self-binding) | TestImpactIgnoresDanglingEdgesSelfLoopsAndNonNodeBindings | internal/services/impact_analysis_test.go | red: compile (undefined: models.ImpactAnalysis) |
| T32 | R13, R16 (EC27, EC28) | TestPlanClaimsToRecheckAreSortedAndUnique | internal/services/reverify_planner_test.go | red: compile (undefined: NewSpecDiffService) |
| T33 | R15, §4.1 SpecDiffIsEmpty (EC30) | TestSpecDiffIsEmptyCountsCallerSetFields | internal/services/spec_diff_service_test.go | red: compile (undefined: SpecDiffIsEmpty, models.ValueChange) |
| T34 | R06, R07 (EC31) | TestImpactTreatsANilSpecAsEmpty | internal/services/impact_analysis_test.go | red: compile (undefined: NewSpecDiffService) |
| T35 | R11 (EC32) | TestPlanWithAnEmptyImpactSkipsScopedLayers | internal/services/reverify_planner_test.go | red: compile (undefined: models.ImpactAnalysis) |
| T36 | §4.2 non-nil lists, R11 (EC33) | TestDiffImpactAndPlanNeverReturnNilLists | internal/services/reverify_planner_test.go | red: compile (undefined: NewSpecDiffService) |
| T37 | R17, R18 (EC36) | TestNextVersionRefusesABumpPastTheLimit | internal/services/spec_diff_service_test.go | red: compile (undefined: NewSpecDiffService) |

No e2e rows (spec §7: S52 has no command).

## Edge cases from edge-case-finder (EC01–EC40), verified into the plan

These ids are named EC01 to EC40 so they don't clash with the spec's own §6 ids E01 to E25.

| id | edge case | decision |
|---|---|---|
| EC01 | equal specs and the reordered fixture | covered by T02 (E01 case) and T19 |
| EC02 | nodes and edges reordered, an edge listed twice | covered by T02 and T14 |
| EC03 | set lists reordered vs `rules` reordered | covered by T02 (tools, secrets, data_egress, covers) and T03 (`rules` case) |
| EC04 | `required` reordered inside nested `properties` and `items` | covered by T02: case "schema required reordered inside properties and items" added to its table (R02 "at any depth") |
| EC05 | `human`, `retry`, `on_error` nil on one side | new row T24 |
| EC06 | empty `human`, `retry` or `on_error` block vs nil | new row T24 (empty block = absent, no change; decision below) |
| EC07 | `retry.on` reordered | new row T26 (a change: `retry` compares as ordered JSON per §4.3) |
| EC08 | `verify` lists reordered | new row T26 (a change, per §4.3) |
| EC09 | map key order (`in`, `verify.thresholds`) | covered by T02 E01 case: the reordered fixture sorts `thresholds` and `in` keys |
| EC10 | `step_cap` 0 ↔ N | new row T24 (0 = absent, so old/new text is "") |
| EC11 | `effects` blank vs `none` | new row T25 |
| EC12 | kind changes away from `human` | covered by T16: case "kind changed away from human" added (D07) |
| EC13 | added node of kind `human` | covered by T16: case "human node added" added (logic_change) |
| EC14 | added node with effects `write` | covered by T16: case "write node added" added (logic_change) |
| EC15 | `uses` and `effects` change in one edit | new row T27 |
| EC16 | `uses` change on an external_write node | covered by T16 (E07 case) |
| EC17 | blank `uses`, `mcp:x`, `mcp:/op` | covered by T07: three cases added to its table |
| EC18 | prompt forms `a@3@4`, `a@`, `a@-1`, `a@007`, overflow, `@2`, empty | covered by T06: seven cases added to its table |
| EC19 | other fields change, prompt unchanged | new row T28 |
| EC20 | model change on an action node | covered by T16 and T17 (E21 cases) |
| EC21 | model swap with no llm/agent nodes; no duplicates in L1 | new row T29 |
| EC22 | removed node whose successors are removed too | new row T30 |
| EC23 | dangling edge, self-loop | new row T31 |
| EC24 | bindings that name no node (`trigger.payload`, literal) | new row T31 |
| EC25 | binding to the node itself / node id containing a dot | self-binding: new row T31. Dotted id: out of scope, because S05 validation only accepts ids matching `^[a-z][a-z0-9_]*$` (internal/services/spec_service_guards.go:122), so no valid spec has one |
| EC26 | blank `out.schema` with changed schemas | new row T30 |
| EC27 | `rate_limit` not in `research://claims/<id>` form | new rows T30 (impact) and T32 (ClaimsToRecheck) |
| EC28 | duplicate or unknown ids in `ChangedClaims` | new row T32 |
| EC29 | `AutonomyChange` with equal or empty values | out of scope: R16 says a finding is added "when set", and D06 makes the caller (S63) responsible for setting it only on a real change. S52 follows R16 literally, which over-selects in line with D01, so no test pins it |
| EC30 | `SpecDiffIsEmpty` with caller-set fields | new row T33 |
| EC31 | `Impact` with a nil spec | new row T34 |
| EC32 | `PlanReverify` with a zero `ImpactAnalysis` | new row T35 |
| EC33 | every output list is non-nil, and there are always 5 layers | new row T36 |
| EC34 | duplicate node ids inside one spec | out of scope: S05 validation rejects them (internal/services/spec_service_rules_test.go:226, `broken_duplicate_node_id.yaml`) before any caller diffs |
| EC35 | unicode or blank ids, ids containing the separator | out of scope: node ids are limited to `^[a-z][a-z0-9_]*$` (spec_service_guards.go:122), so the `edgeKey` separator cannot clash with a valid id |
| EC36 | `NextVersion` at the 999999 limit, and `v0.0.0` | new row T37 (a bump past the limit is refused). `v0.0.0` and `v999999.999999.999998` patch cases added to T21 |
| EC37 | empty, whitespace or uppercase input, 4 parts, `+build`, `v+1.2.3`, `v1.-2.3`, both arguments bad | covered by T22: cases added to its table. When both are bad, `version` is reported |
| EC38 | bump `none` with an invalid version | covered by T22: case added (field `version`) |
| EC39 | findings order inside one class and node | covered by T20 |
| EC40 | inputs not changed; nested slice aliasing | covered by T09: the inputs carry unsorted `Tools`, `Covers`, `DataEgress`, `Secrets`, schema `required` (nested too), and `Rules` and `Verify` lists |

## Choices the tests pin (open in the spec; recorded as decisions)
- An empty `human`, `retry` or `on_error` block equals an absent one: no change is reported (T24).
- A zero `step_cap` (or a blank text field) is "absent": its old/new text is "" (T24).
- A blank `effects` is shown as `"none"` in the field text and in `OldEffects`/`NewEffects` (T25).
- In a prompt, `@` followed by digits only is a version (`a@007` gives 7). Anything else (`a@-1`, `a@`, overflow) gives version 0 and keeps the whole value as the path (T06).
- `connectorName`: `mcp:` with no `/`, or with nothing between `mcp:` and `/`, keeps the whole value (T07).
- Edge findings have an empty `NodeID`, path `edge` and detail `from → to` (T15). Within one class and node, findings follow the §4.3 path order (T27).
- A field finding's detail is `old → new` with the raw values; the test pins the prompt case (T15).
- `NextVersion` checks `version` before `bump`. A bump that would take a part past 999999 is `ErrInvalidInput` with field `version` (T22, T37).
- A claim id named twice in `ChangedClaims` gives one `stale_claim` finding. Ids no node uses are still rechecked (T32).
- `Impact` on a nil spec treats it as an empty spec (T34).
- `fieldValue` has a `Path string` field (T23 reads it).
