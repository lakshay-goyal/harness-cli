# S18 review (codex-judge-adapter)

## Findings

| ID | Severity | Owner | Summary | Status |
|---|---|---|---|---|
| F01 | major | fixer | Run returned an error for a program that exited 0 when a child held the pipes (exec.ErrWaitDelay) | fixed (round 1, 50ec51b) |
| F02 | major | fixer | askCodex fell back on every ErrJudgeUnavailable, not only "codex not found" | fixed (round 1) |
| F03 | major | fixer | No test failed without WaitDelay | fixed (new TestProcessRunnerExitLeavingChildKeepsResultAndReturnsSoon) |
| F04 | minor | human | ErrJudgeFailed has no ExitCode() method (field name clash, Unwrap sentinel) | fixed (kept workaround; decision recorded: spec 4.7 names the field ExitCode) |
| F05 | minor | fixer | Test helpers lacked the domain prefix | fixed (renamed) |
| F06 | minor | fixer | readCodexVerdict gave one reason for three cases | fixed (three reasons, T16 asserts them) |
| F07 | minor | fixer | Cancel test used a fixed 700 ms delay | fixed (waits for the pid file) |
| F08 | nit | fixer | "First failure event wins" untested | fixed (T15 case added) |
| F09 | nit | fixer | RemoveAll error ignored without explanation | fixed (removeJudgeFolder helper documents it) |

Open follow-up (not a finding): the manifest T07 entry for the new WaitDelay test must be added through the feature-tdd skill; the manifest is not hand-edited.

## Checks

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 88.5%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: node/pytest suites not run (no tests in the sidecar and runtime folders); make test-race passed per fixer, not re-run by the lead

## Verdict

ready: 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed in the lead's run.
