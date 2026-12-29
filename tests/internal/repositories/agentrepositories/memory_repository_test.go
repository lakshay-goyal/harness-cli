package agentrepositories_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	agentrepositories "harness_cli/internal/repositories/agentrepositories"

	"harness_cli/internal/models/agentmodels"
	"harness_cli/internal/storage"
)

func TestFindMemoryNotesOfAMissingFileIsEmpty(t *testing.T) {
	repository := agentrepositories.NewMemoryRepository(storage.NewMemoryFileStore())

	notes, err := repository.FindMemoryNotes(agentmodels.MemoryKindFact)

	if err != nil {
		t.Fatalf("FindMemoryNotes() error = %v", err)
	}
	if len(notes.Entries) != 0 || len(notes.OtherLines) != 0 {
		t.Errorf("notes = %+v, want empty", notes)
	}
}

func TestSavedMemoryNotesAreBulletLinesAndReadBack(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := agentrepositories.NewMemoryRepository(fileStore)
	notes := &agentmodels.MemoryNotes{Entries: []agentmodels.MemoryEntry{
		{Name: "prefers-typescript", Description: "every workflow in TypeScript"},
		{Name: "timezone", Description: "Asia/Kolkata"},
	}}

	if err := repository.SaveMemoryNotes(agentmodels.MemoryKindFact, notes); err != nil {
		t.Fatalf("SaveMemoryNotes() error = %v", err)
	}
	data, err := fileStore.ReadFile("memory/facts.md")
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	if !strings.Contains(string(data), "- **prefers-typescript**: every workflow in TypeScript\n") {
		t.Errorf("facts.md = %q, want a bullet line per entry", data)
	}
	readBack, err := repository.FindMemoryNotes(agentmodels.MemoryKindFact)
	if err != nil {
		t.Fatalf("FindMemoryNotes() error = %v", err)
	}
	if len(readBack.Entries) != 2 || readBack.Entries[1].Description != "Asia/Kolkata" || len(readBack.OtherLines) != 0 {
		t.Errorf("read back %+v, want the two entries and nothing else", readBack)
	}
}

func TestProceduresGoToTheirOwnFile(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := agentrepositories.NewMemoryRepository(fileStore)
	notes := &agentmodels.MemoryNotes{Entries: []agentmodels.MemoryEntry{{Name: "verify", Description: "fill .env first"}}}

	if err := repository.SaveMemoryNotes(agentmodels.MemoryKindProcedure, notes); err != nil {
		t.Fatalf("SaveMemoryNotes() error = %v", err)
	}

	data, err := fileStore.ReadFile("memory/procedures.md")
	if err != nil || !strings.HasPrefix(string(data), "# Procedures") {
		t.Errorf("procedures.md = %q, %v; want a Procedures file", data, err)
	}
}

func TestHandWrittenLinesAreKeptWhenNotesAreSavedAgain(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	handWritten := "# Facts\n\nSome note I wrote myself\n- **tone**: short answers\n- a plain bullet\n"
	if err := fileStore.WriteFile("memory/facts.md", []byte(handWritten)); err != nil {
		t.Fatal(err)
	}
	repository := agentrepositories.NewMemoryRepository(fileStore)

	notes, err := repository.FindMemoryNotes(agentmodels.MemoryKindFact)
	if err != nil {
		t.Fatalf("FindMemoryNotes() error = %v", err)
	}
	if err := repository.SaveMemoryNotes(agentmodels.MemoryKindFact, notes); err != nil {
		t.Fatalf("SaveMemoryNotes() error = %v", err)
	}

	data, _ := fileStore.ReadFile("memory/facts.md")
	for _, wanted := range []string{"Some note I wrote myself", "- a plain bullet", "- **tone**: short answers"} {
		if !strings.Contains(string(data), wanted) {
			t.Errorf("facts.md lost %q:\n%s", wanted, data)
		}
	}
	if strings.Count(string(data), "# Facts") != 1 {
		t.Errorf("facts.md repeats its title:\n%s", data)
	}
}

func TestEpisodesAreAppendedAndReadOldestFirstSkippingBrokenLines(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := agentrepositories.NewMemoryRepository(fileStore)
	firstTime := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)

	if err := repository.AppendEpisode(agentmodels.Episode{Time: firstTime, Kind: agentmodels.EpisodeKindTurn, Prompt: "first"}); err != nil {
		t.Fatal(err)
	}
	if err := fileStore.AppendFile("memory/episodes.jsonl", []byte("not json\n")); err != nil {
		t.Fatal(err)
	}
	if err := repository.AppendEpisode(agentmodels.Episode{Kind: agentmodels.EpisodeKindTurn, Prompt: "second"}); err != nil {
		t.Fatal(err)
	}
	episodes, err := repository.FindEpisodes()

	if err != nil {
		t.Fatalf("FindEpisodes() error = %v", err)
	}
	if len(episodes) != 2 || episodes[0].Prompt != "first" || episodes[1].Prompt != "second" || !episodes[0].Time.Equal(firstTime) {
		t.Errorf("episodes = %+v, want first then second", episodes)
	}
}

func TestSaveEpisodesReplacesTheLog(t *testing.T) {
	repository := agentrepositories.NewMemoryRepository(storage.NewMemoryFileStore())
	for _, prompt := range []string{"a", "b", "c"} {
		if err := repository.AppendEpisode(agentmodels.Episode{Prompt: prompt}); err != nil {
			t.Fatal(err)
		}
	}

	if err := repository.SaveEpisodes([]agentmodels.Episode{{Prompt: "c"}}); err != nil {
		t.Fatalf("SaveEpisodes() error = %v", err)
	}

	episodes, err := repository.FindEpisodes()
	if err != nil || len(episodes) != 1 || episodes[0].Prompt != "c" {
		t.Errorf("episodes = %+v, %v; want only c", episodes, err)
	}
}

func TestFindEpisodesOfAMissingLogIsEmpty(t *testing.T) {
	episodes, err := agentrepositories.NewMemoryRepository(storage.NewMemoryFileStore()).FindEpisodes()

	if err != nil || len(episodes) != 0 {
		t.Errorf("FindEpisodes() = %+v, %v; want empty", episodes, err)
	}
}

func TestAppendEpisodeKeepsTheLogOutOfGitAndKeepsTheLinesOfThePerson(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	if err := fileStore.WriteFile(".gitignore", []byte("my-notes/\n")); err != nil {
		t.Fatal(err)
	}
	repository := agentrepositories.NewMemoryRepository(fileStore)

	for _, prompt := range []string{"first", "second"} {
		if err := repository.AppendEpisode(agentmodels.Episode{Prompt: prompt}); err != nil {
			t.Fatalf("AppendEpisode() error = %v", err)
		}
	}

	data, err := fileStore.ReadFile(".gitignore")
	if err != nil || string(data) != "my-notes/\nmemory/episodes.jsonl\n" {
		t.Errorf(".gitignore = %q, %v; want the line of the person, then the episode log once", data, err)
	}
}

// noNewFilesStore can append to files but refuses to write one, so the .gitignore line cannot be added.
type noNewFilesStore struct {
	*storage.MemoryFileStore
}

func (noNewFilesStore) WriteFile(string, []byte) error { return errors.New("the disk is read-only") }

func TestAppendEpisodeWritesNothingWhenTheIgnoreLineCannotBeAdded(t *testing.T) {
	fileStore := noNewFilesStore{storage.NewMemoryFileStore()}
	repository := agentrepositories.NewMemoryRepository(fileStore)

	err := repository.AppendEpisode(agentmodels.Episode{Prompt: "first"})

	exists, _ := fileStore.FileExists("memory/episodes.jsonl")
	if err == nil || exists {
		t.Errorf("AppendEpisode() error = %v, log written = %v; want the storage error and no log", err, exists)
	}
}
