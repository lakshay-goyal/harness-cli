package agenterrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrNoSavedChat means this project has no saved chat to go on with.
type ErrNoSavedChat struct{}

// NewErrNoSavedChat creates an ErrNoSavedChat.
func NewErrNoSavedChat() error {
	return &ErrNoSavedChat{}
}

func (e *ErrNoSavedChat) Error() string {
	return "this folder has no saved chat to go on with; run forge without --continue to start one, " +
		"or go to the folder where you had the chat"
}

func (e *ErrNoSavedChat) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrNoSavedChat) ErrorCode() string { return "agent_no_saved_chat" }

// ErrChatInUse means another Forge process has the chat open.
type ErrChatInUse struct{}

// NewErrChatInUse creates an ErrChatInUse.
func NewErrChatInUse() error {
	return &ErrChatInUse{}
}

func (e *ErrChatInUse) Error() string {
	return "this chat is open in another Forge window; go on there, or close that window and try again. " +
		"A plain forge starts a new chat, and /resume in it lists the other ones"
}

func (e *ErrChatInUse) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrChatInUse) ErrorCode() string { return "agent_chat_in_use" }

// ErrLoadingChat wraps a failure while opening a saved chat or listing the chats.
type ErrLoadingChat struct {
	Err error
}

// NewErrLoadingChat creates an ErrLoadingChat.
func NewErrLoadingChat(err error) error {
	return &ErrLoadingChat{Err: err}
}

func (e *ErrLoadingChat) Error() string {
	return fmt.Sprintf("the saved chats in .forge/chats could not be opened: %v", e.Err)
}

func (e *ErrLoadingChat) Unwrap() error     { return e.Err }
func (e *ErrLoadingChat) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingChat) ErrorCode() string { return "agent_chat_load_failed" }
