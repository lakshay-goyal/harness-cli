package sharederrors

import "fmt"

// loginHint tells the user how to get past every "no key" error.
const loginHint = "run `forge login` to save your OpenRouter API key"

// ErrNotLoggedIn means a model call is needed but no OpenRouter key is saved in the project.
type ErrNotLoggedIn struct {
	Directory string
}

// NewErrNotLoggedIn creates an ErrNotLoggedIn.
func NewErrNotLoggedIn(directory string) error {
	return &ErrNotLoggedIn{Directory: directory}
}

func (e *ErrNotLoggedIn) Error() string {
	return fmt.Sprintf("no OpenRouter API key is saved in %s: %s", e.Directory, loginHint)
}

func (e *ErrNotLoggedIn) ExitCode() int     { return ExitCodeBlocked }
func (e *ErrNotLoggedIn) ErrorCode() string { return "not_logged_in" }

// ErrOpenRouterKeyRejected means OpenRouter said the key is not valid. The key itself is never in the message.
type ErrOpenRouterKeyRejected struct {
	StatusCode int
}

// NewErrOpenRouterKeyRejected creates an ErrOpenRouterKeyRejected.
func NewErrOpenRouterKeyRejected(statusCode int) error {
	return &ErrOpenRouterKeyRejected{StatusCode: statusCode}
}

func (e *ErrOpenRouterKeyRejected) Error() string {
	return fmt.Sprintf("OpenRouter rejected the API key (HTTP %d); check it at https://openrouter.ai/settings/keys", e.StatusCode)
}

func (e *ErrOpenRouterKeyRejected) ExitCode() int     { return ExitCodeInvalidInput }
func (e *ErrOpenRouterKeyRejected) ErrorCode() string { return "openrouter_key_rejected" }

// ErrOpenRouterUnreachable means the key could not be checked: no network, a timeout or an unexpected answer.
type ErrOpenRouterUnreachable struct {
	Err error
}

// NewErrOpenRouterUnreachable creates an ErrOpenRouterUnreachable.
func NewErrOpenRouterUnreachable(err error) error {
	return &ErrOpenRouterUnreachable{Err: err}
}

func (e *ErrOpenRouterUnreachable) Error() string {
	return fmt.Sprintf("could not check the key with OpenRouter, nothing was saved: %v", e.Err)
}

func (e *ErrOpenRouterUnreachable) Unwrap() error     { return e.Err }
func (e *ErrOpenRouterUnreachable) ExitCode() int     { return ExitCodeDependencyUnavailable }
func (e *ErrOpenRouterUnreachable) ErrorCode() string { return "openrouter_unreachable" }

// ErrSavingCredentials wraps a failure while writing .forge/credentials.json.
type ErrSavingCredentials struct {
	Err error
}

// NewErrSavingCredentials creates an ErrSavingCredentials.
func NewErrSavingCredentials(err error) error {
	return &ErrSavingCredentials{Err: err}
}

func (e *ErrSavingCredentials) Error() string {
	return fmt.Sprintf("could not save the OpenRouter API key: %v", e.Err)
}

func (e *ErrSavingCredentials) Unwrap() error     { return e.Err }
func (e *ErrSavingCredentials) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrSavingCredentials) ErrorCode() string { return "credentials_save_failed" }

// ErrLoadingCredentials wraps a failure while reading .forge/credentials.json (unreadable or not valid JSON).
type ErrLoadingCredentials struct {
	Err error
}

// NewErrLoadingCredentials creates an ErrLoadingCredentials.
func NewErrLoadingCredentials(err error) error {
	return &ErrLoadingCredentials{Err: err}
}

func (e *ErrLoadingCredentials) Error() string {
	return fmt.Sprintf("could not read the saved OpenRouter API key (run `forge login` again to fix it): %v", e.Err)
}

func (e *ErrLoadingCredentials) Unwrap() error     { return e.Err }
func (e *ErrLoadingCredentials) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrLoadingCredentials) ErrorCode() string { return "credentials_load_failed" }
