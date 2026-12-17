package intake_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/types"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// frameworkChangePrompter answers every confirm question with one scripted answer and records the questions.
type frameworkChangePrompter struct {
	answer    string
	questions []sharedmodels.Question
}

func (prompter *frameworkChangePrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.questions = append(prompter.questions, question)
	return sharedmodels.Answer{QuestionID: question.ID, Values: []string{prompter.answer}}, nil
}

// AsksPerson says the scripted answers stand for a person at the screen.
func (prompter *frameworkChangePrompter) AsksPerson() bool { return true }

// newFrameworkChangeService builds the service that compares config.json with the signed target.
func newFrameworkChangeService(harness *intakeTestHarness) types.FrameworkChangeService {
	return intake.NewFrameworkChangeService(types.IntakeDependencies{
		PhaseService:     harness.phaseService,
		UsePolicyService: harness.policy,
		RecipeService:    harness.recipes,
		SlotEngine:       harness.slotEngine,
		IntentService:    harness.intentService,
		IntentRepository: harness.intentRepository,
		ProfileService:   harness.profiles,
		CoreAdapter:      harness.core,
		EventSink:        harness.sink,
		SavedAnswers:     harness.savedAnswers,
		Config:           harness.config,
	}, testutil.DiscardLogger(), testutil.FixedClock())
}

// signedN8nProject is a project signed for n8n whose phases up to build passed, with an old n8n product folder.
func signedN8nProject(t *testing.T) (*intakeTestHarness, string) {
	t.Helper()
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	requireNoError(t, harness.config.SetPreferences(map[string]string{"framework": "n8n"}), "saving the login framework")
	intent := intakeSignableIntent()
	intent.Assumptions[0].Value = "n8n"
	intent.Target = &sharedmodels.ProductTarget{Framework: "n8n", Hosting: "n8n_self_hosted"}
	signedHash := harness.saveSignedIntent(t, intent)
	for _, phaseGate := range sharedmodels.PipelinePhases() {
		if phaseGate.Phase == sharedmodels.PhaseVerify {
			break
		}
		requireNoError(t, harness.phaseService.StartPhase(phaseGate.Phase), "starting "+string(phaseGate.Phase))
		gate := sharedmodels.GateRecord{Gate: phaseGate.Gate, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser}
		requireNoError(t, harness.phaseService.RecordGate(gate), "approving "+string(phaseGate.Gate))
		requireNoError(t, harness.phaseService.CompletePhase(phaseGate.Phase), "completing "+string(phaseGate.Phase))
	}
	requireNoError(t, harness.memoryStore.WriteFile("exports/n8n/workflow.json", []byte(`{"nodes":[],"connections":{}}`)), "writing the old product")
	return harness, signedHash
}

// editFrameworkInConfig does what a user does by hand: it writes another framework into config.json.
func editFrameworkInConfig(t *testing.T, harness *intakeTestHarness, framework string) {
	t.Helper()
	text := `{"schema_version":1,"framework":"` + framework + `","answers":[],"decisions":[]}`
	requireNoError(t, harness.memoryStore.WriteFile("config.json", []byte(text)), "editing config.json")
}

// T6 (S01-038..046): config and signed target agree, so nothing is asked and nothing changes.
func TestFrameworkChangeServiceDoesNothingWhenConfigMatchesTheSignedTarget(t *testing.T) {
	harness, _ := signedN8nProject(t)
	before := harness.fileBytes(t, "intent.yaml")
	prompter := &frameworkChangePrompter{answer: "yes"}

	err := newFrameworkChangeService(harness).CheckFrameworkBeforeStage(context.Background(), prompter)

	requireNoError(t, err, "CheckFrameworkBeforeStage")
	if len(prompter.questions) != 0 || !bytes.Equal(before, harness.fileBytes(t, "intent.yaml")) {
		t.Errorf("questions = %d, intent changed = %v; want neither", len(prompter.questions), !bytes.Equal(before, harness.fileBytes(t, "intent.yaml")))
	}
}

// T6: an unknown name stops Forge, lists the six names and asks nothing.
func TestFrameworkChangeServiceStopsOnAnUnknownNameAndListsTheSix(t *testing.T) {
	harness, _ := signedN8nProject(t)
	editFrameworkInConfig(t, harness, "cobol")
	prompter := &frameworkChangePrompter{answer: "yes"}

	err := newFrameworkChangeService(harness).CheckFrameworkBeforeStage(context.Background(), prompter)

	if errorCodeOf(err) != "unknown_framework" {
		t.Fatalf("err = %v, want unknown_framework", err)
	}
	requireExitCode(t, err, 2)
	for _, name := range intakemodels.FrameworkOptions() {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q does not list %q", err.Error(), name)
		}
	}
	if len(prompter.questions) != 0 {
		t.Errorf("asked %d questions, want none", len(prompter.questions))
	}
}

// T6: after yes the new target is written and signed again, design and build are stale, the old folder stays.
func TestFrameworkChangeServiceYesWritesTheNewTargetAndSignsAgain(t *testing.T) {
	harness, oldHash := signedN8nProject(t)
	editFrameworkInConfig(t, harness, "crewai")
	prompter := &frameworkChangePrompter{answer: sharedmodels.ConfirmAnswerYes}

	err := newFrameworkChangeService(harness).CheckFrameworkBeforeStage(context.Background(), prompter)

	requireNoError(t, err, "CheckFrameworkBeforeStage")
	wantQuestion := "You changed the framework from n8n to crewai. The contract and the design are for n8n. Sign again for crewai?"
	if len(prompter.questions) != 1 || prompter.questions[0].Text != wantQuestion || prompter.questions[0].Kind != sharedmodels.QuestionKindConfirm {
		t.Fatalf("questions = %+v, want one confirm question %q", prompter.questions, wantQuestion)
	}
	saved := harness.savedIntent(t)
	if saved.Target == nil || saved.Target.Framework != "crewai" || saved.Target.Hosting != "this_computer" {
		t.Errorf("target = %+v, want crewai on this_computer", saved.Target)
	}
	if framework := intakeFindAssumption(t, saved, "framework").Value; framework != "crewai" {
		t.Errorf("framework assumption = %q, want crewai too", framework)
	}
	if saved.Signature == nil || saved.Signature.ContentHash == oldHash {
		t.Errorf("signature = %+v, want a new signature (old hash %s)", saved.Signature, oldHash)
	}
	problems, validateErr := harness.intentService.ValidateIntent()
	if validateErr != nil || len(problems) != 0 {
		t.Errorf("the new signature does not match: %v %v", problems, validateErr)
	}
	state := loadStoredState(t, harness.memoryStore)
	for _, phase := range []sharedmodels.ProjectPhase{sharedmodels.PhaseDesign, sharedmodels.PhaseBuild} {
		if state.Phases[phase].Status != sharedmodels.PhaseStatusStale {
			t.Errorf("phase %s is %q, want stale", phase, state.Phases[phase].Status)
		}
	}
	if exists, _ := harness.memoryStore.FileExists("exports/n8n/workflow.json"); !exists {
		t.Error("the old product folder was removed, want it kept")
	}
}

// T6: a no changes nothing and stops with framework_mismatch (exit 6); no person (nil prompter) does the same.
func TestFrameworkChangeServiceNoOrHeadlessStopsAndChangesNothing(t *testing.T) {
	testCases := []struct {
		name     string
		prompter types.Prompter
		asked    bool
	}{
		{"the user says no", &frameworkChangePrompter{answer: sharedmodels.ConfirmAnswerNo}, true},
		{"headless", nil, false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness, _ := signedN8nProject(t)
			editFrameworkInConfig(t, harness, "crewai")
			intentBefore := harness.fileBytes(t, "intent.yaml")

			err := newFrameworkChangeService(harness).CheckFrameworkBeforeStage(context.Background(), testCase.prompter)

			if errorCodeOf(err) != "framework_mismatch" {
				t.Fatalf("err = %v, want framework_mismatch", err)
			}
			requireExitCode(t, err, 6)
			if !bytes.Equal(intentBefore, harness.fileBytes(t, "intent.yaml")) {
				t.Error("intent.yaml changed")
			}
			if status := loadStoredState(t, harness.memoryStore).Phases[sharedmodels.PhaseBuild].Status; status != sharedmodels.PhaseStatusPassed {
				t.Errorf("build is %q, want passed (nothing changed)", status)
			}
			if prompter, isRecording := testCase.prompter.(*frameworkChangePrompter); isRecording && testCase.asked && len(prompter.questions) != 1 {
				t.Errorf("asked %d questions, want 1", len(prompter.questions))
			}
		})
	}
}
