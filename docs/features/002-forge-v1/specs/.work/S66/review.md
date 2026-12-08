# S66 review (fresh-context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | R03 | CROSS-SPEC (R11): S59 moved the task-file error to `*apperrors.ErrBenchTaskFileInvalid` (S59 D10); `repositories.BenchTaskFileError` no longer exists. | R03 now maps an error matching `*apperrors.ErrBenchTaskFileInvalid` (`errors.As`) to `ErrScorecardTaskInvalid`. |
| F02 | major | D17, §4.7, §5, §7 | decisions.md D23 gave S66 the scorecard DTO and mapper (print a DTO, not the model), and 08-workflow Owns lists them, but the spec still said "no DTO or mapper" and the command formatted `models.Scorecard` directly (AGENTS §4/§9). | D17 rewritten; new §4.7 `dtos.ScorecardDTO` (+ task, rate, headline DTOs) and `mappers.ToScorecardDTO`; R19 maps then prints; §5 rows 5a/5b; T18a mapper test. |
| F03 | minor | §4.4 | Layout vs S67 was implied ("other files are ignored"). | Now names S67 D18, the runner files beside `forge/` (`stdout.jsonl`, `stderr.log`, `task.json`, `persona.yaml`, `tmp/`, `run.json`) as never read, and ties `InfraBlockedTasks` to S67 `BenchInfraBlockedTasks(run)` with its `<status>:<reason>` values. |
| F04 | minor | R02, §8 | `OpenBenchTasks`/`OpenTaskArtifacts` are function fields (an injected opener), not interfaces. | Accepted: one call per task, matches the "app builds repositories" rule; no closure chain in services. |
| F05 | block | R04, §4.4, E05, E29, T10, Q01 | Found with S67: the child's FORGE_DIR `<task>/forge` beside `<task>/workspace` breaks S44 R03 (FORGE_DIR must be `<project>/.forge`), so every bench simulate would exit 2. | S67 now uses `<task>/workspace/.forge`; S66 reads `<run-dir>/<task-id>/workspace/.forge/` everywhere (R04, §4.4, E05, E29, T10, Q01). |

Layout check vs S67 (after F05): S67 D02/D18 and its file list put the child's FORGE_DIR at `<run-dir>/<task-id>/workspace/.forge/` (events.jsonl inside, written by the child) and `stdout.jsonl` beside it; S66 §4.4 reads only that folder. `BenchInfraBlockedTasks(run *models.BenchRun) map[string]string` matches `ScoreRunRequest.InfraBlockedTasks`. Also checked: S44 `ParseLedgerRules`, `EvaluateLedgerRules`, `SimulationWindow`, `FindLatestRun`; S38 `FindVariantRecord`, `FindVariantLint`, `Attempts`; S07 `EventRepository.ListEvents`; S59 `PersonaRecall.ContainsAny`, `BenchGap.Keywords`, `NewBenchTaskRepository`; `ProjectRepository.ProjectStateExists` (code, `project_repository.go:60`). No writes, no goroutines; errors only in `apperrors`; §5 within Owns. check_spec: ok.

VERDICT: pass

## Late cross-spec fixes
| item | section | change |
|---|---|---|
| RW2: bench layout | T21 | missing folder is `workspace/.forge/` (S67 layout) |

VERDICT: pass
