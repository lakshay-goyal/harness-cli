# S82 test manifest: Recipe library expansion

All rows are red because the seven new recipe files do not exist yet (the library still holds three). No compile error: the tests use only existing code.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01 | TestRecipeRepositoryListsTenEmbeddedRecipesSortedByID | internal/repositories/recipe_repository_test.go | red: assertion (3 ids, expected 10) |
| T02 | R01, R02, R03, R11 | TestEmbeddedRecipesPassEveryContentRule | internal/services/recipe_service_test.go | red: assertion (ids are 3, expected 10) |
| T03 | R02 | TestNewRecipesHaveTheFrontMatterOfTheSpec | internal/services/recipe_service_test.go | red: GetRecipe not found for each new id |
| T03b (new) | R02, E18 | TestNewRecipeSlotOptionsStayStrings | internal/services/recipe_service_test.go | red: connectors/google-sheets missing |
| T04 | R04 | TestRecipeSlotsNeverReuseABaseSlotID | internal/services/recipe_service_test.go | red: new recipes not found |
| T05 | R05 | TestNewRecipesStateNoPlatformNumbers | internal/services/recipe_service_test.go | red: new recipes not found |
| T06 | R06 | TestRecipeTextOnlyNamesRecipeIDsThatExist | internal/services/recipe_service_test.go | red: recipes not found (ten ids requested) |
| T07 | R07 | TestNoKeywordIsSharedByTwoRecipes | internal/services/recipe_service_test.go | red: recipes not found |
| T08 | R08 | TestMatchRecipeFindsEachRecipeFromItsSampleRequest | internal/services/recipe_service_test.go | red: seven sample requests match nothing or the wrong recipe |
| T09 | R09 | TestMatchRecipeKeepsEarlierResultsWithTenRecipes | internal/services/recipe_service_test.go | red: assertion (ten recipes expected, three listed); the match rows alone are green-before |
| T10 | R08 | TestMatchRecipePrefersTheDomainRecipeOverAConnectorRecipe | internal/services/recipe_service_test.go | red: assertion (no new recipes) |
| T11 | R10 | TestPinRecipeWritesAnEntryForEveryEmbeddedRecipe | internal/services/recipe_service_test.go | red: PinRecipe not found for new ids |
| T12 | R01 | TestListRecipesReturnsTenSummariesWithoutBodies | internal/services/recipe_service_test.go | red: assertion (3 summaries, expected 10) |
| T13 | R12 | TestRecipesListPrintsTenRowsSortedByID | internal/cli/recipes_command_test.go | red: assertion (4 lines, expected 11) |
| T14 | R12 | TestRecipesListJSONPrintsTenRecipes | internal/cli/recipes_command_test.go | red: assertion (3 recipes, expected 10) |
| T15 | R12 | TestUserCanListAndShowTheTenRecipes | tests/e2e/wave_12_e2e_test.go | handed to wire-wave-12 (S85); not written here |
| T16 (new) | R08, E02 | TestMatchRecipeNormalisesCaseAndHyphensForNewKeywords | internal/services/recipe_service_test.go | red: new keywords do not exist |
| T17 (new) | R10, E33 | TestPinRecipeKeepsEarlierPinsWhenALaterWriteFails | internal/services/recipe_service_test.go | red: fourth pin fails (new id not found) |
| T18 (new) | R01, E40 | TestEmbeddedLibraryHoldsExactlyTenRecipeFiles | internal/services/recipe_service_test.go | red: assertion (3 files, expected 10) |

## Edge-case decisions (step 2)

| edge | decision |
|---|---|
| E01 | Added a blank-goal assert to T09 (existing S14 test TestMatchRecipeWithBlankGoalReturnsInvalidInput also covers it). |
| E02 | New row T16. |
| E03 | Covered by existing S14 TestMatchRecipeReturnsNilOnTieOrNoMatch (10k-word goal). |
| E04 | Covered by spec E03 in T09. |
| E05 | Out of scope as a new row: other specs' goals were grepped; no test over real assets uses the new one-word keywords as a goal. R09 stays pinned by T09. |
| E06 | Covered by T07, which runs over the ten real files, S14 keywords included. |
| E07 | Covered by T09 (`email me job alerts`). |
| E08 | Covered by T10. |
| E09 | Covered by T08: a tie returns nil, so a returned winner is strictly higher than the runner-up. |
| E10 | Covered by T09. |
| E11, E12 | Covered by T02 through the S14 guards (GetRecipe). Repeats inside one recipe are also tested by T07 (a map repeat across the whole library). |
| E13 | Out of scope: S14 test TestListRecipesFailsWholeWhenTwoRecipesShareAnID exists. |
| E14 | Covered by T01 (FindRecipe per id) and the S14 repository test "id differs from folder". |
| E15, E16, E17, E19, E21, E22, E28 | Covered by T02, T03, T04. |
| E18 | New row T03b. |
| E20 | Decision: `sending_mailbox` is used by two recipes on purpose (Q06: one recipe per run). No test. |
| E23 | Out of scope: S14 guard, longest new description is far below the limit. |
| E24 | Covered by T05. |
| E25 | Decision: T05 scans only the four texts R05 names; slot text is not scanned (spec R05 does not list it). |
| E26 | Covered by T05. |
| E27 | Covered by T06 (known domains only), known limit. |
| E29, E31 | Covered by existing S14 repository tests (later dash lines, other files ignored). |
| E30 | Covered by T01. |
| E32, E34, E35 | Added to T11 (second pass writes nothing; wrong versions refused; hash is 64 hex). |
| E33 | New row T17. |
| E36, E37 | Covered by T14. |
| E38, E39 | Out of scope: not relevant to list/show; no clock in the content. |
| E40 | New row T18; grep found no other test that counts three recipes, except tests/e2e/wave_02 (only checks presence). |
