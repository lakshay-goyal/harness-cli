package bench_test

import (
	"strings"
	"testing"
	"time"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	bench "harness_cli/internal/services/bench"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/shared"
)

// T6: with no live measurements the thinking proof is honestly not_run with the action to take.
func TestSlice27ThinkingProofWithoutLiveRunIsNotRunWithAction(t *testing.T) {
	proof := bench.EvaluateThinkingProof(bench.ThinkingProofInput{Measured: false})
	if proof.Status != bench.ThinkingProofNotRun || proof.Reason == "" || !strings.Contains(proof.Reason, "live bench was not run") {
		t.Errorf("expected not_run with reason, got %+v", proof)
	}
	if !strings.Contains(proof.Action, "forge bench") {
		t.Errorf("expected the action to run the live bench, got %q", proof.Action)
	}
}

// T6, S09-080: thinking tokens halved and pass rate not lower passes; either failing fails the proof.
func TestSlice27ThinkingProofHalvedTokensAndPassNotLower(t *testing.T) {
	passed := bench.EvaluateThinkingProof(bench.ThinkingProofInput{
		Measured: true, BaselineThinkingTokens: 4000, CandidateThinkingTokens: 2000,
		BaselinePassRate: 0.80, CandidatePassRate: 0.80,
	})
	if passed.Status != bench.ThinkingProofPassed || !passed.TokensHalved || !passed.PassRateNotLower {
		t.Errorf("expected passed with halved tokens and same pass rate, got %+v", passed)
	}
	notHalved := bench.EvaluateThinkingProof(bench.ThinkingProofInput{
		Measured: true, BaselineThinkingTokens: 4000, CandidateThinkingTokens: 2001,
		BaselinePassRate: 0.80, CandidatePassRate: 0.80,
	})
	if notHalved.Status != bench.ThinkingProofFailed || notHalved.TokensHalved {
		t.Errorf("expected 2001 of 4000 to fail the half rule, got %+v", notHalved)
	}
	lostPass := bench.EvaluateThinkingProof(bench.ThinkingProofInput{
		Measured: true, BaselineThinkingTokens: 4000, CandidateThinkingTokens: 1000,
		BaselinePassRate: 0.80, CandidatePassRate: 0.70,
	})
	if lostPass.Status != bench.ThinkingProofFailed || lostPass.PassRateNotLower {
		t.Errorf("expected a lower pass rate to fail, got %+v", lostPass)
	}
}

// T6, S09-082: no single thinking phase is longer than the time limit of its number, on both sides.
func TestSlice27ThinkingPhaseWithinLimitBothSides(t *testing.T) {
	limits := []int{20, 45, 90, 150, 240}
	for index := 0; index < 5; index++ {
		number := index + 1
		atLimit := bench.ThinkingPhaseMeasurement{Task: shared.ThinkingTaskPlanDesign, Number: number, Level: shared.ThinkingLevelMedium, Duration: time.Duration(limits[index]) * time.Second}
		if !bench.ThinkingPhaseWithinLimit(atLimit) {
			t.Errorf("number %d at exactly %d s must be within the limit", number, limits[index])
		}
		overLimit := atLimit
		overLimit.Duration += time.Second
		if bench.ThinkingPhaseWithinLimit(overLimit) {
			t.Errorf("number %d at %d s must be over the limit", number, limits[index]+1)
		}
	}
	offAtLimit := bench.ThinkingPhaseMeasurement{Task: shared.ThinkingTaskForm, Number: 5, Level: shared.ThinkingLevelOff, Duration: 20 * time.Second}
	if !bench.ThinkingPhaseWithinLimit(offAtLimit) {
		t.Errorf("level off must use number 1 limits of 20 s")
	}
	proof := bench.EvaluateThinkingProof(bench.ThinkingProofInput{
		Measured: true, BaselineThinkingTokens: 4000, CandidateThinkingTokens: 1000,
		BaselinePassRate: 0.9, CandidatePassRate: 0.9,
		CandidatePhases: []bench.ThinkingPhaseMeasurement{{
			Task: shared.ThinkingTaskPlanDesign, Number: 2, Level: shared.ThinkingLevelLow, Duration: 46 * time.Second,
		}},
	})
	if proof.Status != bench.ThinkingProofFailed || proof.PhasesWithinTime {
		t.Errorf("expected a phase over its number's limit to fail the proof, got %+v", proof)
	}
}

// T6, S09-081: ten of ten offline bench designs serve every requirement with no unexplained extra step.
func TestSlice27TenOfTenBenchDesignsCoverEveryRequirementOffline(t *testing.T) {
	requests := []string{
		"Email me the latest AI news every morning.",
		"Post my scheduled content to X every weekday.",
		"Send a weekly sales report to my manager.",
		"Alert me on Slack when an overdue invoice appears.",
		"Route new leads from a webhook to the right salesperson.",
		"Summarise support tickets every hour and escalate urgent ones.",
		"Follow up with cold outreach prospects after three days.",
		"Track job applications and remind me of interviews.",
		"Refresh a KPI deck from our board every Monday.",
		"File receipt images into the right expense folders.",
	}
	if len(requests) != 10 {
		t.Fatalf("expected ten bench requests, got %d", len(requests))
	}
	for index, request := range requests {
		intent := &intakemodels.IntentContract{
			SchemaVersion: intakemodels.CurrentIntentSchemaVersion,
			Goal:          request,
			Target:        &sharedmodels.ProductTarget{Framework: intakemodels.FrameworkTypeScript},
			Trigger:       intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule, Every: "1h"},
			Autonomy:      intakemodels.AutonomyApproveEach,
			SuccessCriteria: []intakemodels.SuccessCriterion{
				{ID: "SC1", Text: "every hour", Check: intakemodels.CriterionCheckSimulatedClock},
				{ID: "SC2", Text: "the source the user asked for", Check: intakemodels.CriterionCheckDeterministic},
				{ID: "SC3", Text: "send to the user", Check: intakemodels.CriterionCheckDeterministic},
				{ID: "SC4", Text: "I approve each send", Check: intakemodels.CriterionCheckDeterministic},
			},
		}
		plan := designmodels.DesignPlan{
			Plan: []designmodels.DesignPlanStep{
				{Step: "trigger.schedule", Serves: []string{"R1"}, Because: "runs every hour"},
				{Step: "source.read", Serves: []string{"R2"}, Because: "reads the requested source"},
				{Step: "message.send", Serves: []string{"R3"}, Because: "sends the result to the user"},
				{Step: "approval.ask", Serves: []string{"R4"}, Because: "a person approves each send"},
				{Step: "failure_log", Serves: []string{}, Because: "writes a failed send to the failure log"},
			},
			Conflicts: []designmodels.DesignPlanConflict{},
			Missing:   []string{},
		}
		result, err := design.CheckPlanCoversRequest(plan, intent)
		if err != nil {
			t.Errorf("bench request %d (%q): expected every requirement served, got %v", index+1, request, err)
			continue
		}
		if result.Covered != 4 || result.Total != 4 || len(result.NotAskedFor) != 0 {
			t.Errorf("bench request %d: expected 4/4 and no unexplained extra step, got %+v", index+1, result)
		}
	}
}
