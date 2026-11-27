// Package apperrors holds every typed error Forge can return.
//
// Rules (see docs/architecture/errors.md):
//   - one file per domain: project_errors.go, validation_errors.go, ...
//   - one struct per failure, each with a NewErr... constructor
//   - each error knows its own exit code, so there is no giant switch anywhere
package apperrors

// ExitCoder is implemented by errors that know which process exit code to use.
type ExitCoder interface {
	ExitCode() int
}

// ErrorCoder is implemented by errors that have a short machine-readable code,
// for example "project_not_found". Useful for JSON output and tests.
type ErrorCoder interface {
	ErrorCode() string
}
