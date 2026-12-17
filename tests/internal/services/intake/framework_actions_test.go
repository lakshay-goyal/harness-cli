package intake_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// The second table of the review (D75, D89): every ACTION that can touch the framework, against the same states as the
// matrix: contract (none, unsigned, signed, hand-edited target, broken) × config.json (blank, same, other) × old copy
// (none, same, other). Per cell it checks whether a person is asked, the result, what ends up in config.json, that the
// old copy is only deleted once a framework is saved, and that the deployed workflow still runs afterwards exactly as
// it did before the action.

type actionState struct {
	contract string // none, unsigned, signed, edited, broken
	config   string // blank, same, other
	copyKind string // none, same, other
}

func (state actionState) String() string {
	return fmt.Sprintf("contract %s / config %s / copy %s", state.contract, state.config, state.copyKind)
}

var frameworkOfName = map[string]string{"same": "typescript", "other": "crewai"}

// prepare puts the harness in the state. The contract is for typescript (its slot answer, and its target when signed).
func (state actionState) prepare(t *testing.T, harness *intakeTestHarness) {
	t.Helper()
	switch state.contract {
	case "unsigned":
		draft := intakeSignableIntent()
		draft.Assumptions[0].Value = "typescript"
		harness.saveIntent(t, draft)
	case "signed", "edited":
		intent := intakeSignableIntent()
		intent.Assumptions[0].Value = "typescript"
		intent.Target = &sharedmodels.ProductTarget{Framework: "typescript", Hosting: sharedmodels.HostingThisComputer}
		harness.saveSignedIntent(t, intent)
		saveSpecForTarget(t, harness, intent.Target)
		if state.contract == "edited" {
			editIntent(t, harness, func(intent *intakemodels.IntentContract) { intent.Target.Framework = "crewai" })
		}
	case "broken":
		requireNoError(t, harness.memoryStore.WriteFile("intent.yaml", []byte("<<<<<<< HEAD\n: : :\n")), "breaking intent.yaml")
	}
	text := `{"schema_version":1,"answers":[],"decisions":[]}`
	framework := frameworkOfName[state.config]
	if framework != "" {
		text = strings.Replace(text, `"answers"`, `"framework":"`+framework+`","answers"`, 1)
	}
	if copied := frameworkOfName[state.copyKind]; copied != "" {
		text = strings.Replace(text, `"answers"`, `"preferences":{"framework":"`+copied+`"},"answers"`, 1)
	}
	requireNoError(t, harness.memoryStore.WriteFile("config.json", []byte(text)), "writing config.json")
}

// runStops says whether a run of the deployed typescript workflow stops in this state.
func runStops(harness *intakeTestHarness) bool {
	return matrixService(harness, false).CheckFrameworkBeforeRun("typescript") != nil
}

// runStopsBefore says whether a run stops in a fresh copy of the state. The run check itself may write the signed
// framework back, so it is never run on the harness before the action.
func runStopsBefore(t *testing.T, state actionState) bool {
	t.Helper()
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	state.prepare(t, harness)
	return runStops(harness)
}

func (harness *intakeTestHarness) frameworkQuestionsAsked() []string {
	asked := []string{}
	for _, question := range harness.prompter.asked {
		if question.Slot == intakemodels.FrameworkSlot || question.ID == intake.FrameworkSigningQuestionID || question.ID == intake.FrameworkChangeQuestionID {
			asked = append(asked, question.ID)
		}
	}
	return asked
}

func TestEveryActionOnTheFrameworkFollowsTheRule(t *testing.T) {
	for _, contract := range []string{"none", "unsigned", "signed", "edited", "broken"} {
		for _, config := range []string{"blank", "same", "other"} {
			for _, copyKind := range []string{"none", "same", "other"} {
				state := actionState{contract, config, copyKind}
				t.Run("login / "+state.String(), func(t *testing.T) { checkLogin(t, state) })
				t.Run("answers file / "+state.String(), func(t *testing.T) { checkIntake(t, state, true) })
				t.Run("interview / "+state.String(), func(t *testing.T) { checkIntake(t, state, false) })
				t.Run("saving another answer / "+state.String(), func(t *testing.T) { checkSavingAnotherAnswer(t, state) })
				for _, who := range []string{"terminal yes", "chat after yes", "nobody"} {
					t.Run("signing "+who+" / "+state.String(), func(t *testing.T) { checkSigning(t, state, who) })
				}
			}
		}
	}
}

// expectedFramework applies the rule of D75 by hand: config.json, the signed contract that fits, an old copy only
// without any contract file.
func (state actionState) expectedFramework() (framework string, contractExists bool) {
	contractExists = state.contract != "none"
	if state.config != "blank" {
		return frameworkOfName[state.config], contractExists
	}
	if state.contract == "signed" {
		return "typescript", true
	}
	if !contractExists && state.copyKind != "none" {
		return frameworkOfName[state.copyKind], false
	}
	return "", contractExists
}

func checkLogin(t *testing.T, state actionState) {
	t.Helper()
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	state.prepare(t, harness)
	before := runStopsBefore(t, state)
	credentialsRepository := sharedrepositories.NewCredentialsRepository(storage.AsSecretFileStore(harness.memoryStore))
	finder := intake.NewFrameworkFinder(harness.config, harness.intentService, credentialsRepository)
	login := shared.NewLoginService(credentialsRepository, testutil.AcceptingKeyChecker(), harness.config, finder, nil, testutil.DiscardLogger())
	wantFramework, contractExists := state.expectedFramework()

	_, isFixed := login.FixedFramework()
	settled := login.FrameworkSettledAtSigning()
	_, err := login.Login(context.Background(), requests.LoginRequest{APIKey: testutil.TestOpenRouterAPIKey})

	requireNoError(t, err, "Login")
	if isFixed != (wantFramework != "") || settled != (wantFramework == "" && contractExists) {
		t.Errorf("fixed = %v, settled at signing = %v; want a framework %q and a contract %v", isFixed, settled, wantFramework, contractExists)
	}
	wantSaved := wantFramework
	if wantFramework == "" && !contractExists {
		wantSaved = "typescript" // the first login of a project with nothing: the default choice
	}
	if saved := configProjectOf(t, harness).Framework; saved != wantSaved {
		t.Errorf("config framework = %q, want %q", saved, wantSaved)
	}
	if after := runStops(harness); after != before {
		t.Errorf("a run stopped = %v before and %v after the login", before, after)
	}
}

func checkIntake(t *testing.T, state actionState, withAnswersFile bool) {
	t.Helper()
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	state.prepare(t, harness)
	before := runStopsBefore(t, state)
	request := intakeTestRequest()
	if withAnswersFile {
		request.AnswersFlagGiven = true
		request.AnswersPath = intakeTestAnswersPath
		harness.prompter.answers["framework"] = []string{"n8n"}
	}
	frameworkBefore, copyBefore := configProjectOf(t, harness).Framework, configProjectOf(t, harness).Preferences["framework"]

	_, err := harness.runIntake(request)

	wantFramework, _ := state.expectedFramework()
	asked := len(harness.frameworkQuestionsAsked()) > 0
	if err != nil && state.contract != "broken" && state.contract != "signed" && state.contract != "edited" {
		t.Fatalf("intake: %v", err)
	}
	// Whatever else intake does with an existing contract, it never writes the framework (D75) ...
	if config := configProjectOf(t, harness); config.Framework != frameworkBefore || (frameworkBefore == "" && config.Preferences["framework"] != copyBefore) {
		t.Errorf("intake changed the framework %q -> %q or the old copy %q -> %q", frameworkBefore, config.Framework, copyBefore, config.Preferences["framework"])
	}
	// ... never asks a framework question that config.json or a signed contract already answered ...
	usedOldCopy := state.config == "blank" && state.copyKind != "none" && state.contract == "none"
	if wantFramework != "" && !usedOldCopy && asked && !withAnswersFile {
		t.Errorf("asked %v although the framework is %q", harness.frameworkQuestionsAsked(), wantFramework)
	}
	// ... and an answers file never overrides a known framework.
	if withAnswersFile && wantFramework != "" && err == nil {
		if answer, found := intake.FindAssumption(harness.savedIntent(t), intakemodels.FrameworkSlot); found && answer.Value == "n8n" {
			t.Errorf("the answers file's n8n replaced the framework %q", wantFramework)
		}
	}
	if after := runStops(harness); after != before {
		t.Errorf("a run stopped = %v before and %v after the intake", before, after)
	}
}

func checkSavingAnotherAnswer(t *testing.T, state actionState) {
	t.Helper()
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	state.prepare(t, harness)
	before := runStopsBefore(t, state)

	err := harness.config.RememberAnswer(sharedmodels.ConfigAnswer{Slot: "budget", Values: []string{"5"}})

	requireNoError(t, err, "RememberAnswer")
	config := configProjectOf(t, harness)
	wantFramework := frameworkOfName[state.config]
	if config.Framework != wantFramework {
		t.Errorf("config framework = %q, want %q: saving a budget never writes the framework", config.Framework, wantFramework)
	}
	if state.config == "blank" && state.copyKind != "none" && config.Preferences["framework"] == "" && len(config.Answers) < 2 {
		// The copy must survive while the framework is blank.
		if config.Preferences["framework"] != frameworkOfName[state.copyKind] {
			t.Errorf("the old copy was deleted: %+v", config.Preferences)
		}
	}
	if after := runStops(harness); after != before {
		t.Errorf("a run stopped = %v before and %v after saving", before, after)
	}
}

func checkSigning(t *testing.T, state actionState, who string) {
	t.Helper()
	if state.contract == "none" || state.contract == "broken" {
		return // nothing to sign: SignIntent says so, and the signing tests cover the message
	}
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	state.prepare(t, harness)
	before := runStopsBefore(t, state)
	person := &frameworkChangePrompter{answer: sharedmodels.ConfirmAnswerYes}
	request := requests.SignIntentRequest{SignedBy: requests.DefaultSignerName}
	chosen := frameworkOfName[state.config]
	if chosen == "" {
		chosen = "typescript" // the contract's own answer
	}
	switch who {
	case "terminal yes":
		request.Prompter = person
	case "chat after yes":
		request.Prompter, request.ConfirmedFramework = person, chosen
	}

	_, err := harness.service.SignIntent(context.Background(), request)

	contractFramework := "typescript"
	if state.contract == "edited" {
		contractFramework = "crewai"
	}
	needsAnswer := state.contract != "signed" && contractFramework != chosen
	switch {
	case !needsAnswer:
		requireNoError(t, err, "SignIntent")
		if len(person.questions) != 0 {
			t.Errorf("asked %v, want no question", person.questions)
		}
	case who == "nobody":
		if errorCodeOf(err) != "framework_mismatch" || !strings.Contains(err.Error(), contractFramework) || !strings.Contains(err.Error(), chosen) {
			t.Errorf("err = %v, want exit 6 naming %s and %s", err, contractFramework, chosen)
		}
		if signed := harness.savedIntent(t); signed.Target != nil && signed.Target.Framework != contractFramework {
			t.Errorf("a refused signing changed the contract: %+v", signed.Target)
		}
	case who == "terminal yes":
		requireNoError(t, err, "SignIntent")
		if asked := harness.frameworkQuestionsAsked(); len(person.questions) != 1 || person.questions[0].ID != intake.FrameworkSigningQuestionID {
			t.Errorf("questions = %v %v, want the one signing question", person.questions, asked)
		}
	case who == "chat after yes":
		requireNoError(t, err, "SignIntent")
		if len(person.questions) != 0 {
			t.Errorf("asked %v after a yes in the chat", person.questions)
		}
	}
	if err == nil && state.contract != "signed" {
		if saved := harness.savedIntent(t); saved.Target == nil || saved.Target.Framework != chosen {
			t.Errorf("signed target = %+v, want %q", saved.Target, chosen)
		}
		if config := configProjectOf(t, harness).Framework; config != chosen {
			t.Errorf("config framework = %q, want %q", config, chosen)
		}
	}
	if err != nil {
		if config := configProjectOf(t, harness).Framework; config != frameworkOfName[state.config] {
			t.Errorf("a refused signing changed the framework in config.json to %q", config)
		}
		if after := runStops(harness); after != before {
			t.Errorf("a run stopped = %v before and %v after the refused signing", before, after)
		}
	}
}

var _ types.Prompter = (*frameworkChangePrompter)(nil)
