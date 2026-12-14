package types

// PersonaExchange is one question the persona answered.
type PersonaExchange struct {
	QuestionID             string   `json:"question_id"`
	Slot                   string   `json:"slot,omitempty"`
	Kind                   string   `json:"kind"`
	Values                 []string `json:"values"`
	UsedDefault            bool     `json:"used_default"`
	RevealedRequirementIDs []string `json:"revealed_requirement_ids"`   // never nil
	Gate                   string   `json:"gate,omitempty"`             // gate id when the question is a gate (R21)
	PersonaApproved        bool     `json:"persona_approved,omitempty"` // the persona approved that gate
}
