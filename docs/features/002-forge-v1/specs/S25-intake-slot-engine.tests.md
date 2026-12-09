# S25 test manifest

All rows are in package `services`. Whole package fails to build, so every row is `red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState)`.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01 | TestLoadIntentSlotCatalogKeepsSlotAndTermOrder | internal/services/slot_engine_catalog_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T02 | R02 | TestLoadIntentSlotCatalogRejectsBrokenDocuments | internal/services/slot_engine_catalog_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T03 | R03 | TestEmbeddedIntentSlotCatalogLoadsWithTheBaseSlots | internal/services/slot_engine_catalog_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T04 | R03 | TestEmbeddedCatalogAsksAutonomyIrreversibleActionsAndAccountsFirst | internal/services/slot_engine_catalog_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T05 | R04 | TestOpenSlotsWithoutRecipeReturnsBaseSlotsInOrder | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T06 | R04 | TestOpenSlotsAppendsNewRecipeSlotsAfterBaseSlots | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T07 | R04 | TestOpenSlotsRecipeOverrideNeverMakesARequiredSlotOptional | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T08 | R04 | TestOpenSlotsSkipsBlankAndRepeatedRecipeSlotIDs | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T09 | R05 | TestOpenSlotsReadsFilledValuesFromTheIntent | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T10 | R05 | TestOpenSlotsMarksAssumedOnlyForAssumedEntries | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T11 | R05 | TestOpenSlotsWithNilIntentLeavesEverySlotOpen | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T12 | R06 | TestAmbiguityScoreCountsRequiredSlotsThatAreOpenOrLowConfidence | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T13 | R07 | TestNextQuestionsAsksRequiredSlotsFirstByLeverage | internal/services/slot_engine_questions_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T14 | R07 | TestNextQuestionsNeverReturnsMoreThanTheBudget | internal/services/slot_engine_questions_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T15 | R07 | TestNextQuestionsSkipsFilledAndAssumedSlots | internal/services/slot_engine_questions_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T16 | R08 | TestNextQuestionsBuildsTypedQuestionsFromSlots | internal/services/slot_engine_questions_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T17 | R08 | TestNextQuestionsConfirmsLowConfidenceValues | internal/services/slot_engine_questions_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T18 | R09 | TestApplyAnswerWritesTheIntentFieldAndRecordsTheAnswer | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T19 | R09 | TestApplyAnswerTwiceKeepsOneAssumptionPerSlot | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T20 | R10 | TestApplyAnswerWithUseDefaultRecordsAssumedTrue | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T21 | R11 | TestApplyAnswerRejectsBadAnswersAndLeavesTheIntentUnchanged | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T22 | R12 | TestApplyAnswerRejectsValuesTheIntentFieldCannotHold | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T23 | R13 | TestAssumeDefaultsFillsOnlySlotsThatHaveDefaults | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T24 | R13 | TestAssumeDefaultsStopsAtTheFirstFailingDefault | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T25 | R14 | TestFindUntestableCriteriaReportsEachRule | internal/services/slot_engine_criteria_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T26 | R14 | TestFindUntestableCriteriaAcceptsMeasurableAndRubricBackedCriteria | internal/services/slot_engine_criteria_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T27 | R14 | TestUntestableCriteriaReturnsTheIDsInIntentOrder | internal/services/slot_engine_criteria_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T28 | R15 | TestSlotEngineResultsAreRepeatableAndDoNotChangeTheInput | internal/services/slot_engine_questions_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T31 | R02 (E01) | TestLoadIntentSlotCatalogRejectsEmptyAndNonObjectDocuments | internal/services/slot_engine_catalog_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T32 | R02 (E02) | TestLoadIntentSlotCatalogRejectsTrailingData | internal/services/slot_engine_catalog_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T33 | R02 (E04) | TestLoadIntentSlotCatalogRejectsOtherSchemaVersions | internal/services/slot_engine_catalog_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T34 | R02 (E05) | TestLoadIntentSlotCatalogRejectsIdsOutsideTheIdPattern | internal/services/slot_engine_catalog_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T35 | R02 (E06, E09) | TestLoadIntentSlotCatalogAllowsDefaultWithoutOptionsAndZeroLeverage | internal/services/slot_engine_catalog_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T36 | R15 (E10) | TestSlotEngineHandlesVeryLargeInputs | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T37 | R14 (E12, E14, E15) | TestFindUntestableCriteriaSplitsWordsOnEveryNonLetterAndDigit | internal/services/slot_engine_criteria_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T38 | R14 (E16) | TestFindUntestableCriteriaReportsTheFirstTermInCatalogOrder | internal/services/slot_engine_criteria_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T39 | R14 (E17, E18, E19) | TestFindUntestableCriteriaCheckExemptionsAreExact | internal/services/slot_engine_criteria_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T40 | R14 (E21) | TestFindUntestableCriteriaReportsDuplicateIDsSeparately | internal/services/slot_engine_criteria_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T41 | R04 (E23) | TestOpenSlotsTreatsRecipeIDsThatDifferByCaseAsNewSlots | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T42 | R04 (E24) | TestOpenSlotsRecipeOverrideKeepsBaseValuesForFieldsItDoesNotSet | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T43 | R10, R11 (E26) | TestApplyAnswerWithUseDefaultFailsWhenARecipeDroppedTheDefaultFromTheOptions | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T44 | R05 (E31, E32) | TestOpenSlotsFilledRuleBoundariesForTriggerAndCanaryRuns | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T45 | R09 (E37) | TestApplyAnswerForTriggerEveryKeepsAnExistingTriggerType | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T46 | R13 (E40) | TestAssumeDefaultsSkipsFilledLowConfidenceSlotsAndHandlesEmptyAndNilInput | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T47 | R13 (E41) | TestAssumeDefaultsTwiceDoesNotAssumeAgain | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T48 | R15 (E44) | TestOpenSlotsAndNextQuestionsDoNotShareOptionsWithTheEngine | internal/services/slot_engine_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T49 | R03, R08 (E08) | TestEmbeddedCatalogOptionsHaveNoCommaAndQuestionsAreNeverMultiChoice | internal/services/slot_engine_catalog_test.go | red: compile (undefined: SlotEngine, LoadIntentSlotCatalog, assets.IntentSlotsYAML, models.SlotState) |
| T29 | R03 | TestForgeStartsWithTheEmbeddedSlotCatalog | tests/e2e/wave_03_e2e_test.go | not written here: handed to wire-wave-3 (S28 owns that file) |
| T30 | R09, R10 | TestIntakeWithUseDefaultsRecordsAssumedSlots | tests/e2e/wave_04_e2e_test.go | not written here: handed to wire-wave-4 with S29 |

## Edge-case decisions

| edge case | decision |
|---|---|
| E01 empty/null/[] | new T31 |
| E02 trailing data | new T32 |
| E03 | covered by T02 |
| E04 version 2 / missing | new T33 |
| E05 id pattern | new T34 |
| E06 default without options | new T35 |
| E07 blank/duplicate option | out of scope: spec has no rule for it |
| E08 comma in options | new T49 |
| E09 leverage 0 | new T35; tie ordering covered by T13 |
| E10 large input | new T36 |
| E11 unicode case folding (ss, Turkish I) | out of scope: spec only says ToLower; unicode text covered by T26 |
| E12 underscore | new T37; apostrophe not pinned (spec silent) |
| E13 | covered by T26 |
| E14 punctuation/line break between words | new T37 (words are letter/digit runs, so it matches) |
| E15 etc. | new T37 |
| E16 several terms | new T38 |
| E17, E18, E19 | new T39 |
| E20 | covered by T25 |
| E21 duplicate criterion ids | new T40 |
| E22 nil vs empty slice | covered by T27 (length only; nil-vs-empty not pinned) |
| E23 recipe id by case | new T41 |
| E24 partial override | new T42 (zero value means not set) |
| E25 | covered by T22 |
| E26 options override drops default | new T43 |
| E27 | covered by T07 |
| E28 | covered by T05 |
| E29 | covered by T09 |
| E30 duplicate Assumption entries | out of scope: ApplyAnswer keeps one per slot; spec silent on foreign input |
| E31, E32 | new T44 |
| E33 trimming, E34 mixed blank values, E35 blank constraints | out of scope: spec is silent; no behaviour pinned |
| E36 lossy join | out of scope: accepted by spec (separators differ by design) |
| E37 | new T45 |
| E38, E39 | covered by T21, T22, T24 |
| E40 | new T46 |
| E41 | new T47 (ApplyAnswer repeat: T19) |
| E42 | covered by T14 (nil/empty states, budget 1) |
| E43 | covered by T13 |
| E44 aliasing | new T48 |
| E45 concurrency | out of scope: no goroutines in tests (AGENTS.md section 2); `make test-race` covers the immutable engine |
| E46 wiring | handed to wire-wave-3 (T29) |
| E47 | not applicable |
