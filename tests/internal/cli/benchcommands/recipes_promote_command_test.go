package benchcommands_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	benchcommands "harness_cli/internal/cli/benchcommands"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/bench"
	"harness_cli/internal/services/shared"
)

// recipePromotionCommandFakeService records the request and prompter of PromoteRecipes and returns a scripted result.
// With askQuestion set it asks that question once through the prompter it was given.
type recipePromotionCommandFakeService struct {
	result      benchmodels.RecipePromotionResult
	promoteErr  error
	askQuestion *sharedmodels.Question
	requests    []bench.PromoteRecipesRequest
	prompters   []shared.Prompter
	answers     []sharedmodels.Answer
}

// DetectProposals is not called by the command.
func (service *recipePromotionCommandFakeService) DetectProposals(ctx context.Context, request bench.PromoteRecipesRequest) (benchmodels.RecipePromotionResult, error) {
	return benchmodels.RecipePromotionResult{}, nil
}

// ReviewProposals is not called by the command.
func (service *recipePromotionCommandFakeService) ReviewProposals(ctx context.Context, prompter shared.Prompter) ([]benchmodels.ProposalDecision, error) {
	return nil, nil
}

// PromoteRecipes records its input, optionally asks one question, and returns the script.
func (service *recipePromotionCommandFakeService) PromoteRecipes(ctx context.Context, request bench.PromoteRecipesRequest, prompter shared.Prompter) (benchmodels.RecipePromotionResult, error) {
	service.requests = append(service.requests, request)
	service.prompters = append(service.prompters, prompter)
	if service.askQuestion != nil {
		answer, err := prompter.Ask(*service.askQuestion)
		if err != nil {
			return benchmodels.RecipePromotionResult{}, err
		}
		service.answers = append(service.answers, answer)
	}
	return service.result, service.promoteErr
}

// recipePromotionCommandQuestion is the promote question of one proposal id (the id holds slashes).
func recipePromotionCommandQuestion() *sharedmodels.Question {
	return &sharedmodels.Question{
		ID:   "promote:social/x-posting/v1.1.0",
		Text: "Promote social/x-posting/v1.1.0 into the recipe library?",
		Kind: sharedmodels.QuestionKindSingleChoice,
		Options: []sharedmodels.QuestionOption{
			{Value: benchmodels.ProposalAnswerApprove}, {Value: benchmodels.ProposalAnswerReject}, {Value: benchmodels.ProposalAnswerLater},
		},
		Default: benchmodels.ProposalAnswerLater,
	}
}

// recipePromotionCommandFullResult is the result behind the §4.6 text example.
func recipePromotionCommandFullResult() benchmodels.RecipePromotionResult {
	return benchmodels.RecipePromotionResult{
		ProjectsScanned:  3,
		SkippedProjects:  []benchmodels.SkippedProject{{Directory: "/work/old-bot", Reason: "forge.lock pins no recipe"}},
		StaleProposals:   []string{"email/triage/v1.1.0"},
		HeldBackRecipes:  []benchmodels.HeldBackRecipe{{RecipeID: "email/triage", Reason: "proposal email/triage/v1.2.0 is waiting for review"}},
		CreatedProposals: []benchmodels.CreatedProposal{{ProposalID: "social/x-posting/v1.1.0", Location: "/work/x-poster-a/.forge/proposals/recipes/social/x-posting/v1.1.0.md", AdditionCount: 1, DeferredCount: 0}},
		Decisions: []benchmodels.ProposalDecision{
			{ProposalID: "social/x-posting/v1.1.0", Status: benchmodels.ProposalStatusApproved, RecipeLocation: "/work/x-poster-a/.forge/proposals/recipes/social/x-posting/v1.1.0/RECIPE.md"},
			{ProposalID: "email/triage/v1.2.0", Status: benchmodels.ProposalStatusRejected},
		},
	}
}

// recipePromotionCommandWriteAnswers writes an answer file and returns its path.
func recipePromotionCommandWriteAnswers(t *testing.T, content string) string {
	t.Helper()
	answerPath := filepath.Join(t.TempDir(), "approve.json")
	if err := os.WriteFile(answerPath, []byte(content), 0o600); err != nil {
		t.Fatalf("writing the answer file: %v", err)
	}
	return answerPath
}

// recipePromotionCommandExpectedText is the exact §4.6 text for recipePromotionCommandFullResult.
const recipePromotionCommandExpectedText = `Scanned 3 projects.
Skipped /work/old-bot: forge.lock pins no recipe
Marked stale: email/triage/v1.1.0
Held back email/triage: proposal email/triage/v1.2.0 is waiting for review
Created proposal social/x-posting/v1.1.0 with 1 addition (0 deferred): /work/x-poster-a/.forge/proposals/recipes/social/x-posting/v1.1.0.md
Approved social/x-posting/v1.1.0: wrote /work/x-poster-a/.forge/proposals/recipes/social/x-posting/v1.1.0/RECIPE.md
Rejected email/triage/v1.2.0
Left pending: none
`

// T35 (R25, R26, E08, E53, E56): --from values become absolute (spaces and non-ASCII kept), --min-runs is passed,
// --answers gives an answer-file prompter that reads keys with slashes, and the summary has the §4.6 lines.
func TestRecipesPromoteCommandUsesTheAnswerFileAndPrintsTheSummary(t *testing.T) {
	answerPath := recipePromotionCommandWriteAnswers(t, `{"schema_version":1,"answers":{"promote:social/x-posting/v1.1.0":"approve"}}`)
	service := &recipePromotionCommandFakeService{result: recipePromotionCommandFullResult(), askQuestion: recipePromotionCommandQuestion()}
	workingDirectory, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd failed: %v", err)
	}

	result := clitest.RunCommand(t, benchcommands.NewRecipesPromoteCommand(service), "", "--from", "relative dir", "--from", "/work/ünï projet", "--min-runs", "4", "--answers", answerPath)

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	if result.Stdout != recipePromotionCommandExpectedText {
		t.Errorf("expected:\n%s\ngot:\n%s", recipePromotionCommandExpectedText, result.Stdout)
	}
	if len(service.requests) != 1 || service.requests[0].MinimumRuns != 4 ||
		strings.Join(service.requests[0].ExtraProjectDirectories, "|") != filepath.Join(workingDirectory, "relative dir")+"|/work/ünï projet" {
		t.Errorf("unexpected request: %+v", service.requests)
	}
	if _, isAnswerFile := service.prompters[0].(*prompteradapters.AnswerFilePrompter); !isAnswerFile {
		t.Errorf("expected an AnswerFilePrompter, got %T", service.prompters[0])
	}
	if len(service.answers) != 1 || strings.Join(service.answers[0].Values, ",") != benchmodels.ProposalAnswerApprove {
		t.Errorf("expected the answer approve from the file, got %+v", service.answers)
	}
}

// T41 (R25, E01, E55, E56): singular and plural wording, one line per stale id, pending ids joined by ", ", and the last line always prints.
func TestRecipesPromoteCommandPrintsSingularPluralAndPendingLines(t *testing.T) {
	testCases := []struct {
		name     string
		result   benchmodels.RecipePromotionResult
		expected string
	}{
		{"one project and nothing else", benchmodels.RecipePromotionResult{ProjectsScanned: 1}, "Scanned 1 project.\nLeft pending: none\n"},
		{"plural additions and two stale", benchmodels.RecipePromotionResult{
			ProjectsScanned:  2,
			StaleProposals:   []string{"a/b/v1.1.0", "c/d/v1.1.0"},
			CreatedProposals: []benchmodels.CreatedProposal{{ProposalID: "a/b/v1.2.0", Location: "/f/a.md", AdditionCount: 2, DeferredCount: 3}},
		}, "Scanned 2 projects.\nMarked stale: a/b/v1.1.0\nMarked stale: c/d/v1.1.0\nCreated proposal a/b/v1.2.0 with 2 additions (3 deferred): /f/a.md\nLeft pending: none\n"},
		{"two pending", benchmodels.RecipePromotionResult{
			ProjectsScanned: 3,
			Decisions: []benchmodels.ProposalDecision{
				{ProposalID: "a/b/v1.1.0", Status: benchmodels.ProposalStatusPending},
				{ProposalID: "c/d/v1.1.0", Status: benchmodels.ProposalStatusPending},
			},
		}, "Scanned 3 projects.\nLeft pending: a/b/v1.1.0, c/d/v1.1.0\n"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := &recipePromotionCommandFakeService{result: testCase.result}

			result := clitest.RunCommand(t, benchcommands.NewRecipesPromoteCommand(service), "")

			if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != testCase.expected {
				t.Errorf("expected exit 0 and %q, got exit %d and %q", testCase.expected, result.ExitCode, result.Stdout)
			}
			if len(service.requests) != 1 || service.requests[0].MinimumRuns != bench.DefaultMinimumRuns || len(service.requests[0].ExtraProjectDirectories) != 0 {
				t.Errorf("expected the default minimum 3 and no extra folders, got %+v", service.requests)
			}
		})
	}
}

// T36 (R25, R26, E24, E54, E57): --json prints one JSON object on stdout and the terminal prompter writes to stderr;
// with --answers and --json stdout is still only the JSON.
func TestRecipesPromoteCommandPrintsJSONOnlyOnStdout(t *testing.T) {
	service := &recipePromotionCommandFakeService{result: benchmodels.RecipePromotionResult{ProjectsScanned: 1}, askQuestion: recipePromotionCommandQuestion()}

	result := clitest.RunCommand(t, benchcommands.NewRecipesPromoteCommand(service), "approve\n", "--json")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	var decoded map[string]any
	if err := json.Unmarshal([]byte(result.Stdout), &decoded); err != nil {
		t.Fatalf("stdout is not one JSON object: %v\n%s", err, result.Stdout)
	}
	if list, isList := decoded["decisions"].([]any); !isList || len(list) != 0 {
		t.Errorf("expected decisions to be [], got %v", decoded["decisions"])
	}
	if !strings.Contains(result.Stderr, "Promote social/x-posting/v1.1.0") || strings.Contains(result.Stdout, "Promote social/x-posting") {
		t.Errorf("expected the question on stderr only, got stderr %q", result.Stderr)
	}
	if !strings.Contains(result.Stdout, "\n  ") {
		t.Errorf("expected indented JSON, got %q", result.Stdout)
	}
	if len(service.answers) != 1 || strings.Join(service.answers[0].Values, ",") != benchmodels.ProposalAnswerApprove {
		t.Errorf("expected the terminal answer approve, got %+v", service.answers)
	}

	answerPath := recipePromotionCommandWriteAnswers(t, `{"schema_version":1,"answers":{}}`)
	answerService := &recipePromotionCommandFakeService{result: benchmodels.RecipePromotionResult{ProjectsScanned: 1}, askQuestion: recipePromotionCommandQuestion()}
	answerResult := clitest.RunCommand(t, benchcommands.NewRecipesPromoteCommand(answerService), "", "--json", "--answers", answerPath)
	if err := json.Unmarshal([]byte(answerResult.Stdout), &decoded); err != nil || answerResult.ExitCode != sharederrors.ExitCodeSuccess {
		t.Errorf("expected only JSON on stdout with --answers, got exit %d and %q", answerResult.ExitCode, answerResult.Stdout)
	}
}

// T37 (R20, R23): the exit code is the service error's code and the message is printed once.
func TestRecipesPromoteCommandExitsWithTheServiceErrorCode(t *testing.T) {
	testCases := []struct {
		name         string
		err          error
		expectedExit int
	}{
		{"invalid input", sharederrors.NewErrInvalidInput("min runs", "must be between 2 and 1000"), sharederrors.ExitCodeInvalidInput},
		{"not a project", bencherrors.NewErrPromotionSourceNotProject("/tmp/empty"), sharederrors.ExitCodeNotFound},
		{"prompt input closed", sharederrors.NewErrPromptInputClosed("promote:social/x-posting/v1.1.0"), sharederrors.ExitCodeCancelled},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := &recipePromotionCommandFakeService{promoteErr: testCase.err}

			result := clitest.RunCommand(t, benchcommands.NewRecipesPromoteCommand(service), "")

			if result.ExitCode != testCase.expectedExit || result.Stdout != "" {
				t.Errorf("expected exit %d and no stdout, got exit %d and %q", testCase.expectedExit, result.ExitCode, result.Stdout)
			}
			if strings.Count(result.Stderr, testCase.err.Error()) != 1 || !strings.HasPrefix(result.Stderr, "Error: ") {
				t.Errorf("expected the message once on stderr, got %q", result.Stderr)
			}
		})
	}
}

// T59 (E10, E58): extra arguments, an unknown flag and a --min-runs that is not a number are usage errors; the service never runs.
func TestRecipesPromoteCommandRejectsUsageErrorsBeforeCallingTheService(t *testing.T) {
	testCases := []struct {
		name      string
		arguments []string
	}{
		{"positional argument", []string{"foo"}},
		{"unknown flag", []string{"--nope"}},
		{"min runs not a number", []string{"--min-runs", "abc"}},
		{"min runs with a fraction", []string{"--min-runs", "2.5"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := &recipePromotionCommandFakeService{}

			result := clitest.RunCommand(t, benchcommands.NewRecipesPromoteCommand(service), "", testCase.arguments...)

			if result.ExitCode == sharederrors.ExitCodeSuccess || result.Stdout != "" || !strings.HasPrefix(result.Stderr, "Error: ") {
				t.Errorf("expected a usage error, got exit %d, stdout %q, stderr %q", result.ExitCode, result.Stdout, result.Stderr)
			}
			if len(service.requests) != 0 {
				t.Errorf("the service must not run, got %+v", service.requests)
			}
		})
	}
}

// T60 (R25, R26, E52): an unreadable answer file stops the command before the service runs, with the adapter's error.
func TestRecipesPromoteCommandFailsBeforeTheServiceWhenTheAnswerFileIsMissing(t *testing.T) {
	service := &recipePromotionCommandFakeService{}
	missingPath := filepath.Join(t.TempDir(), "missing.json")

	result := clitest.RunCommand(t, benchcommands.NewRecipesPromoteCommand(service), "", "--answers", missingPath)

	if result.ExitCode == sharederrors.ExitCodeSuccess || len(service.requests) != 0 || !strings.HasPrefix(result.Stderr, "Error: ") {
		t.Errorf("expected an error and no service call, got exit %d, stderr %q, calls %d", result.ExitCode, result.Stderr, len(service.requests))
	}
}
