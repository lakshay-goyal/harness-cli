# S61 brief (wire-wave-7)
Row: S61 | wire-wave-7 | REQ-X03 | deps S53–S60 | wave 8 | light | Owns app.go, root_command.go, tests/e2e/wave_07_e2e_test.go, feature README, features index (+D19).
Wires: S54 verify (VerifyDependencies, HTML writer adapter over S50, event-log trajectory source replaces S45's NewNoTrajectorySource), S55 monitor, S56 history/rollback, S57 n8n + S58 agent-sdk compile targets (into S36's addCompileService), S59 nothing, S60 recipes promote under recipes.
S21 (from S28): ReportRepository = S53 forgeReportRepository; S21 T24 here.
e2e: S54 T27–T28, S55 T21, S56 T34, S57 T18, S58 T37–T38, S60 T38–T39, S47 T20, S48 T22, S21 T24, S40 T29, S41 T17, S18 T25 second half, real verify path (S53 §8).
Flags: S56 VersionSpecDiffer vs S52 Diff (signatures match → resolved); S54 VerifyHTMLWriter adapter; S55 JudgeModel = S48's "" ; S53 deploy settings not on App → monitorRunTimeout().
Names: .work/S61/names.md.
