# S72 headless-exec review

## Findings

Round 1. All 8 findings had owner "fixer"; the fixer commit is 2ea4921.

| ID | Severity | Where | Summary | Status |
|---|---|---|---|---|
| F01 | major | internal/services/exec_service.go:190 | No test checked that answer-file and defaults-only prompter events reach the event log | fixed (TestExecSendsPrompterEventsToTheEventLog) |
| F02 | major | internal/services/exec_service.go:131 | finishWithoutPipeline returned typed I/O errors without logging them | fixed (Logger.Error added; T13 checks the log) |
| F03 | minor | internal/services/exec_service.go:171 | A sink failure aborted persona runs, unlike the other modes | fixed (execBestEffortEventSink; new persona stdout test) |
| F04 | minor | internal/services/exec_service.go:212 | Logging of prompter-event failures was untested | fixed (TestExecWhenTheEventLogFailsLogsAndKeepsRunning) |
| F05 | minor | internal/services/exec_service.go:446 | The success path of OpenAnswerFile was untested | fixed (TestExecInputOpenerOpensAValidAnswerFile) |
| F06 | minor | internal/cli/exec_command.go:71 | An unknown flag mapping to exit 2 was untested | fixed ("unknown flag" case added) |
| F07 | nit | internal/services/exec_service.go:350 | The returned ExecResult disagreed with the returned output-failure error | fixed (withExecError on the final error) |
| F08 | nit | internal/adapters/jsonl_event_sink.go:88 | An unencodable event was reported as a redaction failure | fixed (doc comment; decision recorded) |

Open blockers: 0. Open majors: 0.

## Checks

From my own `make verify` run (exit 0). Log: /private/tmp/claude-501/-Users-lakshay-Desktop-harness-cli/07186217-4367-4a2d-83d6-458095e480d7/scratchpad/verify-s72-r1.log

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 92.3%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: passed (typescript-sidecar, python-sidecar with 243 passed and 1 skipped, typescript-runtime)

## Verdict

ready. 0 blockers and 0 majors are open, and fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run.
