package shared_test

import (
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// T3 (S08-034): old config with an answer in both lists loads without the duplicate, and each answer is saved once.
func TestConfigSavesEachAnswerOnceAndKeepsOnlyNonAnswerDecisions(t *testing.T) {
	store := storage.NewMemoryFileStore()
	oldConfig := `{
  "schema_version": 1,
  "framework": "python",
  "answers": [
    {"slot": "schedule", "question": "How often?", "values": ["every hour"], "answered_at": "2026-11-28T09:00:00Z"}
  ],
  "decisions": [
    {"id": "schedule", "slot": "schedule", "question": "How often?", "values": ["every hour"], "answered_at": "2026-11-28T09:00:00Z"},
    {"id": "design.pick_variant", "slot": "variant", "question": "Pick a design variant", "values": ["b"], "answered_at": "2026-11-28T09:01:00Z"}
  ]
}`
	if err := store.WriteFile("config.json", []byte(oldConfig)); err != nil {
		t.Fatal(err)
	}
	service := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(store), testutil.DiscardLogger(), testutil.FixedClock())

	config, err := service.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if len(config.Answers) != 1 || config.Answers[0].Slot != "schedule" {
		t.Fatalf("answers = %+v, want the schedule answer once", config.Answers)
	}
	if len(config.Decisions) != 1 || config.Decisions[0].ID != "design.pick_variant" {
		t.Fatalf("decisions = %+v, want only the non-answer choice", config.Decisions)
	}

	if err := service.RememberAnswer(sharedmodels.ConfigAnswer{Slot: "schedule", Question: "How often?", Values: []string{"daily 09:00"}}); err != nil {
		t.Fatal(err)
	}
	if err := service.RecordDecision(sharedmodels.ConfigDecision{ID: "schedule", Slot: "schedule", Question: "How often?", Values: []string{"weekly"}}); err != nil {
		t.Fatal(err)
	}
	if err := service.RecordDecision(sharedmodels.ConfigDecision{ID: "gaps_ack", Slot: "gaps", Question: "Accept gaps?", Values: []string{"yes"}}); err != nil {
		t.Fatal(err)
	}
	data, err := store.ReadFile("config.json")
	if err != nil {
		t.Fatal(err)
	}
	var saved sharedmodels.ProjectConfig
	if err := json.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	scheduleAnswers := 0
	for _, answer := range saved.Answers {
		if answer.Slot == "schedule" {
			scheduleAnswers++
			if len(answer.Values) != 1 || answer.Values[0] != "weekly" {
				t.Errorf("schedule answer = %+v, want the updated value once", answer)
			}
		}
	}
	if scheduleAnswers != 1 {
		t.Fatalf("answers = %+v, want schedule once", saved.Answers)
	}
	for _, decision := range saved.Decisions {
		if decision.ID == "schedule" || decision.Slot == "schedule" {
			t.Fatalf("decisions = %+v, want no duplicate schedule decision", saved.Decisions)
		}
	}
	if !strings.Contains(string(data), `"gaps_ack"`) {
		t.Errorf("config = %s, want the non-answer gaps choice kept", data)
	}
}
