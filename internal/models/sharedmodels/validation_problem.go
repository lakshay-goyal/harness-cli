package sharedmodels

// ValidationProblem is one rule a stored artifact breaks. Path is like "success_criteria[2].rubric".
type ValidationProblem struct {
	Path    string `json:"path" yaml:"path"`
	Message string `json:"message" yaml:"message"`
}
