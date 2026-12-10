# S78 review (spec-diagram), round 1

## Findings

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | blocker | fixer | internal/services/mermaid_renderer_test.go | T08 contradicted itself (entity ends in ";" yet raw ";" forbidden) | fixed: entities stripped before the raw-character scan |
| F02 | minor | fixer | internal/services/report_render_service_diagram.go | SpecHash failure branch untested | fixed: TestReportShowsANoteWhenTheSpecCannotBeHashed |
| F03 | minor | fixer | internal/apperrors/spec_diagram_errors.go | Error codes and messages untested | fixed: spec_diagram_errors_test.go |
| F04 | minor | fixer | internal/services/report_render_service.go | Diagram step hidden inside an argument | fixed: own numbered step |
| F05 | minor | fixer | internal/services/report_render_service_diagram.go | Feature split across two files | fixed: kept, recorded as a decision (Owns cell allows it) |
| F06 | minor | fixer | internal/services/mermaid_renderer.go | Generic helper names | fixed: diagram-prefixed names |
| F07 | nit | fixer | internal/cli/diagram_command.go | Duplicate display-length constant | fixed: linking comment |
| F08 | nit | fixer | internal/cli/diagram_command_test.go | Map table in test | fixed: slice table (real-service variant skipped, e2e covers it) |

Open blockers: 0. Open majors: 0.

## Checks

Run by the lead in the worktree at commit 3a45b4f.

- fmt_check: passed
- vet: passed (including -tags e2e)
- build: passed
- test: passed
- test_e2e: passed (run by hand, because make verify stops earlier)
- cover: passed, 92.4% total (minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: test-sidecars passed (243 passed, 1 skipped); test-runtime passed. `make test-race` FAILED on TestRedactTextHandlesLargeTexts (secret_scanner_test.go:423, a wall-clock limit that took 77s under the race detector). It belongs to the secret scanner, outside S78. The S78 packages pass under -race (services Diagram/Mermaid/Report tests, cli, apperrors). `make verify` therefore exits 1 at test-race, and the targets after it were run by hand.

## Verdict

ready. 0 blockers and 0 majors are open, and fmt_check, vet, build, test, test_e2e and cover all passed. The one failure, the test-race timing test, is outside S78 and is flagged for the integration owner. Lint did not run.
