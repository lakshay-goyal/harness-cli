# S60 built: Recipe promotion

`forge recipes promote` finds verified research claims that recur in several Forge projects that use the
same recipe, writes one proposal file per recipe with a readable diff, and asks a human to approve or reject
it. Approval writes a new recipe version file next to the proposal. The embedded recipe library, `forge.lock`
and every scanned project are never changed.

## What was built
- `RecipePromotionService` with `DetectProposals`, `ReviewProposals` and `PromoteRecipes` (detect, then review).
- `forge recipes promote [--from dir]... [--min-runs n] [--answers file] [--json]`. The command is built by
  `newRecipesPromoteCommand(service)` but is **not wired** into `root_command.go` or `app.go`: S61 (wire wave 7) does that, as spec §8 says.

## Files by layer
| layer | file | what |
|---|---|---|
| model | `internal/models/recipe_proposal.go` | `RecipeProposal`, `ProposedAddition`, `ProjectEvidence`, `RecipePromotionResult` and parts, status/target/answer consts |
| errors | `internal/apperrors/recipe_promotion_errors.go` | the five typed errors of spec §4.2 |
| repository | `internal/repositories/proposal_repository.go` | list and save proposals (Markdown + YAML front matter), save approved `RECIPE.md`, locations, `RenderProposalDiff`, `ParseRecipeVersion` |
| repository | `internal/repositories/proposal_repository_evidence.go` | `ProjectEvidenceRepository` (reads another project's claims and lock), `OpenLocalFileStore` |
| service | `internal/services/recipe_promotion_service.go` | interface, constructor, the three feature functions with their helpers below them (detect, review, approve, reject) |
| service | `internal/services/recipe_promotion_service_guards.go` | request check, skip reasons, held-back reasons, unsafe-text check, known signatures |
| service | `internal/services/recipe_promotion_service_rules.go` | pure helpers: `NormalizeClaimText`, `ClaimSignature`, `ProposalTargetFor`, `NextMinorVersion`, `CompareRecipeVersions` |
| dto / mapper | `internal/dtos/recipe_promotion_dto.go`, `internal/mappers/recipe_promotion_mapper.go` | `RecipePromotionDTO` and `ToRecipePromotionDTO` (empty lists are `[]`) |
| cli | `internal/cli/recipes_promote_command.go` | flags, prompter choice, absolute `--from`, text and JSON output |

Spec §5 lists `recipe_promotion_service_review.go`; per D39 the review code lives in
`recipe_promotion_service.go`. Every §4 name and signature is unchanged.

## Rules
- Scan order: the current project, then each `--from` folder; a folder is scanned once (cleaned paths).
  A folder without `.forge/state.json` is exit 3; unreadable claims or lock is exit 1. Nothing is written
  until every project was read.
- Only `verified`, non-stale claims count, once per project, keyed by the sha256 of the normalized text.
- A project is skipped (with a reason) when its lock is missing, pins no recipe, pins two or more, or pins an unknown recipe.
- A claim recurs at `--min-runs` projects (2 to 1000, default 3). Known entries, rejected signatures, text over 500
  characters and text with `<` or `>` are dropped. Facets `platform` and `failure_modes` go to `known_limits`, the rest to `checklist`.
- One pending proposal per recipe, at most 20 additions (highest run count, then signature). A pending proposal, or an approved
  one above the library version, holds the recipe back. A pending proposal with an old base hash becomes `stale`.
- Review asks `promote:<id>` (approve, reject, later; default later). `approve` writes `RECIPE.md` first, then saves `approved`.
  `reject` asks `reject_reason:<id>`. Prompter errors are returned unchanged.

## Known narrowing and review choices
- R19 first branch (a pending proposal whose recipe left the library is marked stale) is not built: `ProposalRepository` lists by
  recipe id only, and review walks library recipes. Proposals of removed recipes stay untouched.
- A proposal file whose `recipe_id` or `target_version` disagrees with its `id` is invalid (`recipe_id "<v>" does not match its id`).
- `repositories.ParseRecipeVersion` keeps its own version pattern, next to S14's `recipeVersionPattern`; both accept `vN.N.N`.
- A `--from` path that is a plain file is "not a Forge project" (exit 3).

## Data on disk (current Forge folder only)
- `proposals/recipes/<recipe id>/<target version>.md`: the proposal.
- `proposals/recipes/<recipe id>/<target version>/RECIPE.md`: the approved new recipe version, for a maintainer to ship.

## How to try it
```bash
go test -run 'Promot|Proposal|ClaimSignature|NormalizeClaim|NextMinor|ProjectEvidence' ./internal/...
```
After S61 wires the command: `forge recipes promote --from ../b --from ../c --answers approve.json`.
