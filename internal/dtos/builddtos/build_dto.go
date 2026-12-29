package builddtos

// BuildDTO is what `forge build` prints: the outcome, one line per node, the file counts and the cost.
type BuildDTO struct {
	Status            string         `json:"status"`
	FailedNodeID      string         `json:"failed_node_id,omitempty"`
	Workflow          string         `json:"workflow"`
	SpecHash          string         `json:"spec_hash"`
	Nodes             []BuildNodeDTO `json:"nodes"`
	TemplatedFiles    int            `json:"templated_files"`
	LLMFiles          int            `json:"llm_files"`
	TestFiles         int            `json:"test_files"`
	BuilderRuns       int            `json:"builder_runs"`
	CostUSD           string         `json:"cost_usd"`            // "0.73", the known costs only
	UnknownCostTokens int            `json:"unknown_cost_tokens"` // tokens without a known price
	CostText          string         `json:"cost_text"`           // "$0.73 (estimate) + unknown (2000 tokens)"
	CostIsEstimate    bool           `json:"cost_is_estimate"`    // some part comes from a price list
	GateApproved      bool           `json:"gate_approved"`
	Export            BuildExportDTO `json:"export"`
	Secrets           BuildSecretDTO `json:"secrets"`
	Warnings          []string       `json:"warnings"` // build check warnings; the build went on
}

// BuildToolDTO is what the agent's run_build tool returns: what is missing or went wrong, then the build. The order
// matters, because a long tool result is cut at the end.
type BuildToolDTO struct {
	NotFinished  string           `json:"not_finished,omitempty"` // for a product that never ran: what is missing, and how to allow the install
	Failure      *BuildFailureDTO `json:"failure,omitempty"`
	TestStatus   string           `json:"test_status,omitempty"` // "tested" or "converted, not tested"
	TestedFolder string           `json:"tested_folder,omitempty"`
	BuildDTO
}

// BuildFailureDTO is the diagnosis of the step that stopped the build.
type BuildFailureDTO struct {
	Cause    string `json:"cause"`
	NodeID   string `json:"node_id"`
	Evidence string `json:"evidence"`
	Fix      string `json:"fix"`
}

// BuildSecretDTO lists the secret names the user fills in .env after the build (feature 006). Never values.
type BuildSecretDTO struct {
	SecretNames  []string `json:"secret_names"`
	MissingNames []string `json:"missing_names"`
	EnvFile      string   `json:"env_file,omitempty"`
	ExampleFile  string   `json:"example_file,omitempty"`
}

// BuildExportDTO says what the build exported for the framework picked in intake.
type BuildExportDTO struct {
	Framework    string   `json:"framework"`
	Exported     bool     `json:"exported"`
	Directory    string   `json:"directory,omitempty"`
	Files        int      `json:"files"`
	Checked      bool     `json:"checked"`
	BuiltNotRun  bool     `json:"built_not_run"`            // true: the product was never run, because its Python or a package is missing
	NotRunReason string   `json:"not_run_reason,omitempty"` // what is missing
	PortedNodes  []string `json:"ported_nodes"`
	TestedFolder string   `json:"tested_folder,omitempty"`
	TestStatus   string   `json:"test_status,omitempty"`
}

// BuildNodeDTO is one node's line in the build output.
type BuildNodeDTO struct {
	NodeID            string   `json:"node_id"`
	Kind              string   `json:"kind"`
	Action            string   `json:"action"`
	BuilderRuns       int      `json:"builder_runs"`
	CostUSD           string   `json:"cost_usd"`
	UnknownCostTokens int      `json:"unknown_cost_tokens"`
	CostText          string   `json:"cost_text"`        // "$0.73 (estimate) + unknown (2000 tokens)"
	CostIsEstimate    bool     `json:"cost_is_estimate"` // some part comes from a price list
	L1Status          string   `json:"l1_status"`
	Failures          []string `json:"failures"` // "<assertion>: <message>"; never nil
}
