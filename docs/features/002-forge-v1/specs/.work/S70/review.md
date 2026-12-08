# S70 review (fresh context, stage 6)

Checked: §1–§9 against S67 §4 (`BenchRunnerService.LoadBenchTasks`/`RunTasks`, `BenchRunOptions`, `BenchTaskRun`, `BenchTaskStatus*`, `BenchInfraBlockedTasks`, `BenchRunFolder`, `DefaultBenchOutputDirectory`, errors), S66 §4 (`ScoreRun`, `ScoreRunRequest`, `BuildScorecardHeadline`, `ScorecardHeadline` fields, `ScorecardTaskInfraBlocked`, `BlockedReason`), 08-workflow row S70, decisions.md D22, REFINEMENTS S66/S67/S70.
All signatures match exactly. `BenchInfraBlockedTasks(run)` is used as S67 R28 defines it (task id → `<status>:<reason>`, empty non-nil map when all completed) and passed as `ScoreRunRequest.InfraBlockedTasks`. Run order is strict alternation by pair index; `RandomSource` feeds only `NewLiveRunID` (no seeded shuffle). Owns extension approved by D22.

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §7 T01 | T01 says "rows 1–7" but the §4.3 rule table has 5 rows, so the test cannot prove R01 as written. | Fixed: "§4.3 rows 1–5 in order (rows 2 and 4 both reasons)". |
| F02 | minor | §2 R05 | Says "the request's `TasksDirectory`"; the request field is `TaskDirectory` (S67's option is `TasksDirectory`). | Fixed: `TasksDirectory` = the request's `TaskDirectory`. |
| F03 | minor | §9 Q04 | "`false_pass_rate` is always required" contradicts E19/T06 (nil in both arms → `not_compared`). | Fixed: Q04 now says the same rule applies (E19). |
| F04 | minor | §5 | Cited 08-workflow.md:95 and said the four files still had to be added (Q05); the cell (line 97) already holds them per D22. | Fixed: §5 header and Q05 cite D22. |
| F05 | minor | §4.8 | Example message names metric `cost_usd`, which is not in §4.5. | Fixed: `mean_cost_usd`. |
| F06 | minor | §4.2 | Example `headline` shows only `comparisons`, while `ABHeadline` also holds `baseline`/`candidate` headlines. | Left: the example is abbreviated; the struct is binding. |
| F07 | minor | §4.4 step 5 | With `--workers` > 1 several S67 `RunTasks` calls run at once; S67 promises per-call isolation (own run id/folder) but no spec states its service is safe for concurrent calls. | Left: S67 D11 writes only per-run/per-task paths and S70 emits no events (no shared EventLog use); default workers 1. Builder should keep S67's shared fields read-only. |

Safety: fail closed (blocked pair → no headline; unavailable candidate value → regressed; zero tolerance), no secrets logged, logs cut to 200 bytes, typed errors only in apperrors, goroutines only via `RunBounded` (ADR 0005 / 05 §6).

VERDICT: pass
