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
