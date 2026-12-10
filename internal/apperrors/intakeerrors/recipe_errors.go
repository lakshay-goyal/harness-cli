package intakeerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrRecipeNotFound means no embedded recipe has the given id.
type ErrRecipeNotFound struct {
	ID string
}

// NewErrRecipeNotFound creates an ErrRecipeNotFound.
func NewErrRecipeNotFound(recipeID string) error {
	return &ErrRecipeNotFound{ID: recipeID}
}

func (e *ErrRecipeNotFound) Error() string {
	return fmt.Sprintf("recipe %q not found (run \"forge recipes list\")", e.ID)
}

func (e *ErrRecipeNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrRecipeNotFound) ErrorCode() string { return "recipe_not_found" }

// ErrRecipeVersionNotFound means this Forge build holds the recipe, but not at the asked version.
type ErrRecipeVersionNotFound struct {
	ID               string
	Version          string
	AvailableVersion string
}

// NewErrRecipeVersionNotFound creates an ErrRecipeVersionNotFound.
func NewErrRecipeVersionNotFound(recipeID string, version string, availableVersion string) error {
	return &ErrRecipeVersionNotFound{ID: recipeID, Version: version, AvailableVersion: availableVersion}
}

func (e *ErrRecipeVersionNotFound) Error() string {
	return fmt.Sprintf("recipe %q has version %s in this Forge build, not %s", e.ID, e.AvailableVersion, e.Version)
}

func (e *ErrRecipeVersionNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrRecipeVersionNotFound) ErrorCode() string { return "recipe_version_not_found" }

// ErrRecipeInvalid means an embedded recipe breaks a content rule. That is a bug in the build.
type ErrRecipeInvalid struct {
	Path   string
	Field  string
	Reason string
}

// NewErrRecipeInvalid creates an ErrRecipeInvalid.
func NewErrRecipeInvalid(path string, field string, reason string) error {
	return &ErrRecipeInvalid{Path: path, Field: field, Reason: reason}
}

func (e *ErrRecipeInvalid) Error() string {
	return fmt.Sprintf("recipe library is broken: %s: %s %s", e.Path, e.Field, e.Reason)
}

func (e *ErrRecipeInvalid) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrRecipeInvalid) ErrorCode() string { return "recipe_invalid" }

// ErrLoadingRecipes wraps a failure while reading the recipe library.
type ErrLoadingRecipes struct {
	Cause error
}

// NewErrLoadingRecipes creates an ErrLoadingRecipes.
func NewErrLoadingRecipes(cause error) error {
	return &ErrLoadingRecipes{Cause: cause}
}

func (e *ErrLoadingRecipes) Error() string {
	return fmt.Sprintf("could not read the recipe library: %v", e.Cause)
}

func (e *ErrLoadingRecipes) Unwrap() error     { return e.Cause }
func (e *ErrLoadingRecipes) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingRecipes) ErrorCode() string { return "loading_recipes_failed" }

// ErrRecipeLockConflict means forge.lock already pins the recipe at another version or hash.
type ErrRecipeLockConflict struct {
	ID               string
	PinnedVersion    string
	PinnedHash       string
	RequestedVersion string
}

// NewErrRecipeLockConflict creates an ErrRecipeLockConflict.
func NewErrRecipeLockConflict(recipeID string, pinnedVersion string, pinnedHash string, requestedVersion string) error {
	return &ErrRecipeLockConflict{ID: recipeID, PinnedVersion: pinnedVersion, PinnedHash: pinnedHash, RequestedVersion: requestedVersion}
}

func (e *ErrRecipeLockConflict) Error() string {
	return fmt.Sprintf("forge.lock already pins %q at %s; refusing to change it to %s", e.ID, e.PinnedVersion, e.RequestedVersion)
}

func (e *ErrRecipeLockConflict) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrRecipeLockConflict) ErrorCode() string { return "recipe_lock_conflict" }

// ErrLoadingLock wraps a failure while reading or decoding forge.lock.
type ErrLoadingLock struct {
	Cause error
}

// NewErrLoadingLock creates an ErrLoadingLock.
func NewErrLoadingLock(cause error) error {
	return &ErrLoadingLock{Cause: cause}
}

func (e *ErrLoadingLock) Error() string {
	return fmt.Sprintf("could not read forge.lock: %v", e.Cause)
}

func (e *ErrLoadingLock) Unwrap() error     { return e.Cause }
func (e *ErrLoadingLock) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingLock) ErrorCode() string { return "loading_lock_failed" }

// ErrLockInvalid means forge.lock was read but its content cannot be used.
type ErrLockInvalid struct {
	Reason string
}

// NewErrLockInvalid creates an ErrLockInvalid.
func NewErrLockInvalid(reason string) error {
	return &ErrLockInvalid{Reason: reason}
}

func (e *ErrLockInvalid) Error() string {
	return fmt.Sprintf("forge.lock is not usable: %s", e.Reason)
}

func (e *ErrLockInvalid) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLockInvalid) ErrorCode() string { return "lock_invalid" }

// ErrSavingLock wraps a failure while writing forge.lock.
type ErrSavingLock struct {
	Cause error
}

// NewErrSavingLock creates an ErrSavingLock.
func NewErrSavingLock(cause error) error {
	return &ErrSavingLock{Cause: cause}
}

func (e *ErrSavingLock) Error() string {
	return fmt.Sprintf("could not save forge.lock: %v", e.Cause)
}

func (e *ErrSavingLock) Unwrap() error     { return e.Cause }
func (e *ErrSavingLock) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingLock) ErrorCode() string { return "saving_lock_failed" }
