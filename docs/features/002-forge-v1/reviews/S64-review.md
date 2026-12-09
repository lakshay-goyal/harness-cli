# S64 review (adopt-existing)

## Findings

Round 1.

| ID | Severity | Owner | Summary | Status |
|---|---|---|---|---|
| F01 | blocker | fixer | Three T06 HTTP subtests had wrong expectations; make verify failed | fixed |
| F02 | major | fixer | Expression HTTP method defaulted to effects read (fail-open) | fixed (external_write, assumed; T11a extended) |
| F03 | minor | fixer | Dotted assumption slots not in intent.schema.json or message | fixed (schema and message updated, files outside Owns cell; dotted-slot test) |
| F04 | minor | fixer | Adopted intent budget and failure_policy defaults undocumented | fixed (decision, built doc line, T17 asserts) |
| F05 | minor | fixer | Ignored json.Unmarshal error | fixed |
| F06 | minor | fixer | Existence-check failure used ErrLoadingAdoptSource | fixed (ErrCheckingAdoptTarget, test) |
| F07 | minor | human | manual_trigger linked to on_fail route targets | fixed (decision recorded, test) |
| F08 | minor | fixer | No test of adopt error texts and codes | fixed (adopt_errors_test.go) |
| F09 | minor | fixer | Flag-error path untested | fixed |
| F10 | minor | human | Symlink read outside project folder | open, accepted by recorded decision (user picks the file, S13 redacts; storage is outside Owns cell). Minor, not blocking |
| F11 | nit | fixer | Deep loop nesting and inline closure | fixed |
| F12 | nit | human | File read fully before size check (no stat in FileStore) | open, nit, accepted (needs storage change outside Owns cell) |
| F13 | nit | fixer | Finding text reads `part: reason` | disputed: taste; existing tests pin the text |

Open blockers: 0. Open majors: 0.

## Checks

From the lead's own `make verify` run (exit 0):

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 92.3%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: typescript-sidecar passed, python-sidecar passed (243 passed, 1 skipped), typescript-runtime passed (662 pass, 0 fail)

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed. Lint not run.
