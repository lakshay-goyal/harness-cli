package testutil

import "harness_cli/internal/models"

// NewXPostingIntent returns the intent that S05's x-posting spec was written for, as a new struct on every call:
// autonomy L1, one non-financial irreversible action, and the success criteria SC1, SC2 and SC3 that the spec's
// nodes cover.
func NewXPostingIntent() *models.IntentContract {
	return &models.IntentContract{
		SchemaVersion: models.CurrentIntentSchemaVersion,
		Goal:          "Post my content calendar to X three times a weekday",
		OwnerTimezone: "Europe/London",
		Trigger:       models.IntentTrigger{Type: models.IntentTriggerSchedule, Cron: "0 9,13,18 * * 1-5"},
		Autonomy:      models.AutonomyApproveEach,
		IrreversibleActions: []models.IrreversibleAction{
			{Action: "publish a post on X", Financial: false},
		},
		SuccessCriteria: []models.SuccessCriterion{
			{ID: fixtureCriterionOneID, Text: "every queued row that is due is posted", Check: models.CriterionCheckDeterministic},
			{ID: "SC2", Text: "no row is posted twice", Check: models.CriterionCheckDeterministic},
			{ID: fixtureCriterionThreeID, Text: "drafts match the brand voice", Check: models.CriterionCheckJudge, Rubric: "rubrics/voice.md"},
		},
		Budget:        models.IntentBudget{LLMUSDPerMonth: 15},
		FailurePolicy: models.FailurePolicy{Notify: "email", On: []string{"auth_error"}},
	}
}

// NewXPostingClaims returns claim C7, the verified platform claim that the publish node's rate_limit binds,
// as a new slice on every call. It is fixture text only and states no real limit.
func NewXPostingClaims() []models.Claim {
	return []models.Claim{
		{
			ID:    "C7",
			Facet: models.ClaimFacetPlatform,
			Claim: "The X API limits how many posts one user can create in each 15-minute window",
			Level: models.ClaimLevelMust,
			Sources: []models.ClaimSource{
				{
					URL:       "https://example.com/x-api/rate-limits",
					Quote:     "Posts are limited per user per 15-minute window",
					Retrieved: "2026-11-27",
					Published: "2026-06",
					Primary:   true,
				},
			},
			Corroboration: 1,
			Confidence:    models.ClaimConfidenceHigh,
			AppliesTo:     []string{fixturePublishNodeID},
			Status:        models.ClaimStatusVerified,
			SchemaVersion: models.CurrentClaimSchemaVersion,
		},
	}
}
