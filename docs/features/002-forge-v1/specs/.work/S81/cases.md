# S81 cases
See spec sections 2, 6, 7: R01-R20, E01-E22, T01-T25. Open questions Q01-Q08 in the spec §9 each have a safe default.

## Revision 2026-12-09 (decisions.md D32)
Added R01-R03 for DecideRun, R19-R28 for unseen notifications, E26-E39, T21-T27 (+ e2e T31-T35), Q01/Q03 closed, Q09 (seen marker) and Q10 open with defaults.
Read for compatibility: S51 §4.7-4.8 (RunListDTO, newRunsCommand(runQueryService, deployService), R36 single JSON object), S55 §4.6 (MonitorReportDTO, newMonitorCommand, T20 behaviour). Signatures kept; new constructors added (pattern of S77 D11).
