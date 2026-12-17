package intake_test

import (
	"strings"
	"testing"

	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// chainCheck is one saved framework_check event of the chain tests.
func chainCheck(stage string, moment string, found string, result string) types.FrameworkCheckData {
	return types.FrameworkCheckData{Stage: stage, Moment: moment, Expected: "crewai", Found: found, Source: "somewhere", Result: result}
}

// chainStages are the stages the report of these tests walks through.
var chainStages = []string{"sign", "research", "design", "build"}

// okChecks are the saved checks of a project whose stages all ended well.
func okChecks() []types.FrameworkCheckData {
	checks := []types.FrameworkCheckData{}
	for _, stage := range chainStages {
		checks = append(checks, chainCheck(stage, "start", "crewai", "ok"), chainCheck(stage, "end", "crewai", "ok"))
	}
	return checks
}

// withoutCheck returns the checks without those of a stage and moment.
func withoutCheck(checks []types.FrameworkCheckData, stage string, moment string) []types.FrameworkCheckData {
	kept := []types.FrameworkCheckData{}
	for _, check := range checks {
		if check.Stage != stage || check.Moment != moment {
			kept = append(kept, check)
		}
	}
	return kept
}

// T8 (S01-012, S01-070): the report prints the chain of Part A, word for word: the heading, one line per stage with
// the label padded with dots, the framework found, and "ok". The line of the signed contract says "(signed)".
func TestTheChainOfAFullProjectIsPrintedAsInPartA(t *testing.T) {
	report := intake.BuildFrameworkChain("crewai", chainStages, okChecks())

	want := "Framework check: you asked for crewai\n" +
		"  intent.yaml ..... crewai   ok (signed)\n" +
		"  research ........ crewai   ok\n" +
		"  design .......... crewai   ok\n" +
		"  build folder .... crewai   ok\n"
	if !strings.HasPrefix(report.Text, want) {
		t.Errorf("text =\n%s\nwant it to start with\n%s", report.Text, want)
	}
	if !report.IsDone || strings.Contains(report.Text, "Nothing was marked as done.") {
		t.Errorf("done = %v, text = %q; want a full chain that is done", report.IsDone, report.Text)
	}
}

// T8 (S01-012, S01-011): the stage that stopped shows the framework found and STOPPED, and the report says that
// nothing was marked as done. This is the example of Part A.
func TestTheChainOfAStoppedBuildShowsStoppedAndIsNotDone(t *testing.T) {
	checks := append(withoutCheck(okChecks(), "build", "end"), chainCheck("build", "end", "python", "mismatch"))

	report := intake.BuildFrameworkChain("crewai", chainStages, checks)

	if !strings.Contains(report.Text, "  build folder .... python   STOPPED\n") {
		t.Errorf("text =\n%s\nwant the line \"  build folder .... python   STOPPED\"", report.Text)
	}
	if report.IsDone || !strings.Contains(report.Text, "Nothing was marked as done.") {
		t.Errorf("done = %v, text = %q; want not done and the sentence \"Nothing was marked as done.\"", report.IsDone, report.Text)
	}
}

// T8 (S01-070, S01-138): a stage without a saved check at its end shows as missing and the report is not done. The
// stage that has only its start saved did not finish, so it is missing too.
func TestAMissingStageShowsAsMissingAndTheReportIsNotDone(t *testing.T) {
	cases := map[string][]types.FrameworkCheckData{
		"no check at all":      withoutCheck(withoutCheck(okChecks(), "design", "start"), "design", "end"),
		"only the start saved": withoutCheck(okChecks(), "design", "end"),
	}
	for name, checks := range cases {
		t.Run(name, func(t *testing.T) {
			report := intake.BuildFrameworkChain("crewai", chainStages, checks)

			line := lineOf(report.Text, "design")
			if !strings.Contains(line, "missing") || strings.Contains(line, " ok") {
				t.Errorf("design line = %q, want it to say missing", line)
			}
			if report.IsDone || !strings.Contains(report.Text, "Nothing was marked as done.") {
				t.Errorf("done = %v, text = %q; want not done", report.IsDone, report.Text)
			}
		})
	}
}

// T8: a stage that failed for lack of evidence (not_proven) is STOPPED, not ok. An empty chain is not done either.
func TestAStageWithoutProofIsStoppedAndAnEmptyChainIsNotDone(t *testing.T) {
	checks := append(withoutCheck(okChecks(), "research", "end"), chainCheck("research", "end", "", "not_proven"))

	report := intake.BuildFrameworkChain("crewai", chainStages, checks)

	if line := lineOf(report.Text, "research"); !strings.Contains(line, "STOPPED") || report.IsDone {
		t.Errorf("research line = %q, done = %v; want STOPPED and not done", line, report.IsDone)
	}
	empty := intake.BuildFrameworkChain("crewai", chainStages, nil)
	if empty.IsDone || !strings.Contains(empty.Text, "missing") {
		t.Errorf("done = %v, text = %q; want every stage missing and not done", empty.IsDone, empty.Text)
	}
}

// lineOf returns the first line of the text that starts with the label (after the indent), or "".
func lineOf(text string, label string) string {
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), label) {
			return line
		}
	}
	return ""
}

// S08-081: the status line of a signed project whose config.json agrees is "Framework   <signed> = <found>, ok". When
// config.json names another framework the line says STOPPED. Without a signed contract there is no line.
func TestTheStatusLineShowsTheSignedAndTheSavedFramework(t *testing.T) {
	harness, _ := signedN8nProject(t)
	source, isSource := newFrameworkChangeService(harness).(types.FrameworkStatusLineSource)
	if !isSource {
		t.Fatal("the framework change service has no FrameworkStatusLine")
	}
	if line := source.FrameworkStatusLine(); line != "Framework   n8n = n8n, ok" {
		t.Errorf("line = %q, want %q", line, "Framework   n8n = n8n, ok")
	}

	editFrameworkInConfig(t, harness, "crewai")
	if line := source.FrameworkStatusLine(); line != "Framework   n8n = crewai, STOPPED" {
		t.Errorf("after the edit: line = %q, want %q", line, "Framework   n8n = crewai, STOPPED")
	}

	unsigned := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	unsignedSource := newFrameworkChangeService(unsigned).(types.FrameworkStatusLineSource)
	if line := unsignedSource.FrameworkStatusLine(); line != "" {
		t.Errorf("without a contract: line = %q, want none", line)
	}
}

// T6, T8: a chain with no saved sign-check shows the sign as missing and is not done, even when the signature fits.
func TestAChainWithoutASavedSignCheckIsNotDone(t *testing.T) {
	harness, _ := signedN8nProject(t)
	changeService := intake.NewFrameworkChangeService(types.IntakeDependencies{
		PhaseService: harness.phaseService, IntentService: harness.intentService,
		IntentRepository: harness.intentRepository, EventSink: harness.sink, Config: harness.config,
		SpecRepository:  designrepositories.NewSpecRepository(harness.memoryStore),
		EventRepository: sharedrepositories.NewEventRepository(harness.memoryStore),
	}, testutil.DiscardLogger(), testutil.FixedClock())
	source, isSource := changeService.(intake.FrameworkChainSource)
	if !isSource {
		t.Fatal("the framework change service has no FrameworkChain")
	}

	report, err := source.FrameworkChain()

	if err != nil {
		t.Fatalf("FrameworkChain failed: %v", err)
	}
	if report.IsDone || !strings.Contains(lineOf(report.Text, "intent.yaml"), "missing") {
		t.Errorf("done = %v, text =\n%s; want the sign line missing and not done", report.IsDone, report.Text)
	}
}
