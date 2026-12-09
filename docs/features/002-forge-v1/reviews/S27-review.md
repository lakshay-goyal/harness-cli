# S27 review (ts-runtime-effects), round 1

## Findings

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | minor | fixer | runtime/ledger.ts:149 | appendJsonLine could throw a raw fs error (close or cut-back) instead of RuntimeFileError write_failed | fixed (close inside try, non-throwing helpers, test T85) |
| F02 | minor | fixer | runtime/connector_client.ts:382 | MCP client checked only the prototype, so BigInt or circular input reached callTool | fixed (isJsonValue check, T27 extended) |
| F03 | minor | human | runtime/connector_client.ts:364 | Live MCP calls do not send the idempotency key | fixed by recorded decision (v1 sends no key per R28/T24; doc comment added). Follow-up for S34 author or closeout if a key should be sent |
| F04 | nit | fixer | runtime/ledger.ts:370 | appendLedger input errors are bare TypeError | fixed by recorded decision (programming errors by design; doc comment) |
| F05 | nit | fixer | runtime/idempotency_store.ts:192 | performOnce bypassed begin() | fixed |
| F06 | nit | fixer | runtime/idempotency_store.ts:220 | releaseAfterRefusal swallowed the write error | fixed (non-enumerable releaseWriteError, T71) |
| F07 | nit | fixer | runtime/tracing.ts:146 | finishSpan stored error_code for any status | fixed (T81 extended) |

Open: 0 blockers, 0 majors, 0 minors, 0 nits.

## Checks

Run by the lead in the worktree (`make verify` with the pyvenv on PATH, exit 0):

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 89.8%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: passed (typescript-runtime node --test 292/292; typescript-sidecar passed; python-sidecar 227 passed, 1 skipped)

## Verdict

ready: 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed. Lint not run.
