package testutil

import (
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
)

// NewXPostingIntent returns the intent that S05's x-posting spec was written for, as a new struct on every call:
// autonomy L1, one non-financial irreversible action, and the success criteria SC1, SC2 and SC3 that the spec's
// nodes cover.
func NewXPostingIntent() *intakemodels.IntentContract {
	return &intakemodels.IntentContract{
		SchemaVersion: intakemodels.CurrentIntentSchemaVersion,
		Goal:          "Post my content calendar to X three times a weekday",
		OwnerTimezone: "Europe/London",
		Trigger:       intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule, Cron: "0 9,13,18 * * 1-5"},
		Autonomy:      intakemodels.AutonomyApproveEach,
		IrreversibleActions: []intakemodels.IrreversibleAction{
			{Action: "publish a post on X", Financial: false},
		},
		SuccessCriteria: []intakemodels.SuccessCriterion{
			{ID: fixtureCriterionOneID, Text: "every queued row that is due is posted", Check: intakemodels.CriterionCheckDeterministic},
			{ID: secondCriterionID, Text: "no row is posted twice", Check: intakemodels.CriterionCheckDeterministic},
			{ID: fixtureCriterionThreeID, Text: "drafts match the brand voice", Check: intakemodels.CriterionCheckJudge, Rubric: "rubrics/voice.md"},
		},
		Budget:        intakemodels.IntentBudget{LLMUSDPerMonth: 15},
		FailurePolicy: intakemodels.FailurePolicy{Notify: "email", On: []string{"auth_error"}},
	}
}

// NewXPostingClaims returns claim C7, the verified platform claim that the publish node's rate_limit binds,
// as a new slice on every call. It is fixture text only and states no real limit.
func NewXPostingClaims() []researchmodels.Claim {
	return []researchmodels.Claim{
		{
			ID:    "C7",
			Facet: researchmodels.ClaimFacetPlatform,
			Fact:  "The X API limits how many posts one user can create in each 15-minute window",
			Level: researchmodels.ClaimLevelMust,
			Sources: []researchmodels.ClaimSource{
				{
					URL:       "https://example.com/x-api/rate-limits",
					Quote:     "Posts are limited per user per 15-minute window",
					Retrieved: "2026-11-27",
					Published: "2026-06",
					Primary:   true,
				},
			},
			Corroboration: 1,
			Confidence:    researchmodels.ClaimConfidenceHigh,
			AppliesTo:     []string{fixturePublishNodeID},
			Status:        researchmodels.ClaimStatusVerified,
			SchemaVersion: researchmodels.CurrentClaimSchemaVersion,
		},
	}
}
