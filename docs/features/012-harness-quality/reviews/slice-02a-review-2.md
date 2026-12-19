# Second review of slice 2a (48f5b70a, change b4da70df..df4ca0e7)

Verdict: 0 blockers, 0 majors, 3 minors. 2A-1 to 2A-7 are closed (2A-4 is accepted by D114).

| id | severity | file:line | rule | failure scenario | fix | owner |
|----|----------|-----------|------|------------------|-----|-------|
| R2-1 | minor | internal/services/monitor/update_service.go:1288 | correctness | The install undeploys first and asks for the lock afterwards. When another Forge is stopped (Ctrl-Z) while it holds the lock, the install waits 10 s, the restore waits 10 s, and the update ends as recovery_failed with the live workflow not deployed. Probe with a lock that is never free: undeployed=true, "the live workflow is NOT deployed". `forge update --abort` works once the lock is free. The earlier stages do not stop it, because a busy count only waits in memory. Rare: the other process must be stopped in the moment it holds the lock. Same cause when `--reinstall` starts from a canary: Undeploy removes the scheduler entry, then BlockPhase is busy; the error says "the previous version was restored", which is not true, and the record is closed (read, not run). | Take and release the lock once just before Undeploy; when that fails, end the update with failUpdate before live is touched. Add a test that Undeploy is not called. | fixer |
| R2-2 | minor | internal/services/monitor/update_service.go:1325 | tests | The branch for a missing live state.json has no test: with it taken out, every monitor test passes. Only the broken file is tested. | Add the missing file as a second case of TestAbortUpdateRestoresABrokenLiveState. | fixer |
| R2-3 | minor | internal/apperrors/sharederrors/core_errors.go:110 | clarity | The strict readers stop with "events.jsonl line N is corrupt". What to do (remove that line) is only in docs/architecture/overview.md. | Add it to the error text. | fixer |

## Answers

1. Costs. No loss and no double count found. Install, rollback and abort all go through installWorkspace, read the live file under the lock and replace the fields of the copy, so doing it again after a crash gives the same result. The candidate's builder counts through its own event log into both projects; judges count only through the live log. No agent run of the candidate resumes a session. The e2e test compares state.json with the sums of both logs. Counts that wait in memory are added to whatever state.json is there later. Gates and phases that another process changes during an update are still lost. That is older behaviour. It matters when someone signs a changed contract during an update: intent.yaml stays new, the phases are the old ones. audit.jsonl keeps the record. Build and the fix loop are refused while a deployment is active.
2. Broken live state.json. Going on is right: stopping would leave the workflow undeployed. The warning is printed at the default log level (warn), but it is only a log line, not part of the result. The costs fall back to those of the copy, not to zero.
3. Lock. No count is saved twice or waits for ever; what is still waiting when the process ends is only in events.jsonl (written in overview.md). Deploy starts its phase before it touches the scheduler, so it is safe. The install of an update is not: R2-1. The text is clear.
4. flock. ENOSYS, ENOTSUP, EOPNOTSUPP and ENOLCK mean "no locks here"; everything else is an error (EIO, EBADF, EACCES). ExFAT and FAT32 test images on macOS: the lock works.
5. Half line. A line is one write. I killed a process with kill -9 during 65 KB appends: 0 half lines in 150 tries on macOS. A short write from a full disk is cut back. What is left: power loss, a cut-back that fails too, and Linux, where I did not test. The next append starts on a fresh line. So strict readers are acceptable; smallest safe repair is R2-3.
6. Tests. With a fix taken out, the matching test fails for: live costs, lock at install, broken live file, candidate recorder, busy count, count saved twice, and the wiring in app.go (only the e2e test sees that one). Not for R2-2. No old expectation was weakened.
7. Nothing else found that the fixes broke.

## Checks

- Go tests of storage, services/shared, services/monitor, services/adopt, sharedrepositories, monitorrepositories: passed
- Race detector on the lock, recorder, cancel and open-phase tests of services/shared: passed
- e2e TestUpdateKeepsEveryCostWithTheRealBinary: passed
- Build of ./internal/... for linux and windows: passed
- `make verify`, lint, coverage, sidecar suites, the other e2e tests: not run (as asked)
