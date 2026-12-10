package designdtos

// SpecDTO is what `forge spec show` prints. Lists are always present (never null in JSON).
type SpecDTO struct {
	Location        string        `json:"location"`
	Path            string        `json:"path"`
	ID              string        `json:"id"`
	Version         int           `json:"version"`
	Intent          string        `json:"intent"`
	TriggerType     string        `json:"trigger_type"`
	TriggerCron     string        `json:"trigger_cron"`
	TriggerEvery    string        `json:"trigger_every"`
	TriggerTimezone string        `json:"trigger_tz"`
	Nodes           []SpecNodeDTO `json:"nodes"`
	Edges           [][2]string   `json:"edges"`
	Secrets         []string      `json:"secrets"` // names only, never values
	ContentHash     string        `json:"content_hash"`
}

// SpecNodeDTO is one node line of `forge spec show`. Effects is "none" when the spec leaves it blank.
type SpecNodeDTO struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Effects string `json:"effects"`
	Uses    string `json:"uses"`
}

// SpecCheckDTO is what `forge spec validate` prints: the OK line, or one line per problem.
// Problems is always present (never null in JSON).
type SpecCheckDTO struct {
	Path        string                     `json:"path"`
	Problems    []SpecValidationProblemDTO `json:"problems"`
	ContentHash string                     `json:"content_hash"`
}

// SpecValidationProblemDTO is one problem line of `forge spec validate`.
type SpecValidationProblemDTO struct {
	Path    string `json:"path"`
	Message string `json:"message"`
}
