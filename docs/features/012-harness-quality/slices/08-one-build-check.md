# Slice 8: lint and builder share one check; schema names

Ledger: S05-002, 013, 042 to 049, 061 to 064, 116 to 119, 131, 142. Spec: S05 Part B step 3 "L0-17", step 5 "Schema names", Tests.

## Facts (`I/` = internal/)
- `Rule` and `LintInput`: `I/types/lintrules.go:13-29`. Rules L0-01 to L0-09: `I/services/lintrules/*_rule.go`. `NewLintRules`
  `I/app/app.go:604`, called twice (`:581`, `:948`). Lint is built at `:234`, the compile service later at `:811`: reorder, or bind late.
- Lint runs in `design.lintVariant` `design_service.go:843` and the tool `lint_spec` `agent_tools.go:377`.
- `CompileTarget` (Name, Compile) and `CompileService` (`CheckTargetCanCompile`): `I/types/compile_target.go:27-42`. `Compile` first calls
  `SpecService.CheckSpec` (`compile_service.go:121`). TypeScript is not dry-run before a build; the others are (`build_service.go:146`).
- Checks, each gives only its FIRST error (`compile-target/`): `definitions/definitions.go:157,244,258-270,286-299,331-366,385,408,437-448,483`;
  `definitions/schemas.go:38-57`; `agent-sdk/guards.go:52-204`; `agent-sdk/target.go:165`. n8n returns all: `n8n/guards.go:96-166`. Python uses
  `definitions` only. Error: `ErrCompileSpecUnsupported{NodeID,Field,Reason}` (`builderrors/compile_errors.go:62`).
- Problem type: `designmodels.SpecValidationProblem{Path,Message}`. Schema names live in two fields only: keys of
  `WorkflowSpec.Schemas` and `SpecNode.Out.Schema` (`workflow_spec.go:59,106`). Patterns: `spec_service_guards.go:126`, `schemas.go:33`.
- Fixtures: `testutil.SpecTestdata`, 25 files in `I/testutil/testdata/specs/`; `I/assets/bench/tasks/*/reference_spec.yaml`.

## Behaviour
1. `CompileTarget` gets `CheckSpec(spec, intent) []designmodels.SpecValidationProblem`: every problem, writes nothing, starts nothing,
   same order every time. All checks named above move behind it. `Compile` of each target calls it first and refuses with the
   same texts. No second copy of a rule.
2. Rule `L0-17 can_be_built` gets the checker of the chosen framework through a small interface in `I/types`, wired in `app.go`. The
   framework comes from the intent. An unknown framework or a missing checker is a finding, never "passed". Both calls of
   `NewLintRules` use it. It runs for each design before the user sees it, and in `lint_spec`.
3. Each finding has a fix text. A message says what is wrong and a suggested value.
4. If the build refuses a design that passed lint, the error says: this is a Forge bug, do not edit the design; it names the
   check. Nothing asks the user to edit `spec.yaml`.
5. Schema names: one pure Go function turns `digest` into `Digest`, `news_item` into `NewsItem`, and changes the map keys and every
   `Out.Schema` (and any `$ref` to a schema name) in one step. Two names that would become equal: report the problem and change
   nothing. It runs when a design enters (proposal, variant, and `lint_spec` on a saved draft is read-only: it reports). No model
   call, no question; one shown line: "Schema names corrected: digest is now Digest." Signed or picked specs never change silently.

## Tests (red first)
| Row | Test |
|---|---|
| T1 | For each of the six targets: every fixture and bench spec that `CheckSpec` accepts also compiles; every one that compiles is accepted |
| T2 | A spec with three wrong parts gives three problems, in a fixed order, for TypeScript, Agent SDK and n8n |
| T3 | `on_fail: "tell the owner"` and a route to a later, not next, step fail lint for each target that refuses them |
| T4 | Agent SDK with two agents or an approval fails lint before a build |
| T5 | `digest` used by three steps becomes `Digest` everywhere, zero model calls; `digest` with `Digest` is reported, nothing changes; already correct names give the same bytes and hash |
| T6 | Lint with an unknown framework: finding. Missing checker: finding |
| T7 | A build refusal after a passed lint carries the "Forge bug" text |
| T8 | `CheckSpec` on a read-only store and with a failing process runner still works (writes and starts nothing) |

## Out of scope
Rules L0-10 to L0-16 and patches (slice 25), `repair_spec` (26), new route support in the engines (slice 14).
