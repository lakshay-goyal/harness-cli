package deploymodels

import (
	"time"

	"harness_cli/internal/models/verifymodels"
)

// CurrentVersionStoreSchemaVersion is the schema_version of index.json, live.json and meta.json.
const CurrentVersionStoreSchemaVersion = 1

// The bumps a recorded version can have. The first version is always "initial".
const (
	WorkflowVersionBumpInitial = "initial"
	WorkflowVersionBumpMajor   = "major"
	WorkflowVersionBumpMinor   = "minor"
	WorkflowVersionBumpPatch   = "patch"
)

// The kinds of trigger that cause a new version.
const (
	VersionTriggerInitial        = "initial"
	VersionTriggerUserRequest    = "user_request"
	VersionTriggerMonitorAlert   = "monitor_alert"
	VersionTriggerResearchExpiry = "research_expiry"
)

// Live pointer change kinds and rollback causes.
const (
	LiveVersionChangePromote  = "promote"
	LiveVersionChangeRollback = "rollback"
	RollbackCauseUser         = "user"
	RollbackCauseMonitorTrip  = "monitor_trip"
)

// The statuses a version has in forge history.
const (
	VersionStatusLive       = "live"
	VersionStatusRetired    = "retired"
	VersionStatusCandidate  = "candidate"
	VersionStatusIncomplete = "incomplete"
)

// WorkflowVersionNumber is a parsed vMAJOR.MINOR.PATCH.
type WorkflowVersionNumber struct {
	Major int
	Minor int
	Patch int
}

// VersionTrigger is what caused a version: a kind and the text that came with it.
type VersionTrigger struct {
	Kind   string `json:"kind"`
	Detail string `json:"detail,omitempty"`
}

// VersionFileRecord is one stored file of a version and its SHA-256.
type VersionFileRecord struct {
	Path   string `json:"path"`   // relative to versions/<version>/, e.g. "prompts/draft.md"
	SHA256 string `json:"sha256"` // 64 lowercase hex
}

// WorkflowVersionMeta is versions/<version>/meta.json, written last.
type WorkflowVersionMeta struct {
	SchemaVersion int                 `json:"schema_version"`
	Version       string              `json:"version"`
	ParentVersion string              `json:"parent_version,omitempty"`
	Bump          string              `json:"bump"`
	Trigger       VersionTrigger      `json:"trigger"`
	SpecHash      string              `json:"spec_hash"`
	LockHash      string              `json:"lock_hash"` // "" when there was no forge.lock
	Verdict       string              `json:"verdict"`
	Files         []VersionFileRecord `json:"files"` // sorted by Path
	ContentHash   string              `json:"content_hash"`
	CreatedAt     time.Time           `json:"created_at"`
}

// VersionIndexEntry is one number handed out.
type VersionIndexEntry struct {
	Version    string    `json:"version"`
	RecordedAt time.Time `json:"recorded_at"`
}

// VersionIndex is versions/index.json.
type VersionIndex struct {
	SchemaVersion int                 `json:"schema_version"`
	Versions      []VersionIndexEntry `json:"versions"` // in the order handed out
}

// LiveVersionChange is one move of the live pointer.
type LiveVersionChange struct {
	At          time.Time `json:"at"`
	Kind        string    `json:"kind"`                   // promote | rollback
	FromVersion string    `json:"from_version,omitempty"` // "" for the first promote
	ToVersion   string    `json:"to_version"`
	Cause       string    `json:"cause,omitempty"` // rollback only: user | monitor_trip
	Note        string    `json:"note,omitempty"`  // rollback only, untrusted text
}

// LiveVersionPointer is versions/live.json.
type LiveVersionPointer struct {
	SchemaVersion int                 `json:"schema_version"`
	LiveVersion   string              `json:"live_version"`
	UpdatedAt     time.Time           `json:"updated_at"`
	Changes       []LiveVersionChange `json:"changes"`
}

// VersionSourceFile is one file read for a new version (never saved as JSON).
type VersionSourceFile struct {
	Path string // relative to versions/<version>/
	Data []byte
}

// VersionHistoryEntry is one line of forge history.
type VersionHistoryEntry struct {
	Version        string
	Status         string // live | retired | candidate | incomplete
	CreatedAt      time.Time
	Bump           string
	Trigger        VersionTrigger
	ParentVersion  string
	Verdict        string
	ReportLocation string // "" for incomplete versions
	DiffLocation   string // "" when there is no diff.json
}

// VersionHistory is the whole timeline, newest first.
type VersionHistory struct {
	LiveVersion string
	Entries     []VersionHistoryEntry
}

// PromotionEvidence is what the update flow measured outside the report.
type PromotionEvidence struct {
	RegressionTestsRun    int
	RegressionTestsPassed int
	CanaryRunsRequired    int
	CanaryRunsSucceeded   int
	MonitorTripped        bool
}

// PromotionCandidate is the candidate's stored report plus its evidence.
type PromotionCandidate struct {
	Version  string
	Report   *verifymodels.VerifyReport
	Evidence PromotionEvidence
}

// PromotionReason is one failed promotion rule.
type PromotionReason struct {
	Rule   string // one of the PromotionRule… constants
	NodeID string // set for metric rules
	Metric string // metric name, or the criterion id for criterion_regressed
	Detail string // e.g. "candidate 0.88 < live 0.92"
}

// PromotionDecision is the answer of CanPromote.
type PromotionDecision struct {
	Allowed bool
	Reasons []PromotionReason
}

// Promotion rule ids, in evaluation order.
const (
	PromotionRuleCandidateReportMissing    = "candidate_report_missing"
	PromotionRuleCandidateNotVerified      = "candidate_not_verified"
	PromotionRuleMetricMissing             = "metric_missing"
	PromotionRuleMetricNotComparable       = "metric_not_comparable"
	PromotionRuleMetricRegressed           = "metric_regressed"
	PromotionRuleCriterionRegressed        = "criterion_regressed"
	PromotionRuleRegressionEvidenceInvalid = "regression_evidence_invalid"
	PromotionRuleRegressionTestsFailed     = "regression_tests_failed"
	PromotionRuleCanaryNotConfigured       = "canary_not_configured"
	PromotionRuleCanaryMonitorTripped      = "canary_monitor_tripped"
	PromotionRuleCanaryIncomplete          = "canary_incomplete"
)
