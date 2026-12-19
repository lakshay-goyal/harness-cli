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
| 1 | `ExitCodeInternalError` | bug, disk failure | `ErrSavingProject`, `ErrWritingForgeIndex`, `ErrLockingProject`, `ErrSavingFrameworkCheck` |
| 2 | `ExitCodeInvalidInput` | bad input shape | `ErrInvalidInput`, `ErrOpenRouterKeyRejected`, `ErrUnknownFramework`, `ErrFrameworkIsFixed` |
| 3 | `ExitCodeNotFound` | missing project/artifact | `ErrProjectNotFound`, `ErrIntentNotFound` |
| 4 | `ExitCodeConflict` | already exists / already decided / already running / another process holds the project | `ErrProjectAlreadyInitialized`, `ErrPythonInstallRunning`, `ErrProjectBusy` |
| 5 | `ExitCodeGateNotPassed` | phase order or a required gate is not approved yet | `ErrGateNotApproved`, `ErrPhaseOutOfOrder` |
| 6 | `ExitCodeCheckFailed` | a check ran and failed (lint, verify, monitor, A/B ship rule) | `ErrLintFailed`, `ErrVerificationFailed`, `ErrFrameworkMismatch`, `ErrDeployedFrameworkMismatch`, `ErrSignedTargetMissing`, `ErrSpecTargetMismatch`, `ErrResearchForOtherFramework`, `ErrFrameworkEvidenceMismatch`, `ErrFrameworkNotProven`, `ErrDesignWithoutAIStep` |
| 7 | `ExitCodeBlocked` | work stopped and needs a human (fix budget spent, rejected must gap, no OpenRouter key saved, a product built but not run because nobody allowed its packages) | `ErrFixBudgetExhausted`, `ErrMustGapRejected`, `ErrNotLoggedIn`, `ErrBuiltNotRun`, `ErrPythonEnvironmentIsLink` |
| 8 | `ExitCodePolicyRefused` | the use policy refuses the request (§14) | `ErrRequestRefused` |
| 9 | `ExitCodeDependencyUnavailable` | a needed tool is missing or broken (node, git, a Python that fits the framework, sidecar, codex, crontab, OpenRouter unreachable, setup incomplete, helper repair failed) | `ErrGitCommandFailed`, `ErrSidecarUnavailable`, `ErrNodeNotInstalled`, `ErrOpenRouterUnreachable`, `ErrFrameworkRuntimeMissing`, `ErrPythonEnvironmentFailed`, `ErrSetupIncomplete`, `ErrHelperRepairFailed` |
| 10 | `ExitCodeCancelled` | the user or a budget aborted the run | `ErrProjectInitCancelled`, `ErrPipelineCancelled`, `ErrVerificationCancelled` |

Codes 0–10 were all added in wave 0 of 002 (ADR 0006). A spec that needs a new code records an open question.

## Rules

- Services return typed errors, never raw `os`, `json` or storage errors.
- On a failure path a service **logs and returns**. Logging never replaces returning.
- Repositories return raw errors. They never log and never decide.
- No `fmt.Errorf` for domain failures. Add a type to `<domain>_errors.go`.
- Never swallow an error (`_ = doThing()`), except in tests that are setting up state.
