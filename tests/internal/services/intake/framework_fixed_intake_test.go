package intake_test

import (
	"strings"
	"testing"

	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/requests"
)

// errorCodeOf is the machine-readable code of a typed error, or "" when it has none.
func errorCodeOf(err error) string {
	coder, isCoder := err.(types.ErrorCoder)
	if !isCoder {
		return ""
	}
	return coder.ErrorCode()
}

// newFixedFrameworkHarness is an intake harness whose login saved the framework in config.json.
func newFixedFrameworkHarness(t *testing.T, framework string) *intakeTestHarness {
	t.Helper()
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	requireNoError(t, harness.config.SetPreferences(map[string]string{"framework": framework}), "saving the login framework")
	return harness
}

// T3 (S01-029..033): start_project cannot forget or change the saved framework, for any value.
func TestStartProjectRefusesToForgetOrChangeTheFixedFramework(t *testing.T) {
	testCases := []struct {
		name    string
		request requests.IntakeRequest
	}{
		{"forget", requests.IntakeRequest{Goal: intakeTestGoal, ForgetAnswers: []string{"framework"}}},
		{"change to another framework", requests.IntakeRequest{Goal: intakeTestGoal,
			ChangeAnswers: []requests.IntakeAnswerChange{{Slot: "framework", Answer: "python"}}}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newFixedFrameworkHarness(t, "crewai")

			_, err := harness.runIntake(testCase.request)

			if errorCodeOf(err) != "framework_is_fixed" {
				t.Fatalf("err = %v, want framework_is_fixed", err)
			}
			requireExitCode(t, err, 2)
			if !strings.Contains(err.Error(), ".forge/config.json") {
				t.Errorf("message %q does not name the file to edit", err.Error())
			}
			harness.requireNoIntentFile(t)
			if config := configProjectOf(t, harness); config.Framework != "crewai" {
				t.Errorf("config framework = %q, want crewai kept", config.Framework)
			}
		})
	}
}

// T3: changing the framework to the value it already has is allowed and changes nothing.
func TestStartProjectAcceptsTheSameFrameworkAgain(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "crewai")
	request := requests.IntakeRequest{Goal: intakeTestGoal,
		ChangeAnswers: []requests.IntakeAnswerChange{{Slot: "framework", Answer: "crewai"}}}

	intent, err := harness.runIntake(request)

	requireNoError(t, err, "RunIntake")
	framework, frameworkErr := intake.FrameworkOf(intent)
	if frameworkErr != nil || framework != "crewai" {
		t.Errorf("framework = %q, err = %v; want crewai", framework, frameworkErr)
	}
}

// T5 (S01-034..036): a request that names another framework changes nothing and asks nothing. Go copies the login
// framework into the target, and the shown line says where it came from.
func TestRequestNamingAnotherFrameworkIsIgnoredAndTheTargetIsTheLoginFramework(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "python")

	intent, err := harness.runIntake(requests.IntakeRequest{Goal: "Build it in n8n: " + intakeTestGoal})
	requireNoError(t, err, "RunIntake")
	_, signErr := harness.signIntent()

	requireNoError(t, signErr, "SignIntent")
	if harness.prompter.askCount("framework") != 0 {
		t.Errorf("framework was asked %d times, want 0", harness.prompter.askCount("framework"))
	}
	saved := harness.savedIntent(t)
	if saved.Target == nil || saved.Target.Framework != "python" {
		t.Fatalf("target = %+v, want python from the login", saved.Target)
	}
	if saved.Target.Hosting != "this_computer" {
		t.Errorf("hosting = %q, want this_computer", saved.Target.Hosting)
	}
	if framework, _ := intake.FrameworkOf(intent); framework != "python" {
		t.Errorf("framework of the draft = %q, want python", framework)
	}
	if line := shared.FrameworkLoginLine("python"); line != "Framework: python (from your login)" {
		t.Errorf("line = %q", line)
	}
}

// T5: n8n gets the self-hosted hosting by default, every other framework this computer.
func TestTargetHostingIsSelfHostedForN8nOnly(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "n8n")

	_, err := harness.runIntake(intakeTestRequest())
	requireNoError(t, err, "RunIntake")
	_, signErr := harness.signIntent()

	requireNoError(t, signErr, "SignIntent")
	saved := harness.savedIntent(t)
	if saved.Target == nil || saved.Target.Framework != "n8n" || saved.Target.Hosting != "n8n_self_hosted" {
		t.Errorf("target = %+v, want n8n on n8n_self_hosted", saved.Target)
	}
}

// m5: slot ids and framework names are read trimmed and lower-cased, and a refused request asks and saves nothing.
func TestStartProjectRefusesTheFixedFrameworkInAnySpelling(t *testing.T) {
	testCases := []struct {
		name    string
		request requests.IntakeRequest
	}{
		{"forget with spaces", requests.IntakeRequest{Goal: intakeTestGoal, ForgetAnswers: []string{" framework "}}},
		{"forget in capitals", requests.IntakeRequest{Goal: intakeTestGoal, ForgetAnswers: []string{"FRAMEWORK"}}},
		{"change in capitals", requests.IntakeRequest{Goal: intakeTestGoal,
			ChangeAnswers: []requests.IntakeAnswerChange{{Slot: " Framework ", Answer: " PYTHON "}}}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newFixedFrameworkHarness(t, "crewai")
			configBefore := string(harness.fileBytes(t, "config.json"))

			_, err := harness.runIntake(testCase.request)

			if errorCodeOf(err) != "framework_is_fixed" {
				t.Fatalf("err = %v, want framework_is_fixed", err)
			}
			if harness.prompter.askCount("framework") != 0 {
				t.Error("the framework was asked")
			}
			harness.requireNoIntentFile(t)
			if configAfter := string(harness.fileBytes(t, "config.json")); configAfter != configBefore {
				t.Errorf("config.json changed to %s", configAfter)
			}
		})
	}
}

// m5: naming the framework the project already has, in any spelling, asks nothing and records no decision.
func TestStartProjectWithTheSameFrameworkInCapitalsAsksNothing(t *testing.T) {
	harness := newFixedFrameworkHarness(t, "python")
	request := requests.IntakeRequest{Goal: intakeTestGoal,
		ChangeAnswers: []requests.IntakeAnswerChange{{Slot: " FRAMEWORK ", Answer: "PYTHON"}}}

	intent, err := harness.runIntake(request)

	requireNoError(t, err, "RunIntake")
	if framework, frameworkErr := intake.FrameworkOf(intent); frameworkErr != nil || framework != "python" {
		t.Errorf("framework = %q, err = %v; want python", framework, frameworkErr)
	}
	if harness.prompter.askCount("framework") != 0 {
		t.Errorf("framework was asked %d times, want 0", harness.prompter.askCount("framework"))
	}
	for _, decision := range configProjectOf(t, harness).Decisions {
		if decision.Slot == "framework" || decision.ID == "framework" {
			t.Errorf("a framework decision was recorded: %+v", decision)
		}
	}
}
