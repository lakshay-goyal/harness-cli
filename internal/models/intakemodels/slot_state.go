package intakemodels

// CurrentIntentSlotCatalogSchemaVersion is the version of intent_slots.yaml.
const CurrentIntentSlotCatalogSchemaVersion = 1

// Slot confidence values.
const (
	SlotConfidenceHigh = "high"
	SlotConfidenceLow  = "low"
)

// Codes of UntestableCriterion.Code.
const (
	UntestableCodeEmptyText          = "empty_text"
	UntestableCodeMissingCheck       = "missing_check"
	UntestableCodeUnknownCheck       = "unknown_check"
	UntestableCodeJudgeWithoutRubric = "judge_without_rubric"
	UntestableCodeVagueTerm          = "vague_term"
)

// SlotState is one checklist slot and how far the interview has filled it (06-contracts.md §5).
type SlotState struct {
	Slot       RecipeSlot `json:"slot"`
	Filled     bool       `json:"filled"`
	Value      string     `json:"value"`
	Confidence string     `json:"confidence"` // high | low
	Assumed    bool       `json:"assumed"`
}

// IntentSlotCatalog is the decoded intent_slots.yaml: the base checklist and the vague-term dictionary.
type IntentSlotCatalog struct {
	SchemaVersion int                    `json:"schema_version"`
	Slots         []IntentSlotDefinition `json:"slots"`
	VagueTerms    []string               `json:"vague_terms"`
}

// IntentSlotDefinition is one base slot as written in intent_slots.yaml.
type IntentSlotDefinition struct {
	ID          string   `json:"id"`
	Question    string   `json:"question"`
	Options     []string `json:"options"`
	Default     string   `json:"default"`
	Leverage    int      `json:"leverage"`
	Required    bool     `json:"required"`
	IntentField string   `json:"intent_field"`
	Ask         string   `json:"ask,omitempty"`
	Derive      string   `json:"derive,omitempty"`
	Specific    string   `json:"specific,omitempty"`
}

// UntestableCriterion names one success criterion that cannot be tested yet, and why.
type UntestableCriterion struct {
	ID     string `json:"id"`     // SC id, or success_criteria[<index>] when blank
	Code   string `json:"code"`   // one of the UntestableCode… constants
	Term   string `json:"term"`   // the vague term found; empty for other codes
	Reason string `json:"reason"` // plain-English sentence
}
