# S26 review (ts-runtime-core)

## Findings

Round 1 (reviewer), fixed by the fixer in commit f89a284.

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | blocker | fixer | runtime/cron.test.ts | T46 expected 525600; R11 and Go give 525540 | fixed (test now 525540, UTC 525600 added; decision recorded) |
| F02 | major | fixer | runtime/llm_client.test.ts | T40 import scan crossed lines; exports hidden in trailing lists | fixed (3-pattern scan, inline exports, self-check) |
| F03 | major | fixer | runtime/cron.ts | White space rules differ from Go (U+FEFF, U+0085) | fixed (isGoSpace, inputs added to T45) |
| F04 | minor | fixer | runtime/clock.ts | sleep above 2^31-1 ms fires after 1 ms | fixed (chained timers, stubbed test) |
| F05 | minor | fixer | built/S26-ts-runtime-core.md | Results and Dispute sections stale | fixed |
| F06 | nit | fixer | runtime/retry.ts | Unreachable throw with misleading error type | fixed |
| F07 | nit | fixer | runtime/cron.ts | formatInTimeZone skipped checkTimeZone | fixed |
| F08 | nit | fixer | runtime/clock.ts | Missing doc comments on VirtualClock methods | fixed |

Open: none. Disputed: none.

## Checks

From my own `make verify` run (exit 0), with the Python venv on PATH:

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 89.8%, minimum 60%)
- lint: NOT RUN (golangci-lint is not installed)
- extra: typescript-runtime passed (129 of 129), typescript-sidecar passed, python-sidecar passed (227 passed, 1 skipped)

## Verdict

ready. 0 blockers and 0 majors are open, and fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run.
