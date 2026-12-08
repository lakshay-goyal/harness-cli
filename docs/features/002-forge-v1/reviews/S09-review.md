# S09 review (sidecar-protocol-go-client)

## Findings

| ID | Severity | Owner | File | Summary | Status (round 1) |
|---|---|---|---|---|---|
| F01 | blocker | fixer | Makefile | Spec §10 race command failed; fix used an out-of-cell Makefile edit | fixed (Makefile reverted; GORACE set in the fake's ProcessSpec.Env; race run passed 3 of 3 with GORACE unset) |
| F02 | major | human | internal/sidecar/client.go:102 | `readerDone` channel is a second channel kind beyond ADR 0005's whitelist | open (needs a human to amend ADR 0005 or choose another design; fixer did not record the D?? decision or correct the built doc, see Verdict) |
| F03 | minor | fixer | internal/config/sidecar_config.go:27 | os.Getwd error ignored, relative Home | fixed (typed ErrSidecarHomeUnknown plus seam test) |
| F04 | nit | fixer | internal/sidecar/client.go:433 | empty error branch in closeStdin/sendShutdown | fixed |
| F05 | nit | fixer | internal/sidecar/framing.go:25 | literal "params" instead of paramsFieldName | fixed |
| F06 | nit | human | docs/architecture/polyglot-sidecars.md:35 | table lacks protocol_version and working_directory | open (outside Owns cell; cross-spec note for the docs owner) |

## Checks

| Check | Result |
|---|---|
| fmt_check | passed |
| vet | passed |
| build | passed |
| test | passed |
| test_e2e | passed |
| cover | passed (total 87.2%, minimum 60%) |
| lint | not run (golangci-lint not installed) |
| extra: `go test -race -count=1 ./internal/sidecar/... ./internal/config/...` (GORACE unset) | passed |
| extra: typescript-sidecar, python-sidecar, typescript-runtime suites | not run (no tests present) |

`make verify` exited 0.

## Verdict

not ready. F02 is a major that is still open: it is an architecture decision (ADR 0005 whitelist) that needs a human, and the fixer did not dispute it with spec text. All mandatory checks passed. F06 is a nit for another owner.
