package agenterrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// Reasons memory cannot be used.
const (
	// GlobalMemoryUnknownHomeReason: Forge does not know the home folder, so there is no ~/.forge/memory.
	GlobalMemoryUnknownHomeReason = "the home folder is unknown (set FORGE_HOME); save it in project memory instead"
	// NoMemoryFolderReason: the agent was built without a memory folder.
	NoMemoryFolderReason = "this session has no memory folder"
)

// ErrMemoryUnavailable means a memory scope cannot be read or written; Reason says why.
type ErrMemoryUnavailable struct {
	Reason string
}

// NewErrMemoryUnavailable creates an ErrMemoryUnavailable.
func NewErrMemoryUnavailable(reason string) error {
	return &ErrMemoryUnavailable{Reason: reason}
}

func (e *ErrMemoryUnavailable) Error() string     { return "memory is not available: " + e.Reason }
func (e *ErrMemoryUnavailable) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrMemoryUnavailable) ErrorCode() string { return "agent_memory_unavailable" }

// ErrLoadingMemory wraps a failed read of a memory file.
type ErrLoadingMemory struct {
	Scope string
	Kind  string
	Err   error
}

// NewErrLoadingMemory creates an ErrLoadingMemory.
func NewErrLoadingMemory(scope string, kind string, err error) error {
	return &ErrLoadingMemory{Scope: scope, Kind: kind, Err: err}
}

func (e *ErrLoadingMemory) Error() string {
	return fmt.Sprintf("reading the %s %s memory failed: %v", e.Scope, e.Kind, e.Err)
}

func (e *ErrLoadingMemory) Unwrap() error     { return e.Err }
func (e *ErrLoadingMemory) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingMemory) ErrorCode() string { return "agent_memory_load_failed" }

// ErrSavingMemory wraps a failed write of a memory file.
type ErrSavingMemory struct {
	Scope string
	Kind  string
	Err   error
}

// NewErrSavingMemory creates an ErrSavingMemory.
func NewErrSavingMemory(scope string, kind string, err error) error {
	return &ErrSavingMemory{Scope: scope, Kind: kind, Err: err}
}

func (e *ErrSavingMemory) Error() string {
	return fmt.Sprintf("saving the %s %s memory failed: %v", e.Scope, e.Kind, e.Err)
}

func (e *ErrSavingMemory) Unwrap() error     { return e.Err }
func (e *ErrSavingMemory) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingMemory) ErrorCode() string { return "agent_memory_save_failed" }

// ErrMemoryHoldsSecret means the agent tried to save something that looks like a key, token or password.
type ErrMemoryHoldsSecret struct{}

// NewErrMemoryHoldsSecret creates an ErrMemoryHoldsSecret.
func NewErrMemoryHoldsSecret() error {
	return &ErrMemoryHoldsSecret{}
}

func (e *ErrMemoryHoldsSecret) Error() string {
	return "not saved: the memory looks like it holds a secret; never save keys, tokens or passwords (they belong in .env)"
}

func (e *ErrMemoryHoldsSecret) ExitCode() int     { return sharederrors.ExitCodePolicyRefused }
func (e *ErrMemoryHoldsSecret) ErrorCode() string { return "agent_memory_holds_secret" }

// ErrMemoryFull means a memory file already holds the most entries Forge loads into a session.
type ErrMemoryFull struct {
	Scope      string
	Kind       string
	MaxEntries int
}

// NewErrMemoryFull creates an ErrMemoryFull.
func NewErrMemoryFull(scope string, kind string, maxEntries int) error {
	return &ErrMemoryFull{Scope: scope, Kind: kind, MaxEntries: maxEntries}
}

func (e *ErrMemoryFull) Error() string {
	return fmt.Sprintf("not saved: the %s %s memory already holds %d entries; merge or forget old entries first", e.Scope, e.Kind, e.MaxEntries)
}

func (e *ErrMemoryFull) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrMemoryFull) ErrorCode() string { return "agent_memory_full" }

// ErrMemoryEntryNotFound means forget_memory named an entry that is not saved.
type ErrMemoryEntryNotFound struct {
	Scope string
	Kind  string
	Name  string
}

// NewErrMemoryEntryNotFound creates an ErrMemoryEntryNotFound.
func NewErrMemoryEntryNotFound(scope string, kind string, name string) error {
	return &ErrMemoryEntryNotFound{Scope: scope, Kind: kind, Name: name}
}

func (e *ErrMemoryEntryNotFound) Error() string {
	return fmt.Sprintf("there is no %s %s memory named %q", e.Scope, e.Kind, e.Name)
}

func (e *ErrMemoryEntryNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrMemoryEntryNotFound) ErrorCode() string { return "agent_memory_entry_not_found" }

// ErrReflectionFailed wraps a failed model call of the end-of-session reflection.
type ErrReflectionFailed struct {
	Err error
}

// NewErrReflectionFailed creates an ErrReflectionFailed.
func NewErrReflectionFailed(err error) error {
	return &ErrReflectionFailed{Err: err}
}

func (e *ErrReflectionFailed) Error() string {
	return fmt.Sprintf("memory was not updated: the reflection call failed: %v", e.Err)
}

func (e *ErrReflectionFailed) Unwrap() error     { return e.Err }
func (e *ErrReflectionFailed) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrReflectionFailed) ErrorCode() string { return "agent_reflection_failed" }

// ErrReflectionUnreadable means the reflection answered with something that is not the JSON it was asked for.
type ErrReflectionUnreadable struct {
	Err error
}

// NewErrReflectionUnreadable creates an ErrReflectionUnreadable.
func NewErrReflectionUnreadable(err error) error {
	return &ErrReflectionUnreadable{Err: err}
}

func (e *ErrReflectionUnreadable) Error() string {
	return fmt.Sprintf("memory was not updated: the reflection's answer is not the expected JSON: %v", e.Err)
}

func (e *ErrReflectionUnreadable) Unwrap() error     { return e.Err }
func (e *ErrReflectionUnreadable) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrReflectionUnreadable) ErrorCode() string { return "agent_reflection_unreadable" }
