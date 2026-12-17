package designmodels

// DesignBlockChoice is one block the architect chose in the first design call.
type DesignBlockChoice struct {
	ID    string `json:"id"`
	Block string `json:"block"`
}

// DesignBlockPlan is the strict answer of the first design call: blocks and their order, without any schema.
type DesignBlockPlan struct {
	Blocks []DesignBlockChoice `json:"blocks"`
}

// SpecRepairOutcome is what the chat repair_spec tool did, or what it suggests when no person is there to say yes.
type SpecRepairOutcome struct {
	Applied           bool     `json:"applied"`
	NeedsConfirmation bool     `json:"needs_confirmation,omitempty"`
	Suggestion        string   `json:"suggestion,omitempty"`
	Problems          []string `json:"problems,omitempty"`
	OldHash           string   `json:"old_hash,omitempty"`
	NewHash           string   `json:"new_hash,omitempty"`
}

// SpecEditOutcome is what checking a hand-edited spec.yaml found and asked.
type SpecEditOutcome struct {
	Changed           bool     `json:"changed"`
	Confirmed         bool     `json:"confirmed,omitempty"`
	NeedsConfirmation bool     `json:"needs_confirmation,omitempty"`
	Diff              string   `json:"diff,omitempty"`
	Problems          []string `json:"problems,omitempty"`
	OldHash           string   `json:"old_hash,omitempty"`
	CurrentHash       string   `json:"current_hash,omitempty"`
}
