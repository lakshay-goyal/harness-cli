package intake_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// oldLiveProject is a deployed typescript project from before the target existed: no target in the contract or spec.
func oldLiveProject(t *testing.T) *intakeTestHarness {
	t.Helper()
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	intent := intakeSignableIntent()
	intent.Assumptions[0].Value = "typescript"
	harness.saveSignedIntent(t, intent)
	saveSpecForTarget(t, harness, nil)
	return harness
}

// F02, D62: an old later login changed config.json; a run of a contract without target compares the contract with the
// deployment only. The stages still ask.
func TestARunOfAContractWithoutATargetIgnoresADifferentConfig(t *testing.T) {
	harness := oldLiveProject(t)
	editFrameworkInConfig(t, harness, "python")
	configBefore := harness.fileBytes(t, "config.json")

	requireNoError(t, newRunCheckService(harness).CheckFrameworkBeforeRun("typescript"), "the run check")

	if !bytes.Equal(configBefore, harness.fileBytes(t, "config.json")) {
		t.Error("the run changed config.json")
	}
	if err := newRunCheckService(harness).CheckFrameworkBeforeStage(context.Background(), nil); errorCodeOf(err) != "framework_mismatch" {
		t.Errorf("the stage check: err = %v, want framework_mismatch", err)
	}
	if err := newRunCheckService(harness).CheckFrameworkBeforeRun("python"); errorCodeOf(err) != "framework_mismatch" {
		t.Errorf("deployment for python, contract for typescript: err = %v, want framework_mismatch", err)
	}
}

// F05, D63: a config.json that cannot be read does not stop a run whose contract and deployment agree. The stage does.
func TestARunGoesOnWhenTheConfigCannotBeRead(t *testing.T) {
	harness := deployedN8nProject(t)
	requireNoError(t, harness.memoryStore.WriteFile("config.json", []byte(`{"schema_version":1,"framework":"n8n",}`)), "breaking config.json")

	requireNoError(t, newRunCheckService(harness).CheckFrameworkBeforeRun("n8n"), "the run check")

	if err := newRunCheckService(harness).CheckFrameworkBeforeStage(context.Background(), nil); err == nil {
		t.Error("the stage check passed with a broken config.json")
	}
	if err := newRunCheckService(harness).CheckFrameworkBeforeRun("crewai"); errorCodeOf(err) != "framework_mismatch" {
		t.Errorf("deployment differs: err = %v, want framework_mismatch", err)
	}
}

// writeFailingConfig is a config service that reads like the real one and cannot save.
type writeFailingConfig struct {
	types.ProjectConfigService
}

func (writeFailingConfig) SetPreferences(map[string]string) error { return testutil.ErrDiskFull }

// F06, D63: a run that cannot write the framework back goes on; a stage stops.
func TestARunGoesOnWhenTheFrameworkCannotBeWrittenBack(t *testing.T) {
	harness := deployedN8nProject(t)
	requireNoError(t, harness.memoryStore.DeleteFile("config.json"), "deleting config.json")
	service := intake.NewFrameworkChangeService(types.IntakeDependencies{
		PhaseService: harness.phaseService, IntentService: harness.intentService, IntentRepository: harness.intentRepository,
		EventSink: harness.sink, Config: writeFailingConfig{harness.config}, SpecRepository: designrepositories.NewSpecRepository(harness.memoryStore),
	}, testutil.DiscardLogger(), testutil.FixedClock())

	requireNoError(t, service.CheckFrameworkBeforeRun("n8n"), "the run check")

	if err := service.CheckFrameworkBeforeStage(context.Background(), nil); err == nil {
		t.Error("the stage check passed although the framework could not be written back")
	}
}

// F08: a missing check service is an error in every helper, never "no check".
func TestAMissingFrameworkCheckServiceIsAnError(t *testing.T) {
	if err := intake.CheckFramework(context.Background(), nil, nil); errorCodeOf(err) != "framework_check_missing" {
		t.Errorf("CheckFramework: err = %v, want framework_check_missing", err)
	}
	if err := intake.CheckFrameworkAndSpec(context.Background(), nil); errorCodeOf(err) != "framework_check_missing" {
		t.Errorf("CheckFrameworkAndSpec: err = %v, want framework_check_missing", err)
	}
	if err := intake.CheckFrameworkBeforeRun(nil, "n8n"); errorCodeOf(err) != "framework_check_missing" {
		t.Errorf("CheckFrameworkBeforeRun: err = %v, want framework_check_missing", err)
	}
	if _, _, err := intake.FrameworkToSign(nil, &intakemodels.IntentContract{Target: &sharedmodels.ProductTarget{Framework: "n8n"}}); errorCodeOf(err) != "framework_check_missing" {
		t.Errorf("FrameworkToSign: err = %v, want framework_check_missing", err)
	}
}

// D62, D63: the notice for status is empty when config.json agrees or nothing is signed, and says what is wrong otherwise.
func TestTheFrameworkNoticeSaysWhenConfigDisagrees(t *testing.T) {
	harness := oldLiveProject(t)
	notice := func() string { return newRunCheckService(harness).FrameworkNotice() }

	editFrameworkInConfig(t, harness, "typescript")
	if got := notice(); got != "" {
		t.Errorf("agreeing: notice = %q, want none", got)
	}
	requireNoError(t, harness.memoryStore.DeleteFile("config.json"), "deleting config.json")
	if got := notice(); got != "" {
		t.Errorf("no framework in config.json: notice = %q, want none", got)
	}
	editFrameworkInConfig(t, harness, "python")
	if got := notice(); !strings.Contains(got, "Framework  typescript") || !strings.Contains(got, "config.json says python") {
		t.Errorf("different: notice = %q", got)
	}
	requireNoError(t, harness.memoryStore.WriteFile("config.json", []byte(`{"schema_version":1,`)), "breaking config.json")
	if got := notice(); !strings.Contains(got, "Framework  typescript") || !strings.Contains(got, "cannot be read") {
		t.Errorf("unreadable: notice = %q", got)
	}
	if got := newRunCheckService(newTestIntakeService(t, intakeTestOptions{withConfig: true})).FrameworkNotice(); got != "" {
		t.Errorf("nothing signed: notice = %q, want none", got)
	}
}

// R03, D75, D89 (this test was TestSigningRefusesATargetEditedByHand and refused for good): a target edited by hand
// in a signed contract is not signed without a question. Without a person signing stops with exit 6 and names both
// frameworks; the contract stays as the user left it.
func TestSigningAHandEditedTargetWithoutAPersonStopsNamingBothFrameworks(t *testing.T) {
	// F4: with a blank config the other framework comes from the contract's own answer, not from the settings.
	sourceWords := map[string]string{"": "its own framework answer says n8n", `{"schema_version":1,"framework":"typescript","answers":[],"decisions":[]}`: "your settings say typescript"}
	for configText, sourceWord := range sourceWords {
		harness := deployedN8nProject(t)
		harness.memoryStore.DeleteFile("config.json") //nolint:errcheck // the file may not matter for the test
		if configText != "" {
			requireNoError(t, harness.memoryStore.WriteFile("config.json", []byte(configText)), "writing config.json")
		}
		editIntent(t, harness, func(intent *intakemodels.IntentContract) {
			intent.Target.Framework = "crewai"
			intent.Assumptions[0].Value = "n8n"
		})
		before := harness.fileBytes(t, "intent.yaml")

		_, err := harness.signIntent()

		if errorCodeOf(err) != "framework_mismatch" || !strings.Contains(err.Error(), "the contract says crewai") || !strings.Contains(err.Error(), sourceWord) {
			t.Errorf("config %q: err = %v, want framework_mismatch naming both frameworks with %q", configText, err, sourceWord)
		}
		if !bytes.Equal(before, harness.fileBytes(t, "intent.yaml")) {
			t.Errorf("config %q: the refused signing changed intent.yaml", configText)
		}
	}
}

// M1, D89: the user answered typescript in the interview, then changed config.json to crewai, then signs. A person is
// asked once; yes signs crewai, no changes nothing, nobody gives exit 6 with both names; a yes already given in the
// chat is not asked again.
func TestSigningAfterTheConfigChangedAsksOnce(t *testing.T) {
	prepare := func(t *testing.T) *intakeTestHarness {
		t.Helper()
		harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
		draft := intakeSignableIntent()
		draft.Assumptions[0].Value = "typescript"
		harness.saveIntent(t, draft)
		editFrameworkInConfig(t, harness, "crewai")
		return harness
	}
	sign := func(harness *intakeTestHarness, request requests.SignIntentRequest) (*intakemodels.IntentContract, error) {
		request.SignedBy = requests.DefaultSignerName
		return harness.service.SignIntent(context.Background(), request)
	}

	t.Run("yes", func(t *testing.T) {
		harness, person := prepare(t), &frameworkChangePrompter{answer: sharedmodels.ConfirmAnswerYes}
		signed, err := sign(harness, requests.SignIntentRequest{Prompter: person})
		requireNoError(t, err, "SignIntent")
		if len(person.questions) != 1 || person.questions[0].Text != "The contract says typescript, your settings say crewai. Sign for crewai?" {
			t.Errorf("questions = %+v, want the one signing question", person.questions)
		}
		if signed.Target == nil || signed.Target.Framework != "crewai" || configProjectOf(t, harness).Framework != "crewai" {
			t.Errorf("target = %+v, want crewai", signed.Target)
		}
	})
	t.Run("no", func(t *testing.T) {
		harness, person := prepare(t), &frameworkChangePrompter{answer: sharedmodels.ConfirmAnswerNo}
		before := harness.fileBytes(t, "intent.yaml")
		_, err := sign(harness, requests.SignIntentRequest{Prompter: person})
		if errorCodeOf(err) != "framework_mismatch" || len(person.questions) != 1 || !bytes.Equal(before, harness.fileBytes(t, "intent.yaml")) {
			t.Errorf("err = %v, questions = %d; want a refusal after one question and no change", err, len(person.questions))
		}
	})
	t.Run("nobody", func(t *testing.T) {
		harness := prepare(t)
		_, err := sign(harness, requests.SignIntentRequest{})
		if errorCodeOf(err) != "framework_mismatch" || !strings.Contains(err.Error(), "typescript") || !strings.Contains(err.Error(), "crewai") {
			t.Errorf("err = %v, want exit 6 naming typescript and crewai", err)
		}
		requireExitCode(t, err, 6)
	})
	t.Run("a yes in the chat counts", func(t *testing.T) {
		harness, person := prepare(t), &frameworkChangePrompter{answer: sharedmodels.ConfirmAnswerNo}
		signed, err := sign(harness, requests.SignIntentRequest{Prompter: person, ConfirmedFramework: "crewai"})
		requireNoError(t, err, "SignIntent")
		if len(person.questions) != 0 || signed.Target.Framework != "crewai" {
			t.Errorf("questions = %d, target = %+v; want no question and crewai", len(person.questions), signed.Target)
		}
	})
	// F1 (b): the person was shown typescript, the config changed to crewai while the question was open. The yes was
	// for typescript, so signing asks again with both names, and with nobody there it stops with exit 6.
	t.Run("a yes for another framework is not a yes for this one", func(t *testing.T) {
		harness, person := prepare(t), &frameworkChangePrompter{answer: sharedmodels.ConfirmAnswerYes}
		signed, err := sign(harness, requests.SignIntentRequest{Prompter: person, ConfirmedFramework: "typescript"})
		requireNoError(t, err, "SignIntent")
		if len(person.questions) != 1 || person.questions[0].Text != "The contract says typescript, your settings say crewai. Sign for crewai?" {
			t.Errorf("questions = %+v, want the one signing question naming both", person.questions)
		}
		if signed.Target == nil || signed.Target.Framework != "crewai" {
			t.Errorf("target = %+v, want crewai", signed.Target)
		}
	})
	// N1: the reverse. The person was shown crewai, the config went back to typescript (the contract's own answer)
	// while the question was open. The yes was for crewai, so signing asks again naming crewai, or stops with exit 6.
	prepareReverse := func(t *testing.T) *intakeTestHarness {
		t.Helper()
		harness := prepare(t)
		editFrameworkInConfig(t, harness, "typescript")
		return harness
	}
	t.Run("the reverse: a yes for crewai while the config went back to typescript", func(t *testing.T) {
		harness, person := prepareReverse(t), &frameworkChangePrompter{answer: sharedmodels.ConfirmAnswerYes}
		signed, err := sign(harness, requests.SignIntentRequest{Prompter: person, ConfirmedFramework: "crewai"})
		requireNoError(t, err, "SignIntent")
		if len(person.questions) != 1 || !strings.Contains(person.questions[0].Text, "crewai") || !strings.Contains(person.questions[0].Text, "typescript") {
			t.Errorf("questions = %+v, want one signing question naming crewai and typescript", person.questions)
		}
		if signed.Target == nil || signed.Target.Framework != "typescript" {
			t.Errorf("target = %+v, want typescript", signed.Target)
		}
	})
	t.Run("the reverse and nobody to ask", func(t *testing.T) {
		harness := prepareReverse(t)
		before := harness.fileBytes(t, "intent.yaml")
		_, err := sign(harness, requests.SignIntentRequest{ConfirmedFramework: "crewai"})
		requireExitCode(t, err, 6)
		if err != nil && (!strings.Contains(err.Error(), "crewai") || !strings.Contains(err.Error(), "typescript")) {
			t.Errorf("err = %v, want both frameworks named", err)
		}
		if !bytes.Equal(before, harness.fileBytes(t, "intent.yaml")) {
			t.Error("the refused signing changed intent.yaml")
		}
	})
	t.Run("a yes for another framework and nobody to ask", func(t *testing.T) {
		harness := prepare(t)
		before := harness.fileBytes(t, "intent.yaml")
		_, err := sign(harness, requests.SignIntentRequest{ConfirmedFramework: "typescript"})
		requireExitCode(t, err, 6)
		if !bytes.Equal(before, harness.fileBytes(t, "intent.yaml")) {
			t.Error("the refused signing changed intent.yaml")
		}
	})
}

// M2, D89: deployed n8n, blank config, a contract edited after signing. Login with Enter asks no framework and
// saves none, so the next run still works (it writes the signed n8n back).
func TestLoginWithAnEditedContractAndABlankConfigLeavesTheRunWorking(t *testing.T) {
	harness := deployedN8nProject(t)
	harness.memoryStore.DeleteFile("config.json") //nolint:errcheck // a missing config is the case
	editIntent(t, harness, func(intent *intakemodels.IntentContract) { intent.FailurePolicy.On = []string{"budget_80pct"} })
	credentialsRepository := sharedrepositories.NewCredentialsRepository(storage.AsSecretFileStore(harness.memoryStore))
	login := shared.NewLoginService(credentialsRepository, testutil.AcceptingKeyChecker(), harness.config,
		intake.NewFrameworkFinder(harness.config, harness.intentService, credentialsRepository), nil, testutil.DiscardLogger())

	_, isFixed := login.FixedFramework()
	_, err := login.Login(context.Background(), requests.LoginRequest{APIKey: testutil.TestOpenRouterAPIKey})

	requireNoError(t, err, "Login")
	if isFixed || !login.FrameworkSettledAtSigning() {
		t.Errorf("fixed = %v, settled at signing = %v; want a contract that settles the framework at signing", isFixed, login.FrameworkSettledAtSigning())
	}
	if saved := configProjectOf(t, harness).Framework; saved != "" {
		t.Errorf("login saved the framework %q, want none", saved)
	}
	requireNoError(t, newRunCheckService(harness).CheckFrameworkBeforeRun("n8n"), "the run after the login")
	if saved := configProjectOf(t, harness).Framework; saved != "n8n" {
		t.Errorf("config framework after the run = %q, want n8n written back", saved)
	}
}

// M3, D75: no contract and an old preferences copy python. Saving another answer first keeps the copy, and an answers
// file naming n8n behaves as it always did: python is used, and a notice says the file's framework is not.
func TestAnAnswersFileFollowsTheOldCopyWithANoticeAfterSavingAnotherAnswer(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	requireNoError(t, harness.memoryStore.WriteFile("config.json", []byte(`{"schema_version":1,"preferences":{"framework":"python"},"answers":[],"decisions":[]}`)), "writing config.json")
	requireNoError(t, harness.config.RememberAnswer(sharedmodels.ConfigAnswer{Slot: "budget", Values: []string{"5"}}), "saving another answer")
	if copied := configProjectOf(t, harness).Preferences["framework"]; copied != "python" {
		t.Fatalf("the old copy after saving another answer = %q, want python kept", copied)
	}
	request := intakeTestRequest()
	request.AnswersFlagGiven = true
	request.AnswersPath = intakeTestAnswersPath
	harness.prompter.answers["framework"] = []string{"n8n"}

	intent, err := harness.runIntake(request)

	requireNoError(t, err, "RunIntake")
	if answer, found := intake.FindAssumption(intent, "framework"); !found || answer.Value != "python" {
		t.Errorf("framework answer = %+v, want python from the old copy", answer)
	}
	if !hasNotice(harness.sink.Events, shared.FrameworkLoginLine("python")+". A framework in the answers file is not used.") {
		t.Error("no notice that the answers file's framework is not used")
	}
}

// S03/D14: the framework is never asked in intake. With no login framework saved, intake assumes the default
// from config/old copy and stays silent about the framework question.
func TestAnInterviewNeverAsksTheFramework(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	requireNoError(t, harness.memoryStore.WriteFile("config.json", []byte(`{"schema_version":1,"preferences":{"framework":"python"},"answers":[],"decisions":[]}`)), "writing config.json")

	intent, err := harness.runIntake(intakeTestRequest())

	requireNoError(t, err, "RunIntake")
	if len(harness.frameworkQuestionsAsked()) != 0 {
		t.Error("the interview asked the framework; S03 says it is never asked here")
	}
	if answer, found := intake.FindAssumption(intent, "framework"); !found || answer.Value != "python" {
		t.Errorf("framework answer = %+v, want python from the config copy", answer)
	}
}

// N3: the whole signing question, for a blank config (the other framework is the contract's own answer) and for a
// saved one (it comes from the settings). The words say where the framework really comes from.
func TestSigningQuestionNamesTheRealSourceOfTheChosenFramework(t *testing.T) {
	cases := []struct {
		name       string
		configText string
		wantText   string
		wantWhy    string
	}{
		{"blank config", "", "The contract says crewai, its own framework answer says n8n. Sign for n8n?",
			"With yes, the contract is signed for n8n. With no, nothing is signed."},
		{"saved config", `{"schema_version":1,"framework":"typescript","answers":[],"decisions":[]}`,
			"The contract says crewai, your settings say typescript. Sign for typescript?",
			"With yes, the contract is signed for typescript. With no, nothing is signed."},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := deployedN8nProject(t)
			harness.memoryStore.DeleteFile("config.json") //nolint:errcheck // the file may not matter for the test
			if testCase.configText != "" {
				requireNoError(t, harness.memoryStore.WriteFile("config.json", []byte(testCase.configText)), "writing config.json")
			}
			editIntent(t, harness, func(intent *intakemodels.IntentContract) {
				intent.Target.Framework = "crewai"
				intent.Assumptions[0].Value = "n8n"
			})
			person := &frameworkChangePrompter{answer: sharedmodels.ConfirmAnswerNo}

			_, _ = harness.service.SignIntent(context.Background(), requests.SignIntentRequest{SignedBy: requests.DefaultSignerName, Prompter: person})

			if len(person.questions) != 1 || person.questions[0].Text != testCase.wantText || person.questions[0].Why != testCase.wantWhy {
				t.Errorf("questions = %+v, want text %q and why %q", person.questions, testCase.wantText, testCase.wantWhy)
			}
		})
	}
}

// N2: the sign question says "from your login" only when config.json names the framework.
func TestFrameworkToSignSaysWhetherTheLoginChoseIt(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	draft := intakeSignableIntent()
	draft.Assumptions[0].Value = "typescript"
	harness.saveIntent(t, draft)
	changeService := newFrameworkChangeService(harness)

	framework, isFromLogin, err := changeService.FrameworkToSign(draft)
	requireNoError(t, err, "FrameworkToSign")
	if framework != "typescript" || isFromLogin {
		t.Errorf("blank config: framework = %q, from login = %v; want typescript from the contract's answer", framework, isFromLogin)
	}

	editFrameworkInConfig(t, harness, "crewai")
	framework, isFromLogin, err = changeService.FrameworkToSign(draft)
	requireNoError(t, err, "FrameworkToSign")
	if framework != "crewai" || !isFromLogin {
		t.Errorf("saved config: framework = %q, from login = %v; want crewai from the login", framework, isFromLogin)
	}
}

// N2: a contract that is signed already has its framework from the contract; the login is named only when config.json holds it.
func TestFrameworkToSignOfASignedContractNamesTheLoginOnlyWhenConfigHoldsIt(t *testing.T) {
	harness := deployedN8nProject(t)
	signed := harness.savedIntent(t)
	harness.memoryStore.DeleteFile("config.json") //nolint:errcheck // a blank config is the case

	_, isFromLogin, err := newFrameworkChangeService(harness).FrameworkToSign(signed)
	requireNoError(t, err, "FrameworkToSign")
	if isFromLogin {
		t.Error("blank config: from login = true, want false")
	}
	editFrameworkInConfig(t, harness, "n8n")
	_, isFromLogin, err = newFrameworkChangeService(harness).FrameworkToSign(signed)
	requireNoError(t, err, "FrameworkToSign")
	if !isFromLogin {
		t.Error("saved config: from login = false, want true")
	}
}
