package sharederrors

// ExitCoder is implemented by errors that know which process exit code to use.
type ExitCoder interface {
	ExitCode() int
}

// ErrorCoder is implemented by errors that have a short machine-readable code,
// for example "project_not_found". Useful for JSON output and tests.
type ErrorCoder interface {
	ErrorCode() string
}
