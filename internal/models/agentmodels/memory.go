// Package agentmodels holds the plain data the forge agent saves: its memory notes, episodes and chats.
package agentmodels

import "time"

// MemoryScope says where a memory lives: in the person's home folder (every project) or in this project.
type MemoryScope string

// The two memory scopes.
const (
	// MemoryScopeGlobal is ~/.forge/memory: facts about the person that hold in every project.
	MemoryScopeGlobal MemoryScope = "global"
	// MemoryScopeProject is <project>/.forge/memory: facts and procedures of this project only.
	MemoryScopeProject MemoryScope = "project"
)

// MemoryKind says what kind of long-term memory a note is (CoALA: semantic and procedural memory).
type MemoryKind string

// The kinds of memory notes the agent writes. Episodes are not a kind: Forge writes them itself after every turn.
const (
	// MemoryKindFact is semantic memory: a preference, a decision or a fact ("prefers TypeScript").
	MemoryKindFact MemoryKind = "fact"
	// MemoryKindProcedure is procedural memory: how to do something that worked ("fill .env, then run verify").
	MemoryKindProcedure MemoryKind = "procedure"
)

// MemoryEntry is one bullet of a memory file, written as "- **Name**: Description".
type MemoryEntry struct {
	Name        string
	Description string
}

// MemoryNotes is one memory file: its entries in order, plus the lines a person wrote that are not entries.
// Those lines are kept as they are, so editing the file by hand never loses text.
type MemoryNotes struct {
	Entries    []MemoryEntry
	OtherLines []string
}

// Episode kinds.
const (
	// EpisodeKindTurn is one prompt of the person and what the agent did about it.
	EpisodeKindTurn = "turn"
	// EpisodeKindSummary is the summary Forge wrote when it compacted a long conversation.
	EpisodeKindSummary = "summary"
	// EpisodeKindSessionEnd is the summary the end-of-session reflection wrote.
	EpisodeKindSessionEnd = "session_end"
)

// Episode is one line of episodic memory (.forge/memory/episodes.jsonl): what happened in one turn.
type Episode struct {
	Time      time.Time `json:"time"`
	SessionID string    `json:"session_id"`
	Kind      string    `json:"kind"`
	Prompt    string    `json:"prompt,omitempty"`
	ToolsUsed []string  `json:"tools_used,omitempty"`
	Outcome   string    `json:"outcome"`
}
