# S18 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | R18, §4.6, T02 | (CROSS-SPEC: S18 use S02 env readers) `LoadJudgeConfig` used a private `readTrimmedJudgeEnvOrDefault` and `loadJudgeConfigWith(lookup)`, and trimmed values, which breaks S02's single set of readers in package `config` and S07 R02 ("values are not trimmed, like every other Forge setting"). | R18 now reads `FORGE_JUDGE` with `readChoiceEnvOrDefault` and the others with `readEnvOrDefault`, untrimmed; §4.6 drops the private helpers (tests use `t.Setenv`); new D21, E39; T02 renamed and reworded. |
| F02 | major | R19, T25, §8 | (CROSS-SPEC F-S18-1, coordinator) T25 said "with `FORGE_JUDGE=gpt` any command exits 2", which contradicts S07 Q03 and S20 D03 (stand-in judge returns the error on first use; `forge version` keeps working). | R19 states the error reaches only judging commands via S20's stand-in; new D20, E40; T25 now expects `forge version` exit 0 and the first judging command exit 2 naming `FORGE_JUDGE`; §8 wiring note names the stand-in. |
| F03 | minor | R19 | Reason text now comes from S02 (`must be one of codex, core, scripted`); before, it was unstated. | Applied with F01. |
| C01 | check | §4.2–§4.4 | Names used from S07 (`JudgeAdapter`, `JudgeRequest{RunID, RubricText, MaterialsJSON, OutputSchemaJSON, Model}`, `JudgeResult{VerdictJSON, ModelFamily, FellBack, Usage}`, `NewScriptedJudgeAdapter`, `CoreScriptEnvName`, `AgentRunRequest`) and S08 (`ProfileJudge`, `AgentProfile.MaxTurns/TokenBudget`, `GetProfile`) exist with the same signatures. Core judge request passes S17 R04 (absolute working folder, run id pattern `{0,99}`, profile `judge` → phase `verify`). | OK. |
| C02 | check | §4.7, D16 | Typed errors live in `internal/apperrors/judge_errors.go` (Owns); exit 9/1 exist (06-contracts §3). | OK. |
| C03 | check | §5 | Files only in the Owns cell. No goroutine written (os/exec copies pipes itself, D14). | OK. |
| C04 | check | safety | Materials HTML-escaped inside a `<data>` block with the repo sentence; codex read-only sandbox, private temp folder, `--ephemeral`, `--ignore-user-config`; judge infra errors are exit 9, never a verdict; no fallback on an installed-but-failing codex. | OK. Q07 (codex shell reads outside folder) stays open as an accepted limit. |

VERDICT: pass
