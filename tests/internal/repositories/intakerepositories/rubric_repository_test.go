package intakerepositories_test

import (
	"strings"
	"testing"

	intakerepositories "harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/storage"
)

// T3 (S08-035): accepting a judge criterion creates its rubric file; an existing rubric is kept.
func TestRubricRepositoryCreatesDefaultRubricOnce(t *testing.T) {
	store := storage.NewMemoryFileStore()
	repository := intakerepositories.NewRubricRepository(store)
	if err := repository.SaveDefaultRubric("rubrics/tone.md", "Tone matches the brand voice"); err != nil {
		t.Fatalf("SaveDefaultRubric: %v", err)
	}
	data, err := store.ReadFile("rubrics/tone.md")
	if err != nil || !strings.Contains(string(data), "Tone matches the brand voice") {
		t.Fatalf("rubric = %q (%v)", data, err)
	}
	if err := store.WriteFile("rubrics/tone.md", []byte("my own rubric\n")); err != nil {
		t.Fatal(err)
	}
	if err := repository.SaveDefaultRubric("rubrics/tone.md", "Tone matches"); err != nil {
		t.Fatal(err)
	}
	data, _ = store.ReadFile("rubrics/tone.md")
	if string(data) != "my own rubric\n" {
		t.Errorf("existing rubric was overwritten: %q", data)
	}
	if err := repository.SaveDefaultRubric("../outside.md", "x"); err == nil {
		t.Error("expected an unsafe rubric path to be refused")
	}
}
