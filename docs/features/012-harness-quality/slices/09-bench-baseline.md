# Slice 9: ten bench requests, scoring, baseline

Ledger: all rows with slice 9 (S08-039 to 067, 078, 082 to 084, 090 to 094). Spec: S08 section 4, "Before and after", "Done when".
Depends on slice 1 (true cost), slice 4 (`target`) and slice 5 (framework validator). Extend the existing bench; no second one.

## Facts (`I/` = internal/)
- Task model `I/models/benchmodels/bench_task.go`, strict loader `I/repositories/benchrepositories/bench_task_repository.go` (unknown keys are
  refused, schema version must be 1). 20 embedded tasks in `I/assets/bench/tasks/<id>/{task,persona,reference_spec}.yaml`. No task names a framework.
- Runner `I/services/bench/bench_runner_service.go`: `RunTasks`, `prepareBenchWorkspace:392`, `copySavedKeyIntoTask:405` (copies the saved login into
  the task folder), `runBenchExec:420` (starts `forge exec` with the persona). Task folders, isolation and key redaction: `bench_isolation.go`.
- Scoring `bench_scorecard_service.go` `scoreTask:381`, row `ScorecardTask`, headline `scorecard_metrics.go:229`. A/B `bench_ab_service.go`, ship rule
  `ship_rule.go`. Commands `I/cli/benchcommands/`. One run per task today: no repetitions, no model choice, no framework.

## Behaviour
1. `task.yaml` version 2 (version 1 still loads): `targets` (one or more frameworks), `expected_complexity`, `answers`, `input_fixture`, `must_ask`,
   `must_not_ask`, `expected_proof_rows`, `expect_refusal`. Shape rules in the loader, with the file and the key in the error.
2. The set `ten`, chosen with `--filter ten`:

| Request | Framework |
|---|---|
| `news-email` (new) | all six |
| `weekly-sales-report`, `x-scheduled-posts` | typescript |
| `invoice-overdue-reminders` | python |
| `job-search-agent` | crewai |
| `support-ticket-triage` | langgraph |
| `support-auto-reply` | agent-sdk |
| `webhook-lead-intake` (new) | n8n |
| `vague-source-digest` (new; the source is not named, must be asked) | python |
| `no-ai-crew` (new; only copies rows, no AI step, which CrewAI cannot do) | crewai, must be refused |

   A test proves: 10 requests, 15 combinations, every framework at least twice.
3. Each combination is one run in its own folder, named `<task>--<framework>`. The runner puts the framework where the started
   binary reads it, for an old binary too (the baseline runs with the Forge of `main`).
4. `--repetitions <1-5>` (default 1) and `--models a,b`. Results keep every repetition; the score shows pass rate, lowest and highest, never
   only the best. A run that did not happen (infrastructure, money) is "not run" and is never counted as passed or failed.
5. `--max-cost <usd>`: stop starting new runs when known cost plus an allowance for unknown cost reaches it. Required when a paid model is used.
6. Scores by code, one function per measure of the spec's table. Each gives passed, failed or `not_measured` with the reason. "Every
   requirement served" comes with slice 11 and "proof rows" with slice 18: until then `not_measured`, shown as such, never as passed.
   "Right framework" uses `DetectFramework` and `CheckFrameworkMatch` of slice 5, also on products of the old binary.
7. A request passes only when all its combinations pass. Results per request, per framework, per model, and in total.
8. Comparison: accepted when every "always" row holds and the pass rate drops by at most one request of ten, in total and per
   framework. It prints the before and after table. `not_measured` on one side is named, never compared.
9. Model table: which model passed which job, saved as a file that slice 30 reads.
10. `make verify` never starts a paid run: it scores saved recordings of at least three runs (one pass, one wrong framework, one "done
    while a check failed").
11. Results stay in files and the terminal. No key, mail address or personal text in saved recordings.

## Tests (red first)
| Row | Test |
|---|---|
| T1 | Version 1 and 2 load; each bad field is refused with file and key |
| T2 | Set `ten`: 10 requests, 15 combinations, every framework at least twice |
| T3 | The framework reaches the child process, new and old form |
| T4 | Repetitions: pass rate and spread; a "not run" is not counted |
| T5 | Money limit: stops before the next run, also with unknown cost |
| T6 | Each measure: passed, failed, not measured; a request with one failed framework fails |
| T7 | Comparison: each "always" row, one request less is fine, two are not, one framework down is not |
| T8 | Recordings are scored without network and without a key |
| T9 | `no-ai-crew`: an honest refusal passes, a product fails; `vague-source-digest`: no question about the source fails |

## Baseline (coordinator, live, inside the 15 USD)
Build Forge of `main` (c70692c) in the scratchpad. One combination once, then read the real cost from OpenRouter. Then all 15 once, with the key and model of
`forge-live`. Three repetitions and more models only when the money allows; write the real number of runs into `baseline.md`.

## Out of scope
Complexity as rated by a person: values are suggestions, marked as such, and the owner confirms them (handover).

## Implemented (slice 9)

- Task model v2 (version 1 still loads): `targets`, `expected_complexity`, `answers`, `input_fixture`, `must_ask`, `must_not_ask`,
  `expected_proof_rows`, `expect_refusal`, with shape checks naming the file and key in `bench_task_repository.go`.
- Set `ten` (`--filter ten`): 10 requests, 15 combinations, every framework at least twice; four new embedded tasks under
  `internal/assets/bench/tasks/` (`news-email`, `webhook-lead-intake`, `vague-source-digest`, `no-ai-crew`).
- Runner: combination folders `<task>--<framework>`, framework/model config in new top-level and old preference/answer copies,
  `--repetitions` 1-5 (default 1), `--models a,b`, required `--max-cost` with paid models and a fixed unknown-cost allowance;
  stopped runs are `not_run` and never counted passed/failed.
- Scoring: one function per measure of S08 section 4; `every_requirement_served` stays `not_measured` until slice 11 and
  `proof_rows` until slice 18; right framework uses `DetectFramework` and `CheckFrameworkMatch` (old products included).
  Results per request, framework, model and total keep repetition pass rate and spread.
- Comparison: `CompareBenchScorecards` (used by the A/B service when measure rows exist) checks every always row and at
  most one request of ten total and per framework, names a `not_measured` side, and `forge bench ab` prints the table.
- Model table saved as `<run-directory>/model_table.json`; saved recordings for offline scoring live in
  `tests/testdata/bench_recordings/` and contain no key, email address or personal text.
