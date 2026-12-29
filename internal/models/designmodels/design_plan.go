package designmodels

// DesignBlockChoice is one block the architect chose in the first design call.
type DesignBlockChoice struct {
	ID    string `json:"id"`
	Block string `json:"block"`
}

// DesignPlanStep is one step of the short plan: what it does, which requirements it serves and why (<=15 words).
type DesignPlanStep struct {
	Step    string   `json:"step"`
	Serves  []string `json:"serves"`
	Because string   `json:"because"`
}

// DesignPlanConflict is one requirement the plan cannot meet as written; it becomes a question to the user.
type DesignPlanConflict struct {
	Requirement string `json:"requirement"`
	Note        string `json:"note"`
}

// DesignPlan is the short plan of S09 step 6: data, not an essay.
type DesignPlan struct {
	Plan      []DesignPlanStep     `json:"plan"`
	Conflicts []DesignPlanConflict `json:"conflicts"`
	Missing   []string             `json:"missing"`
	Unknown   string               `json:"unknown,omitempty"`
}

// DesignBlockPlan is the strict answer of the first design call: blocks and their order, without any schema,
// plus the short plan and its conflicts and missing items.
type DesignBlockPlan struct {
	Blocks    []DesignBlockChoice  `json:"blocks"`
	Plan      []DesignPlanStep     `json:"plan"`
	Conflicts []DesignPlanConflict `json:"conflicts"`
	Missing   []string             `json:"missing"`
	Unknown   string               `json:"unknown,omitempty"`
}

// DesignPlan returns the plan part of the first design call's answer.
func (blockPlan DesignBlockPlan) DesignPlan() DesignPlan {
	return DesignPlan{Plan: blockPlan.Plan, Conflicts: blockPlan.Conflicts, Missing: blockPlan.Missing, Unknown: blockPlan.Unknown}
}

// SpecRepairOutcome is what the chat repair_spec tool did, or what it suggests when no person is there to say yes.
type SpecRepairOutcome struct {
	Applied           bool     `json:"applied"`
	NeedsConfirmation bool     `json:"needs_confirmation,omitempty"`
	NextStep          string   `json:"next_step,omitempty"` // what the agent does now when nobody can confirm; before the long suggestion, which can be cut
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
