package bench_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/benchrepositories"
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
	measure := bench.ThinkingProofMeasure(proof)
	if measure.Name != bench.MeasureThinkingProof || measure.Outcome != benchmodels.MeasureOutcomeNotMeasured || !strings.Contains(measure.Reason, "forge bench") {
		t.Errorf("expected the NOT_RUN proof surfaced as a not_measured measure with its action, got %+v", measure)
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

// T6, S09-081: ten of ten real bench tasks have designs that serve every requirement; extra steps are flagged.
func TestSlice27TenOfTenBenchDesignsCoverEveryRequirementOffline(t *testing.T) {
	tasks := benchrepositories.NewBenchTaskRepository(assets.BenchTaskFiles, assets.BenchTaskDirectory)
	seenTasks := map[string]bool{}
	for _, taskID := range benchmodels.BenchTenTaskIDs() {
		task, err := tasks.FindTask(taskID)
		if err != nil {
			t.Fatalf("load real bench task %s: %v", taskID, err)
		}
		if task.ReferenceSpec == nil {
			t.Fatalf("bench task %s has no reference design", taskID)
		}
		intent, plan, uncovered := slice27IntentAndPlanFromBenchTask(task)
		result, checkErr := design.CheckPlanCoversRequest(plan, intent)
		if checkErr != nil {
			t.Errorf("bench task %s: expected every requirement served, got %v (%v)", taskID, checkErr, result.FailedPoints)
			continue
		}
		if result.Covered != result.Total || result.Total == 0 || len(result.NotAskedFor) != 0 {
			t.Errorf("bench task %s: expected full coverage and no extra step, got %+v", taskID, result)
		}
		// An invented extra step containing the word retry is still flagged, not treated as safety.
		extra := plan
		extra.Plan = append(append([]designmodels.DesignPlanStep{}, plan.Plan...), designmodels.DesignPlanStep{
			Step: "weekly marketing retry report", Serves: []string{}, Because: "sends a weekly marketing report and retries it",
		})
		extraResult, extraErr := design.CheckPlanCoversRequest(extra, intent)
		if extraErr != nil || len(extraResult.NotAskedFor) != 1 {
			t.Errorf("bench task %s: expected extra marketing step flagged not asked for, got %v %v", taskID, extraErr, extraResult.NotAskedFor)
		}
		// Every uncovered non-safety reference node (serves left empty) must be flagged as not asked for.
		for _, uncoveredStep := range uncovered {
			extra := plan
			extra.Plan = append(append([]designmodels.DesignPlanStep{}, plan.Plan...), uncoveredStep)
			flagged, flagErr := design.CheckPlanCoversRequest(extra, intent)
			if flagErr != nil || !containsNotAskedFor(flagged.NotAskedFor, uncoveredStep.Step) {
				t.Errorf("bench task %s: uncovered node %q must be flagged not asked for, got err %v notAsked %v", task.ID, uncoveredStep.Step, flagErr, flagged.NotAskedFor)
			}
		}
		seenTasks[task.ID] = true
	}
	if len(seenTasks) != 10 {
		t.Errorf("expected ten distinct real bench tasks checked, got %d", len(seenTasks))
	}
}

// containsNotAskedFor reports whether the not-asked-for list names a step.
func containsNotAskedFor(steps []string, step string) bool {
	for _, entry := range steps {
		if strings.Contains(entry, step) {
			return true
		}
	}
	return false
}

// slice27IntentAndPlanFromBenchTask turns one real bench task and its reference spec into an intent and plan.
// Steps with no requirement are left with empty serves: a named safety step stays in the green plan, any other
// uncovered node is returned separately and must be flagged as not asked for.
func slice27IntentAndPlanFromBenchTask(task *benchmodels.BenchTask) (*intakemodels.IntentContract, designmodels.DesignPlan, []designmodels.DesignPlanStep) {
	reference := task.ReferenceSpec
	autonomy := intakemodels.AutonomyAutomatic
	hasHuman := false
	coverOrder := []string{}
	coverSeen := map[string]bool{}
	for _, node := range reference.Nodes {
		if node.Kind == designmodels.NodeKindHuman {
			hasHuman = true
		}
		for _, cover := range node.Covers {
			if !coverSeen[cover] {
				coverSeen[cover] = true
				coverOrder = append(coverOrder, cover)
			}
		}
	}
	if hasHuman {
		autonomy = intakemodels.AutonomyApproveEach
	}
	if len(coverOrder) == 0 {
		coverOrder = []string{"SC1"}
	}
	criteria := []intakemodels.SuccessCriterion{}
	coverToR := map[string]string{}
	hiddenRequirementTexts := []string{}
	if task.Persona != nil {
		for _, hidden := range task.Persona.HiddenRequirements {
			hiddenRequirementTexts = append(hiddenRequirementTexts, hidden.Text)
		}
	}
	for index, cover := range coverOrder {
		text := task.Request
		if index < len(hiddenRequirementTexts) {
			text = hiddenRequirementTexts[index]
		}
		id := fmt.Sprintf("SC%d", index+1)
		criteria = append(criteria, intakemodels.SuccessCriterion{ID: id, Text: text, Check: intakemodels.CriterionCheckDeterministic})
		coverToR[cover] = fmt.Sprintf("R%d", index+1)
	}
	approvalR := ""
	if hasHuman {
		approvalR = fmt.Sprintf("R%d", len(criteria))
	}
	trigger := intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule}
	if reference.Trigger.Type == designmodels.SpecTriggerSchedule {
		trigger.Every = reference.Trigger.Every
		trigger.Cron = reference.Trigger.Cron
		if trigger.Every == "" && trigger.Cron == "" {
			trigger.Every = "1h"
		}
	}
	intent := &intakemodels.IntentContract{
		SchemaVersion:   intakemodels.CurrentIntentSchemaVersion,
		Goal:            task.Request,
		Target:          &sharedmodels.ProductTarget{Framework: intakemodels.FrameworkTypeScript},
		Trigger:         trigger,
		Autonomy:        autonomy,
		SuccessCriteria: criteria,
	}
	steps := []designmodels.DesignPlanStep{}
	uncovered := []designmodels.DesignPlanStep{}
	assignedByOrder := map[string][]string{}
	if len(coverOrder) == 1 && coverOrder[0] == "SC1" && !hasAnyCover(reference) {
		// Real tasks without covers: assign the first real non-human nodes one-to-one to the requirements.
		requirementIndex := 0
		for _, node := range reference.Nodes {
			if node.Kind == designmodels.NodeKindHuman || requirementIndex >= len(criteria) {
				continue
			}
			assignedByOrder[node.ID] = []string{fmt.Sprintf("R%d", requirementIndex+1)}
			requirementIndex++
		}
	}
	for _, node := range reference.Nodes {
		if node.Kind == designmodels.NodeKindHuman {
			steps = append(steps, designmodels.DesignPlanStep{Step: node.ID, Serves: []string{approvalR}, Because: "a person approves before the external write"})
			continue
		}
		serves := []string{}
		for _, cover := range node.Covers {
			if mapped, found := coverToR[cover]; found {
				serves = append(serves, mapped)
			}
		}
		if len(serves) == 0 {
			serves = assignedByOrder[node.ID]
		}
		if len(serves) > 0 {
			steps = append(steps, designmodels.DesignPlanStep{Step: node.ID, Serves: serves, Because: "step " + node.ID + " serves the request"})
			continue
		}
		if node.ID == "log" || node.ID == "log_failure" || node.ID == "failure_log" {
			steps = append(steps, designmodels.DesignPlanStep{Step: "failure_log", Serves: []string{}, Because: "writes a failed send to the failure log"})
			continue
		}
		uncovered = append(uncovered, designmodels.DesignPlanStep{Step: node.ID, Serves: []string{}, Because: "reference node " + node.ID})
	}
	return intent, designmodels.DesignPlan{Plan: steps, Conflicts: []designmodels.DesignPlanConflict{}, Missing: []string{}}, uncovered
}

// hasAnyCover reports whether any reference node names a requirement cover.
func hasAnyCover(reference *designmodels.WorkflowSpec) bool {
	for _, node := range reference.Nodes {
		if len(node.Covers) > 0 {
			return true
		}
	}
	return false
}

// T6: baseline phases are checked too, and an earlier failure reason is kept when another check fails.
func TestSlice27FixThinkingProofChecksBaselinePhasesAndKeepsReasons(t *testing.T) {
	proof := bench.EvaluateThinkingProof(bench.ThinkingProofInput{
		Measured: true, BaselineThinkingTokens: 4000, CandidateThinkingTokens: 1000,
		BaselinePassRate: 0.9, CandidatePassRate: 0.9,
		BaselinePhases: []bench.ThinkingPhaseMeasurement{{Task: shared.ThinkingTaskPlanDesign, Number: 2, Level: shared.ThinkingLevelLow, Duration: 46 * time.Second}},
	})
	if proof.Status != bench.ThinkingProofFailed || proof.PhasesWithinTime {
		t.Errorf("expected a baseline phase over its number's limit to fail, got %+v", proof)
	}
	both := bench.EvaluateThinkingProof(bench.ThinkingProofInput{
		Measured: true, BaselineThinkingTokens: 4000, CandidateThinkingTokens: 4000,
		BaselinePassRate: 0.9, CandidatePassRate: 0.8,
		CandidatePhases: []bench.ThinkingPhaseMeasurement{{Task: shared.ThinkingTaskPlanDesign, Number: 2, Level: shared.ThinkingLevelLow, Duration: 46 * time.Second}},
	})
	if both.Status != bench.ThinkingProofFailed || !strings.Contains(both.Reason, "thinking tokens") || !strings.Contains(both.Reason, "pass rate") {
		t.Errorf("expected all failure reasons kept, got %+v", both)
	}
}

// m3: the scorecard production measures include the thinking proof NOT_RUN with its action.
func TestSlice27FixBenchMeasuresSurfaceThinkingProofNotRun(t *testing.T) {
	measures := bench.EvaluateMeasures(bench.ScoreMeasureInput{})
	found := false
	for _, measure := range measures {
		if measure.Name == bench.MeasureThinkingProof {
			found = true
			if measure.Outcome != benchmodels.MeasureOutcomeNotMeasured || !strings.Contains(measure.Reason, "forge bench") {
				t.Errorf("expected NOT_RUN thinking proof measure with action, got %+v", measure)
			}
		}
	}
	if !found {
		t.Errorf("expected the thinking proof measure in the bench measures, got %+v", measures)
	}
}
