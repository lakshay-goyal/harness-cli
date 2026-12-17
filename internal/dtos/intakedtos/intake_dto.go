package intakedtos

// IntakeResultDTO is what `forge intake` prints after it saved the intent draft.
type IntakeResultDTO struct {
	IntentPath      string                `json:"intent_path"` // always ".forge/intent.yaml"
	Goal            string                `json:"goal"`
	RecipeID        string                `json:"recipe_id"`
	Autonomy        string                `json:"autonomy"`
	RegulatedDomain string                `json:"regulated_domain"`
	AnsweredSlots   []string              `json:"answered_slots"` // assumptions with assumed:false, in order
	AssumedSlots    []string              `json:"assumed_slots"`  // assumptions with assumed:true, in order
	Assumptions     []IntakeAssumptionDTO `json:"assumptions"`    // every assumption with its value for the final report
	Criteria        []IntakeCriterionDTO  `json:"criteria"`
}

// IntakeAssumptionDTO is one assumption repeated in the final report.
type IntakeAssumptionDTO struct {
	Slot       string `json:"slot"`
	Value      string `json:"value"`
	Assumed    bool   `json:"assumed"`
	Unresolved bool   `json:"unresolved,omitempty"`
}

// IntakeCriterionDTO is one success criterion of the draft.
type IntakeCriterionDTO struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Check    string `json:"check"`
	Rubric   string `json:"rubric"`
	Origin   string `json:"origin,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

// IntentSignedDTO is what `forge intent sign` prints after it signed the intent.
type IntentSignedDTO struct {
	IntentPath  string `json:"intent_path"`
	SignedBy    string `json:"signed_by"`
	SignedAt    string `json:"signed_at"` // "2006-01-02 15:04 UTC"
	ContentHash string `json:"content_hash"`
	Gate        string `json:"gate"` // "intent_signed"
}

// DifficultySummaryDTO is the saved difficulty summary printed after the draft.
type DifficultySummaryDTO struct {
	Summary string `json:"summary"`
}
