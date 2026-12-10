package benchdtos

// RecipePromotionDTO is what `forge recipes promote --json` prints.
type RecipePromotionDTO struct {
	ProjectsScanned  int                   `json:"projects_scanned"`
	SkippedProjects  []SkippedProjectDTO   `json:"skipped_projects"`
	CreatedProposals []CreatedProposalDTO  `json:"created_proposals"`
	StaleProposals   []string              `json:"stale_proposals"`
	HeldBackRecipes  []HeldBackRecipeDTO   `json:"held_back_recipes"`
	Decisions        []ProposalDecisionDTO `json:"decisions"`
}

// SkippedProjectDTO is one scanned project that gave no evidence.
type SkippedProjectDTO struct {
	Directory string `json:"directory"`
	Reason    string `json:"reason"`
}

// CreatedProposalDTO is one proposal file saved by this run.
type CreatedProposalDTO struct {
	ProposalID    string `json:"proposal_id"`
	Location      string `json:"location"`
	AdditionCount int    `json:"addition_count"`
	DeferredCount int    `json:"deferred_count"`
}

// HeldBackRecipeDTO is one recipe that got no new proposal, with the reason.
type HeldBackRecipeDTO struct {
	RecipeID string `json:"recipe_id"`
	Reason   string `json:"reason"`
}

// ProposalDecisionDTO is the review outcome of one proposal.
type ProposalDecisionDTO struct {
	ProposalID     string `json:"proposal_id"`
	Status         string `json:"status"`
	RecipeLocation string `json:"recipe_location,omitempty"`
}
