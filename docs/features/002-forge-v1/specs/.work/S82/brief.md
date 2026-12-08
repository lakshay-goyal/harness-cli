# S82 brief
Row (08-workflow.md:109): S82 recipe-library-expansion · REQ-C22 · depends S14, S25 · wave 12 · standard.
Owns: internal/assets/recipes/**, internal/assets/recipe_assets*, internal/repositories/recipe_repository_test.go, internal/services/recipe_service_test.go.
REQ-C22 (02-requirements.md:82): PRD §17 M4 "recipe library (10 recipes)"; seven more embedded recipes; each passes content rules and matches its sample request.
Decisions: D27, D28 (S82 may change recipe assets and their count tests; never weaken a test).
Gap brief: seven recipes in S14 format (§4.3 rules, §4.5 depth); no platform numbers; "re-verify at run time" (S14 D18); update count tests to ten; each recipe matches its sample request and no other recipe's.
Not owned: internal/cli/recipes_command_test.go (S14 T25/T26 count rows) -> raised as Q02. tests/e2e/wave_02_e2e_test.go (S20 T13 lists ids) -> handed to S85.
Contracts used: S14 §4.1 (Recipe, RecipeSlot, RecipeService), §4.3 content rules, §4.5 body headings; S25 §4.3 base slot ids; S25 D08 (recipe slot may replace a base slot).
