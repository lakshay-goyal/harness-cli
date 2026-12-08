# S02 self-review (spec-reviewer list + 05/06/08), 2026-11-28

| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §7 T05 | a read-only file fails at open, so it never proves "truncate after a partial write" | added the `appendTarget` seam (swapped by a test fake) and `appendWithoutPartialWrite`; T05 now has both cases — fixed |
| F02 | major | §7 T15 | testing `testutil` from package `storage` risks an import cycle once a `<domain>_fakes.go` imports storage | moved to `failing_file_store_test.go`, package `storage_test` — fixed |
| F03 | minor | §3 D16 | cobra nil-args claim cited without a line | verified `cobra@v1.10.2/command.go:1105` and cited it — fixed |
| F04 | minor | §4.9 | `make test-race` is not in 06-contracts | sourced from decisions.md D06 / 05 §6; reported as a contract refinement; S01 Q06 aligns AGENTS.md — accepted |
| F05 | minor | §7 T36 | script behaviour has no automated test | there is no owned place for a shell test; the manual commands are in §10 and their output goes into the built note — accepted |

Checks against binding docs:
- Owns (08-workflow:25): every §5 file is inside the Owns cell (`int/storage/*.go` covers storage_errors.go and the new tests) or is the built note. Not touched: execute.go, status_command_test.go (S03), docs.
- 06-contracts §3 codes 5–10 exact; §4 FORGE_PROJECT_DIR default `.`; §5 S02 names and signatures unchanged (AppendFile, ListFiles, DeleteFile, RunBounded, runCommandForTest/commandTestResult{Stdout,Stderr,ExitCode}, App.ProjectFileStore).
- S03 D17 needs `newStatusCommand(projectService services.ProjectService)`: matches §4.8.
- 05 §3 rule 5 (config.go frozen after S02): shared env readers added now (D13). Rule 6 (testutil.go frozen): FailingFileStore completed.
- Repo rules: yaml only in repositories; goroutines only in RunBounded; no new deps besides yaml.v3 (ADR 0003 by S01); typed errors unchanged; storage/repository sentinels are raw errors, services wrap.
- Every decision has a source; no product decision invented. Risk: `go test -race` needs cgo (macOS fine; CI must have a C toolchain).
Verdict: pass (no open block/major).
