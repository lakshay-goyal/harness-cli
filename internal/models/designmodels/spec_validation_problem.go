package designmodels

// SpecValidationProblem is one rule a workflow spec breaks: where it is and what is wrong.
type SpecValidationProblem struct {
	Path    string `json:"path" yaml:"path"` // for example "nodes[2].effects"
	Message string `json:"message" yaml:"message"`
}
