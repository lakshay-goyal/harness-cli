package sharedmodels

// CheckStatus is the result of one check, node, edge, criterion or layer.
type CheckStatus string

// The six statuses a check can have (PRD §10.5).
const (
	CheckStatusPass       CheckStatus = "pass"
	CheckStatusFail       CheckStatus = "fail"
	CheckStatusWarn       CheckStatus = "warn"
	CheckStatusErrorInfra CheckStatus = "error_infra" // the check could not run (infra); never pass, never fail
	CheckStatusUnknown    CheckStatus = "unknown"     // no evidence; never pass
	CheckStatusSkipped    CheckStatus = "skipped"     // not run on purpose
)

// CheckFailure is one failed assertion, with the node it belongs to when there is one.
type CheckFailure struct {
	Assertion string `json:"assertion"`
	Message   string `json:"message"`
	NodeID    string `json:"node_id,omitempty"`
}
