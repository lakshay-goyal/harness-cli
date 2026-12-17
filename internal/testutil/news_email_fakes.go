package testutil

import (
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
)

// NewNewsEmailIntent returns the S05 demo news-email request as a signed-ready intent for tests.
func NewNewsEmailIntent() *intakemodels.IntentContract {
	return &intakemodels.IntentContract{
		SchemaVersion: intakemodels.CurrentIntentSchemaVersion,
		Goal:          "Every hour, email me a summary of new AI news, but let me approve each email first.",
		Target:        &sharedmodels.ProductTarget{Framework: intakemodels.FrameworkTypeScript, Hosting: sharedmodels.HostingThisComputer},
		OwnerTimezone: "Europe/London",
		Trigger:       intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule, Every: "1h"},
		Autonomy:      intakemodels.AutonomyApproveEach,
		SuccessCriteria: []intakemodels.SuccessCriterion{
			{ID: "SC1", Text: "new AI news is collected and filtered without repeats", Check: intakemodels.CriterionCheckDeterministic},
			{ID: secondCriterionID, Text: "the summary is emailed only after approval", Check: intakemodels.CriterionCheckDeterministic},
			{ID: "SC3", Text: "a failed send is written to the failure log", Check: intakemodels.CriterionCheckDeterministic},
		},
		Budget:        intakemodels.IntentBudget{LLMUSDPerMonth: 15},
		FailurePolicy: intakemodels.FailurePolicy{Notify: "email", On: []string{"auth_error"}},
	}
}
