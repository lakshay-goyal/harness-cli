# Errors and validation

## Validation has two homes

| Kind | Example | Home | Returns |
|---|---|---|---|
| **Shape** (structural) | name is required, at most 60 characters, lowercase | `internal/requests/*_request.go` → `Validate()`, built from `internal/validators/` | `ErrInvalidInput` |
| **Business** | a project must not exist yet | `internal/services/<phase>/<domain>_service_guards.go` → `guardXxx()` | a domain error, e.g. `ErrProjectAlreadyInitialized` |

The command calls `request.Validate()` **before** calling the service. The service runs its guards
first, then the happy path. Neither kind of check is mixed into the main logic.

## Errors are typed, one file per domain

```go
// internal/apperrors/sharederrors/project_errors.go
type ErrProjectNotFound struct{ Directory string }
func NewErrProjectNotFound(directory string) error { return &ErrProjectNotFound{Directory: directory} }
func (e *ErrProjectNotFound) Error() string     { return "no forge project found in " + e.Directory }
func (e *ErrProjectNotFound) ExitCode() int     { return ExitCodeNotFound }
func (e *ErrProjectNotFound) ErrorCode() string { return "project_not_found" }
```

- Errors that wrap a cause implement `Unwrap()`, so `errors.Is` and `errors.As` still work.
- An error whose field is named `ExitCode` cannot also have the method `ExitCode()`. It unwraps to a small type that carries the code instead (`ErrGitCommandFailed`, `ErrCompileCheckFailed`).
- Every error knows its own exit code. `sharederrors.ExitCodeFor(err)` asks it, so there is no central switch.
- `cli.Execute` is **the only place** that prints errors.

## Exit codes

| Code | Constant | Meaning | Example error |
|---|---|---|---|
| 0 | `ExitCodeSuccess` | success | — |
| 1 | `ExitCodeInternalError` | bug, disk failure | `ErrSavingProject`, `ErrWritingForgeIndex`, `ErrLockingProject`, `ErrLoadingChat`, `ErrSavingFrameworkCheck` |
| 2 | `ExitCodeInvalidInput` | bad input shape | `ErrInvalidInput`, `ErrOpenRouterKeyRejected`, `ErrUnknownFramework`, `ErrFrameworkIsFixed` |
| 3 | `ExitCodeNotFound` | missing project/artifact | `ErrProjectNotFound`, `ErrIntentNotFound`, `ErrNoSavedChat` |
| 4 | `ExitCodeConflict` | already exists / already decided / already running / another process holds the project or the chat | `ErrProjectAlreadyInitialized`, `ErrPythonInstallRunning`, `ErrProjectBusy`, `ErrProjectInUse`, `ErrChatInUse` |
| 5 | `ExitCodeGateNotPassed` | phase order or a required gate is not approved yet | `ErrGateNotApproved`, `ErrPhaseOutOfOrder` |
| 6 | `ExitCodeCheckFailed` | a check ran and failed (lint, verify, monitor, A/B ship rule) | `ErrLintFailed`, `ErrVerificationFailed`, `ErrFrameworkMismatch`, `ErrDeployedFrameworkMismatch`, `ErrSignedTargetMissing`, `ErrSpecTargetMismatch`, `ErrResearchForOtherFramework`, `ErrFrameworkEvidenceMismatch`, `ErrFrameworkNotProven`, `ErrDesignWithoutAIStep` |
| 7 | `ExitCodeBlocked` | work stopped and needs a human (fix budget spent, rejected must gap, no OpenRouter key saved, a product built but not run because nobody allowed its packages, a question of `forge -p` that nobody answered) | `ErrFixBudgetExhausted`, `ErrQuestionNotAnswered`, `ErrMustGapRejected`, `ErrNotLoggedIn`, `ErrBuiltNotRun`, `ErrPythonEnvironmentIsLink` |
| 8 | `ExitCodePolicyRefused` | the use policy refuses the request (§14) | `ErrRequestRefused` |
| 9 | `ExitCodeDependencyUnavailable` | a needed tool is missing or broken (node, git, a Python that fits the framework, sidecar, codex, crontab, OpenRouter unreachable, setup incomplete, helper repair failed) | `ErrGitCommandFailed`, `ErrSidecarUnavailable`, `ErrNodeNotInstalled`, `ErrOpenRouterUnreachable`, `ErrFrameworkRuntimeMissing`, `ErrPythonEnvironmentFailed`, `ErrSetupIncomplete`, `ErrHelperRepairFailed` |
| 10 | `ExitCodeCancelled` | the user or a budget aborted the run | `ErrProjectInitCancelled`, `ErrPipelineCancelled`, `ErrVerificationCancelled`, `ErrPromptCancelled` |

Codes 0–10 were all added in wave 0 of 002 (ADR 0006). A spec that needs a new code records an open question.

### The exit code of `forge -p`

The model gets a failed tool as text, so a turn can end well although the work did not. `forge -p` therefore looks at
its own turn, in this order:

1. **The turn failed** (model call, setup check …): the exit code of that error. After Ctrl-C or SIGTERM it is always 10,
   also when a question was waiting.
2. **A question got no usable answer** (stdin ended, or the answer file has no entry or a wrong one, or it has no entry for
   a yes/no question that takes no by default although the work needs a yes, such as the signature, `ErrYesMissing`): 7,
   `ErrQuestionNotAnswered`. Before feature 013 this was 0. The cause inside it, `ErrPromptInputClosed`, still has 10 for
   the internal commands; in `forge -p` the answer is 7, because a person is needed and nobody cancelled.
   The question is not open any more when the same one is answered later in the turn. An offer that Forge recommends to
   refuse (more thinking or a stronger model after two failed repairs) counts only when no stage works after it.
3. **The last call of a stage tool failed, or ended blocked:** the exit code of that tool's error, and 7 for a blocked
   verify (`ErrStageNotFinished`). A later success of the same stage clears it. With several open stages the first one
   counts.
4. Otherwise 0.

One case is outside these rules: when the turn is a success and only closing the AI helper process fails, the process exits
1 after the JSON of `--json` already said 0.

Failed reads, searches and shows do not count, and neither does a phase that was already blocked before this turn. The
chat screen does not use these rules. The tools of each stage are in `agent.StageOfTool`.

### When a failed chat call is made again

A chat call that fails for a moment (`isTransientModelError`) is made again after 1, 3 and 10 seconds, or after a longer
`Retry-After` of up to 60 seconds. What already arrived decides whether that is allowed:

| What arrived before the failure | What Forge does |
|---|---|
| nothing | asks again |
| only reasoning | says "The connection to the model was lost while it was thinking. Forge asks again in 1 s.", then asks again |
| answer text, or a piece of a tool call | ends the turn with the error |

Nobody watches a helper call, such as a summary, so it is made again in all three cases. The reasoning of a lost try stays
readable on the screen, but it never joins the conversation. The usage of every try counts. When a
reply began (reasoning is enough) and broke before OpenRouter named its cost, the session's cost is unknown. A refused try,
such as a 503, costs nothing.
Esc or Ctrl-C during the wait ends the turn at once. The code is `callChatWithRetries` in the agent service.

## Rules

- Services return typed errors, never raw `os`, `json` or storage errors.
- On a failure path a service **logs and returns**. Logging never replaces returning.
- Repositories return raw errors. They never log and never decide.
- No `fmt.Errorf` for domain failures. Add a type to `<domain>_errors.go`.
- Never swallow an error (`_ = doThing()`), except in tests that are setting up state.
