# S20 review (fresh context, wiring)

Checked against owners' §4: S12 NewSpecLintService(spec, intent, research, rules, clock, logger), NewDAGRule/NewBindingsRule, newLintCommand;
S13 NewSecretScanner, RedactText(text, scanner) (nil = default), logger.NewRedacting(level, logger.LiteralSecretFinder) (services.SecretScanner satisfies it, same method);
S14 NewRecipeRepository(fs.FS, dir), NewLockRepository(projectFileStore), NewRecipeService(recipe, lock, logger), newRecipesCommand, assets.RecipeLibraryDirectory;
S17 NewCoreAdapterFromConfig(coreConfig, sidecarConfig, ToolCallDecider, logger) (ClosableCoreAdapter, error) (ToolGateService has DecideToolCall), SidecarProcessSpecFor;
S18 LoadJudgeConfig, NewProcessRunner, NewJudgeAdapterFromConfig(judgeConfig, runner, core, models.AgentProfile); S07 Run/Fork/Judge/EventRedactor shapes; S08 GetProfile, models.ProfileJudge;
S07 LoadCoreConfig, S09 LoadSidecarConfig. All match. Handed rows exist: S12 T30–T32, S13 T31, S14 T31, S15 T28, S16 T30, S17 T37, S18 T25; all reachable with lint/recipes/spec/status/version.
§5 edits only Owns files plus D19 implicit (execute.go, cli_test.go). S18 now agrees a bad FORGE_JUDGE fails only judging commands (R19).

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F1 | major | §7 T12 | CROSS-SPEC: T12 relied on `forge lint`/`spec validate` with a missing file logging the path; S12 does not log the not-found path, so the log-redaction half (R03) was not proven by the real binary. | Fixed: T12 (a) writes a valid spec under a key-shaped file name and runs `spec validate --file` (S05 logs `spec validated` with `path` at info); stderr must hold `[REDACTED]` and never the key. (b) keeps the error-line check with `lint --file` of a missing key-named file. |
| F2 | minor | §3 D01, §8 | F-S12-1 described as open; S12 D11/R04 now say `FORGE_DIR`. | Fixed: marked resolved. |
| F3 | minor | §3 D03, §8, §9 Q01 | F-S18-1 / Q01 described as open; S18 R19 now matches D03. | Fixed: marked resolved/closed. |
| F4 | minor | §3 D11 | S18 T25 part "FORGE_JUDGE=gpt → first judging command exits 2" was not in the handed-on list. | Fixed: added to D11 (T03 covers the stand-in at command level). |
| F5 | minor | §4.1 | Two `NewSecretScanner()` values (logger and App). | Left: Q03 explains; scanner is stateless. |

VERDICT: pass
