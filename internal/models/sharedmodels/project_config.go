package sharedmodels

// CurrentProjectConfigSchemaVersion is the version of .forge/config.json this code writes and reads.
const CurrentProjectConfigSchemaVersion = 1

// ProjectConfig is .forge/config.json: the one place that remembers the inputs, answers and major decisions the
// user gave while working on the project. Login writes the framework and the model here, intake reuses the
// framework and the answers instead of asking them again, and every question a stage asks is recorded as a
// decision. It never holds a secret: the OpenRouter API key stays in credentials.json.
type ProjectConfig struct {
	SchemaVersion int               `json:"schema_version"`
	Framework     string            `json:"framework,omitempty"` // the only place of the framework; fixed after the first login
	Model         string            `json:"model,omitempty"`
	Models        ProjectModels     `json:"models,omitzero"`
	Preferences   map[string]string `json:"preferences,omitempty"`
	Answers       []ConfigAnswer    `json:"answers"`
	Decisions     []ConfigDecision  `json:"decisions"`
}

// ProjectModels is the optional models block of .forge/config.json (S07 step 6): one model per job. A blank value
// means default, and a blank default means the login model.
type ProjectModels struct {
	Default  string `json:"default,omitempty"`
	Design   string `json:"design,omitempty"`
	Build    string `json:"build,omitempty"`
	Review   string `json:"review,omitempty"`
	Stronger string `json:"stronger,omitempty"`
}

// ConfigAnswer is one answer the user gave, keyed by its intake slot or by its question text. It mirrors the
// saved answer in .forge/answers.json, so the project has one configuration file that holds every input.
type ConfigAnswer struct {
	Slot       string   `json:"slot,omitempty"`
	Goal       string   `json:"goal,omitempty"`
	Question   string   `json:"question,omitempty"`
	Values     []string `json:"values"`
	Assumed    bool     `json:"assumed,omitempty"`
	AnsweredAt string   `json:"answered_at,omitempty"`
}

// ConfigDecision is one question a stage asked and the answer the user gave: signing the intent, picking a design
// variant, deciding a research gap, accepting a simulation, and so on. It is the project's record of every major
// decision and change, kept in .forge/config.json.
type ConfigDecision struct {
	ID         string   `json:"id"`
	Slot       string   `json:"slot,omitempty"`
	Question   string   `json:"question,omitempty"`
	Values     []string `json:"values"`
	AnsweredAt string   `json:"answered_at,omitempty"`
}
