package intakerepositories_test

import (
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"

	intakerepositories "harness_cli/internal/repositories/intakerepositories"

	"harness_cli/internal/models/intakemodels"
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
	storedData, err := fileStore.ReadFile("answers.json")
	if err != nil || !strings.Contains(string(storedData), "\n  \"answers\"") {
		t.Fatalf("answers.json = %q (%v), want pretty JSON", storedData, err)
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
