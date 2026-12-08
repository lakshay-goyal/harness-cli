# S08 review (agent profiles and tool gate)

## Findings

| ID | Severity | File | Summary | Round | Status |
|---|---|---|---|---|---|
| F01 | blocker | internal/services/tool_gate_service.go | Paths starting with `~` were allowed (home-folder expansion by SDK file tools); now `path_outside_project` / `pattern_escapes` | 1 | fixed |
| F02 | minor | internal/services/tool_gate_service_guards.go | Read-denylist folder check skipped writes; now covers writes (`read_denied`) | 1 | fixed |
| F03 | minor | internal/repositories/profile_repository.go | `ListProfiles` had no test; test added | 1 | fixed |
| F04 | minor | internal/services/profile_service.go | `ListProfiles` loaded the catalog 7 times; now once | 1 | fixed |
| F05 | nit | internal/services/tool_gate_service.go | `DecideToolCall` 65 lines; now 59 | 1 | fixed |
| F06 | nit | internal/services/tool_gate_service.go | Backtracking on many `**`; profiles now reject more than 2 `**` segments | 1 | fixed |
| F07 | nit | internal/services/profile_service.go | Confusing error name for override folder; now `.forge/profiles/*.yaml` | 1 | fixed |

Open blockers: 0. Open majors: 0. Disputed: 0.
Note: the test manifest S08-agent-profiles-tool-gate.tests.md was not updated (manifests are not hand-edited); new rows are listed in the fixer report.

## Checks

Run by the lead with `make verify` (exit 0), commit 7ea5ecd.

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 89.5%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: not run (no node or pytest tests in sidecars/typescript, sidecars/python or internal/assets/typescript/runtime)

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed.
