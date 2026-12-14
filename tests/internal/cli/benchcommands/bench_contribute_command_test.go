package benchcommands_test

import (
	"path"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"

	benchcommands "harness_cli/internal/cli/benchcommands"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/monitorrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/bench"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// The run and task of the bench contribute command tests (S76 §4.2 example).
const (
	benchContributeCommandRunID  = "run-20261128T130000-a1b2c3"
	benchContributeCommandTaskID = "prod-157f0f67e47d"
)

// benchContributeCommandNotes are the four fixed review notes of S76 §4.2, in order.
var benchContributeCommandNotes = []string{
	"Names and other personal details inside free text are not found automatically: read every text field of every file.",
	"reference_spec.yaml is the workflow that failed in production, not an expert reference: correct it before use.",
	"persona.yaml answers come from your intent: rewrite any answer that still identifies you or your accounts.",
	"Nothing was sent anywhere. To use this task, copy the folder into a task directory and run forge bench run --tasks <dir>.",
}

// benchContributeCommandCountsLine is the shape of the "Anonymized:" line; the counts depend on the seeded texts.
var benchContributeCommandCountsLine = regexp.MustCompile(`^Anonymized: secret [0-9]+, known_term [0-9]+, url [0-9]+, email [0-9]+, phone [0-9]+$`)

// benchContributeCommandFakeService is a BenchContributionService that remembers every request.
type benchContributeCommandFakeService struct {
	requests []requests.BenchContributeRequest
}

// ContributeProductionFailure remembers the request and returns a fixed draft.
func (service *benchContributeCommandFakeService) ContributeProductionFailure(request requests.BenchContributeRequest) (*benchmodels.BenchContributionResult, error) {
	service.requests = append(service.requests, request)
	return &benchmodels.BenchContributionResult{
		Folder: "/home/user/project/.forge/contributions/bench/" + benchContributeCommandTaskID,
		Record: benchmodels.BenchContribution{SchemaVersion: 1, TaskID: benchContributeCommandTaskID, Files: []string{"task.yaml", "persona.yaml", "reference_spec.yaml"},
			Anonymization:  []benchmodels.AnonymizationCount{{Rule: "secret", Count: 0}, {Rule: "known_term", Count: 0}, {Rule: "url", Count: 0}, {Rule: "email", Count: 0}, {Rule: "phone", Count: 0}},
			ReviewRequired: true, ReviewNotes: benchmodels.BenchContributionReviewNotes()},
	}, nil
}

// benchContributeCommandSeed puts one failed run with its fixture, a personal intent and a spec with a ledger
// assert on publish into the memory store.
func benchContributeCommandSeed(t *testing.T, fileStore *storage.MemoryFileStore) {
	t.Helper()
	entry := deploymodels.RunIndexEntry{SchemaVersion: 1, RunID: benchContributeCommandRunID, Status: deploymodels.RunStatusFailed, Trigger: deploymodels.RunTriggerSchedule,
		StartedAt: testutil.FixedTime, RecordedAt: testutil.FixedTime}
	if err := deployrepositories.NewRunRepository(fileStore).AppendRunIndexEntry(entry); err != nil {
		t.Fatalf("could not seed the run index: %v", err)
	}
	specRepository := designrepositories.NewSpecRepository(testutil.NewMemoryStoreWithSpec(t, "x_posting_valid.yaml", "spec.yaml"))
	spec, err := specRepository.FindSpec("spec.yaml")
	if err != nil {
		t.Fatalf("could not load the x-posting spec: %v", err)
	}
	spec.Nodes[4].Verify.Assert = []string{"ledger: at most 3 posts per day"}
	specService := design.NewSpecService(designrepositories.NewSpecRepository(fileStore), testutil.DiscardLogger())
	if err := designrepositories.NewSpecRepository(fileStore).SaveSpec(designmodels.DefaultSpecPath, spec); err != nil {
		t.Fatalf("could not seed spec.yaml: %v", err)
	}
	savedSpec, err := specService.GetSpec(designmodels.DefaultSpecPath)
	if err != nil {
		t.Fatalf("could not load the seeded spec: %v", err)
	}
	specHash, err := specService.SpecHash(savedSpec)
	if err != nil {
		t.Fatalf("could not hash the spec: %v", err)
	}
	fixture := &monitormodels.RegressionFixture{SchemaVersion: 1, RunID: benchContributeCommandRunID, SpecHash: specHash, FailedNode: "publish",
		ErrorCode: "unauthorized", Reason: "x/create_post answered 401", StartedAt: testutil.FixedTime, CapturedAt: testutil.FixedTime}
	if _, err := monitorrepositories.NewRegressionFixtureRepository(fileStore).SaveRegressionFixture(fixture); err != nil {
		t.Fatalf("could not seed the fixture: %v", err)
	}
	intent := testutil.NewXPostingIntent()
	intent.Goal = "Post my content calendar to X for jane.doe@example.com"
	intent.Constraints = []string{"never post on weekends", "Call +44 20 7946 0958 if it breaks"}
	if err := intakerepositories.NewIntentRepository(fileStore).SaveIntent(intent); err != nil {
		t.Fatalf("could not seed intent.yaml: %v", err)
	}
}

// benchContributeCommandService builds the real contribution service on the memory store.
func benchContributeCommandService(fileStore *storage.MemoryFileStore) types.BenchContributionService {
	specRepository := designrepositories.NewSpecRepository(fileStore)
	openContributionTasks := func() types.BenchTaskRepository {
		taskFiles := fstest.MapFS{}
		filePaths, err := fileStore.ListFiles(path.Join(benchrepositories.BenchContributionsDirectory, benchContributeCommandTaskID))
		if err != nil {
			return benchrepositories.NewBenchTaskRepository(taskFiles, ".")
		}
		for _, filePath := range filePaths {
			data, err := fileStore.ReadFile(filePath)
			if err == nil {
				taskFiles[strings.TrimPrefix(filePath, benchrepositories.BenchContributionsDirectory+"/")] = &fstest.MapFile{Data: data}
			}
		}
		return benchrepositories.NewBenchTaskRepository(taskFiles, ".")
	}
	return bench.NewBenchContributionService(types.BenchContributionDependencies{
		RunRepository:               deployrepositories.NewRunRepository(fileStore),
		RegressionFixtureRepository: monitorrepositories.NewRegressionFixtureRepository(fileStore),
		IntentRepository:            intakerepositories.NewIntentRepository(fileStore),
		SpecService:                 design.NewSpecService(specRepository, testutil.DiscardLogger()),
		SpecRepository:              specRepository,
		BenchContributionRepository: benchrepositories.NewBenchContributionRepository(fileStore),
		OpenContributionTasks:       openContributionTasks,
		SecretScanner:               shared.NewSecretScanner(),
		Logger:                      testutil.DiscardLogger(),
		CurrentTime:                 testutil.FixedClock(),
	}, types.BenchContributionSettings{HomeDirectory: "/Users/janedoe"})
}

// benchContributeCommandDraftFiles lists the files in the draft folder of the test run.
func benchContributeCommandDraftFiles(t *testing.T, fileStore *storage.MemoryFileStore) []string {
	t.Helper()
	filePaths, err := fileStore.ListFiles(path.Join(benchrepositories.BenchContributionsDirectory, benchContributeCommandTaskID))
	if err != nil {
		t.Fatalf("could not list the draft folder: %v", err)
	}
	return filePaths
}

// T28 (R23): with consent the real service writes the draft and the command prints the folder, the files, the counts
// and the four review notes, and exits 0.
func TestBenchContributeCommandPrintsTheDraftFolderAndReviewNotes(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	benchContributeCommandSeed(t, fileStore)

	result := clitest.RunCommand(t, benchcommands.NewBenchContributeCommand(benchContributeCommandService(fileStore)), "",
		benchContributeCommandRunID, "--consent", "--category", "social_posting", "--difficulty", "medium")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected exit 0, got %d: %s", result.ExitCode, result.Stderr)
	}
	folder := benchrepositories.NewBenchContributionRepository(fileStore).ContributionFolder(benchContributeCommandTaskID)
	expectedLines := []string{
		"Draft ForgeBench task prod-157f0f67e47d written for your review (nothing was sent anywhere):",
		"  " + strings.TrimSuffix(folder, "/") + "/",
		"  files: task.yaml, persona.yaml, reference_spec.yaml, contribution.json",
		"", // the counts line, checked by its shape
		"Before you use or share it:",
	}
	for _, note := range benchContributeCommandNotes {
		expectedLines = append(expectedLines, "  - "+note)
	}
	lines := strings.Split(strings.TrimSuffix(result.Stdout, "\n"), "\n")
	if len(lines) != len(expectedLines) || !strings.HasSuffix(result.Stdout, "\n") {
		t.Fatalf("expected %d lines ending in a newline, got:\n%s", len(expectedLines), result.Stdout)
	}
	for lineIndex, expectedLine := range expectedLines {
		if lineIndex == 3 {
			if !benchContributeCommandCountsLine.MatchString(lines[lineIndex]) {
				t.Errorf("unexpected counts line %q", lines[lineIndex])
			}
			continue
		}
		if lines[lineIndex] != expectedLine {
			t.Errorf("line %d: expected %q, got %q", lineIndex+1, expectedLine, lines[lineIndex])
		}
	}
	if len(benchContributeCommandDraftFiles(t, fileStore)) != 4 {
		t.Errorf("expected four draft files, got %v", benchContributeCommandDraftFiles(t, fileStore))
	}
}

// T29 (R01, R02, E01, E02): without consent (also --consent=false) the command exits 5, prints the refusal once on
// stderr and writes no draft.
func TestBenchContributeCommandWithoutConsentExitsFiveAndWritesNothing(t *testing.T) {
	for name, consentArguments := range map[string][]string{"no flag": {}, "explicit false": {"--consent=false"}} {
		t.Run(name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			benchContributeCommandSeed(t, fileStore)
			arguments := append([]string{benchContributeCommandRunID, "--category", "social_posting", "--difficulty", "medium"}, consentArguments...)

			result := clitest.RunCommand(t, benchcommands.NewBenchContributeCommand(benchContributeCommandService(fileStore)), "", arguments...)

			if result.ExitCode != sharederrors.ExitCodeGateNotPassed {
				t.Errorf("expected exit 5, got %d (%s)", result.ExitCode, result.Stderr)
			}
			if strings.Count(result.Stderr, "needs your consent") != 1 || result.Stdout != "" {
				t.Errorf("expected the refusal once on stderr and nothing on stdout, got %q / %q", result.Stderr, result.Stdout)
			}
			if files := benchContributeCommandDraftFiles(t, fileStore); len(files) != 0 {
				t.Errorf("expected no draft file, got %v", files)
			}
		})
	}
}

// T30 (R02, E03, E05): no run id, two run ids or a bad category exit 2 naming the field; the service is never called.
func TestBenchContributeCommandRejectsBadArgumentsWithExitTwo(t *testing.T) {
	testCases := []struct {
		name            string
		arguments       []string
		expectedMessage string
	}{
		{"no run id", []string{"--consent", "--category", "social_posting", "--difficulty", "medium"}, "invalid run-id: give exactly one run id"},
		{"two run ids", []string{benchContributeCommandRunID, "run-20261128T130000-ffffff", "--consent", "--category", "social_posting", "--difficulty", "medium"},
			"invalid run-id: give exactly one run id"},
		{"bad category", []string{benchContributeCommandRunID, "--consent", "--category", "dating", "--difficulty", "medium"}, "invalid category"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fakeService := &benchContributeCommandFakeService{}

			result := clitest.RunCommand(t, benchcommands.NewBenchContributeCommand(fakeService), "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput || !strings.Contains(result.Stderr, testCase.expectedMessage) {
				t.Errorf("expected exit 2 with %q, got %d / %q", testCase.expectedMessage, result.ExitCode, result.Stderr)
			}
			if len(fakeService.requests) != 0 {
				t.Errorf("expected the service never called, got %v", fakeService.requests)
			}
		})
	}
}

// T40 (R01, R02, §4.8, finder E15, E16, E17): input errors win over a missing consent (exit 2, not 5); a bad
// --consent value, an unknown flag or a flag without its value exits 2 like every other flag error; a valid call
// passes the flags to the service, with a comma kept inside one --redact term and feasibility defaulting to feasible.
func TestBenchContributeCommandChecksInputBeforeConsentAndKeepsFlagValues(t *testing.T) {
	testCases := []struct {
		name      string
		arguments []string
	}{
		{"missing category without consent", []string{benchContributeCommandRunID, "--difficulty", "medium"}},
		{"consent with a bad value", []string{benchContributeCommandRunID, "--consent=maybe", "--category", "social_posting", "--difficulty", "medium"}},
		{"unknown flag", []string{benchContributeCommandRunID, "--consent", "--sned", "--category", "social_posting", "--difficulty", "medium"}},
		{"flag without its value", []string{benchContributeCommandRunID, "--consent", "--difficulty", "medium", "--category"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fakeService := &benchContributeCommandFakeService{}

			result := clitest.RunCommand(t, benchcommands.NewBenchContributeCommand(fakeService), "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d (%s)", result.ExitCode, result.Stderr)
			}
			if len(fakeService.requests) != 0 {
				t.Errorf("expected the service never called, got %v", fakeService.requests)
			}
		})
	}

	t.Run("flag values reach the service", func(t *testing.T) {
		fakeService := &benchContributeCommandFakeService{}

		result := clitest.RunCommand(t, benchcommands.NewBenchContributeCommand(fakeService), "", benchContributeCommandRunID, "--consent",
			"--category", "social_posting", "--difficulty", "medium", "--redact", "Doe, Jane", "--redact", "Acme Corp")

		expectedRequest := requests.BenchContributeRequest{
			RunID: benchContributeCommandRunID, ArgumentCount: 1, Consent: true, Category: "social_posting", Difficulty: "medium",
			Feasibility: "feasible", RedactTerms: []string{"Doe, Jane", "Acme Corp"},
		}
		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected exit 0, got %d (%s)", result.ExitCode, result.Stderr)
		}
		if len(fakeService.requests) != 1 || !reflect.DeepEqual(fakeService.requests[0], expectedRequest) {
			t.Errorf("expected one call with %#v, got %#v", expectedRequest, fakeService.requests)
		}
	})
}
