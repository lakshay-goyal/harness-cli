package sharedmodels

// CurrentPersonaSchemaVersion is the only persona.yaml format version Forge reads.
const CurrentPersonaSchemaVersion = 1

// PersonaRecallFields are the intent fields (S04 json names) a recall check may read. Read only.
var PersonaRecallFields = []string{"assumptions", "autonomy", "budget", "canary_runs", "constraints", "failure_policy", "goal",
	"inputs", "irreversible_actions", "outputs", "owner_timezone", "regulated_domain", "success_criteria", "trigger"}

// Persona is a simulated user with hidden requirements (PRD §11.1).
type Persona struct {
	SchemaVersion         int                 `yaml:"schema_version" json:"schema_version"`
	ID                    string              `yaml:"id" json:"id"`
	Name                  string              `yaml:"name" json:"name"`
	Background            string              `yaml:"background,omitempty" json:"background,omitempty"` // for task authors; never answered
	DefaultFreeTextAnswer string              `yaml:"default_free_text_answer" json:"default_free_text_answer"`
	HiddenRequirements    []HiddenRequirement `yaml:"hidden_requirements" json:"hidden_requirements"`
	Gates                 map[string]string   `yaml:"gates,omitempty" json:"gates,omitempty"` // gate id → approve | reject | letter | recommended
}

// Persona gate ids: the human gates a persona may answer through its gates block.
const (
	PersonaGateSignIntent = "sign_intent" // question pipeline.sign_intent (S69 §4.5), confirm
	PersonaGateDesignPick = "design_pick" // questions design.pick_variant (S38 §4.7) and design.single_variant (S05), single choice
	PersonaGateAccept     = "accept"      // question acceptance.decision (S49 §4.4), confirm
)

// PersonaGateDesignSingleQuestionID is the one-variant design question id the design_pick gate answers.
const PersonaGateDesignSingleQuestionID = "design.single_variant"

// Persona gate values.
const (
	PersonaGateApprove         = "approve"
	PersonaGateReject          = "reject"
	PersonaGatePickRecommended = "recommended"
)

// PersonaGateQuestionIDs maps each gate id to the question id it answers. Read only.
var PersonaGateQuestionIDs = map[string]string{
	PersonaGateSignIntent: "pipeline.sign_intent",
	PersonaGateDesignPick: "design.pick_variant",
	PersonaGateAccept:     "acceptance.decision",
}

// PersonaGateQuestionAliases maps extra question ids to their gate id. Read only.
var PersonaGateQuestionAliases = map[string]string{
	PersonaGateDesignSingleQuestionID: PersonaGateDesignPick,
}

// HiddenRequirement is one thing the persona wants but only says when asked (ids H1, H2 …).
type HiddenRequirement struct {
	ID       string        `yaml:"id" json:"id"`
	Text     string        `yaml:"text" json:"text"`                             // what it means; never answered
	Slots    []string      `yaml:"slots,omitempty" json:"slots,omitempty"`       // question slots that touch it
	Keywords []string      `yaml:"keywords,omitempty" json:"keywords,omitempty"` // words or phrases that touch it
	Answer   string        `yaml:"answer" json:"answer"`                         // free-text answer when touched
	Choices  []string      `yaml:"choices,omitempty" json:"choices,omitempty"`   // preferred option values or labels, best first
	Confirm  string        `yaml:"confirm,omitempty" json:"confirm,omitempty"`   // "", "yes" or "no"
	Recall   PersonaRecall `yaml:"recall" json:"recall"`
}

// PersonaRecall says how S66 decides the requirement reached the intent: the lower-cased canonical JSON of any
// listed intent field contains any listed phrase (lower-cased).
type PersonaRecall struct {
	Fields      []string `yaml:"fields" json:"fields"` // subset of PersonaRecallFields
	ContainsAny []string `yaml:"contains_any" json:"contains_any"`
}
