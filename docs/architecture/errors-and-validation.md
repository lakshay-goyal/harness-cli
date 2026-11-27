# Errors and validation

## Validation has two homes

| Kind | Example | Home | Returns |
|---|---|---|---|
| **Shape** (structural) | name is required, at most 60 characters, lowercase | `internal/requests/*_request.go` → `Validate()`, built from `internal/validators/` | `ErrInvalidInput` |
| **Business** | a project must not exist yet | `internal/services/<domain>_service_guards.go` → `guardXxx()` | a domain error, e.g. `ErrProjectAlreadyInitialized` |

The command calls `request.Validate()` **before** calling the service. The service runs its guards
first, then the happy path. Neither kind of check is mixed into the main logic.

## Errors are typed, one file per domain

```go
// internal/apperrors/project_errors.go
type ErrProjectNotFound struct{ Directory string }
func NewErrProjectNotFound(directory string) error { return &ErrProjectNotFound{Directory: directory} }
func (e *ErrProjectNotFound) Error() string     { return "no forge project found in " + e.Directory }
func (e *ErrProjectNotFound) ExitCode() int     { return ExitCodeNotFound }
func (e *ErrProjectNotFound) ErrorCode() string { return "project_not_found" }
```

- Errors that wrap a cause implement `Unwrap()`, so `errors.Is` and `errors.As` still work.
- Every error knows its own exit code. `apperrors.ExitCodeFor(err)` asks it, so there is no central switch.
- `cli.Execute` is **the only place** that prints errors.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | success |
| 1 | internal error (bug, disk failure …) |
| 2 | invalid input |
| 3 | not found |
| 4 | conflict (already exists) |

When a PRD feature needs a new code, add it to `exit_codes.go` and to this table in the same change.

## Rules

- Services return typed errors, never raw `os`, `json` or storage errors.
- On a failure path a service **logs and returns**. Logging never replaces returning.
- Repositories return raw errors. They never log and never decide.
- No `fmt.Errorf` for domain failures. Add a type to `<domain>_errors.go`.
- Never swallow an error (`_ = doThing()`), except in tests that are setting up state.
