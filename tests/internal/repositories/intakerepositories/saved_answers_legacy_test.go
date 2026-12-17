package intakerepositories_test

import (
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	intakerepositories "harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/storage"
)

// T3 (S08-034): old answers.json is readable and the next write goes to config.json, keeping both paths readable.
func TestSavedAnswersReadsOldAnswersFileAndWritesConfigJSON(t *testing.T) {
	store := storage.NewMemoryFileStore()
	old := `{"schema_version":1,"answers":[{"slot":"schedule","question":"When?","values":["every hour"],"answered_at":"2026-11-28T09:00:00Z"}]}`
	if err := store.WriteFile("answers.json", []byte(old)); err != nil {
		t.Fatal(err)
	}
	if err := store.WriteFile("config.json", []byte(`{"schema_version":1,"framework":"python","answers":[],"decisions":[]}`)); err != nil {
		t.Fatal(err)
	}
	repository := intakerepositories.NewSavedAnswersRepository(store)

	found, err := repository.FindSavedAnswers()
	if err != nil || len(found.Answers) != 1 || found.Answers[0].Slot != "schedule" {
		t.Fatalf("old answers = %+v (%v)", found, err)
	}
	if err := repository.SaveSavedAnswers(&intakemodels.SavedAnswers{SchemaVersion: 1, Answers: []intakemodels.SavedAnswer{
		{Slot: "schedule", Question: "When?", Values: []string{"daily 09:00"}, AnsweredAt: "2026-11-28T09:01:00Z"},
		{Slot: "budget", Question: "Budget?", Values: []string{"20"}, AnsweredAt: "2026-11-28T09:02:00Z"},
	}}); err != nil {
		t.Fatal(err)
	}
	if oldAfter, _ := store.ReadFile("answers.json"); string(oldAfter) != old {
		t.Errorf("old answers.json was rewritten: %s", oldAfter)
	}
	configData, err := store.ReadFile("config.json")
	if err != nil {
		t.Fatal(err)
	}
	var config sharedmodels.ProjectConfig
	if err := json.Unmarshal(configData, &config); err != nil {
		t.Fatal(err)
	}
	if config.Framework != "python" {
		t.Errorf("config framework = %q, want python kept", config.Framework)
	}
	if len(config.Answers) != 2 || config.Answers[0].Slot != "schedule" || config.Answers[0].Values[0] != "daily 09:00" {
		t.Errorf("config answers = %+v, want both answers in config.json", config.Answers)
	}
	if !strings.Contains(string(configData), `"slot": "budget"`) {
		t.Errorf("config.json = %s, want the new answer", configData)
	}
	// Both paths still load, with config.json winning.
	if err := store.WriteFile("answers.json", []byte(`{"schema_version":1,"answers":[{"slot":"schedule","question":"When?","values":["old"],"answered_at":"2026-11-28T09:00:00Z"}]}`)); err != nil {
		t.Fatal(err)
	}
	both, err := repository.FindSavedAnswers()
	if err != nil {
		t.Fatal(err)
	}
	for _, answer := range both.Answers {
		if answer.Slot == "schedule" && answer.Values[0] != "daily 09:00" {
			t.Errorf("schedule = %+v, want the new config value to win", answer)
		}
	}
}
