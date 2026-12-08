# S25 findings (code at commit d8d6c6d, checked 2026-11-28)

## What exists today
- No slot, intent, recipe or question code yet: `internal/models/` holds only `project_state.go` (`internal/models/project_state.go:27`).
- No `internal/assets/` package yet. S02 (wave 0) creates `internal/assets/assets.go` (08-workflow.md S02 row); S04 adds
  `internal/assets/intent_schema_assets.go` (06-contracts.md §5 S04). S25 adds a sibling `intent_slot_assets.go`.

## Shapes S25 copies
- Service interface + unexported struct + `New…` constructor: `internal/services/project_service.go:24` (interface),
  `:31` (struct), `:39` (constructor with injected dependencies).
- Guards in their own file, each `guardXxx() error`: `internal/services/project_service_guards.go:6`, `:19`.
- Package doc comment explaining the file split: `internal/services/project_service.go:1-10`.
- Model: plain struct with json tags, schema-version constant: `internal/models/project_state.go:10`, `:27-34`.
- Typed error with field + reason, exit 2: `internal/apperrors/validation_errors.go:6` `ErrInvalidInput{Field, Reason}`,
  `:12` `NewErrInvalidInput(field, reason)`, `:20` `ExitCode() = ExitCodeInvalidInput`.
- One-rule validators returning `ErrInvalidInput`: `internal/validators/string_validators.go:19` `RequireNotBlank`.
- A package-level compiled `regexp` var is the accepted precedent for a read-only pattern:
  `internal/validators/string_validators.go:16`.

## Tests
- Service tests build the real thing with test helpers: `internal/services/project_service_test.go:16`.
- Arrange / act / assert with blank lines and `errors.As` on typed errors: `internal/services/project_service_test.go:37-47`.
- Fixed clock and silent logger: `internal/testutil/testutil.go:17`, `:22` (S25 needs neither: the engine has no clock and no logger).

## Rules that shape the design
- YAML only in repositories (decisions.md D01; 05-architecture.md §7).
- Services log on failure (`.claude/rules/errors-and-validation.md`); the reference service logs at the
  service boundary (`internal/services/project_service.go:60`, `:76`).
- Exit code table (06-contracts.md §3): 2 = `ErrInvalidInput`. `exit_codes.go` is a hot spot S25 must not touch
  (05-architecture.md §3.2).
- S25 owns no `apperrors` file and no repository file (08-workflow.md S25 row).

## Contracts from earlier waves (06-contracts.md §5) — the only facts S25 may use about them
- S04 `IntentContract`, `IntentTrigger{Type, Every, Cron}`, `SuccessCriterion{ID, Text, Check, Rubric}`,
  `Assumption{Slot, Value, Assumed}`, `Autonomy AutonomyLevel /*L0..L3*/`, `CanaryRuns int`, `Constraints []string`.
  The inner fields of `NamedSource`, `IntentBudget` and `FailurePolicy` are not in the contract.
- S14 `Recipe{… Slots []RecipeSlot …}`, `RecipeSlot{ID, Question, Options, Default, Leverage, Required, IntentField}`.
  The json/yaml tags of `RecipeSlot` are not in the contract.
- S19 `Question{ID, Slot, Text, Kind, Options []QuestionOption, Default, Recommended, Why}`, `Answer{QuestionID, Values, UsedDefault}`.
  The fields of `QuestionOption` are not in the contract.
- S10 `cron.Parse` exists (wave 1) but S25 does not depend on S10 (08-workflow.md), so schedule text is not parsed here.

## Toolchain
- Go 1.24 (`go.mod:3`); `embed` is stdlib.
