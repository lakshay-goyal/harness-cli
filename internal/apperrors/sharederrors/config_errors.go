package sharederrors

import "fmt"

// ErrSavingConfig wraps a failure while writing .forge/config.json.
type ErrSavingConfig struct {
	Err error
}

// NewErrSavingConfig creates an ErrSavingConfig.
func NewErrSavingConfig(err error) error {
	return &ErrSavingConfig{Err: err}
}

func (e *ErrSavingConfig) Error() string {
	return fmt.Sprintf("could not save the project config (.forge/config.json): %v", e.Err)
}

func (e *ErrSavingConfig) Unwrap() error     { return e.Err }
func (e *ErrSavingConfig) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrSavingConfig) ErrorCode() string { return "config_save_failed" }

// ErrLoadingConfig wraps a failure while reading .forge/config.json.
type ErrLoadingConfig struct {
	Location string
	Err      error
}

// NewErrLoadingConfig creates an ErrLoadingConfig.
func NewErrLoadingConfig(location string, err error) error {
	return &ErrLoadingConfig{Location: location, Err: err}
}

func (e *ErrLoadingConfig) Error() string {
	return fmt.Sprintf("could not read the project config (%s): %v", e.Location, e.Err)
}

func (e *ErrLoadingConfig) Unwrap() error     { return e.Err }
func (e *ErrLoadingConfig) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrLoadingConfig) ErrorCode() string { return "config_load_failed" }
