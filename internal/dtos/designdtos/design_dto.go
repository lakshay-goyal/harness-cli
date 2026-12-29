package designdtos

// DesignResultDTO is what `forge design` prints and the agent's run_design tool returns: the pick, the recommendation,
// the flow story, framework note, checks line and variants. The pick comes first, because a long tool result is cut at
// the end.
type DesignResultDTO struct {
	Picked        string              `json:"picked"`
	Recommended   string              `json:"recommended"`
	SpecPath      string              `json:"spec_path"` // ".forge/spec.yaml" when picked, else ""
	DesignRunID   string              `json:"design_run_id"`
	FlowStory     string              `json:"flow_story"`
	FrameworkNote string              `json:"framework_note"`
	ChecksLine    string              `json:"checks_line"`
	Warnings      []string            `json:"warnings,omitempty"` // for example an agent step that needs test cases
	Variants      []VariantSummaryDTO `json:"variants"`
}

// VariantSummaryDTO is one row of the variant table.
type VariantSummaryDTO struct {
	Letter         string   `json:"letter"`
	Style          string   `json:"style"`
	Title          string   `json:"title"`
	Score          float64  `json:"score"`
	CostText       string   `json:"cost_text"`        // "$2.10/mo" | "cost unknown"
	MonthlyCostUSD *float64 `json:"monthly_cost_usd"` // null when unknown
	ApprovalsText  string   `json:"approvals_text"`
	LintText       string   `json:"lint_text"`
	ReviewText     string   `json:"review_text"`
	Pickable       bool     `json:"pickable"`
	NodeCount      int      `json:"node_count"`
	SchemaNote     string   `json:"schema_note,omitempty"` // "Schema names corrected: digest is now Digest."
}

// PickResultDTO is what `forge design pick` prints.
type PickResultDTO struct {
	Picked   string `json:"picked"`
	SpecPath string `json:"spec_path"`
	Gate     string `json:"gate"`
}

// VariantDiffDTO is what `forge diff` prints: two variants side by side and their differences.
type VariantDiffDTO struct {
	Left             VariantSummaryDTO        `json:"left"`
	Right            VariantSummaryDTO        `json:"right"`
	Criteria         []CriterionComparisonDTO `json:"criteria"`
	NodesOnlyInLeft  []string                 `json:"nodes_only_in_left"`
	NodesOnlyInRight []string                 `json:"nodes_only_in_right"`
	ChangedNodes     []NodeFieldChangeDTO     `json:"changed_nodes"`
	EdgesOnlyInLeft  []string                 `json:"edges_only_in_left"`
	EdgesOnlyInRight []string                 `json:"edges_only_in_right"`
}

// CriterionComparisonDTO is one design criterion of both variants.
type CriterionComparisonDTO struct {
	Criterion  string   `json:"criterion"`
	Weight     int      `json:"weight"`
	LeftScore  *float64 `json:"left_score"` // null when the criterion is missing
	RightScore *float64 `json:"right_score"`
}

// NodeFieldChangeDTO names the fields of one node that differ between the two variants.
type NodeFieldChangeDTO struct {
	NodeID string   `json:"node_id"`
	Fields []string `json:"fields"`
}

// DataFlowDTO is one node that sends data off the machine, as shown to the user.
type DataFlowDTO struct {
	NodeID       string   `json:"node_id"`
	NodeKind     string   `json:"node_kind"`
	Category     string   `json:"category"`
	CategoryText string   `json:"category_text"` // "model provider" | "target" | "target via x-api" | "connector x-api" | "declared"
	Hosts        []string `json:"hosts"`
	Fields       []string `json:"fields"`
	Declared     bool     `json:"declared"`
}

// DataHandlingDTO is the data-handling section of one variant.
type DataHandlingDTO struct {
	Variant           string        `json:"variant"`
	Style             string        `json:"style"`
	StaysLocal        bool          `json:"stays_local"`
	Headline          string        `json:"headline"`
	Flows             []DataFlowDTO `json:"flows"`
	UndeclaredNodeIDs []string      `json:"undeclared_node_ids"`
	SpecHash          string        `json:"spec_hash,omitempty"`
	RecordedAt        string        `json:"recorded_at,omitempty"` // RFC 3339 UTC
}

// DisclosedDesignResultDTO is what `forge design --json` prints: the S38 result plus the data handling of every variant.
type DisclosedDesignResultDTO struct {
	DesignResultDTO
	DataHandling []DataHandlingDTO `json:"data_handling"`
	RecordedPath string            `json:"recorded_path"` // ".forge/data_handling.json" when a variant was picked, else ""
}

// DisclosedPickResultDTO is what `forge design pick --json` prints.
type DisclosedPickResultDTO struct {
	PickResultDTO
	DataHandling DataHandlingDTO `json:"data_handling"`
	RecordedPath string          `json:"recorded_path"`
}
