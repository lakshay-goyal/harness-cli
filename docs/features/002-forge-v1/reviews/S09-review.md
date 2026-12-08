# S09 review (sidecar-protocol-go-client)

## Findings

| ID | Severity | Owner | File | Summary | Status (round 1) | Status (round 2) | Status (round 3) |
|---|---|---|---|---|---|---|---|
| F01 | blocker | fixer | Makefile | Spec §10 race command failed; fix used an out-of-cell Makefile edit | fixed (Makefile reverted; GORACE set in the fake's ProcessSpec.Env; race run passed 3 of 3 with GORACE unset) | fixed | fixed |
| F02 | major | human | internal/sidecar/client.go:102 | `readerDone` channel is a second channel kind beyond ADR 0005's whitelist | open (needs a human to amend ADR 0005 or choose another design; fixer did not record the D?? decision or correct the built doc, see Verdict) | open (D?? recorded by fixer; ADR 0005 still not amended; human decision needed) | open (ADR 0005 unchanged; human must amend it, outside Owns cell) |
| F03 | minor | fixer | internal/config/sidecar_config.go:27 | os.Getwd error ignored, relative Home | fixed (typed ErrSidecarHomeUnknown plus seam test) | fixed | fixed |
| F04 | nit | fixer | internal/sidecar/client.go:433 | empty error branch in closeStdin/sendShutdown | fixed | fixed | fixed |
| F05 | nit | fixer | internal/sidecar/framing.go:25 | literal "params" instead of paramsFieldName | fixed | fixed | fixed |
| F06 | nit | human | docs/architecture/polyglot-sidecars.md:35 | table lacks protocol_version and working_directory | open (outside Owns cell; cross-spec note for the docs owner) | open (outside Owns cell; cross-spec note below) | open (outside Owns cell; docs owner) |
| F07 | minor | fixer | built/S09-sidecar-protocol-go-client.md:35 | built doc wrongly said ADR 0005 covers readerDone; stale cover 87.4% | new | fixed (doc corrected, cover 87.2%) | fixed |
| F08 | nit | fixer | built/S09-sidecar-protocol-go-client.md:36 | built doc said 'decision D??' placeholder | - | - | fixed (described in words) |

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

not ready. F02 (major) is still open: the extra `readerDone` channel goes beyond ADR 0005's whitelist, and only a human can amend docs/decisions/0005 (outside the Owns cell) or pick another design. It is not disputed with spec text. All mandatory checks passed in the round 3 run (make verify exit 0; lint not run). F06 is a nit for the docs/architecture owner: polyglot-sidecars.md lines 35 and 37 should show hello params {forge_version, protocol_version} and agent.fork params {session_id, working_directory?}.
