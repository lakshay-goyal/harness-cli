# S37 gap-analysis review

## Findings

| ID | Severity | Owner | File | Summary | Status (round 1) | Status (round 2) |
|---|---|---|---|---|---|---|
| F01 | major | human | internal/services/gap_service.go:215 | Failed `--refresh` save leaves new reference.json next to old decided gaps.json; audit log claims decisions were discarded | open | fixed (option b, decision recorded; test TestRefreshWhenASaveFailsKeepsTheEarlierAnalysis) |
| F02 | major | fixer | internal/cli/gaps_command.go:136 | `Research passed.` rule untested; `GapAnalysis.ResearchPassed` undocumented | fixed | fixed |
| F03 | major | fixer | internal/services/gap_service_test.go:962 | Two test helpers lacked the gap prefix | fixed | fixed |
| F04 | minor | fixer | internal/cli/gaps_command.go:144 | cli counted decisions itself | fixed | fixed |
| F05 | minor | human | internal/cli/gaps_command.go:83 | `decide` makes two service calls (accepted in manifest decision 4) | open | fixed (read-only LoadSavedGaps, decision recorded) |
| F06 | minor | fixer | internal/services/gap_service.go:1083 | plainGapText untested | fixed | fixed |
| F07 | minor | fixer | built/S37-gap-analysis.md | Built doc had no checks / NOT RUN lines | fixed | fixed |
| F08 | minor | fixer | internal/services/gap_service.go:736 | ErrGapsAlreadyDecided not logged | fixed | fixed |
| F09 | nit | fixer | internal/cli/gaps_command.go:133 | Column misalignment | fixed | fixed |
| F10 | nit | fixer | internal/services/brief_renderer.go:24 | brief.md ended with two newlines | fixed | fixed |
| F11 | nit | fixer | internal/services/gap_service.go:553 | Regexp compiled per call; duplicate constant | fixed | fixed |

| F12 | minor | fixer | internal/services/gap_service.go:1057 | Decision counting and sanitize rule written twice (service and mappers) | - | fixed (service uses mappers.ToGapDecisionCountsDTO and ToPlainGapText) |
| F13 | nit | human | specs/S37-gap-analysis.tests.md:119 | Five review tests have no manifest row; manifest decision 6 and 4 out of date | - | open (nit; manifest is owned by feature-tdd, not hand-edited) |

Round 2 notes: F01 leftover risk (a failed restore is only logged; audit entry may over-report) is recorded as a decision. F05 still makes two service calls but the second is read-only. 

## Checks

Run by the lead with `make verify` (exit 0), round 2.

- fmt_check: passed
- vet: passed
- build: passed
- test: passed (test-race also passed)
- test_e2e: passed (existing suite; S37 rows T35 and T36 NOT RUN here, handed to wire-wave-5 / S45)
- cover: passed (total 91.7%, minimum 60%)
- lint: NOT RUN (golangci-lint is not installed)
- extra: passed (typescript-sidecar, python-sidecar with pyvenv, typescript-runtime 615 pass / 0 fail)

## Verdict

ready. 0 blockers and 0 majors open; only nit F13 (manifest rows) is open. All required checks passed.
