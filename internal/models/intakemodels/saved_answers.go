package intakemodels

// CurrentSavedAnswersSchemaVersion is the schema version of .forge/answers.json.
const CurrentSavedAnswersSchemaVersion = 1

// SavedAnswers is .forge/answers.json: every answer the user gave, so no question is asked twice.
type SavedAnswers struct {
	SchemaVersion int           `json:"schema_version"`
	Answers       []SavedAnswer `json:"answers"`
}

// SavedAnswer is one answer the user gave. Slot is the interview slot id; it is empty for a question the
// agent asked itself (ask_user), which is then found again by its question text. Assumed is true when the user
// took the default instead of giving an answer, so a reused answer keeps being shown as an assumption. Goal is the
// goal of the interview that asked it.
type SavedAnswer struct {
	Slot       string   `json:"slot,omitempty"`
	Goal       string   `json:"goal,omitempty"`
	Question   string   `json:"question"`
	Values     []string `json:"values"`
	Assumed    bool     `json:"assumed,omitempty"`
	AnsweredAt string   `json:"answered_at"`
}
