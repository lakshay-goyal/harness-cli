# S33 test manifest · Design scoring

All rows are unit tests in package `services`. Today the whole package fails to compile because the S33 types do not exist yet. Command: `go test ./internal/services/ -run 'DesignWeights|DesignScoring|ScoreVariant' -count=1`.

| row | requirement | test name | file | status now |
|---|---|---|---|---|
| T01 | R01 | TestDefaultDesignWeightsMatchThePRDTable | internal/services/design_scoring_service_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T02 | R01, R02 | TestNewDesignScoringServiceChecksWeights | internal/services/design_scoring_service_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T03 | R03 | TestScoreVariantReportsSixCriteriaInRubricOrder | internal/services/design_scoring_service_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T04 | R15 | TestScoreVariantTotalIsTheWeightedSumOfPoints | internal/services/design_scoring_service_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T05 | R16 | TestScoreVariantWithNilSpecScoresZeroOnEveryCriterion | internal/services/design_scoring_service_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T06 | R04 | TestScoreVariantIntentCoverageNeedsCoveringNodeAndPlannedTest | internal/services/design_scoring_service_criteria_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T07 | R05 | TestScoreVariantIntentWithoutSuccessCriteriaScoresZeroCoverage | internal/services/design_scoring_service_criteria_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T08 | R06 | TestScoreVariantReliabilityAveragesFourSubChecks | internal/services/design_scoring_service_criteria_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T09 | R07, R08 | TestScoreVariantBestPracticeCountsCitedMustClaims | internal/services/design_scoring_service_criteria_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T10 | R09 | TestScoreVariantRiskTreatsASecondPathAroundTheHumanNodeAsUngated | internal/services/design_scoring_service_criteria_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T11 | R09 | TestScoreVariantRiskCountsAutonomyApprovalAsAGate | internal/services/design_scoring_service_criteria_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T12 | R10 | TestScoreVariantRiskWithNoStartNodeCountsWritesAsUngated | internal/services/design_scoring_service_criteria_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T13 | R11, R12 | TestScoreVariantRunCostScalesAgainstTheBudget | internal/services/design_scoring_service_criteria_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T14 | R13 | TestScoreVariantHumanEffortCountsApprovalsPerWeek | internal/services/design_scoring_service_criteria_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T15 | R13, R14 | TestScoreVariantHumanEffortRecordsCanaryApprovalsAndUnknownRuns | internal/services/design_scoring_service_criteria_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T16 | R16 | TestScoreVariantWithNilIntentScoresAgainstAnEmptyIntent | internal/services/design_scoring_service_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T17 | R17 | TestScoreVariantIsDeterministicAndLeavesInputsUnchanged | internal/services/design_scoring_service_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T18 | R17 | TestScoreVariantNeverReturnsNilLists | internal/services/design_scoring_service_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T19 | R03, R04, R06, R07, R09, R11, R13, R15 | TestScoreVariantMatchesTheWorkedExample | internal/services/design_scoring_service_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T20 | R06 | TestScoreVariantNotesListNodeIdentifiersInSpecOrder | internal/services/design_scoring_service_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T21 | R04, R07 | TestScoreVariantDoesNotDependOnOtherVariants | internal/services/design_scoring_service_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T22 (new) | R02 | TestNewDesignScoringServiceReportsTheFirstNegativeAndSumsAboveOneHundred | internal/services/design_scoring_service_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T23 (new) | R04 | TestScoreVariantIntentCoverageCountsACriterionCoveredTwiceOnce | internal/services/design_scoring_service_criteria_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T24 (new) | R06 | TestScoreVariantReliabilityCountsNilAndNegativeRetryAsNoneAndEachNodeOnce | internal/services/design_scoring_service_criteria_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T25 (new) | R07 | TestScoreVariantBestPracticeMatchesClaimsExactly | internal/services/design_scoring_service_criteria_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T26 (new) | R09 | TestScoreVariantRiskComplianceCountsOnlyLegalAndPlatformFacets | internal/services/design_scoring_service_criteria_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T27 (new) | R09, R13 | TestScoreVariantRiskAndEffortTreatGateWritesAsGatedOnce | internal/services/design_scoring_service_criteria_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T28 (new) | R09 | TestScoreVariantRiskEndsOnACycleWithAStartNode | internal/services/design_scoring_service_criteria_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T29 (new) | R09 | TestScoreVariantRiskSurvivesSelfLoopsDuplicateEdgesAndDuplicateNodeIdentifiers | internal/services/design_scoring_service_criteria_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |
| T30 (new) | R13 | TestScoreVariantHumanEffortHandlesZeroRunsAndZeroCanaryRuns | internal/services/design_scoring_service_criteria_test.go | red: compile (undefined: DesignScoringService, models.DesignScore, DefaultDesignWeights, NewDesignScoringService) |

## Edge case decisions (edge-case-finder E01-E40, ids differ from spec section 6)

- E01-E04: covered by T02. E05: new T22. E06: new T22 (sum 110). E07 (MaxInt overflow): out of scope, spec defines no guard; adding one is a behaviour change for a later spec.
- E08, E09 (padding and case of SC ids): out of scope, spec pins exact matching and says nothing more. E10: new T23. E11 (`[""]` slices count as a test): out of scope, R04 wording only; not pinned.
- E12 (zero nodes score as reliable): out of scope; follows R06 "no nodes to judge = 10000" (T08 transform-only row shows the shape). Recorded as a decision for review. E13 (unknown kind or effects skipped): out of scope, spec reads exact constants.
- E14, E15: new T24. E16 (schema name missing from Schemas): out of scope, R06 checks non-blank only. E17: covered by T08.
- E18 (intent notify without on_error): out of scope, R06 reads the spec only. E19, E20, E22, E23, E24: new T25. E21: covered by T09 duplicate row.
- E25: new T26. E26: new T27 (E26 also T10/T14). E27-E29: covered by T10, T12. E30: new T28. E31, E32: new T29.
- E33, E34, E36: covered by T11/T14, T13/T15. E35: T13 gains a negative-budget row. E37 (NaN/Inf/negative cost): out of scope, spec silent. E38 (TotalUSDPerMonth vs LLM budget): out of scope, R11 states TotalUSDPerMonth. E39, E40: new T30.
