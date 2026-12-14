package researchcommands_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	researchcommands "harness_cli/internal/cli/researchcommands"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/dtos/researchdtos"
	"harness_cli/internal/mappers/researchmappers"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/research"
	"harness_cli/internal/services/shared"
)

// gapsCommandExpectedText is the exact S37 §4.7 text of `forge gaps` for gapsCommandTestAnalysis.
const gapsCommandExpectedText = `Reference workflow (2 steps):
  1. Load subscribers who have not unsubscribed.  [C14]
  2. Add a one-click unsubscribe header to every message.  [C14, C15]
Gaps vs your request: must 1 · should 1 · could 0
  G1  must    pending  request: send to everyone at once
                       practice: bulk senders must offer one-click unsubscribe  [C14]
  G2  should  pending  request: post at fixed times
                       practice: vary posting minutes  [C3, C10]
Next: forge gaps decide
`

// gapsCommandNextLine is the last line of `forge gaps` while a gap is pending.
const gapsCommandNextLine = "Next: forge gaps decide"

// gapsCommandFakeService records what the gap commands pass and returns a scripted analysis and errors.
// With askQuestion set, DecideGaps asks it once through the given prompter.
type gapsCommandFakeService struct {
	analysis       research.GapAnalysis
	loadError      error
	decideError    error
	askQuestion    *sharedmodels.Question
	refreshValues  []bool
	prompters      []shared.Prompter
	answers        []sharedmodels.Answer
	analyzeCalls   int
	loadSavedCalls int
}

// LoadSavedGaps counts calls and returns the scripted gap list.
func (service *gapsCommandFakeService) LoadSavedGaps() (*researchmodels.GapList, error) {
	service.loadSavedCalls++
	return service.analysis.Gaps, service.loadError
}

// AnalyzeGaps is not called by the commands; it counts calls so a test can prove that.
func (service *gapsCommandFakeService) AnalyzeGaps(ctx context.Context) (*researchmodels.GapList, error) {
	service.analyzeCalls++
	return service.analysis.Gaps, service.loadError
}

// LoadOrAnalyzeGaps records the refresh flag and returns the script.
func (service *gapsCommandFakeService) LoadOrAnalyzeGaps(ctx context.Context, refresh bool) (research.GapAnalysis, error) {
	service.refreshValues = append(service.refreshValues, refresh)
	return service.analysis, service.loadError
}

// DecideGaps records the prompter, optionally asks one question, and returns the script.
func (service *gapsCommandFakeService) DecideGaps(prompter shared.Prompter) error {
	service.prompters = append(service.prompters, prompter)
	if service.askQuestion != nil {
		answer, err := prompter.Ask(*service.askQuestion)
		if err != nil {
			return err
		}
		service.answers = append(service.answers, answer)
	}
	return service.decideError
}

// gapsCommandTestAnalysis is the saved analysis of the §4.7 text example: two steps, two pending gaps.
func gapsCommandTestAnalysis() research.GapAnalysis {
	return research.GapAnalysis{
		Reference: &researchmodels.ReferenceWorkflow{
			SchemaVersion: researchmodels.CurrentReferenceWorkflowSchemaVersion,
			Steps: []researchmodels.ReferenceStep{
				{Order: 1, Text: "Load subscribers who have not unsubscribed.", ClaimIDs: []string{"C14"}},
				{Order: 2, Text: "Add a one-click unsubscribe header to every message.", ClaimIDs: []string{"C14", "C15"}},
			},
		},
		Gaps: &researchmodels.GapList{
			SchemaVersion: researchmodels.CurrentGapListSchemaVersion,
			Gaps: []researchmodels.Gap{
				{ID: "G1", Severity: researchmodels.GapSeverityMust, RequestSays: "send to everyone at once",
					PracticeSays: "bulk senders must offer one-click unsubscribe", ClaimIDs: []string{"C14"}, Decision: researchmodels.GapDecisionPending},
				{ID: "G2", Severity: researchmodels.GapSeverityShould, RequestSays: "post at fixed times",
					PracticeSays: "vary posting minutes", ClaimIDs: []string{"C3", "C10"}, Decision: researchmodels.GapDecisionPending},
			},
		},
		Analyzed: false,
	}
}

// gapsCommandDecidedAnalysis is the saved analysis after a decide run: one gap of every decision.
func gapsCommandDecidedAnalysis() research.GapAnalysis {
	analysis := gapsCommandTestAnalysis()
	analysis.Gaps = &researchmodels.GapList{
		SchemaVersion: researchmodels.CurrentGapListSchemaVersion,
		Gaps: []researchmodels.Gap{
			{ID: "G1", Severity: researchmodels.GapSeverityMust, RequestSays: "r1", PracticeSays: "p1", ClaimIDs: []string{"C14"},
				Decision: researchmodels.GapDecisionRejected, Reason: "internal list only", Override: true},
			{ID: "G2", Severity: researchmodels.GapSeverityShould, RequestSays: "r2", PracticeSays: "p2", ClaimIDs: []string{"C3"}, Decision: researchmodels.GapDecisionDeferred},
			{ID: "G3", Severity: researchmodels.GapSeverityCould, RequestSays: "r3", PracticeSays: "p3", ClaimIDs: []string{"C10"}, Decision: researchmodels.GapDecisionAdopted},
		},
	}
	return analysis
}

// gapsCommandMustQuestion is the question the service asks about a must gap (S37 R17).
func gapsCommandMustQuestion() *sharedmodels.Question {
	return &sharedmodels.Question{
		ID:          "G1",
		Text:        "G1 (must): send to everyone at once",
		Kind:        sharedmodels.QuestionKindSingleChoice,
		Options:     []sharedmodels.QuestionOption{{Value: "adopt", Label: "adopt"}, {Value: "reject", Label: "reject"}},
		Recommended: "adopt",
	}
}

// writeGapsAnswerFile writes an answer file into a fresh temporary folder and returns its path.
func writeGapsAnswerFile(t *testing.T, fileName string, content string) string {
	t.Helper()
	answerFilePath := filepath.Join(t.TempDir(), fileName)
	if err := os.WriteFile(answerFilePath, []byte(content), 0o600); err != nil {
		t.Fatalf("writing the answer file: %v", err)
	}
	return answerFilePath
}

// T30 (S37 R14, §4.7): `forge gaps` prints the reference and the gaps exactly as documented, ending with the
// Next: line while a gap is pending.
func TestGapsCommandPrintsReferenceAndGaps(t *testing.T) {
	gapService := &gapsCommandFakeService{analysis: gapsCommandTestAnalysis()}

	result := clitest.RunCommand(t, researchcommands.NewGapsCommand(gapService), "")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	if result.Stdout != gapsCommandExpectedText {
		t.Errorf("expected:\n%s\ngot:\n%s", gapsCommandExpectedText, result.Stdout)
	}
	if result.Stderr != "" {
		t.Errorf("expected nothing on stderr, got %q", result.Stderr)
	}
}

// T30b (S37 §4.7): the last line is `Research passed.` only when no gap is pending and research has passed;
// otherwise it stays `Next: forge gaps decide`.
func TestGapsCommandEndsWithResearchPassedOnlyWhenNothingIsPending(t *testing.T) {
	testCases := []struct {
		name             string
		analysis         research.GapAnalysis
		researchPassed   bool
		expectedLastLine string
	}{
		{name: "all decided and research passed", analysis: gapsCommandDecidedAnalysis(), researchPassed: true, expectedLastLine: "Research passed."},
		{name: "pending gaps and research passed", analysis: gapsCommandTestAnalysis(), researchPassed: true, expectedLastLine: gapsCommandNextLine},
		{name: "all decided and research not passed", analysis: gapsCommandDecidedAnalysis(), researchPassed: false, expectedLastLine: gapsCommandNextLine},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			analysis := testCase.analysis
			analysis.ResearchPassed = testCase.researchPassed
			gapService := &gapsCommandFakeService{analysis: analysis}

			result := clitest.RunCommand(t, researchcommands.NewGapsCommand(gapService), "")

			if result.ExitCode != sharederrors.ExitCodeSuccess {
				t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
			}
			if !strings.HasSuffix(result.Stdout, "\n"+testCase.expectedLastLine+"\n") {
				t.Errorf("expected the last line %q, got:\n%s", testCase.expectedLastLine, result.Stdout)
			}
			if testCase.expectedLastLine != gapsCommandNextLine && strings.Contains(result.Stdout, "Next:") {
				t.Errorf("expected no Next: line, got:\n%s", result.Stdout)
			}
		})
	}
}

// T30c (S37 §4.7): "practice:" lines up under "request:" also for decisions longer than "pending" and for
// ids from G10 on.
func TestGapsCommandLinesUpPracticeUnderRequestForLongValues(t *testing.T) {
	analysis := gapsCommandDecidedAnalysis()
	analysis.Gaps.Gaps[2].ID = "G10"
	gapService := &gapsCommandFakeService{analysis: analysis}

	result := clitest.RunCommand(t, researchcommands.NewGapsCommand(gapService), "")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(result.Stdout, "  G1  must    rejected  request: r1\n                        practice: p1  [C14]\n") {
		t.Errorf("expected the rejected row lined up, got:\n%s", result.Stdout)
	}
	lines := strings.Split(result.Stdout, "\n")
	checkedRows := 0
	for index := 1; index < len(lines); index++ {
		practiceColumn := strings.Index(lines[index], "practice: ")
		if practiceColumn < 0 {
			continue
		}
		checkedRows++
		if requestColumn := strings.Index(lines[index-1], "request: "); requestColumn != practiceColumn {
			t.Errorf("expected practice: at column %d under request:, got %d in:\n%s\n%s", requestColumn, practiceColumn, lines[index-1], lines[index])
		}
	}
	if checkedRows != len(analysis.Gaps.Gaps) {
		t.Errorf("expected %d gap rows, got %d", len(analysis.Gaps.Gaps), checkedRows)
	}
}

// T31 (S37 R14, §4.7): `forge gaps --json` prints the GapAnalysisDTO as indented JSON and no Next: line.
func TestGapsCommandWithJSONPrintsTheDTO(t *testing.T) {
	analysis := gapsCommandTestAnalysis()
	analysis.Analyzed = true
	gapService := &gapsCommandFakeService{analysis: analysis}

	result := clitest.RunCommand(t, researchcommands.NewGapsCommand(gapService), "", "--json")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	var printedDTO researchdtos.GapAnalysisDTO
	decoder := json.NewDecoder(strings.NewReader(result.Stdout))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&printedDTO); err != nil {
		t.Fatalf("expected the output to decode into GapAnalysisDTO, got %v:\n%s", err, result.Stdout)
	}
	expectedDTO := researchmappers.ToGapAnalysisDTO(analysis.Reference, analysis.Gaps, true)
	if !reflect.DeepEqual(printedDTO, expectedDTO) {
		t.Errorf("expected %+v, got %+v", expectedDTO, printedDTO)
	}
	if !strings.Contains(result.Stdout, "\n  \"reference\": [") {
		t.Errorf("expected indented JSON, got:\n%s", result.Stdout)
	}
	if strings.Contains(result.Stdout, gapsCommandNextLine) {
		t.Errorf("expected no Next: line with --json, got:\n%s", result.Stdout)
	}
}

// T32 (S37 R01, R13; edge case E36): the command passes --refresh to LoadOrAnalyzeGaps (false without it);
// an extra argument is a usage error and the service is not called.
func TestGapsCommandPassesRefreshToTheService(t *testing.T) {
	testCases := []struct {
		name            string
		arguments       []string
		expectedRefresh bool
	}{
		{name: "no flag", arguments: []string{}, expectedRefresh: false},
		{name: "refresh", arguments: []string{"--refresh"}, expectedRefresh: true},
		{name: "refresh with json", arguments: []string{"--refresh", "--json"}, expectedRefresh: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			gapService := &gapsCommandFakeService{analysis: gapsCommandTestAnalysis()}

			result := clitest.RunCommand(t, researchcommands.NewGapsCommand(gapService), "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeSuccess {
				t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
			}
			if !reflect.DeepEqual(gapService.refreshValues, []bool{testCase.expectedRefresh}) {
				t.Errorf("expected one call with refresh %v, got %v", testCase.expectedRefresh, gapService.refreshValues)
			}
			if gapService.analyzeCalls != 0 || len(gapService.prompters) != 0 {
				t.Errorf("expected only LoadOrAnalyzeGaps to be called")
			}
		})
	}

	t.Run("extra argument", func(t *testing.T) {
		gapService := &gapsCommandFakeService{analysis: gapsCommandTestAnalysis()}

		result := clitest.RunCommand(t, researchcommands.NewGapsCommand(gapService), "", "extra")

		if result.ExitCode == sharederrors.ExitCodeSuccess || result.Stdout != "" || !strings.HasPrefix(result.Stderr, "Error: ") {
			t.Errorf("expected a usage error with no stdout, got exit %d, stdout %q, stderr %q", result.ExitCode, result.Stdout, result.Stderr)
		}
		if len(gapService.refreshValues) != 0 {
			t.Errorf("expected the service not to run, got %v", gapService.refreshValues)
		}
	})
}

// T33 (S37 R25, R27; edge case E37): `forge gaps decide --answers <file>` hands an AnswerFilePrompter on the
// file (a path with a space) to DecideGaps once, and prints the one summary line.
func TestGapsDecideCommandUsesTheAnswerFileAndPrintsTheSummary(t *testing.T) {
	answerFilePath := writeGapsAnswerFile(t, "my answers.json", `{"schema_version":1,"answers":{"G1":"reject"}}`)
	gapService := &gapsCommandFakeService{analysis: gapsCommandDecidedAnalysis(), askQuestion: gapsCommandMustQuestion()}

	result := clitest.RunCommand(t, researchcommands.NewGapsCommand(gapService), "", "decide", "--answers", answerFilePath)

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	if len(gapService.prompters) != 1 {
		t.Fatalf("expected DecideGaps called once, got %d", len(gapService.prompters))
	}
	if _, isAnswerFile := gapService.prompters[0].(*prompteradapters.AnswerFilePrompter); !isAnswerFile {
		t.Errorf("expected an AnswerFilePrompter, got %T", gapService.prompters[0])
	}
	if len(gapService.answers) != 1 || !reflect.DeepEqual(gapService.answers[0].Values, []string{"reject"}) {
		t.Errorf("expected the answer reject from the file, got %+v", gapService.answers)
	}
	expectedLine := "Gaps decided: adopted 1 · rejected 1 (1 override) · deferred 1. Research passed (gate gaps_acknowledged approved).\n"
	if result.Stdout != expectedLine {
		t.Errorf("expected %q, got %q", expectedLine, result.Stdout)
	}
	for _, refresh := range gapService.refreshValues {
		if refresh {
			t.Errorf("expected decide never to ask for a refresh")
		}
	}
	if gapService.analyzeCalls != 0 {
		t.Errorf("expected decide never to run an analysis")
	}
	// Review F05: the summary only reads the saved gaps.json; it never goes through LoadOrAnalyzeGaps.
	if len(gapService.refreshValues) != 0 || gapService.loadSavedCalls != 1 {
		t.Errorf("expected one LoadSavedGaps call and no LoadOrAnalyzeGaps call, got %d and %d", gapService.loadSavedCalls, len(gapService.refreshValues))
	}
}

// T34 (S37 R22, R27): a rejected must gap exits 7 with the message once on stderr and nothing on stdout;
// without --answers the service gets a terminal prompter that reads standard input.
func TestGapsDecideCommandReturnsExitSevenForRejectedMust(t *testing.T) {
	mustError := researcherrors.NewErrMustGapRejected([]string{"G1"})
	gapService := &gapsCommandFakeService{analysis: gapsCommandDecidedAnalysis(), askQuestion: gapsCommandMustQuestion(), decideError: mustError}

	result := clitest.RunCommand(t, researchcommands.NewGapsCommand(gapService), "reject\n", "decide")

	if result.ExitCode != sharederrors.ExitCodeBlocked {
		t.Fatalf("expected exit %d, got %d with stderr %q", sharederrors.ExitCodeBlocked, result.ExitCode, result.Stderr)
	}
	if strings.Count(result.Stderr, mustError.Error()) != 1 || !strings.HasPrefix(result.Stderr, "Error: ") {
		t.Errorf("expected the message once on stderr, got %q", result.Stderr)
	}
	if strings.Contains(result.Stdout, "Gaps decided") {
		t.Errorf("expected no summary line, got %q", result.Stdout)
	}
	if len(gapService.prompters) != 1 {
		t.Fatalf("expected DecideGaps called once, got %d", len(gapService.prompters))
	}
	if _, isTerminal := gapService.prompters[0].(*sharedcommands.TerminalPrompter); !isTerminal {
		t.Errorf("expected the terminal prompter without --answers, got %T", gapService.prompters[0])
	}
	if len(gapService.answers) != 1 || !reflect.DeepEqual(gapService.answers[0].Values, []string{"reject"}) {
		t.Errorf("expected the answer reject read from standard input, got %+v", gapService.answers)
	}
}

// T41 (S37 R27, §4.7; edge case E36): `forge gaps decide` refuses extra arguments, unknown flags and a bad
// answer file before the service runs; the answer-file error keeps its S19 exit code.
func TestGapsDecideCommandRejectsBadArgumentsAndAnswerFiles(t *testing.T) {
	missingAnswerFile := filepath.Join(t.TempDir(), "missing.json")
	invalidAnswerFile := writeGapsAnswerFile(t, "answers.json", "this is not json")
	testCases := []struct {
		name             string
		arguments        []string
		expectedExitCode int // 0 means "any failure"
	}{
		{name: "extra argument", arguments: []string{"decide", "extra"}},
		{name: "json flag is not defined", arguments: []string{"decide", "--json"}},
		{name: "missing answer file", arguments: []string{"decide", "--answers", missingAnswerFile}, expectedExitCode: sharederrors.ExitCodeNotFound},
		{name: "invalid answer file", arguments: []string{"decide", "--answers", invalidAnswerFile}, expectedExitCode: sharederrors.ExitCodeInvalidInput},
		{name: "blank answers flag", arguments: []string{"decide", "--answers", ""}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			gapService := &gapsCommandFakeService{analysis: gapsCommandDecidedAnalysis()}

			result := clitest.RunCommand(t, researchcommands.NewGapsCommand(gapService), "", testCase.arguments...)

			if result.ExitCode == sharederrors.ExitCodeSuccess {
				t.Fatalf("expected a failure, got exit 0 and stdout %q", result.Stdout)
			}
			if testCase.expectedExitCode != 0 && result.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d with stderr %q", testCase.expectedExitCode, result.ExitCode, result.Stderr)
			}
			if result.Stdout != "" || !strings.HasPrefix(result.Stderr, "Error: ") {
				t.Errorf("expected no stdout and an error line, got stdout %q stderr %q", result.Stdout, result.Stderr)
			}
			if len(gapService.prompters) != 0 || len(gapService.refreshValues) != 0 {
				t.Errorf("expected the service not to run")
			}
		})
	}
}

// T48 (S37 R14; edge cases E23, E26): text from the model reaches the terminal with no escape sequence and no
// line break inside a gap row.
func TestGapsCommandStripsControlCharactersFromTheText(t *testing.T) {
	analysis := gapsCommandTestAnalysis()
	analysis.Reference.Steps[0].Text = "Load \x1b[31msubscribers\x1b[0m\nnow."
	analysis.Gaps.Gaps[0].RequestSays = "send\nto everyone\x07"
	analysis.Gaps.Gaps[1].PracticeSays = "vary\tposting \x1b]0;pwned\x07minutes"
	gapService := &gapsCommandFakeService{analysis: analysis}

	textResult := clitest.RunCommand(t, researchcommands.NewGapsCommand(gapService), "")
	jsonResult := clitest.RunCommand(t, researchcommands.NewGapsCommand(gapService), "", "--json")

	for _, output := range []string{textResult.Stdout, jsonResult.Stdout} {
		if strings.ContainsAny(output, "\x1b\x07\t") || strings.Contains(output, `\u001b`) || strings.Contains(output, `\u0007`) {
			t.Errorf("expected no control character in the output, got %q", output)
		}
	}
	expectedLines := []string{
		"  1. Load [31msubscribers[0m now.  [C14]\n",
		"  G1  must    pending  request: send to everyone\n",
		"                       practice: vary posting ]0;pwnedminutes  [C3, C10]\n",
	}
	for _, expectedLine := range expectedLines {
		if !strings.Contains(textResult.Stdout, expectedLine) {
			t.Errorf("expected the line %q, got:\n%s", expectedLine, textResult.Stdout)
		}
	}
}
