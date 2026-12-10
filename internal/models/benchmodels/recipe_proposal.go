package benchmodels

import (
	"time"

	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
)

// CurrentRecipeProposalSchemaVersion is the version of the proposal file front matter.
const CurrentRecipeProposalSchemaVersion = 1

// Proposal statuses.
const (
	ProposalStatusPending  = "pending"
	ProposalStatusApproved = "approved"
	ProposalStatusRejected = "rejected"
	ProposalStatusStale    = "stale"
)

// Where an addition goes in the recipe front matter.
const (
	ProposalTargetChecklist   = "checklist"
	ProposalTargetKnownLimits = "known_limits"
)

// Review answers.
const (
	ProposalAnswerApprove = "approve"
	ProposalAnswerReject  = "reject"
	ProposalAnswerLater   = "later"
)

// RecipeProposal is one proposed recipe update, saved as proposals/recipes/<recipe id>/<target version>.md.
type RecipeProposal struct {
	SchemaVersion int                `json:"schema_version" yaml:"schema_version"`
	ID            string             `json:"id" yaml:"id"` // "social/x-posting/v1.1.0"
	RecipeID      string             `json:"recipe_id" yaml:"recipe_id"`
	BaseVersion   string             `json:"base_version" yaml:"base_version"`
	BaseHash      string             `json:"base_hash" yaml:"base_hash"` // Recipe.ContentHash: 64 lowercase hex, no prefix
	TargetVersion string             `json:"target_version" yaml:"target_version"`
	Status        string             `json:"status" yaml:"status"`
	CreatedAt     time.Time          `json:"created_at" yaml:"created_at"`
	DecidedAt     *time.Time         `json:"decided_at,omitempty" yaml:"decided_at,omitempty"`
	RejectReason  string             `json:"reject_reason,omitempty" yaml:"reject_reason,omitempty"`
	Additions     []ProposedAddition `json:"additions" yaml:"additions"`
}

// ProposedAddition is one recurring claim proposed as a new recipe entry.
type ProposedAddition struct {
	Signature  string   `json:"signature" yaml:"signature"` // 64 lowercase hex
	Target     string   `json:"target" yaml:"target"`       // checklist | known_limits
	Text       string   `json:"text" yaml:"text"`
	Level      string   `json:"level" yaml:"level"`
	Facet      string   `json:"facet" yaml:"facet"`
	RunCount   int      `json:"run_count" yaml:"run_count"`
	Projects   []string `json:"projects" yaml:"projects"`       // absolute folders, scan order
	SourceURLs []string `json:"source_urls" yaml:"source_urls"` // at most 5, first-seen order
}

// ProjectEvidence is what one scanned project offers: its pinned recipes and its claims.
type ProjectEvidence struct {
	Directory     string
	PinnedRecipes []sharedmodels.LockedItem // from forge.lock; nil when the lock is missing
	LockMissing   bool
	Claims        []researchmodels.Claim
}

// RecipePromotionResult is the outcome of one `forge recipes promote` run.
type RecipePromotionResult struct {
	ProjectsScanned  int
	SkippedProjects  []SkippedProject
	CreatedProposals []CreatedProposal
	StaleProposals   []string // proposal ids
	HeldBackRecipes  []HeldBackRecipe
	Decisions        []ProposalDecision
}

// SkippedProject is a scanned project that gave no evidence, with the reason.
type SkippedProject struct{ Directory, Reason string }

// CreatedProposal is one proposal file saved by detection.
type CreatedProposal struct {
	ProposalID    string
	Location      string // absolute path of the .md file
	AdditionCount int
	DeferredCount int
}

// HeldBackRecipe is a recipe that had candidates but got no new proposal, with the reason.
type HeldBackRecipe struct{ RecipeID, Reason string }

// ProposalDecision is the review outcome of one pending proposal.
type ProposalDecision struct {
	ProposalID     string
	Status         string // approved | rejected | pending | stale
	RecipeLocation string // absolute path of the written RECIPE.md; "" unless approved
}
