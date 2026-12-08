# S81 self-review (revision 2)
Checked against spec-reviewer list, 05 and 06:
- Owns: every changed file is in the S81 row of 08-workflow.md incl. D32 extension (cli runs/monitor, dtos deploy/monitor, mappers deploy/monitor). deploy_command* untouched (S77).
- Compatibility: newRunsCommand, newMonitorCommand, ToRunListDTO, ToMonitorReportDTO, RunListDTO/MonitorReportDTO JSON unchanged when nothing unseen (omitempty). No existing test weakened; new tests in new files only.
- Every R01-R28 has a test row; every error path has a row (T18, T22, T25, T27). e2e rows T31-T35 at the end, handed to wire-wave-12.
- No invented decision: seen-marker format is Q09 with default; unsupported events Q04/Q05.
- Wiring order and new registrations in §8.
Residual: 06-contracts §2 needs rows for notifications.jsonl and notifications_seen.json (orchestrator).
