# S20 · Wire wave 2: what was built

## Commands now reachable
`forge lint [--file] [--json]`, `forge recipes list [--json]`, `forge recipes show <id> [--json]`.

## Files by layer
- `internal/app/app.go` (wiring): `repositorySet` gains `researchRepository`, `recipeRepository`, `lockRepository`;
  `App` gains `SecretScanner`, `SpecLintService`, `RecipeService`, `ProcessRunner`, `CoreAdapter`, `JudgeAdapter`.
  New helpers `addLintService`, `newLintRules`, `addRecipeService`, `addAgentAdapters`, `newCoreAdapter`,
  `newJudgeAdapter`, `scannerEventRedactor`, and the stand-ins `unavailableCoreAdapter` and `unavailableJudgeAdapter`.
- `internal/cli/execute.go`: `Execute` now calls `runAndClose`; `executeRootCommand` is shared with `RunWithApp`.
- `internal/cli/root_command.go`: registers `lint` and `recipes`.
- Docs: feature README wiring status (wave 2 row and handed-on rows).

## Rules
- The logger and the event log redact literal secrets; the `Error:` line is redacted too (`[REDACTED]`).
- Bad `FORGE_CORE` / `FORGE_JUDGE` settings do not stop the App: a stand-in adapter returns the setting error on first use.
- `Execute` closes the core exactly once. Command and close errors are joined with `errors.Join`; the command's exit code wins.
  `RunWithApp` never closes.

## Data on disk
None new. `forge lint` reads `.forge/spec.yaml`.

## Try it
`forge init demo --goal x && forge recipes list && FORGE_CORE=nope FORGE_JUDGE=gpt forge version` (exit 0).
