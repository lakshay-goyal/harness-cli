# S14 recipe-library: test manifest

All rows are red at compile time: each package fails to build because the production types are not written yet
(`undefined: RecipeRepository`, `NewRecipeRepository`, `NewLockRepository`, `models.RecipeSummary`, `models.Recipe`,
`models.RecipeSlot`, `services.RecipeService`, `assets.RecipeFiles`, `apperrors.ErrRecipeInvalid`, `ToRecipeListDTO`,
`newRecipesCommand` and others). T31 (e2e) is handed to wire-wave-2 (S20).

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R02, R06 | TestListRecipeSummariesReadsFrontMatterOnlySortedByID | internal/repositories/recipe_repository_test.go | red: compile (undefined: RecipeRepository) |
| T02 | R03, R04 | TestRecipeRepositoryRejectsBrokenFrontMatter | internal/repositories/recipe_repository_test.go | red: compile (undefined: RecipeRepository) |
| T03 | R07 | TestFindRecipeReturnsBodyAndContentHash | internal/repositories/recipe_repository_test.go | red: compile (undefined: RecipeRepository) |
| T04 | R09 | TestFindRecipeReturnsNilWhenTheFileIsMissing | internal/repositories/recipe_repository_test.go | red: compile (undefined: RecipeRepository) |
| T05 | R01, R20, R05 | TestEmbeddedRecipesPassEveryContentRule | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T06 | R05 | TestGetRecipeRejectsRecipesThatBreakContentRules | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T07 | R04, R03 | TestListRecipesFailsWholeWhenTwoRecipesShareAnID | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T08 | R06 | TestListRecipesReturnsSummariesWithoutBodies | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T09 | R08, R09 | TestGetRecipeChecksIDShapeThenExistence | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T10 | R10, R20 | TestMatchRecipeFindsTheRecipeForEachWorkedExample | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T11 | R10 | TestSplitIntoWordsAndContainsWordRun | internal/services/recipe_service_test.go | red: compile (undefined: splitIntoWords) |
| T12 | R11 | TestMatchRecipeReturnsNilOnTieOrNoMatch | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T13 | R12 | TestMatchRecipeWithBlankGoalReturnsInvalidInput | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T14 | R13 | TestPinRecipeWritesSortedLockKeepingOtherEntries | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T15 | R13 | TestLockRepositoryRoundTripsTheLockFile | internal/repositories/lock_repository_test.go | red: compile (undefined: NewLockRepository) |
| T16 | R17 | TestLockRepositoryRejectsUnknownKeysAndBrokenYAML | internal/repositories/lock_repository_test.go | red: compile (undefined: NewLockRepository) |
| T17 | R14 | TestPinRecipeTwiceLeavesTheLockUnchanged | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T18 | R15 | TestPinRecipeAtOtherPinnedVersionReturnsLockConflict | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T19 | R16 | TestPinRecipeRejectsBadAndUnknownVersions | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T20 | R17 | TestPinRecipeWithUnusableLockReturnsLoadOrInvalidError | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T21 | R17 | TestPinRecipeReturnsSavingErrorWhenStorageFails | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T22 | R09 | TestPinRecipeForUnknownRecipeReturnsNotFound | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T23 | R11 | TestMatchRecipeLogsTheOutcome | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T24 | R06, R07 | TestRecipeMappersCopyEveryField | internal/mappers/recipe_mapper_test.go | red: compile (undefined: models.RecipeSummary) |
| T25 | R18 | TestRecipesListPrintsTableSortedByID | internal/cli/recipes_command_test.go | red: compile (undefined: services.RecipeService) |
| T26 | R18 | TestRecipesListJSONPrintsRecipeListDTO | internal/cli/recipes_command_test.go | red: compile (undefined: services.RecipeService) |
| T27 | R19 | TestRecipesShowPrintsTheFullRecipe | internal/cli/recipes_command_test.go | red: compile (undefined: services.RecipeService) |
| T28 | R19 | TestRecipesShowJSONPrintsRecipeDetailDTO | internal/cli/recipes_command_test.go | red: compile (undefined: services.RecipeService) |
| T29 | R19, R09 | TestRecipesShowUnknownIDExitsNotFound | internal/cli/recipes_command_test.go | red: compile (undefined: services.RecipeService) |
| T30 | R19, R08 | TestRecipesShowBadIDExitsInvalidInput | internal/cli/recipes_command_test.go | red: compile (undefined: services.RecipeService) |
| T31 | R18, R19 | (e2e, handed to S20 wire-wave-2) | tests/e2e/wave_02_e2e_test.go | not written here (owned by S20) |
| T32 | E01, E02, E05, E06, E07, E11 | TestRecipeRepositoryRejectsMalformedFileShapes | internal/repositories/recipe_repository_test.go | red: compile (undefined: RecipeRepository) |
| T33 | E03, E04 | TestFindRecipeKeepsLaterDashLinesAndHashesRawBytes | internal/repositories/recipe_repository_test.go | red: compile (undefined: RecipeRepository) |
| T34 | E12, E13, E14 | TestListRecipeSummariesIgnoresOtherFilesAndReportsMissingLibrary | internal/repositories/recipe_repository_test.go | red: compile (undefined: RecipeRepository) |
| T35 | E32 | TestLockRepositoryReadsNullListsAndReportsMissingLock | internal/repositories/lock_repository_test.go | red: compile (undefined: NewLockRepository) |
| T36 | E19, E20, E21 | TestGetRecipeAcceptsValuesOnTheEdgeOfTheRules | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T37 | E10 | TestGetRecipeRejectsRecipeWhoseIDBreaksTheShapeRule | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T38 | E16 | TestListRecipesDoesNotRunTheFullContentCheck | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T39 | E13, E14 | TestListRecipesReportsMissingLibraryAndAcceptsEmptyLibrary | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T40 | E26, E28 | TestMatchRecipeScoresEachKeywordOnceAndDecomposedAccents | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T41 | E31, E32, E33 | TestPinRecipeNormalizesOddButValidLocks | internal/services/recipe_service_test.go | red: compile (undefined: models.RecipeSummary) |
| T42 | E23, E24 | TestRecipesShowAndListRejectWrongArgumentsAndFlags | internal/cli/recipes_command_test.go | red: compile (undefined: services.RecipeService) |
| T43 | E24, E40 | TestRecipesWithoutSubcommandPrintsHelpAndNeedsNoProject | internal/cli/recipes_command_test.go | red: compile (undefined: services.RecipeService) |

## Edge-case decisions (step 2)

| edge case | decision |
|---|---|
| E01 empty / one-line file | new row T32 |
| E02 BOM, leading blank line | new row T32 (strict: first line must be exactly `---`) |
| E03 later `---` in body | new row T33 |
| E04 CRLF body and raw-byte hash | new row T33 (T01 covers CRLF parsing) |
| E05 closing line last, empty body | new row T32 |
| E06 non-map or null front matter | new row T32 |
| E07 second YAML document | T32 (closing line is the first `---`, so the codec never sees a second document) |
| E08 unquoted `default: 10` | added to T06 table (type mismatch is `ErrRecipeInvalid`) |
| E09 schema_version missing | added to T06 table |
| E10 id shape | new row T37 |
| E11 wrong nesting depth | new row T32 (decision: error) |
| E12 other files in library | new row T34 |
| E13 missing library directory | new rows T34, T39 |
| E14 empty library | new rows T34, T39; JSON `[]` in T26 and T24 |
| E15 broken vs missing | covered by T02 and T04 |
| E16 list vs full check | new row T38 |
| E17, E18 empty or double-space keyword | added to T06 table (repeat-after-normalize reason text not asserted: out of scope, minor) |
| E19, E20, E21 boundaries | new row T36 and T06 |
| E22 id edge shapes | added to T09 and T22 |
| E23, E24 CLI args and flags | new rows T42, T43 |
| E25 punctuation-only and huge goal | added to T12 |
| E26 NFD text | new row T40 and T11 |
| E27 punctuation between keyword words | added to T11 |
| E28 repeated and overlapping keywords | new row T40 |
| E29 PRD examples cross-score | covered by T10 |
| E30 no goal in logs or errors | covered by T23; blank-goal error checked in T13 |
| E31 empty lock file | added to T20 and T16 |
| E32 null list, duplicate id | new rows T35, T41 |
| E33 out-of-order lock | new row T41 |
| E34 same version, other hash | covered by T18 |
| E35 version forms | added to T19 |
| E36 order of checks | added to T22 |
| E37 read-failing lock store | added to T20 |
| E38 old lock intact on write failure | added to T21 |
| E39 hand-formatted lock | added to T17 |
| E40 list and show need no project | new row T43 |
| E41 no clock | out of scope: lock has no time field |
