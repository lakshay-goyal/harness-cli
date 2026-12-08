# S81 brief
Row (08-workflow.md:108): S81 post-run-monitors · REQ-C21 · depends S04, S51, S55 · wave 12 · standard.
Owns: int/services/{monitored_deploy_service,failure_notification}*, int/models/notification.go, int/repositories/notification_repository*. Implicit: internal/apperrors/post_run_monitors_errors.go, built/S81-post-run-monitors.md.
REQ-C21 (02-requirements.md:81): monitor check after each finished production run; notification per failure_policy; a monitor error never fails the run record.
PRD 00-prd.md:464 monitors; :196 failure_policy { notify: email, on: [auth_error, 3_consecutive_failures] }.
GAP-BRIEF S81: decorator NewMonitoredDeployService around StartRun; local notifications file; email = open question. decisions D27, D28.
Coordination: S85 chain S51 -> S65 -> S81 -> S77 (outermost). S77 D12 states the same.
Contracts: 06-contracts.md §2 gets one new file notifications.jsonl (refinement).
