package sharederrors

import (
	"fmt"
	"strings"
)

// knownProfileNamesText lists the seven agent profile names, sorted, for the not-found message.
const knownProfileNamesText = "architect, builder, interviewer, judge, researcher, spec_reviewer, verifier"

// problemSeparator joins the problems of an invalid profile into one message.
const problemSeparator = "; "

// ErrProfileNotFound means an agent profile was asked for that is not one of the seven.
type ErrProfileNotFound struct {
	Name string
}

// NewErrProfileNotFound creates an ErrProfileNotFound.
func NewErrProfileNotFound(name string) error {
	return &ErrProfileNotFound{Name: name}
}

func (e *ErrProfileNotFound) Error() string {
	return fmt.Sprintf("no agent profile named %q (known: %s)", e.Name, knownProfileNamesText)
}

func (e *ErrProfileNotFound) ExitCode() int     { return ExitCodeNotFound }
func (e *ErrProfileNotFound) ErrorCode() string { return "profile_not_found" }

// ErrInvalidProfile means a profile file exists but breaks one or more profile rules.
type ErrInvalidProfile struct {
	Name     string
	Source   string
	Problems []string
}

// NewErrInvalidProfile creates an ErrInvalidProfile.
func NewErrInvalidProfile(name string, source string, problems []string) error {
	return &ErrInvalidProfile{Name: name, Source: source, Problems: problems}
}

func (e *ErrInvalidProfile) Error() string {
	return fmt.Sprintf("agent profile %q in %s is invalid: %s", e.Name, e.Source, strings.Join(e.Problems, problemSeparator))
}

func (e *ErrInvalidProfile) ExitCode() int     { return ExitCodeInvalidInput }
func (e *ErrInvalidProfile) ErrorCode() string { return "invalid_profile" }

// ErrLoadingProfile wraps a lower-level failure while reading an agent profile.
type ErrLoadingProfile struct {
	Name  string
	Cause error
}

// NewErrLoadingProfile creates an ErrLoadingProfile.
func NewErrLoadingProfile(name string, cause error) error {
	return &ErrLoadingProfile{Name: name, Cause: cause}
}

func (e *ErrLoadingProfile) Error() string {
	return fmt.Sprintf("could not load agent profile %q: %v", e.Name, e.Cause)
}

func (e *ErrLoadingProfile) Unwrap() error     { return e.Cause }
func (e *ErrLoadingProfile) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrLoadingProfile) ErrorCode() string { return "loading_profile" }

// ErrLoadingSystemPrompt wraps a failure while reading a profile's system prompt, or a blank prompt.
type ErrLoadingSystemPrompt struct {
	ProfileName string
	FileName    string
	Cause       error
}

// NewErrLoadingSystemPrompt creates an ErrLoadingSystemPrompt.
func NewErrLoadingSystemPrompt(profileName string, fileName string, cause error) error {
	return &ErrLoadingSystemPrompt{ProfileName: profileName, FileName: fileName, Cause: cause}
}

func (e *ErrLoadingSystemPrompt) Error() string {
	return fmt.Sprintf("could not load system prompt %s for profile %q: %v", e.FileName, e.ProfileName, e.Cause)
}

func (e *ErrLoadingSystemPrompt) Unwrap() error     { return e.Cause }
func (e *ErrLoadingSystemPrompt) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrLoadingSystemPrompt) ErrorCode() string { return "loading_system_prompt" }

// ErrLoadingToolCatalog wraps a failure while reading the tool catalog, or an invalid catalog.
type ErrLoadingToolCatalog struct {
	Cause error
}

// NewErrLoadingToolCatalog creates an ErrLoadingToolCatalog.
func NewErrLoadingToolCatalog(cause error) error {
	return &ErrLoadingToolCatalog{Cause: cause}
}

func (e *ErrLoadingToolCatalog) Error() string {
	return fmt.Sprintf("could not load the tool catalog: %v", e.Cause)
}

func (e *ErrLoadingToolCatalog) Unwrap() error     { return e.Cause }
func (e *ErrLoadingToolCatalog) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrLoadingToolCatalog) ErrorCode() string { return "loading_tool_catalog" }
