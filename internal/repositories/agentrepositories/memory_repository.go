// Package agentrepositories loads and saves the forge agent's memory: fact and procedure notes as Markdown bullets,
// and episodes as JSON lines.
package agentrepositories

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"

	"harness_cli/internal/models/agentmodels"
	"harness_cli/internal/storage"
)

// Memory file names, relative to the store's root (.forge for a project, ~/.forge for global memory).
const (
	memoryFolderName   = "memory"
	factsFileName      = "memory/facts.md"
	proceduresFileName = "memory/procedures.md"
	episodesFileName   = "memory/episodes.jsonl"
)

// entryPrefix and entrySeparator shape one entry line: "- **name**: description".
const (
	entryPrefix    = "- **"
	entrySeparator = "**: "
)

// notesHeaderHint is written under the title of every notes file, so a person editing it knows the format.
const notesHeaderHint = "<!-- Forge memory. One entry per line: \"- **name**: description\". Forge loads this file at the start of every session. -->"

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

type memoryRepository struct {
	fileStore storage.FileStore
}

// NewMemoryRepository creates a MemoryRepository on top of any FileStore.
func NewMemoryRepository(fileStore storage.FileStore) MemoryRepository {
	return &memoryRepository{fileStore: fileStore}
}

// FindMemoryNotes reads one notes file and splits it into entries and other lines.
func (repository *memoryRepository) FindMemoryNotes(kind agentmodels.MemoryKind) (*agentmodels.MemoryNotes, error) {
	data, err := repository.fileStore.ReadFile(notesFileName(kind))
	if errors.Is(err, fs.ErrNotExist) {
		return &agentmodels.MemoryNotes{}, nil
	}
	if err != nil {
		return nil, err
	}
	return parseMemoryNotes(string(data), notesTitle(kind)), nil
}

// SaveMemoryNotes renders the notes as Markdown and writes the file.
func (repository *memoryRepository) SaveMemoryNotes(kind agentmodels.MemoryKind, notes *agentmodels.MemoryNotes) error {
	return repository.fileStore.WriteFile(notesFileName(kind), []byte(renderMemoryNotes(notes, notesTitle(kind))))
}

// AppendEpisode writes the episode as one JSON line.
func (repository *memoryRepository) AppendEpisode(episode agentmodels.Episode) error {
	line, err := json.Marshal(episode)
	if err != nil {
		return err
	}
	return repository.fileStore.AppendFile(episodesFileName, append(line, '\n'))
}

// FindEpisodes reads episodes.jsonl line by line.
func (repository *memoryRepository) FindEpisodes() ([]agentmodels.Episode, error) {
	data, err := repository.fileStore.ReadFile(episodesFileName)
	if errors.Is(err, fs.ErrNotExist) {
		return []agentmodels.Episode{}, nil
	}
	if err != nil {
		return nil, err
	}
	episodes := []agentmodels.Episode{}
	for _, line := range bytes.Split(data, []byte("\n")) {
		var episode agentmodels.Episode
		if len(bytes.TrimSpace(line)) == 0 || json.Unmarshal(line, &episode) != nil {
			continue
		}
		episodes = append(episodes, episode)
	}
	return episodes, nil
}

// SaveEpisodes writes every episode as one JSON line, replacing the file atomically.
func (repository *memoryRepository) SaveEpisodes(episodes []agentmodels.Episode) error {
	var content bytes.Buffer
	for _, episode := range episodes {
		line, err := json.Marshal(episode)
		if err != nil {
			return err
		}
		content.Write(line)
		content.WriteByte('\n')
	}
	return repository.fileStore.WriteFile(episodesFileName, content.Bytes())
}

// MemoryFolder joins the store's root and the memory folder name.
func (repository *memoryRepository) MemoryFolder() string {
	return filepath.Join(repository.fileStore.RootDirectory(), memoryFolderName)
}

// notesFileName returns the file of one kind of notes.
func notesFileName(kind agentmodels.MemoryKind) string {
	if kind == agentmodels.MemoryKindProcedure {
		return proceduresFileName
	}
	return factsFileName
}

// notesTitle returns the Markdown title of one kind of notes.
func notesTitle(kind agentmodels.MemoryKind) string {
	if kind == agentmodels.MemoryKindProcedure {
		return "# Procedures"
	}
	return "# Facts"
}

// parseMemoryNotes reads entry lines into entries. The title, the format hint and blank lines are dropped, because
// rendering writes them again; every other line is kept in OtherLines.
func parseMemoryNotes(text string, title string) *agentmodels.MemoryNotes {
	notes := &agentmodels.MemoryNotes{}
	for _, line := range strings.Split(text, "\n") {
		trimmedLine := strings.TrimSpace(line)
		if trimmedLine == "" || trimmedLine == title || trimmedLine == notesHeaderHint {
			continue
		}
		entry, isEntry := parseMemoryEntry(trimmedLine)
		if isEntry {
			notes.Entries = append(notes.Entries, entry)
			continue
		}
		notes.OtherLines = append(notes.OtherLines, strings.TrimRight(line, " \t\r"))
	}
	return notes
}

// parseMemoryEntry reads "- **name**: description".
func parseMemoryEntry(line string) (agentmodels.MemoryEntry, bool) {
	if !strings.HasPrefix(line, entryPrefix) {
		return agentmodels.MemoryEntry{}, false
	}
	name, description, found := strings.Cut(strings.TrimPrefix(line, entryPrefix), entrySeparator)
	if !found || strings.TrimSpace(name) == "" {
		return agentmodels.MemoryEntry{}, false
	}
	return agentmodels.MemoryEntry{Name: strings.TrimSpace(name), Description: strings.TrimSpace(description)}, true
}

// renderMemoryNotes writes the title, the hint, one line per entry, then the other lines as they were.
func renderMemoryNotes(notes *agentmodels.MemoryNotes, title string) string {
	var content strings.Builder
	content.WriteString(title + "\n\n" + notesHeaderHint + "\n\n")
	for _, entry := range notes.Entries {
		content.WriteString(entryPrefix + entry.Name + entrySeparator + entry.Description + "\n")
	}
	if len(notes.OtherLines) > 0 {
		content.WriteString("\n" + strings.Join(notes.OtherLines, "\n") + "\n")
	}
	return content.String()
}
