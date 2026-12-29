package types

import (
	"harness_cli/internal/models/agentmodels"
)

// ContextRepository saves tool results the agent moved out of the conversation to save context, so they can be
// read again with read_project_file or grep_project (lossless compaction).
type ContextRepository interface {
	// SaveToolResult writes the result as context/<fileName>.txt, after making sure git ignores the folder.
	// It returns the path relative to the forge folder.
	SaveToolResult(fileName string, content string) (string, error)
	// ToolResultPath is where SaveToolResult writes fileName, relative to the forge folder.
	ToolResultPath(fileName string) string
	// ListToolResults returns the saved result paths sorted by name (file names start with the save time).
	ListToolResults() ([]string, error)
	// DeleteToolResult removes one saved result.
	DeleteToolResult(relativePath string) error
}

// ChatRepository saves and loads the conversations of a project, one file per chat.
type ChatRepository interface {
	// SaveChat replaces the whole file at once. Only its owner may read it, and git ignores the folder.
	SaveChat(chat agentmodels.Chat) error
	// FindChat loads one chat. A missing chat gives an error that matches fs.ErrNotExist. A file that is damaged or
	// written by a newer Forge gives another error.
	FindChat(chatID string) (agentmodels.Chat, error)
	// ListChatIDs returns the id of every chat file, also of one that cannot be read, sorted by the start of the chat.
	ListChatIDs() ([]string, error)
	// DeleteChat removes a chat. The caller holds its lock.
	DeleteChat(chatID string) error
	// LockChat takes the lock of a chat and returns the function that gives it back; the caller must keep that function.
	// When another Forge process holds it, the error is storage.ErrLockHeld.
	LockChat(chatID string) (release func() error, err error)
}

// MemoryRepository saves and loads one memory folder. A missing file is never an error: it reads as empty.
type MemoryRepository interface {
	// FindMemoryNotes reads facts.md or procedures.md.
	FindMemoryNotes(kind agentmodels.MemoryKind) (*agentmodels.MemoryNotes, error)
	// SaveMemoryNotes writes facts.md or procedures.md atomically.
	SaveMemoryNotes(kind agentmodels.MemoryKind, notes *agentmodels.MemoryNotes) error
	// AppendEpisode adds one line to episodes.jsonl.
	AppendEpisode(episode agentmodels.Episode) error
	// FindEpisodes returns every episode, oldest first; lines that are not valid JSON are skipped.
	FindEpisodes() ([]agentmodels.Episode, error)
	// SaveEpisodes replaces episodes.jsonl with these episodes.
	SaveEpisodes(episodes []agentmodels.Episode) error
	// MemoryFolder is the folder that holds the memory files, for messages.
	MemoryFolder() string
}
