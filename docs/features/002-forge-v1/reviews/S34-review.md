# S34 review (ts-compiler-scaffold)

## Findings

| ID | Severity | Round | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | blocker | 1 | internal/assets/typescript/project/tests/forge/fixtures/workflow_fixture.ts:21 | Fixture held an ISO time; T21 red, `make verify` failed (R14) | fixed (uses `Date.UTC`, goldens refreshed, T21 scan unchanged) |
| F02 | major | 1 | internal/assets/typescript/project/src/forge/connectors.ts:34 | Live-mode code untested (loadLiveConnectors, LiveEffectGate, `--run-once`) | fixed (3 node:test cases, run through T42; design decision recorded) |
| F03 | minor | 1 | internal/services/compile_service.go:133 | Untested error paths (target error, PathError, hashSpec error, check not run) | fixed (new tests added) |
| F04 | minor | 1 | internal/services/typescript_target_definitions.go:1 | Target split over three files, no decision | fixed (decision recorded, files kept per spec 4.4) |
| F05 | minor | 1 | internal/services/typescript_target_definitions.go:27 | Unrecorded behaviour beyond spec (extra unsupported reasons, 24h timeout, extra template fields) | fixed (decisions recorded) |
| F06 | nit | 1 | internal/assets/typescript/project/package.json.tmpl:16 | SpecHash/Version pasted raw into JSON | fixed (SpecHashJSON/VersionJSON, new test) |
| F07 | nit | 1 | internal/services/compile_service.go:200 | Node command name always "node" in errors | fixed (limitation recorded as decision) |
| F08 | nit | 1 | internal/services/typescript_target.go:126 | Unreachable error branch, mixed const block comment | fixed (consts split, comment explains branch) |

Open blockers: 0. Open majors: 0.

## Checks

Run by the lead in the worktree: `make verify` exit 0.

- fmt_check: passed
- vet: passed
- build: passed
- test: passed (including race run)
- test_e2e: passed (cached result)
- cover: passed (total 90.3%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: typescript-sidecar passed; python-sidecar passed (227 passed, 1 skipped, venv pytest); typescript-runtime passed (421 tests, 0 failed); T42 RealNode and the 25 project TS cases ran as part of the fixer's run and passed.

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run (tool missing), which is not a failure.
