package sharedmodels

// Question kinds. Each kind decides how an answer is typed and checked.
const (
	QuestionKindSingleChoice = "single_choice"
	QuestionKindMultiChoice  = "multi_choice"
	QuestionKindFreeText     = "free_text"
	QuestionKindConfirm      = "confirm"
)

// Answers a confirm question can have.
const (
	ConfirmAnswerYes = "yes"
	ConfirmAnswerNo  = "no"
)

// MultiChoiceSeparator splits a multi_choice default or typed answer into items.
const MultiChoiceSeparator = ","

// QuestionOption is one choice of a single_choice or multi_choice question.
// Label is what the user sees (Value when blank); Value is what the answer holds.
type QuestionOption struct {
	Value       string `json:"value" yaml:"value"`
	Label       string `json:"label,omitempty" yaml:"label,omitempty"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
}

// Question is one typed question that fills one slot (PRD §8 phase 0).
type Question struct {
	ID          string           `json:"id" yaml:"id"`
	Slot        string           `json:"slot,omitempty" yaml:"slot,omitempty"`
	Text        string           `json:"text" yaml:"text"`
	Kind        string           `json:"kind" yaml:"kind"`
	Options     []QuestionOption `json:"options,omitempty" yaml:"options,omitempty"`
	Default     string           `json:"default,omitempty" yaml:"default,omitempty"`
	Recommended string           `json:"recommended,omitempty" yaml:"recommended,omitempty"`
	Why         string           `json:"why,omitempty" yaml:"why,omitempty"`
	// AllowOther marks a single_choice question that also accepts a typed answer that is not one of the options.
	AllowOther bool `json:"allow_other,omitempty" yaml:"allow_other,omitempty"`
}

// Answer is the checked answer to one question. UsedDefault means the user took the default.
type Answer struct {
	QuestionID  string   `json:"question_id" yaml:"question_id"`
	Values      []string `json:"values" yaml:"values"`
	UsedDefault bool     `json:"used_default" yaml:"used_default"`
}
