package intakerepositories_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"

	intakerepositories "harness_cli/internal/repositories/intakerepositories"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
)

func TestSavedAnswersRepositorySavesAndFindsTheAnswersAsPrettyJSON(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := intakerepositories.NewSavedAnswersRepository(fileStore)
	savedAnswers := &intakemodels.SavedAnswers{SchemaVersion: 1, Answers: []intakemodels.SavedAnswer{
		{Slot: "schedule", Question: "How often should it run?", Values: []string{"every hour"}, AnsweredAt: "2026-12-12T09:00:00Z"},
		{Question: "Which inbox?", Values: []string{"work"}, Assumed: true, AnsweredAt: "2026-12-12T09:01:00Z"},
	}}

	saveError := repository.SaveSavedAnswers(savedAnswers)
	foundAnswers, findError := repository.FindSavedAnswers()

	if saveError != nil || findError != nil {
		t.Fatalf("expected no errors, got %v and %v", saveError, findError)
	}
	if !reflect.DeepEqual(foundAnswers, savedAnswers) {
		t.Fatalf("found %+v, want %+v", foundAnswers, savedAnswers)
	}
	storedData, err := fileStore.ReadFile("config.json")
	if err != nil || !strings.Contains(string(storedData), "\n  \"answers\"") {
		t.Fatalf("config.json = %q (%v), want pretty JSON", storedData, err)
	}
}

func TestSavedAnswersRepositoryReportsAMissingFileAsNotExist(t *testing.T) {
	repository := intakerepositories.NewSavedAnswersRepository(storage.NewMemoryFileStore())

	_, err := repository.FindSavedAnswers()

	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected fs.ErrNotExist, got %v", err)
	}
}

func TestSavedAnswersRepositoryReportsABrokenFile(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	if err := fileStore.WriteFile("answers.json", []byte("{")); err != nil {
		t.Fatal(err)
	}
	repository := intakerepositories.NewSavedAnswersRepository(fileStore)

	_, err := repository.FindSavedAnswers()

	if err == nil || errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected a decode error, got %v", err)
	}
}

// N1: saving answers prunes decisions that merely repeat an answer, keeping non-answer decisions.
func TestSaveSavedAnswersPrunesMatchingDecisions(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	seed := `{
  "schema_version": 1,
  "answers": [{"slot":"schedule","question":"When?","values":["every hour"],"answered_at":"2026-11-28T09:00:00Z"}],
  "decisions": [
    {"id":"schedule","slot":"schedule","question":"When?","values":["every hour"],"answered_at":"2026-11-28T09:00:00Z"},
    {"id":"design.pick_variant","slot":"variant","question":"Pick a variant","values":["b"],"answered_at":"2026-11-28T09:01:00Z"}
  ]
}`
	if err := fileStore.WriteFile("config.json", []byte(seed)); err != nil {
		t.Fatal(err)
	}
	repository := intakerepositories.NewSavedAnswersRepository(fileStore)
	if err := repository.SaveSavedAnswers(&intakemodels.SavedAnswers{SchemaVersion: 1, Answers: []intakemodels.SavedAnswer{
		{Slot: "schedule", Question: "When?", Values: []string{"daily"}, AnsweredAt: "2026-11-28T09:02:00Z"},
		{Slot: "budget", Question: "Budget?", Values: []string{"20"}, AnsweredAt: "2026-11-28T09:03:00Z"},
	}}); err != nil {
		t.Fatal(err)
	}
	data, err := fileStore.ReadFile("config.json")
	if err != nil {
		t.Fatal(err)
	}
	var config sharedmodels.ProjectConfig
	if err := json.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	for _, decision := range config.Decisions {
		if decision.Slot == "schedule" || decision.ID == "schedule" {
			t.Fatalf("decision %+v repeats a saved answer", decision)
		}
	}
	found := false
	for _, decision := range config.Decisions {
		if decision.ID == "design.pick_variant" {
			found = true
		}
	}
	if !found {
		t.Errorf("decisions = %+v, want non-answer decision kept", config.Decisions)
	}
}
