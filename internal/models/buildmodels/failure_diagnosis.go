package buildmodels

// The causes of a failed step (S07 step 3). The first matching rule wins.
const (
	FailureCauseCode        = "code"
	FailureCauseTest        = "test"
	FailureCauseSpec        = "spec"
	FailureCauseTemplate    = "template"
	FailureCauseEnvironment = "environment"
	FailureCauseUnknown     = "unknown"
)

// FailureDiagnosis says why a step failed and who fixes it (S07 step 3).
type FailureDiagnosis struct {
	Cause    string `json:"cause"` // code | test | spec | template | environment | unknown
	NodeID   string `json:"node_id"`
	Evidence string `json:"evidence"` // the shortest deciding line
	Fix      string `json:"fix"`
}
