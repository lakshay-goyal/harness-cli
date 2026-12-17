package verify_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/testutil"
)

// guardMismatch is the error a stage's framework guard returns for a forced mismatch.
var guardMismatch = sharederrors.NewErrFrameworkMismatch("n8n", "python")

// S01-009, S01-068: TypeScript and Python are built directly since slice 17, CrewAI since slice 20 and LangGraph
// since slice 21; the other two frameworks keep today's TypeScript test product. The report says "converted, not
// tested" for them, and never says "tested" for them. The directly built frameworks get no such note.
func TestVerifySaysConvertedNotTestedForEveryExportFramework(t *testing.T) {
	for _, framework := range intakemodels.FrameworkOptions() {
		t.Run(framework, func(t *testing.T) {
			fixture := newVerifyLadderServiceFixture(t)
			fixture.intent.Target = &sharedmodels.ProductTarget{Framework: framework, Hosting: sharedmodels.HostingThisComputer}

			outcome, _ := fixture.run(t, requests.VerifyRequest{})

			if outcome.Report == nil {
				t.Fatal("verify saved no report")
			}
			notes := strings.Join(outcome.Report.Layers["L0"].Notes, "\n")
			if framework == "typescript" || framework == "python" || framework == "n8n" || framework == "crewai" || framework == "langgraph" {
				if strings.Contains(notes, "converted, not tested") {
					t.Errorf("notes = %q; %s is tested", notes, framework)
				}
				return
			}
			if !strings.Contains(notes, framework+": converted, not tested") {
				t.Errorf("notes = %q, want %q", notes, framework+": converted, not tested")
			}
			if strings.Contains(notes, framework+": tested") {
				t.Errorf("notes = %q; %s must never be called tested", notes, framework)
			}
		})
	}
}

// S01-068, T5: a partial verify is a stage too. A forced mismatch at its start stops it: no layer runs and no report
// is saved.
func TestAPartialVerifyStopsWhenItsFrameworkGuardFails(t *testing.T) {
	fixture := newVerifyLadderServiceFixture(t)
	changeService := &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{"verify start": guardMismatch}}
	fixture.frameworkChangeService = changeService

	outcome, err := fixture.run(t, requests.VerifyRequest{NodeID: "fetch"})

	if !errors.Is(err, guardMismatch) {
		t.Fatalf("err = %v, want the guard's mismatch", err)
	}
	if outcome.Report != nil || len(fixture.log.entries) != 0 {
		t.Errorf("report = %v, calls = %v; want neither", outcome.Report, fixture.log.entries)
	}
}

// T5 (S01-139): the acceptance of a simulation is a stage. A forced mismatch at its start stops it before a question
// is asked or a label is saved.
func TestAcceptanceStopsAtItsStartWhenTheFrameworkGuardFails(t *testing.T) {
	setup := newAcceptanceSetup(t)
	changeService := &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{"acceptance start": guardMismatch}}
	setup.frameworkChangeService = changeService
	setup.rebuildService()

	_, err := setup.collect(acceptanceTestRunID)

	if !errors.Is(err, guardMismatch) {
		t.Fatalf("err = %v, want the guard's mismatch", err)
	}
	if len(setup.prompter.questions) != 0 || len(setup.savedLabels(t)) != 0 || len(setup.phase.calls) > 1 {
		t.Errorf("asked %d questions, saved %d labels, phase calls %v; want nothing done", len(setup.prompter.questions), len(setup.savedLabels(t)), setup.phase.calls)
	}
}

// T5, T6 (S01-139): a forced mismatch at the end of the acceptance stops it before the gate is recorded and before the
// simulate phase is completed: the result is not "done".
func TestAcceptanceDoesNotFinishWhenTheFrameworkGuardFailsAtItsEnd(t *testing.T) {
	setup := newAcceptanceSetup(t)
	setup.frameworkChangeService = &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{"acceptance end": guardMismatch}}
	setup.rebuildService()
	setup.prompter.answers = map[string]string{"acceptance.decision": "yes"}

	_, err := setup.collect(acceptanceTestRunID)

	if !errors.Is(err, guardMismatch) {
		t.Fatalf("err = %v, want the guard's mismatch", err)
	}
	for _, call := range setup.phase.calls {
		if call == "RecordGate" || call == "CompletePhase(simulate)" {
			t.Errorf("phase calls = %v; the stage went on to %s", setup.phase.calls, call)
		}
	}
}

// T6: a passing acceptance is checked exactly at its start and at its end, in that order.
func TestAnApprovedAcceptanceIsCheckedAtItsStartAndItsEnd(t *testing.T) {
	setup := newAcceptanceSetup(t)
	changeService := &testutil.FakeFrameworkChangeService{}
	setup.frameworkChangeService = changeService
	setup.rebuildService()
	setup.prompter.answers = map[string]string{"acceptance.decision": "yes"}

	if _, err := setup.collect(acceptanceTestRunID); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if want := []string{"acceptance start", "acceptance end"}; !reflect.DeepEqual(changeService.GuardCalls, want) {
		t.Errorf("guard calls = %v, want %v", changeService.GuardCalls, want)
	}
}

// S01-061, S01-138: a partial verify is a stage too: it saves both its start and its end check.
func TestAPartialVerifySavesAStartAndAnEndCheck(t *testing.T) {
	fixture := newVerifyLadderServiceFixture(t)
	changeService := &testutil.FakeFrameworkChangeService{}
	fixture.frameworkChangeService = changeService

	if _, err := fixture.run(t, requests.VerifyRequest{NodeID: "fetch"}); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	if want := []string{"verify start", "verify end"}; !reflect.DeepEqual(changeService.GuardCalls, want) {
		t.Errorf("guard calls = %v, want %v", changeService.GuardCalls, want)
	}
}

// S01-061, S01-138: a full verify whose verdict fails still saves its end check before blocking the phase.
func TestAFullVerifyThatFailsStillSavesItsEndCheck(t *testing.T) {
	fixture := newVerifyLadderServiceFixture(t)
	fixture.lintService.report = verifyLadderLintReport(3, 0)
	changeService := &testutil.FakeFrameworkChangeService{}
	fixture.frameworkChangeService = changeService

	_, _ = fixture.run(t, requests.VerifyRequest{})

	foundEnd := false
	for _, call := range changeService.GuardCalls {
		if call == "verify end" {
			foundEnd = true
		}
	}
	if !foundEnd {
		t.Errorf("guard calls = %v, want a verify end check", changeService.GuardCalls)
	}
}

// S01-139: a rejected acceptance is a finished stage too: it checks acceptance end and simulate end before blocking.
func TestARejectedAcceptanceIsCheckedAtItsEnd(t *testing.T) {
	setup := newAcceptanceSetup(t)
	setup.prompter.answers = map[string]string{"acceptance.decision": "no"}
	setup.frameworkChangeService = &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{"acceptance end": guardMismatch}}
	setup.rebuildService()

	_, err := setup.collect(acceptanceTestRunID)

	if !errors.Is(err, guardMismatch) || len(setup.phase.gates) != 0 || len(setup.phase.blockReasons) != 0 {
		t.Errorf("err = %v, gates = %+v, blocks = %v; want the mismatch before the gate and block", err, setup.phase.gates, setup.phase.blockReasons)
	}
}

// S01-139: a rejected acceptance checks the simulate end before it blocks the phase.
func TestARejectedAcceptanceChecksSimulateEndBeforeBlocking(t *testing.T) {
	setup := newAcceptanceSetup(t)
	setup.prompter.answers = map[string]string{"acceptance.decision": "no"}
	setup.frameworkChangeService = &testutil.FakeFrameworkChangeService{GuardErrors: map[string]error{"simulate end": guardMismatch}}
	setup.rebuildService()

	_, err := setup.collect(acceptanceTestRunID)

	if !errors.Is(err, guardMismatch) || len(setup.phase.blockReasons) != 0 {
		t.Errorf("err = %v, blocks = %v; want the mismatch before BlockPhase", err, setup.phase.blockReasons)
	}
}
