# S22 test manifest (feature-tdd)

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01 | TestEmbeddedPriceTableMatchesTheOfficialListPrices | internal/assets/pricing_assets_test.go | red: compile (undefined: assets.ModelPricesJSON, models.PriceTable) |
| T02 | R02, R03 | TestNewCostServiceRejectsInvalidPriceTables | internal/services/cost_service_pricing_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T03 | R04 | TestPriceUsageAddsAllFourTokenClasses | internal/services/cost_service_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T04 | R04 | TestPriceUsageResolvesTheTierFastAlias | internal/services/cost_service_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T05 | R05 | TestPriceUsageRejectsBlankModelAndNegativeTokens | internal/services/cost_service_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T06 | R06, R20 | TestPriceUsageReturnsUnknownModelPriceForUnlistedModels | internal/services/cost_service_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T07 | R07 | TestProjectMonthlyCostCountsRunsFromTheTriggerSchedule | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T08 | R12 | TestProjectMonthlyCostRejectsTriggersWithoutAUsableSchedule | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T09 | R08, R09 | TestProjectMonthlyCostPricesLLMAndAgentNodes | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T10 | R13 | TestProjectMonthlyCostReturnsUnknownModelPriceWithTheNodeID | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T11 | R10, R20 | TestProjectMonthlyCostListsAssumptionsInAFixedOrder | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T12 | R11 | TestProjectMonthlyCostFlagsPricesOlderThanTheRecheckPeriod | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T13 | R14, R15 | TestCostBudgetRuleUsesAKnownCostWithoutCallingTheProjector | internal/services/lintrules/cost_budget_rule_test.go | red: compile (undefined: lintrules.NewCostBudgetRule, models.CostProjection, apperrors.ErrUnknownModelPrice) |
| T14 | R16 | TestCostBudgetRuleFailsClosedWhenCostOrBudgetIsUnknown | internal/services/lintrules/cost_budget_rule_test.go | red: compile (undefined: lintrules.NewCostBudgetRule, models.CostProjection, apperrors.ErrUnknownModelPrice) |
| T15 | R17, R20 | TestCostBudgetRuleReportsAnOverBudgetSpecAtItsMostExpensiveNode | internal/services/lintrules/cost_budget_rule_test.go | red: compile (undefined: lintrules.NewCostBudgetRule, models.CostProjection, apperrors.ErrUnknownModelPrice) |
| T16 | R18 | TestCostBudgetRuleWarnsNearTheBudgetAndOnStalePrices | internal/services/lintrules/cost_budget_rule_test.go | red: compile (undefined: lintrules.NewCostBudgetRule, models.CostProjection, apperrors.ErrUnknownModelPrice) |
| T17 | R19 | TestCostBudgetRuleWithTheCostServicePassesTheXPostingSpec | internal/services/cost_service_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T18 | R17, R19 | TestCostBudgetRuleWithTheCostServiceFailsAnExpensiveAgentSpec | internal/services/cost_service_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T19 | R14, R19 | TestLintReportsProjectedCostOverBudget (e2e, handed to wire-wave-3; not written here) | tests/e2e/wave_03_e2e_test.go | not written: owned by wire-wave-3 |
| T20 | R05 (E01) | TestPriceUsageTreatsAWhitespaceModelAsBlank | internal/services/cost_service_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T21 | R06 (E04) | TestPriceUsageMatchesModelNamesExactly | internal/services/cost_service_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T22 | R05 (E02) | TestPriceUsageNamesTheNegativeTokenField | internal/services/cost_service_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T23 | R04 (E03) | TestPriceUsageStaysFiniteForHugeTokenCounts | internal/services/cost_service_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T24 | R02 (E06, E07, E08) | TestNewCostServiceDecodesThePriceJSONStrictly | internal/services/cost_service_pricing_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T25 | R03 (E11) | TestNewCostServiceReportsTheFirstBrokenRule | internal/services/cost_service_pricing_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T26 | §4.3 (E12) | TestNewCostServiceWithANilClockFallsBackToTheRealClock | internal/services/cost_service_pricing_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T27 | D08 (E14) | TestProjectMonthlyCostIsPureAndReturnsFreshResults | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T28 | R07, R12 (E15, E16) | TestProjectMonthlyCostMatchesTriggerTypesExactly | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T29 | R07 (E17, E18) | TestProjectMonthlyCostPrefersCronAndTreatsSpacesAsBlank | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T30 | R12 (E19) | TestProjectMonthlyCostKeepsTheScheduleErrorOfARefusedEveryForm | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T31 | R12, R20 (E20) | TestProjectMonthlyCostQuotesAHostileTimeZoneName | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T32 | R07 (E21) | TestProjectMonthlyCostGivesZeroRunsForAScheduleThatDoesNotFireInTheWindow | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T33 | R07 (E22) | TestProjectMonthlyCostCountsAnEveryMinuteSchedule | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T34 | R07 (E23) | TestProjectMonthlyCostWindowExcludesNowAndIncludesTheEnd | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T35 | R11 (E26) | TestProjectMonthlyCostJudgesStalenessInUTCForAZonedClock | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T36 | R12 (E27) | TestProjectMonthlyCostHandlesASpecWithNoNodes | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T37 | R08 (E28) | TestProjectMonthlyCostIgnoresNodesOfOtherKinds | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T38 | R08 (E29) | TestProjectMonthlyCostTreatsANegativeStepCapAsTheDefault | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T39 | R08 (E30) | TestProjectMonthlyCostKeysCostsByNodeIDAndPosition | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T40 | R13 (E31) | TestProjectMonthlyCostNamesTheNodeOfAnUnknownModelEvenWithoutAnID | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T41 | R20 (E33) | TestProjectMonthlyCostQuotesUnsafeNodeIDsInAssumptions | internal/services/cost_service_projection_test.go | red: compile (undefined: NewCostService, models.PriceTable, CostService) |
| T42 | R15, R16 (E35) | TestCostBudgetRuleRejectsAnInvalidKnownCost | internal/services/lintrules/cost_budget_rule_test.go | red: compile (undefined: lintrules.NewCostBudgetRule, models.CostProjection, apperrors.ErrUnknownModelPrice) |
| T43 | R17, R18 (E36) | TestCostBudgetRuleComparesTinyBudgetsInWholeCents | internal/services/lintrules/cost_budget_rule_test.go | red: compile (undefined: lintrules.NewCostBudgetRule, models.CostProjection, apperrors.ErrUnknownModelPrice) |
| T44 | R18 (E37) | TestCostBudgetRuleDoesNotWarnExactlyAtEightyPercent | internal/services/lintrules/cost_budget_rule_test.go | red: compile (undefined: lintrules.NewCostBudgetRule, models.CostProjection, apperrors.ErrUnknownModelPrice) |
| T45 | R17 (E38) | TestCostBudgetRuleNamesNoNodeWhenThereAreNoNodeCosts | internal/services/lintrules/cost_budget_rule_test.go | red: compile (undefined: lintrules.NewCostBudgetRule, models.CostProjection, apperrors.ErrUnknownModelPrice) |
| T46 | R17 (E39) | TestCostBudgetRuleFindsTheFirstNodeWithTheMostExpensiveID | internal/services/lintrules/cost_budget_rule_test.go | red: compile (undefined: lintrules.NewCostBudgetRule, models.CostProjection, apperrors.ErrUnknownModelPrice) |

Every Go package that holds these tests fails to compile today, because the production types do not exist yet. That is the red state. No row is green-before.

## Edge-case decisions
| edge | decision |
|---|---|
| E01 | New row T20. A model of only spaces is blank (invalid usage, exit 1). |
| E02 | New row T22 (all four fields). |
| E03 | New row T23 (huge counts stay finite). |
| E04 | New row T21 (exact, case-sensitive, no trimming; `tier:` and padded aliases unknown). |
| E05 | Covered by T06 (R20) and T41. |
| E06, E07, E08 | New row T24 (empty, whitespace, BOM, second value, overflow, string number; trailing whitespace accepted). Also T02 P01. |
| E09, E10 | Covered by T02 (P04, P08, P09). |
| E11 | New row T25 (first broken rule reported). |
| E12 | New row T26. Decision: a nil clock falls back to time.Now (no panic, no error). |
| E13 | Covered by T01. |
| E14 | New row T27 (pure, fresh results). |
| E15, E16 | New row T28 (exact trigger type; poll with every; poll with neither). |
| E17, E18 | New row T29 (spaces-only cron falls back to every; cron wins). |
| E19 | New row T30. |
| E20 | Covered by T08 and new row T31 (unknown and control-character zone, quoted). |
| E21 | New row T32 (`0 0 29 2 *` gives 0 runs; `0 0 31 2 *` is refused by cron.Parse, so it is not used). |
| E22 | New row T33. |
| E23 | New row T34 (daily 09:00 from 09:00 gives exactly 30). |
| E24 | Covered by T07. |
| E25 | Covered by T07 and T11: every zone-dependent test names its zone. |
| E26 | New row T35. Uses clocks whose local date and UTC verdict agree, because spec R11 ("date") and section 4.3 ("now > asOf + days x 24h") differ for in-between instants. T12 pins the exact boundary at 00:00 UTC. |
| E27 | Covered by T08 (nil spec/intent) and new row T36 (nil nodes). |
| E28 | New row T37. |
| E29 | New row T38. |
| E30 | New row T39 (repeated ids add; blank id key `nodes[i]`; a real id `nodes[2]` shares that key). |
| E31 | New row T40. Decision: for a blank node id the error carries `nodes[i]`. |
| E32 | Covered by T11 (E20 map node). |
| E33 | New row T41 (unicode, control characters, 300-character plain id). |
| E34 | Covered by T14 (E25). |
| E35 | New row T42. |
| E36 | New row T43. |
| E37 | New row T44 (integer 80% line). |
| E38 | New row T45 for an empty PerNode. All-zero node costs are not tested: section 4.7 says `mostExpensiveNode` is false only for an empty map. |
| E39 | New row T46. |
| E40 | Covered by T16. |
| T19 (e2e) | Out of scope: wire-wave-3 owns it. |
