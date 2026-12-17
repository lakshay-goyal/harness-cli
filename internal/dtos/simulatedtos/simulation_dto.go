package simulatedtos

// SimulationDTO is what `forge simulate` prints: the forecast, the metrics and every ledger assertion.
type SimulationDTO struct {
	RunID      string                   `json:"run_id"`
	Window     string                   `json:"window"`
	TimeZone   string                   `json:"time_zone"`
	Seed       int64                    `json:"seed"`
	Faults     bool                     `json:"faults"`
	Status     string                   `json:"status"`
	ExitCode   int                      `json:"harness_exit_code"` // how the generated project ended: 0 completed, 1 aborted, 2 refused, 4 runs failed
	Metrics    map[string]string        `json:"metrics"`
	Timeline   []string                 `json:"timeline"` // "On Mon 30 Nov 09:00 it would call x.posts.create (node publish): {…}"
	Assertions []SimulationAssertionDTO `json:"assertions"`
	Notes      []string                 `json:"notes"`
	Directory  string                   `json:"directory"` // ".forge/sim/<run-id>/"
	Proof      *ProofSheetDTO           `json:"proof,omitempty"`
}

// ProofSheetDTO is the S06 proof sheet as `forge simulate` prints it.
type ProofSheetDTO struct {
	Header         string        `json:"header"`
	Product        string        `json:"product"`
	Framework      string        `json:"framework"`
	FrameworkSteps int           `json:"framework_steps"`
	Rows           []ProofRowDTO `json:"rows"`
	Notes          []string      `json:"notes,omitempty"`
}

// ProofRowDTO is one proof sheet row: label, passed/failed/not_done status and the reason.
type ProofRowDTO struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// SimulationAssertionDTO is one ledger assertion as printed.
type SimulationAssertionDTO struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Text     string `json:"text"`
	Observed string `json:"observed"`
	Message  string `json:"message"`
}
