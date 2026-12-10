---
paths:
  - "internal/apperrors/**"
  - "internal/requests/**"
  - "internal/validators/**"
  - "internal/services/**"
---

# Errors and validation rules

- Shape rules (required, length, format) go in `requests/*_request.go` → `Validate()`.
- Business rules go in `services/<domain>_service_guards.go` as `guardXxx() error`.
- One error file per domain: `apperrors/<phase>errors/<domain>_errors.go`. One struct per failure, plus a `NewErrXxx` constructor.
- Every error implements `Error()`, `ExitCode()` and `ErrorCode()`. Wrapping errors also implement `Unwrap()`.
- Don't use `fmt.Errorf` for domain failures. Don't add a central switch over error types.
- On a failure, a service logs (`logger.Error`) **and** returns the typed error.
- A new exit code goes into `apperrors/sharederrors/exit_codes.go` and into the table in `docs/architecture/errors-and-validation.md`.
