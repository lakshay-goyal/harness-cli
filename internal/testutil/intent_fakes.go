package testutil

import (
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/types"
)

// intentFileName is the file UnreadableIntentFileStore pretends to have.
const intentFileName = "intent.yaml"

// secondCriterionID is the fixture id of the second success criterion.
const secondCriterionID = "SC2"

// JobSearchIntentYAML is the PRD §7.1 job-search Intent Contract in its read form (spec S04 §4.2), byte for byte.
const JobSearchIntentYAML = `schema_version: 1
goal: "Apply to remote senior backend roles that fit me, with tailored materials"
owner_timezone: Europe/Berlin
trigger: { type: schedule, every: "weekday 08:00" }
inputs:
  - resume: file://resume.pdf
  - preferences: { roles: [backend, platform], seniority: senior, remote: required, min_salary: ask }
outputs:
  - tracker: google_sheets://Job Search/Applications
  - drafts: per-job tailored resume + cover letter (markdown)
autonomy: L1 # L0 draft-only · L1 approve each send · L2 approve first N · L3 auto + monitors
constraints:
  - never submit an application without my approval
  - max 10 new matches per day
  - only use sources whose terms allow automated access
success_criteria:
  - { id: SC1, text: "≥80% of surfaced jobs match all hard preferences", check: deterministic }
  - { id: SC2, text: "no job is surfaced twice", check: deterministic }
  - { id: SC3, text: "cover letters cite 2+ specifics from the posting", check: judge(rubric/cover-letter.md) }
  - { id: SC4, text: "daily digest arrives by 08:30 local", check: simulated-clock }
budget: { llm_usd_per_month: 15 }
failure_policy: { notify: email, on: [auth_error, 3_consecutive_failures] }
`

// NewJobSearchIntent returns the contract that JobSearchIntentYAML describes, as a new struct on every call.
func NewJobSearchIntent() *intakemodels.IntentContract {
	return &intakemodels.IntentContract{
		SchemaVersion: 1,
		Goal:          "Apply to remote senior backend roles that fit me, with tailored materials",
		OwnerTimezone: "Europe/Berlin",
		Trigger:       intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule, Every: "weekday 08:00"},
		Inputs: []intakemodels.NamedSource{
			{Name: "resume", Value: "file://resume.pdf"},
			{Name: "preferences", Settings: map[string]any{
				"roles":      []any{"backend", "platform"},
				"seniority":  "senior",
				"remote":     "required",
				"min_salary": "ask",
			}},
		},
		Outputs: []intakemodels.NamedSource{
			{Name: "tracker", Value: "google_sheets://Job Search/Applications"},
			{Name: "drafts", Value: "per-job tailored resume + cover letter (markdown)"},
		},
		Autonomy: intakemodels.AutonomyApproveEach,
		Constraints: []string{
			"never submit an application without my approval",
			"max 10 new matches per day",
			"only use sources whose terms allow automated access",
		},
		SuccessCriteria: []intakemodels.SuccessCriterion{
			{ID: fixtureCriterionOneID, Text: "≥80% of surfaced jobs match all hard preferences", Check: intakemodels.CriterionCheckDeterministic},
			{ID: secondCriterionID, Text: "no job is surfaced twice", Check: intakemodels.CriterionCheckDeterministic},
			{ID: fixtureCriterionThreeID, Text: "cover letters cite 2+ specifics from the posting", Check: intakemodels.CriterionCheckJudge, Rubric: "rubric/cover-letter.md"},
			{ID: "SC4", Text: "daily digest arrives by 08:30 local", Check: intakemodels.CriterionCheckSimulatedClock},
		},
		Budget:        intakemodels.IntentBudget{LLMUSDPerMonth: 15},
		FailurePolicy: intakemodels.FailurePolicy{Notify: "email", On: []string{"auth_error", "3_consecutive_failures"}},
	}
}

// UnreadableIntentFileStore says intent.yaml exists but fails to read it with ErrDiskFull.
// Every other call goes to the embedded FileStore, so build it with a real store inside.
type UnreadableIntentFileStore struct {
	types.FileStore
}

// FileExists reports intent.yaml as present.
func (store UnreadableIntentFileStore) FileExists(relativePath string) (bool, error) {
	if relativePath == intentFileName {
		return true, nil
	}
	return store.FileStore.FileExists(relativePath)
}

// ReadFile fails for intent.yaml.
func (store UnreadableIntentFileStore) ReadFile(relativePath string) ([]byte, error) {
	if relativePath == intentFileName {
		return nil, ErrDiskFull
	}
	return store.FileStore.ReadFile(relativePath)
}

// ChangingIntentFileStore serves FirstContent the first time intent.yaml is read and LaterContent on
// every later read, as if the user edited the file in between. ReadCount says how often it was read.
// Every other call goes to the embedded FileStore, so build it with a real store inside.
type ChangingIntentFileStore struct {
	types.FileStore
	FirstContent string
	LaterContent string
	ReadCount    int
}

// FileExists reports intent.yaml as present.
func (store *ChangingIntentFileStore) FileExists(relativePath string) (bool, error) {
	if relativePath == intentFileName {
		return true, nil
	}
	return store.FileStore.FileExists(relativePath)
}

// ReadFile counts the reads of intent.yaml and returns FirstContent only for the first one.
func (store *ChangingIntentFileStore) ReadFile(relativePath string) ([]byte, error) {
	if relativePath != intentFileName {
		return store.FileStore.ReadFile(relativePath)
	}
	store.ReadCount++
	if store.ReadCount == 1 {
		return []byte(store.FirstContent), nil
	}
	return []byte(store.LaterContent), nil
}
