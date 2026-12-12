package builderrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrWritingSecretEnvFiles wraps a failure while writing .env, .env.example or the .gitignore line for .env.
type ErrWritingSecretEnvFiles struct {
	Err error
}

// NewErrWritingSecretEnvFiles creates an ErrWritingSecretEnvFiles.
func NewErrWritingSecretEnvFiles(err error) error {
	return &ErrWritingSecretEnvFiles{Err: err}
}

func (e *ErrWritingSecretEnvFiles) Error() string {
	return fmt.Sprintf("could not write the secret files .env and .env.example: %v", e.Err)
}

func (e *ErrWritingSecretEnvFiles) Unwrap() error     { return e.Err }
func (e *ErrWritingSecretEnvFiles) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrWritingSecretEnvFiles) ErrorCode() string { return "secret_env_files_write_failed" }

// ErrReadingSecretEnvFile wraps a failure while reading the project's .env. The message never holds a value.
type ErrReadingSecretEnvFile struct {
	Err error
}

// NewErrReadingSecretEnvFile creates an ErrReadingSecretEnvFile.
func NewErrReadingSecretEnvFile(err error) error {
	return &ErrReadingSecretEnvFile{Err: err}
}

func (e *ErrReadingSecretEnvFile) Error() string {
	return fmt.Sprintf("could not read the secret file .env: %v", e.Err)
}

func (e *ErrReadingSecretEnvFile) Unwrap() error     { return e.Err }
func (e *ErrReadingSecretEnvFile) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrReadingSecretEnvFile) ErrorCode() string { return "secret_env_file_read_failed" }

// ErrInvalidSecretName means an entry of the spec's secrets is not an environment variable name. The message gives
// the entry's position only, never its text: a wrong entry may be a pasted secret value.
type ErrInvalidSecretName struct {
	Position int // 1-based
}

// NewErrInvalidSecretName creates an ErrInvalidSecretName.
func NewErrInvalidSecretName(position int) error {
	return &ErrInvalidSecretName{Position: position}
}

func (e *ErrInvalidSecretName) Error() string {
	return fmt.Sprintf("secrets entry %d of spec.yaml is not an environment variable name (letters, digits and _, "+
		"not starting with a digit); list secret names there, never values", e.Position)
}

func (e *ErrInvalidSecretName) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrInvalidSecretName) ErrorCode() string { return "invalid_secret_name" }
