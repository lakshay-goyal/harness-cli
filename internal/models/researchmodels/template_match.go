package researchmodels

import "harness_cli/internal/models/designmodels"

// CurrentTemplateMatchSchemaVersion is the format version of research/template_match.json.
const CurrentTemplateMatchSchemaVersion = 1

// CurrentSharedResearchAnswerSchemaVersion is the format version of one shared cache answer file.
const CurrentSharedResearchAnswerSchemaVersion = 1

// The kinds of source a template match may come from (S04 step 1).
const (
	TemplateMatchKindTemplate = "template"
	TemplateMatchKindRecipe   = "recipe"
	TemplateMatchKindWorkflow = "workflow"
)

// StrongMatchThreshold is the score at or above which a match becomes the base design for design (S04 step 1).
const StrongMatchThreshold = 50

// The places a question may be answered, written as answered_by in question JSON (S04 step 2).
const (
	AnsweredByBlock         = "block"
	AnsweredByFrameworkPage = "framework_page"
	AnsweredByCache         = "cache"
	AnsweredByWeb           = "web"
	// AnsweredByPerson marks a choice only the person can make, such as which source to use.
	AnsweredByPerson = "person"
)

// TemplateFact is one known fact of a matched template: a node setting or a template limit.
type TemplateFact struct {
	NodeID  string `json:"node_id,omitempty"`
	Block   string `json:"block,omitempty"`
	Setting string `json:"setting,omitempty"`
	Text    string `json:"text"`
}

// TemplateMatch is one template, recipe or earlier workflow that fits the signed request.
type TemplateMatch struct {
	SchemaVersion int                        `json:"schema_version"`
	TemplateID    string                     `json:"template_id"`
	Kind          string                     `json:"kind"`
	Title         string                     `json:"title"`
	Framework     string                     `json:"framework"`
	Version       string                     `json:"version,omitempty"`
	Score         int                        `json:"score"`
	Strong        bool                       `json:"strong"`
	Matched       []string                   `json:"matched,omitempty"`
	Diff          []string                   `json:"diff,omitempty"`
	BaseDesign    *designmodels.WorkflowSpec `json:"base_design,omitempty"`
	Facts         []TemplateFact             `json:"facts,omitempty"`
}

// EarlierWorkflow is one workflow the project designed or picked before this research run.
type EarlierWorkflow struct {
	ID   string
	Spec *designmodels.WorkflowSpec
}

// SharedResearchAnswer is one answer stored in the user's shared research cache: source, quote and date only.
type SharedResearchAnswer struct {
	SchemaVersion int    `json:"schema_version"`
	Framework     string `json:"framework"`
	Version       string `json:"version"`
	Answer        string `json:"answer"`
	Source        string `json:"source"`
	Quote         string `json:"quote,omitempty"`
	Date          string `json:"date"`
}
