package monitordtos

// NorthStarDTO is what `forge metrics north-star` prints.
type NorthStarDTO struct {
	MeasuredAt  string                 `json:"measured_at"` // RFC 3339 UTC
	KeepDays    int                    `json:"keep_days"`
	Generated   int                    `json:"generated"`
	Eligible    int                    `json:"eligible"`
	Kept        int                    `json:"kept"`
	TooYoung    int                    `json:"too_young"`
	NotDeployed int                    `json:"not_deployed"`
	Rate        *float64               `json:"rate"`
	RateText    string                 `json:"rate_text"` // "67% (2 of 3 eligible)" or "no eligible workflows yet"
	Workflows   []NorthStarWorkflowDTO `json:"workflows"`
}

// NorthStarWorkflowDTO is one workflow of the report.
type NorthStarWorkflowDTO struct {
	Directory  string              `json:"directory"`
	Name       string              `json:"name"`
	Status     string              `json:"status"`
	DeployedAt string              `json:"deployed_at,omitempty"`
	AgeDays    int                 `json:"age_days"`
	EligibleAt string              `json:"eligible_at,omitempty"`
	Checks     []NorthStarCheckDTO `json:"checks,omitempty"`
	Reasons    []string            `json:"reasons"`
}

// NorthStarCheckDTO is one check of a workflow.
type NorthStarCheckDTO struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}
