# S14 · Recipe library: what was built

S14 adds the embedded recipe library (three recipes), a matcher, the `forge.lock` file with recipe pins, and the
commands `forge recipes list` and `forge recipes show <id>`. The command is built and tested on its own;
`internal/app/app.go` and `internal/cli/root_command.go` are not changed here, so wiring is left to the next
wire-wave spec (S20). The e2e row T31 is also S20's.

## Commands
- `forge recipes list [--json]`: table `ID  VERSION  TITLE`, sorted by id; `--json` prints `RecipeListDTO`.
- `forge recipes show <id> [--json]`: the recipe in the spec's text layout; `--json` prints `RecipeDetailDTO`.
- Exit codes: 0 ok, 2 bad id shape, 3 unknown id, 1 broken library.

## Service (library API for later specs)
`RecipeService`: `ListRecipes`, `GetRecipe(id)`, `MatchRecipe(goal)` (nil, nil when no single best match), `PinRecipe(id, version)`.

## Files by layer
| layer | files |
|---|---|
| models | `internal/models/recipe.go`, `internal/models/forge_lock.go` |
| errors | `internal/apperrors/recipe_errors.go` (eight errors) |
| assets | `internal/assets/recipe_assets.go`, `internal/assets/recipes/{social/x-posting,email/lead-follow-up,jobs/job-search}/RECIPE.md` |
| repositories | `internal/repositories/recipe_repository.go` (reads an `fs.FS`), `internal/repositories/lock_repository.go` |
| service | `internal/services/recipe_service.go` (features, then plumbing and matcher helpers), `internal/services/recipe_service_guards.go` |
| dto / mapper | `internal/dtos/recipe_dto.go`, `internal/mappers/recipe_mapper.go` |
| cli | `internal/cli/recipes_command.go` |

## Rules
- A recipe is `RECIPE.md`: YAML front matter between two `---` lines, then a Markdown body. The first line must be exactly `---`; the closing line must end with a line break. `\r\n` is accepted.
- Recipes are found by walking the library; a new recipe is a new folder. The id must equal `<domain>/<name>` of its folder.
- `ListRecipes` checks summary fields only; `GetRecipe` and `PinRecipe` check every content rule.
- Matching: words are lowercase runs of letters, digits and combining marks; each keyword scores its word count once if it appears as a contiguous run; the single highest score above 0 wins; a tie or no score gives nil. Logs never hold the goal text.
- `PinRecipe` never silently replaces a pin: another version or hash is exit 4; an equal pin writes nothing; unknown recipe (3) wins over a broken lock.
- Content hash: sha256 of the exact file bytes, 64 lowercase hex, no prefix.

## Data on disk
`forge.lock` in the project root (`schema_version: 1`, `recipes`, `connectors`, `prompts`), written atomically; empty lists are `[]`.

## How to try it
```
go test ./internal/repositories ./internal/services ./internal/mappers ./internal/cli
```
After wire-wave 2 registers the command: `forge recipes list`, `forge recipes show social/x-posting`.
