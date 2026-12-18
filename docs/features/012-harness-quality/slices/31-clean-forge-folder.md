# Slice 31: clean `.forge` folder

Ledger: S08-031 to S08-037, S08-073, S08-074, S08-085, S08-086.
Spec: S08 section 3 ("A clean `.forge` folder"), tests. Decisions D44 (`.forge/sim` out of git, sim-inputs secrets), D31/D40/D55 cost, D72/D79 redaction, D112 readable events, D114 event log size recheck, D118 logs secrets, D121. Depends on prior slices producing all run data (1,2a,2b,5,6,14a,18,23).

## Facts
- `.forge` layout/writers today: state `sharedrepositories/project_repository.go:13`; events `event_repository.go:17,42,78-106` (whole file read each phase, D114); lock `lock_repository.go:9`; gitignore `forge_gitignore.go:14,22`; credentials `credentials_repository.go:14,62-65`; audit `audit_repository.go:16`; profiles `profile_repository.go:15`; sessions `session_repository.go:11`; prices `model_price_repository.go:10`; context `agentrepositories/context_repository.go:16,33`.
- Folders: research `research_repository.go:19-24` (`claims.jsonl,reference.json,gaps.json,brief.md`), page cache `page_cache_repository.go:13-16`, facet outputs `facet_progress_repository.go:16-17`; design variants `designrepositories/variant_repository.go:17-22`, traceability `traceability_repository.go:16`, data handling `data_handling_repository.go:16`; verify reports `verifyrepositories/report_repository.go:19-21`, blocked `blocked_report_repository.go:14`, evals `eval_repository.go:22-27`, holistic `holistic_judge_repository.go:10`; sim `verifymodels/simulation.go:15-21,229-230` judge/sim-inputs inputs.jsonl, repo `simulaterepositories/simulation_repository.go:117,267`; deploy `deployrepositories/deployment_repository.go:13`, runs `run_repository.go:17-21`, versions `version_repository.go:17-23`, probes `live_probe_repository.go:12`; monitor alerts `alert_repository.go:16-17`, notifications `notification_repository.go:16-17`, updates `update_workspace_repository.go:22-61`.
- Config/answers: `sharedmodels/project_config.go:6-39` answers+decisions duplicate; `intakerepositories/saved_answers_repository.go:11` answers.json; `shared/config_service.go:103-179`. State migrations `sharedmodels/project_state.go:7` schema v3, `sharedrepositories/project_state_migrations.go:25-67`; tests `project_state_migrations_test.go:88-271`, `project_repository_test.go:84-110`.
- Existing cleanup: design deleteOldVariants `design_service.go:424-432`; research ResetFacets `research_facet_service.go:263-277`; update workspace copy list `update_workspace_repository.go:29-39`, fail cleanup `update_service.go:630-654`; adopt `adopt_service.go:328`; no clean/prune command. Index advertises `sim/`, `traceability.json` `forge_index_service.go:207,229`; rubric reference `intake_service.go:62`.
- Redaction/events: `event_log_service.go:20,314-330`, `secret_scanner.go:14-142`, observed `observed_event_log_service.go:18-45`, acceptance `acceptance_service.go:227-231`, label eval `label_eval_case_service.go:192-217`; sim inputs test `.forge/judge/` `label_eval_case_service_test.go:1305-1308`.
- Tests: event repo `tests/internal/repositories/sharedrepositories/event_repository_test.go` (+legacy/versions/new_fields/half_line), gitignore `forge_gitignore_test.go:14`, credentials gitignore `credentials_repository_test.go:81-110`, reports `report_repository_test.go:140-281`; e2e `wave_01_e2e_test.go:266-274`, `live_events_e2e_test.go:15-41`, `wave_02_e2e_test.go:156`; no cleanup tests yet.
- Docs `docs/architecture/overview.md:115-119,138,163-175`.

## Behaviour
1. New `.forge` layout: `config.json`, `intent.yaml`, `spec.yaml`, `research.md` (used facts with links), `state.json`, `credentials.json`, `runs/<run-id>/{summary.json,events.jsonl,proof.json,work/}`, `cache/`. Move files through repositories only: each repository reads new path first then old one, writes only new path; both old/new paths read for two releases (S08-085); old `.forge` loads and next write uses new layout (S08-073).
2. Keep folders `judge/`, `acceptance/`, `sessions/` where tool gate expects (or change gate rules same commit with tests). `.forge/sim` stays out of git (D44) and check judge/sim-inputs inputs.jsonl secrets handling.
3. config.json saves each answer once; `decisions` keeps only choices that are not answers; old config read with both; answers.json old path readable/written new through repo.
4. Remove references to never-made files: demo named `traceability.json` and rubric `rubrics/roundup_content.md`; either create rubric when criterion accepted or refuse criterion; index no stale references.
5. Retention: keep last 10 runs with full logs (approved yes); delete older `work/` folders only, keep their `summary.json`; never delete deployed run; say what was removed. Cache deletable at any time.
6. Each run writes `summary.json` with schema_version, run_id, target, complexity, framework_checks, result ready|needs_you|failed, minutes_working, minutes_waiting, cost_usd/cost_source, tokens{input,output,cached}, questions, web_calls, facts_used, facts_kept, denied_calls, repairs, proof{passed,failed,not_run}. Event log size check D114: measure/avoid whole-log read regression (or record accepted finding with guard/limit).
7. Secrets never in summary/logs/cache; long text via slice2 texts repository; cleanup message printed/shown. Tests old folder load/migration, cleanup deployed run kept, last 10 runs, summary schema fields, no stale references.

## Tests (red first)
| Row | Test |
|---|---|
| T1 | Old .forge fixture loads; next write uses new paths; old+new read for two releases; repositories read-new-first-write-new; state schema/migration |
| T2 | judge/acceptance/sessions stay or gate rules updated with tests; .gitignore keeps sim out; sim-inputs secrets handled |
| T3 | config answers saved once/decisions non-answer only/old both paths read; no stale traceability/rubric references; rubric created or criterion refused |
| T4 | Retention keeps last 10 runs with full logs, deletes only old work/, keeps summary, never deployed run, reports removed items; cache deletable |
| T5 | summary.json exact schema/fields for run outcomes; secrets redacted in summary/events/logs; event log size/whole-read check documented/tested |

## Out of scope
Live benchmark/rating side effects, real email, changing main/pushing.
