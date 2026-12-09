# S16 review (agent-sidecar-python)

## Findings

| ID | Severity | Summary | Status (round 1) |
|---|---|---|---|
| F01 | blocker | run_agent can raise CancelledError while sending the upstream error event | fixed (agent_runner.py; regression test added) |
| F02 | major | SDK bridge (sdk_loader.py) mostly untested | fixed (stub-SDK tests; coverage 27% to 81% without SDK) |
| F03 | minor | Reader stays blocked after a run-task stdout write fails | fixed (on_stop callback; test fails without it) |
| F04 | minor | Malformed response from Forge was answered with -32600 | fixed (never answered; gate ask denied at once) |
| F05 | minor | Task capability crash branch (-32603) untested | fixed (test added) |
| F06 | nit | Two error messages not in spec 4.10 and not recorded | fixed (documented, decisions returned) |
| F07 | nit | Test functions over 40 lines | fixed (helpers extracted) |

Open: 0 blockers, 0 majors.

## Checks

- fmt_check: passed
- vet: passed
- build: passed
- test: passed (Go unit tests, plus race run in make verify)
- test_e2e: passed
- cover: passed (total 88.7%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: Python sidecar suite 227 passed, 1 skipped (T13, needs claude-agent-sdk) in a scratch venv with pytest; `make test-sidecars` itself prints NOT RUN because host python3 has no pytest. TypeScript sidecar and runtime suites: not run (none in scope).

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed.
