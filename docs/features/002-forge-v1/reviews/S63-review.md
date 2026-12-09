# S63 update-flow: review

## Findings

| ID | Severity | Owner | Where | Summary | Status |
|---|---|---|---|---|---|
| F01 | blocker | fixer | update_service_fakes_test.go:1011 | Three committed tests failed (stale undeployCalls, empty first scripted reply) | fixed (round 1) |
| F02 | blocker | fixer | update_workspace_repository.go:360 | DeleteWorkspace/CopyLive left generated files; stale files could reach the next update | fixed (round 1): sweep of project, Forge and per-node folders; 4 new tests |
| F03 | major | fixer | update_service.go:1192 | Cancel during accept did not stop install | fixed (round 1): ctx check in installCandidate; T23 subtest |
| F04 | minor | fixer | update_service.go:1116 | Failed shadow comparison missing from history | fixed (round 1) |
| F05 | minor | fixer | update_service.go:1149 | Nil Prompter panicked in acceptCandidate | fixed (round 1): ErrUpdateNotAccepted |
| F06 | minor | fixer | update_service.go:974 | Copied S52 change class order | fixed (round 1): uses ChangeClassOrder() |
| F07 | minor | fixer | update_service.go:270 | Stage list hidden in feature function | fixed (round 1): stages named in step comments |
| F08 | minor | human | update_service.go:1189 | No SIGINT handler, so D11 Ctrl-C guarantee holds only for context cancel | fixed by recorded decision (round 1); hand-over to S68 |
| F09 | minor | fixer | update_workspace_repository.go:301 | Store-error branches untested | fixed (round 1): 27-case fault test |

Open residue (not a finding): simulation outputs under `<workspace>/.forge/sim/<run-id>/` are not swept (FileStore cannot list folders; disk space only).

## Checks

Run by the lead in the worktree: `make verify` exited 0.

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 91.8%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: passed (test-race, TypeScript sidecar, Python sidecar 243 passed / 1 skipped, TypeScript runtime 662 passed, all inside make verify)

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run.
