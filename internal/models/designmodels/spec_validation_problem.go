package designmodels

// SpecValidationProblem is one rule a workflow spec breaks: where it is and what is wrong.
type SpecValidationProblem struct {
	Path    string `json:"path" yaml:"path"` // for example "nodes[2].effects"
	Message string `json:"message" yaml:"message"`
	// Warning marks a problem that is only a warning: the build still accepts the spec. It is set for a refusal that is
	// new in slice 8 and meets a spec without a target (an older one).
	Warning bool `json:"warning,omitempty" yaml:"warning,omitempty"`
}
