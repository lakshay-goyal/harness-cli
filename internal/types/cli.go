package types

import (
	"context"

	"harness_cli/internal/models/sharedmodels"
)

// CompactionFinishedMessage is sent when /compact returns.
type CompactionFinishedMessage struct {
	Outcome CompactionOutcome
	Err     error
}

// QuestionReply is the user's answer to one question, or why there is none.
type QuestionReply struct {
	Answer sharedmodels.Answer
	Err    error
}

// SessionServices are what the forge agent session needs (ADR 0009).
type SessionServices struct {
	AgentService      AgentService
	LoginService      LoginService
	SetupCheckService SetupCheckService // nil skips the setup check (tests of older behaviour)
	EventObserver     ObservedEventLogService
	Model             string
	ProjectDirectory  string
	MemoryService     MemoryService // /memory shows and changes it
	ReflectOnExit     bool          // leaving and /clear run the end-of-session reflection first
}

// SessionDependencies are what the session screen calls. newTurnContext gives each turn a context the user can
// cancel with Esc, under the command's own context.
type SessionDependencies struct {
	AgentService      AgentService
	LoginService      LoginService
	SetupCheckService SetupCheckService // nil skips the setup check
	Version           string
	Folder            string
	Model             string
	NewTurnContext    func() (context.Context, context.CancelFunc)
	MemoryService     MemoryService // nil: /memory says memory is off
	ReflectOnExit     bool
}

// ReflectionFinishedMessage is sent when the end-of-session reflection returns.
type ReflectionFinishedMessage struct {
	Outcome ReflectionOutcome
	Err     error
	Next    int // afterReflectionNothing, afterReflectionClear or afterReflectionQuit
}

// CommandResult is what one command run printed and returned.
type CommandResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// ReasoningDeltaMessage carries a piece of the model's reasoning.
type ReasoningDeltaMessage struct{ Text string }

// ModelCallFinishedMessage carries the session usage after a model call.
type ModelCallFinishedMessage struct{ Usage SessionUsage }

// ToolStartedMessage carries a tool call that started.
type ToolStartedMessage struct{ Call ToolCall }

// ToolFinishedMessage carries a tool call and its result.
type ToolFinishedMessage struct {
	Call   ToolCall
	Result ToolResult
}

// SubEventMessage carries one progress line from a phase service.
type SubEventMessage struct{ Line string }

// NoticeMessage carries one line from Forge itself that stays on screen, such as the framework of a stage.
type NoticeMessage struct{ Text string }

// QuestionMessage carries a question for the screen and its reply channel.
type QuestionMessage struct {
	Question sharedmodels.Question
	Reply    chan QuestionReply
}

// TurnFinishedMessage carries the error that ended a turn, if any.
type TurnFinishedMessage struct{ Err error }

// PrintDoneMessage tells the screen the queued output has been printed.
type PrintDoneMessage struct{}

// LoginFinishedMessage carries the result of /login.
type LoginFinishedMessage struct {
	MaskedKey string
	Model     string
	Framework string
	// WasFrameworkFixed says the framework was fixed before this login, so the screen explains why it was not asked.
	WasFrameworkFixed bool
	Err               error
}
