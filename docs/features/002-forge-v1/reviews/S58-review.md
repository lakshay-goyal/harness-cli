# S58 agent-sdk-target review

## Findings

| ID | Severity | Owner | File | Summary | Status (round 1) |
|---|---|---|---|---|---|
| F01 | blocker | fixer | assets/agentsdk/project/src/main.ts:45 | `--eval-case` mode failed with usage message | fixed (real-node test added) |
| F02 | blocker | fixer | tool_guard.test.ts:149 | T46 fixture lacked Edit; make verify red | fixed (decision recorded) |
| F03 | major | fixer | eval_mode.ts:44 | Fixture MCP script path relative to SDK cwd | fixed (absolute path; decision) |
| F04 | major | fixer | agent_sdk_target_node_test.go | No real-node test for eval-case mode | fixed |
| F05 | minor | human | 08-workflow.md:85 | Four files outside S58 Owns cell | fixed (files named; Owns widening is a planning task, recorded as decision) |
| F06 | minor | fixer | agent_sdk_eval_runner.go:266 | WalkDir use undocumented | fixed (comment + decision) |
| F07 | minor | fixer | agent_sdk_eval_runner.go:141 | Missing one-source-per-path guard | fixed |
| F08 | minor | fixer | agent_sdk_eval_runner.go:259 | Error causes hidden/misleading | fixed |
| F09 | minor | fixer | agent_sdk_eval_runner.go:253 | Event schema_version/data not checked | fixed |
| F10 | minor | fixer | agent_sdk_eval_runner.go:160 | Untested error paths and codes | fixed |
| F11 | minor | fixer | agent_sdk_target.go:329 | writeAgentSDKOutputs signature differs from spec 4.1 | fixed (settled by recorded decision; no code change) |
| F12 | minor | fixer | agent_sdk_target.go:262 | Missing template folder compiled to zero files | fixed |
| F13 | nit | fixer | agent_sdk_target.go:143 | findAgentRoot called twice | fixed (comment) |
| F14 | nit | fixer | agent_sdk_eval_runner_guards.go:48 | HasPrefix "/" instead of filepath.IsAbs | fixed |

Open blockers: 0. Open majors: 0.

## Checks

From the lead's own run of `make verify` in the worktree:

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 91.9%, minimum 60%)
- lint: NOT RUN (golangci-lint is not installed)
- extra: typescript-runtime suite passed (647 tests, 0 failed); python sidecar suite ran inside make verify and passed

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run.
