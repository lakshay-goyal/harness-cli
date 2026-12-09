package dtos

// DesignResultDTO is what `forge design` prints: the variants, the recommendation and the pick.
type DesignResultDTO struct {
	DesignRunID string              `json:"design_run_id"`
	Variants    []VariantSummaryDTO `json:"variants"`
	Recommended string              `json:"recommended"`
	Picked      string              `json:"picked"`
	SpecPath    string              `json:"spec_path"` // ".forge/spec.yaml" when picked, else ""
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
