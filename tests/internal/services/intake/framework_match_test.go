package intake_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/testutil"
)

// matchIntent is a contract signed for one framework.
func matchIntent(framework string) *intakemodels.IntentContract {
	intent := testutil.NewJobSearchIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: framework, Hosting: sharedmodels.HostingThisComputer}
	return intent
}

// requireErrorText fails unless the error's text contains every part.
func requireErrorText(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatalf("err = nil, want an error naming %q", parts)
	}
	for _, part := range parts {
		if !strings.Contains(err.Error(), part) {
			t.Errorf("error %q does not name %q", err.Error(), part)
		}
	}
}

// T2 (S01-047, S01-049): evidence that names the signed framework passes; any other name fails, also a name that
// differs only in case, and python is not crewai although a CrewAI project is written in Python.
func TestCheckFrameworkMatchComparesExactLowerCaseNames(t *testing.T) {
	passing := []intake.FrameworkEvidence{
		{Stage: "login", Source: "config.json", Framework: "crewai"},
		{Stage: "build", Source: "exports/crewai/forge_workflow.json", Framework: "crewai"},
	}
	if err := intake.CheckFrameworkMatch(matchIntent("crewai"), passing); err != nil {
		t.Errorf("matching evidence failed: %v", err)
	}
	for _, other := range []string{"python", "CrewAI", "crewai ", "langgraph"} {
		evidence := []intake.FrameworkEvidence{{Stage: "build", Source: "exports/crewai", Framework: other}}
		err := intake.CheckFrameworkMatch(matchIntent("crewai"), evidence)
		if errorCodeOf(err) != "framework_mismatch" {
			t.Errorf("evidence %q: err = %v, want framework_mismatch", other, err)
		}
	}
}

// T2 (S01-050, S01-051, S01-117): evidence with an empty framework fails, and so does an empty or missing list.
// Nothing is "probably fine". The error is framework_not_proven with exit 6.
func TestCheckFrameworkMatchFailsWithoutEvidence(t *testing.T) {
	emptyName := []intake.FrameworkEvidence{
		{Stage: "login", Source: "config.json", Framework: "n8n"},
		{Stage: "build", Source: "exports/n8n", Framework: ""},
	}
	cases := map[string][]intake.FrameworkEvidence{"empty framework": emptyName, "empty list": {}, "nil list": nil}
	for name, evidence := range cases {
		t.Run(name, func(t *testing.T) {
			err := intake.CheckFrameworkMatch(matchIntent("n8n"), evidence)

			if errorCodeOf(err) != "framework_not_proven" {
				t.Fatalf("err = %v, want framework_not_proven", err)
			}
			requireExitCode(t, err, 6)
		})
	}
	requireErrorText(t, intake.CheckFrameworkMatch(matchIntent("n8n"), emptyName), "build", "exports/n8n")
}

// T2 (S01-052, S01-116): two mismatches are both in one error, each with stage, expected, found and file. The
// error has the code framework_mismatch and exit 6.
func TestCheckFrameworkMatchNamesEveryMismatchInOneError(t *testing.T) {
	evidence := []intake.FrameworkEvidence{
		{Stage: "login", Source: "config.json", Framework: "crewai"},
		{Stage: "design", Source: "spec.yaml", Framework: "python"},
		{Stage: "build", Source: "exports/crewai/forge_workflow.json", Framework: "langgraph"},
	}

	err := intake.CheckFrameworkMatch(matchIntent("crewai"), evidence)

	if errorCodeOf(err) != "framework_mismatch" {
		t.Fatalf("err = %v, want framework_mismatch", err)
	}
	requireExitCode(t, err, 6)
	requireErrorText(t, err, "design", "spec.yaml", "python", "build", "exports/crewai/forge_workflow.json", "langgraph", "crewai")
	if strings.Contains(err.Error(), "config.json") {
		t.Errorf("error %q names the evidence that matched", err.Error())
	}
}

// T2 (S01-048): the framework of the contract must be one of the six names. Nothing else is compared.
func TestCheckFrameworkMatchRefusesAnUnknownFrameworkInTheContract(t *testing.T) {
	evidence := []intake.FrameworkEvidence{{Stage: "build", Source: "exports/cobol", Framework: "cobol"}}

	err := intake.CheckFrameworkMatch(matchIntent("cobol"), evidence)

	if errorCodeOf(err) != "unknown_framework" {
		t.Errorf("err = %v, want unknown_framework", err)
	}
	if err := intake.CheckFrameworkMatch(nil, evidence); errorCodeOf(err) != "unknown_framework" {
		t.Errorf("without a contract: err = %v, want unknown_framework", err)
	}
}

// T2 (S01-002, S01-047, S01-123): the answer depends on the input only. 100 equal calls give 100 equal answers, for a
// pass and for a failure, and the evidence is not changed.
func TestCheckFrameworkMatchGivesTheSameAnswerEveryTime(t *testing.T) {
	passing := []intake.FrameworkEvidence{{Stage: "build", Source: "exports/n8n", Framework: "n8n"}}
	failing := []intake.FrameworkEvidence{{Stage: "build", Source: "exports/python", Framework: "python"}, {Stage: "login", Source: "config.json", Framework: ""}}
	failingBefore := append([]intake.FrameworkEvidence{}, failing...)
	firstFailure := intake.CheckFrameworkMatch(matchIntent("n8n"), failing)
	if firstFailure == nil {
		t.Fatal("the failing evidence passed")
	}

	for call := 0; call < 100; call++ {
		if err := intake.CheckFrameworkMatch(matchIntent("n8n"), passing); err != nil {
			t.Fatalf("call %d: the passing evidence failed: %v", call, err)
		}
		err := intake.CheckFrameworkMatch(matchIntent("n8n"), failing)
		if err == nil || err.Error() != firstFailure.Error() {
			t.Fatalf("call %d: err = %v, want %v", call, err, firstFailure)
		}
	}
	for index := range failing {
		if failing[index] != failingBefore[index] {
			t.Errorf("evidence %d was changed to %+v", index, failing[index])
		}
	}
}

// S01-071, S01-072, S01-117: the proof a running product gives. The name it prints must be the signed framework. For
// CrewAI, LangGraph and the Agent SDK the number of steps that used the framework must be above zero; 0 and a number
// that is missing (0 as well) are not proven. The runners fill it in with slices 17 to 22.
func TestAFrameworkRunProofNeedsTheNameAndForSomeFrameworksStepsAboveZero(t *testing.T) {
	needsSteps := map[string]bool{"crewai": true, "langgraph": true, "agent-sdk": true}
	for _, framework := range everyFrameworkName() {
		t.Run(framework, func(t *testing.T) {
			intent := matchIntent(framework)
			if err := intake.CheckFrameworkRunProof(intent, intake.FrameworkRunProof{PrintedFramework: framework, FrameworkSteps: 3}); err != nil {
				t.Errorf("a full proof failed: %v", err)
			}
			err := intake.CheckFrameworkRunProof(intent, intake.FrameworkRunProof{PrintedFramework: framework, FrameworkSteps: 0})
			if needsSteps[framework] != (err != nil) || (err != nil && errorCodeOf(err) != "framework_not_proven") {
				t.Errorf("0 steps: err = %v, needs steps = %v; want framework_not_proven only when it needs steps", err, needsSteps[framework])
			}
			err = intake.CheckFrameworkRunProof(intent, intake.FrameworkRunProof{PrintedFramework: "", FrameworkSteps: 3})
			if errorCodeOf(err) != "framework_not_proven" {
				t.Errorf("no printed name: err = %v, want framework_not_proven", err)
			}
			err = intake.CheckFrameworkRunProof(intent, intake.FrameworkRunProof{PrintedFramework: otherThan(framework), FrameworkSteps: 3})
			if errorCodeOf(err) != "framework_mismatch" {
				t.Errorf("another printed name: err = %v, want framework_mismatch", err)
			}
		})
	}
}

// F7: a non-full scenario of a workflow may rightly run no AI step, and the check can say so without changing its count.
func TestAFrameworkRunProofCanAllowZeroStepsForANonFullScenario(t *testing.T) {
	for _, framework := range []string{"crewai", "langgraph", "agent-sdk"} {
		proof := intake.FrameworkRunProof{PrintedFramework: framework, FrameworkSteps: 0, AllowZeroSteps: true}
		if err := intake.CheckFrameworkRunProof(matchIntent(framework), proof); err != nil {
			t.Errorf("%s: err = %v, want zero steps allowed", framework, err)
		}
		if proof.FrameworkSteps != 0 {
			t.Errorf("%s: proof steps = %d, want unchanged 0", framework, proof.FrameworkSteps)
		}
	}
}

// everyFrameworkName lists the six names.
func everyFrameworkName() []string { return intakemodels.FrameworkOptions() }

// otherThan returns a framework name that is not the given one.
func otherThan(framework string) string {
	if framework == "python" {
		return "crewai"
	}
	return "python"
}

// Since slices 17, 19, 20 and 21 TypeScript, Python, n8n, CrewAI and LangGraph are built directly and tested;
// Agent SDK still tests the TypeScript project and its text is "converted, not tested", never "tested".
func TestOnlyTypeScriptPythonN8nCrewAIAndLangGraphCountAsTestedUntilTheDirectBuilds(t *testing.T) {
	for _, framework := range everyFrameworkName() {
		want := "converted, not tested"
		if framework == "typescript" || framework == "python" || framework == "n8n" || framework == "crewai" || framework == "langgraph" {
			want = "tested"
		}
		if got := intake.FrameworkTestStatus(framework); got != want {
			t.Errorf("FrameworkTestStatus(%q) = %q, want %q", framework, got, want)
		}
	}
}
