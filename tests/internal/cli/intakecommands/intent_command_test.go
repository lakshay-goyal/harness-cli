package intakecommands_test

import (
	"encoding/json"
	"strings"
	"testing"

	intakecommands "harness_cli/internal/cli/intakecommands"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/dtos/intakedtos"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// intentCommandTestFileName is where the intent repository keeps the contract.
const intentCommandTestFileName = "intent.yaml"

// newTestIntentService builds a real intent service on top of the given store.
func newTestIntentService(fileStore types.FileStore) types.IntentService {
	intentRepository := intakerepositories.NewIntentRepository(fileStore)
	return intake.NewIntentService(intentRepository, testutil.DiscardLogger())
}

// writeIntentFileForCommandTest puts raw intent.yaml bytes into the store, the way a user would hand-write the file.
func writeIntentFileForCommandTest(t *testing.T, fileStore types.FileStore, content string) {
	t.Helper()

	if err := fileStore.WriteFile(intentCommandTestFileName, []byte(content)); err != nil {
		t.Fatalf("could not write intent.yaml for the test: %v", err)
	}
}

// saveSignedIntentForCommandTest signs the fixture correctly, applies an optional edit, and saves it.
func saveSignedIntentForCommandTest(t *testing.T, fileStore types.FileStore, editAfterSigning string) {
	t.Helper()

	intent := testutil.NewJobSearchIntent()
	contentHash, err := newTestIntentService(fileStore).IntentHash(intent)
	if err != nil {
		t.Fatalf("could not hash the intent for the test: %v", err)
	}
	intent.Signature = &intakemodels.IntentSignature{SignedBy: "user", SignedAt: testutil.FixedTime, ContentHash: contentHash}
	if editAfterSigning != "" {
		intent.Goal = editAfterSigning
	}
	if err := intakerepositories.NewIntentRepository(fileStore).SaveIntent(intent); err != nil {
		t.Fatalf("could not save the intent for the test: %v", err)
	}
}

// fixtureContentHashForCommandTest is the content hash of the PRD §7.1 fixture.
func fixtureContentHashForCommandTest(t *testing.T) string {
	t.Helper()

	contentHash, err := newTestIntentService(storage.NewMemoryFileStore()).IntentHash(testutil.NewJobSearchIntent())
	if err != nil {
		t.Fatalf("could not hash the fixture: %v", err)
	}
	return contentHash
}

// T25 (R22, E22): show prints the §4.6 block, does not validate, and marks a changed signature.
func TestIntentShowPrintsTheContract(t *testing.T) {
	t.Run("the PRD example", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		writeIntentFileForCommandTest(t, fileStore, testutil.JobSearchIntentYAML)
		location := intakerepositories.NewIntentRepository(fileStore).StorageLocation()

		result := clitest.RunCommand(t, intakecommands.NewIntentCommand(newTestIntentService(fileStore)), "", "show")

		expectedOutput := "Intent:   " + location + "\n" +
			"Goal:     Apply to remote senior backend roles that fit me, with tailored materials\n" +
			"Timezone: Europe/Berlin\n" +
			"Trigger:  schedule weekday 08:00\n" +
			"Autonomy: L1 (canary runs: 0)\n" +
			"Inputs:   resume, preferences\n" +
			"Outputs:  tracker, drafts\n" +
			"Budget:   15 USD per month\n" +
			"Criteria: 4\n" +
			"  SC1 deterministic ≥80% of surfaced jobs match all hard preferences\n" +
			"  SC2 deterministic no job is surfaced twice\n" +
			"  SC3 judge (rubric/cover-letter.md) cover letters cite 2+ specifics from the posting\n" +
			"  SC4 simulated-clock daily digest arrives by 08:30 local\n" +
			"Signed:   no\n" +
			"Hash:     " + fixtureContentHashForCommandTest(t) + "\n"
		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
			t.Fatalf("expected exit 0 and no stderr, got exit %d and %q", result.ExitCode, result.Stderr)
		}
		if result.Stdout != expectedOutput {
			t.Errorf("expected\n%s\ngot\n%s", expectedOutput, result.Stdout)
		}
	})

	t.Run("an invalid contract is shown without validating", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		writeIntentFileForCommandTest(t, fileStore, strings.Replace(testutil.JobSearchIntentYAML, "autonomy: L1", "autonomy: L9", 1))

		result := clitest.RunCommand(t, intakecommands.NewIntentCommand(newTestIntentService(fileStore)), "", "show")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected exit 0, got %d and %q", result.ExitCode, result.Stderr)
		}
		if !strings.Contains(result.Stdout, "Autonomy: L9 (canary runs: 0)\n") {
			t.Errorf("expected the invalid autonomy to be printed, got:\n%s", result.Stdout)
		}
	})

	t.Run("a cron trigger and no outputs", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		cronIntentYAML := strings.Replace(testutil.JobSearchIntentYAML, `every: "weekday 08:00"`, `cron: "0 8 * * 1-5"`, 1)
		outputsBlock := "outputs:\n" +
			"  - tracker: google_sheets://Job Search/Applications\n" +
			"  - drafts: per-job tailored resume + cover letter (markdown)\n"
		cronIntentYAML = strings.Replace(cronIntentYAML, outputsBlock, "", 1)
		writeIntentFileForCommandTest(t, fileStore, cronIntentYAML)

		result := clitest.RunCommand(t, intakecommands.NewIntentCommand(newTestIntentService(fileStore)), "", "show")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected exit 0, got %d and %q", result.ExitCode, result.Stderr)
		}
		if !strings.Contains(result.Stdout, "Trigger:  schedule 0 8 * * 1-5\n") {
			t.Errorf("expected the cron text on the trigger line, got:\n%s", result.Stdout)
		}
		if !strings.Contains(result.Stdout, "Outputs:  (none)\n") {
			t.Errorf("expected an empty outputs list to say (none), got:\n%s", result.Stdout)
		}
	})

	t.Run("signed and unchanged", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		saveSignedIntentForCommandTest(t, fileStore, "")

		result := clitest.RunCommand(t, intakecommands.NewIntentCommand(newTestIntentService(fileStore)), "", "show")

		if !strings.Contains(result.Stdout, "Signed:   yes, by user at 2026-11-28T09:00:00Z\n") {
			t.Errorf("expected a matching signature line, got:\n%s", result.Stdout)
		}
	})

	t.Run("signed then edited", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		saveSignedIntentForCommandTest(t, fileStore, "a goal edited by hand")

		result := clitest.RunCommand(t, intakecommands.NewIntentCommand(newTestIntentService(fileStore)), "", "show")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected exit 0, got %d and %q", result.ExitCode, result.Stderr)
		}
		if !strings.Contains(result.Stdout, "Signed:   yes, by user at 2026-11-28T09:00:00Z (changed since signing)\n") {
			t.Errorf("expected the changed-since-signing mark, got:\n%s", result.Stdout)
		}
	})
}

// T26 (R23): show --json prints only the indented DTO, with lists that are never null.
func TestIntentShowJSONPrintsOnlyTheDTO(t *testing.T) {
	t.Run("the PRD example", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		writeIntentFileForCommandTest(t, fileStore, testutil.JobSearchIntentYAML)

		result := clitest.RunCommand(t, intakecommands.NewIntentCommand(newTestIntentService(fileStore)), "", "show", "--json")

		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
			t.Fatalf("expected exit 0 and no stderr, got exit %d and %q", result.ExitCode, result.Stderr)
		}
		var intentDTO intakedtos.IntentDTO
		if err := json.Unmarshal([]byte(result.Stdout), &intentDTO); err != nil {
			t.Fatalf("expected stdout to be only the JSON DTO, got %v for:\n%s", err, result.Stdout)
		}
		if strings.Join(intentDTO.Inputs, ",") != "resume,preferences" {
			t.Errorf("expected inputs [resume preferences], got %v", intentDTO.Inputs)
		}
		if intentDTO.ContentHash != fixtureContentHashForCommandTest(t) || len(intentDTO.SuccessCriteria) != 4 {
			t.Errorf("unexpected hash or criteria: %+v", intentDTO)
		}
		if !strings.Contains(result.Stdout, "\n  \"location\": ") {
			t.Errorf("expected indented JSON, got:\n%s", result.Stdout)
		}
	})

	t.Run("missing lists print as empty lists", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		writeIntentFileForCommandTest(t, fileStore, "schema_version: 1\ngoal: g\nautonomy: L0\n")

		result := clitest.RunCommand(t, intakecommands.NewIntentCommand(newTestIntentService(fileStore)), "", "show", "--json")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected exit 0, got %d and %q", result.ExitCode, result.Stderr)
		}
		for _, expectedPart := range []string{`"inputs": []`, `"outputs": []`, `"constraints": []`, `"success_criteria": []`} {
			if !strings.Contains(result.Stdout, expectedPart) {
				t.Errorf("expected %s in the JSON, got:\n%s", expectedPart, result.Stdout)
			}
		}
	})
}

// T27 (R24, E27): validate prints the OK line, or one line per problem plus the error; it never writes.
func TestIntentValidatePrintsOKOrProblems(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		writeIntentFileForCommandTest(t, fileStore, testutil.JobSearchIntentYAML)

		result := clitest.RunCommand(t, intakecommands.NewIntentCommand(newTestIntentService(fileStore)), "", "validate")

		expectedOutput := "Intent contract is valid (content hash " + fixtureContentHashForCommandTest(t) + ").\n"
		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != expectedOutput || result.Stderr != "" {
			t.Errorf("expected exit 0 and %q, got exit %d, stdout %q, stderr %q", expectedOutput, result.ExitCode, result.Stdout, result.Stderr)
		}
	})

	t.Run("two problems, run twice", func(t *testing.T) {
		brokenYAML := strings.Replace(testutil.JobSearchIntentYAML,
			`goal: "Apply to remote senior backend roles that fit me, with tailored materials"`, `goal: ""`, 1)
		brokenYAML = strings.Replace(brokenYAML, "autonomy: L1", "autonomy: L9", 1)
		fileStore := storage.NewMemoryFileStore()
		writeIntentFileForCommandTest(t, fileStore, brokenYAML)

		firstResult := clitest.RunCommand(t, intakecommands.NewIntentCommand(newTestIntentService(fileStore)), "", "validate")
		secondResult := clitest.RunCommand(t, intakecommands.NewIntentCommand(newTestIntentService(fileStore)), "", "validate")

		expectedOutput := "goal: goal is required\nautonomy: autonomy must be one of L0, L1, L2, L3\n"
		expectedError := "Error: the intent contract has 2 problem(s); ask Forge in the chat to change the answers (start_project with change_answers), then sign again (sign_intent)\n"
		if firstResult.ExitCode != sharederrors.ExitCodeInvalidInput {
			t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInvalidInput, firstResult.ExitCode)
		}
		if firstResult.Stdout != expectedOutput || firstResult.Stderr != expectedError {
			t.Errorf("expected stdout %q and stderr %q, got %q and %q", expectedOutput, expectedError, firstResult.Stdout, firstResult.Stderr)
		}
		if secondResult != firstResult {
			t.Errorf("expected the same result twice, got %+v then %+v", firstResult, secondResult)
		}
		savedBytes, err := fileStore.ReadFile(intentCommandTestFileName)
		if err != nil || string(savedBytes) != brokenYAML {
			t.Errorf("expected intent.yaml to stay unchanged (err %v)", err)
		}
		files, listError := fileStore.ListFiles("")
		if listError != nil || len(files) != 1 {
			t.Errorf("expected only intent.yaml in the store, got %q (err %v)", files, listError)
		}
	})
}

// Review F01 (R24, D06): validate reads intent.yaml once, so the printed hash or problems belong to
// the content that was checked, even when the file changes right after that read.
func TestIntentValidateReadsTheFileOnce(t *testing.T) {
	brokenYAML := strings.Replace(testutil.JobSearchIntentYAML, "autonomy: L1", "autonomy: L9", 1)
	editedGoalYAML := strings.Replace(testutil.JobSearchIntentYAML,
		`goal: "Apply to remote senior backend roles that fit me, with tailored materials"`, `goal: "a goal edited between two reads"`, 1)
	testCases := []struct {
		name             string
		firstContent     string
		laterContent     string
		expectedExitCode int
		expectedOutput   string
	}{
		{name: "valid, then edited", firstContent: testutil.JobSearchIntentYAML, laterContent: editedGoalYAML,
			expectedExitCode: sharederrors.ExitCodeSuccess,
			expectedOutput:   "Intent contract is valid (content hash " + fixtureContentHashForCommandTest(t) + ").\n"},
		{name: "broken, then fixed", firstContent: brokenYAML, laterContent: testutil.JobSearchIntentYAML,
			expectedExitCode: sharederrors.ExitCodeInvalidInput,
			expectedOutput:   "autonomy: autonomy must be one of L0, L1, L2, L3\n"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := &testutil.ChangingIntentFileStore{
				FileStore:    storage.NewMemoryFileStore(),
				FirstContent: testCase.firstContent,
				LaterContent: testCase.laterContent,
			}

			result := clitest.RunCommand(t, intakecommands.NewIntentCommand(newTestIntentService(fileStore)), "", "validate")

			if result.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d (stderr %q)", testCase.expectedExitCode, result.ExitCode, result.Stderr)
			}
			if result.Stdout != testCase.expectedOutput {
				t.Errorf("expected stdout %q, got %q", testCase.expectedOutput, result.Stdout)
			}
			if fileStore.ReadCount != 1 {
				t.Errorf("expected intent.yaml to be read once, it was read %d times", fileStore.ReadCount)
			}
		})
	}
}

// T28 (R25, R03, R05, E01, E26): each failure exits with the code of its typed error.
func TestIntentCommandsExitCodesOnErrors(t *testing.T) {
	testCases := []struct {
		name                string
		fileStore           func(t *testing.T) types.FileStore
		arguments           []string
		expectedExitCode    int
		expectedErrorPieces []string
	}{
		{name: "show with no file", fileStore: emptyStoreForCommandTest, arguments: []string{"show"},
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorPieces: []string{"Error: no intent contract at ", "intent.yaml; tell Forge your goal in the chat to write one (start_project)"}},
		{name: "validate with no file", fileStore: emptyStoreForCommandTest, arguments: []string{"validate"},
			expectedExitCode: sharederrors.ExitCodeNotFound, expectedErrorPieces: []string{"Error: no intent contract at "}},
		{name: "show of a malformed file", fileStore: malformedStoreForCommandTest, arguments: []string{"show"},
			expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedErrorPieces: []string{"field autonmy not found"}},
		{name: "validate of a malformed file", fileStore: malformedStoreForCommandTest, arguments: []string{"validate"},
			expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedErrorPieces: []string{"field autonmy not found"}},
		{name: "show with an extra argument", fileStore: fixtureStoreForCommandTest, arguments: []string{"show", "extra"},
			expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedErrorPieces: []string{"Error: invalid arguments: ", "intent show takes no arguments"}},
		{name: "validate with an extra argument", fileStore: fixtureStoreForCommandTest, arguments: []string{"validate", "extra"},
			expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedErrorPieces: []string{"Error: invalid arguments: ", "intent validate takes no arguments"}},
		{name: "show of an unreadable file", fileStore: unreadableStoreForCommandTest, arguments: []string{"show"},
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorPieces: []string{"could not load the intent contract: disk full"}},
		{name: "validate of an unreadable file", fileStore: unreadableStoreForCommandTest, arguments: []string{"validate"},
			expectedExitCode: sharederrors.ExitCodeInternalError, expectedErrorPieces: []string{"could not load the intent contract: disk full"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			intentService := newTestIntentService(testCase.fileStore(t))

			result := clitest.RunCommand(t, intakecommands.NewIntentCommand(intentService), "", testCase.arguments...)

			if result.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d (stderr %q)", testCase.expectedExitCode, result.ExitCode, result.Stderr)
			}
			if strings.Count(result.Stderr, "Error: ") != 1 {
				t.Errorf("expected exactly one error line, got %q", result.Stderr)
			}
			for _, expectedErrorPiece := range testCase.expectedErrorPieces {
				if !strings.Contains(result.Stderr, expectedErrorPiece) {
					t.Errorf("expected stderr to contain %q, got %q", expectedErrorPiece, result.Stderr)
				}
			}
		})
	}
}

// emptyStoreForCommandTest is a store with no intent.yaml.
func emptyStoreForCommandTest(t *testing.T) types.FileStore {
	t.Helper()

	return storage.NewMemoryFileStore()
}

// fixtureStoreForCommandTest holds the PRD §7.1 fixture.
func fixtureStoreForCommandTest(t *testing.T) types.FileStore {
	t.Helper()

	fileStore := storage.NewMemoryFileStore()
	writeIntentFileForCommandTest(t, fileStore, testutil.JobSearchIntentYAML)
	return fileStore
}

// malformedStoreForCommandTest holds the fixture with a typo key.
func malformedStoreForCommandTest(t *testing.T) types.FileStore {
	t.Helper()

	fileStore := storage.NewMemoryFileStore()
	writeIntentFileForCommandTest(t, fileStore, strings.Replace(testutil.JobSearchIntentYAML, "autonomy: L1", "autonmy: L1", 1))
	return fileStore
}

// unreadableStoreForCommandTest says intent.yaml exists but cannot read it.
func unreadableStoreForCommandTest(t *testing.T) types.FileStore {
	t.Helper()

	return testutil.UnreadableIntentFileStore{FileStore: storage.NewMemoryFileStore()}
}

// T37 (§4.6, finder E40): `forge intent` alone prints help listing show and validate, and exits 0.
func TestIntentWithoutSubcommandPrintsHelp(t *testing.T) {
	intentService := newTestIntentService(storage.NewMemoryFileStore())

	result := clitest.RunCommand(t, intakecommands.NewIntentCommand(intentService), "")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected exit 0, got %d and %q", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(result.Stdout, "show") || !strings.Contains(result.Stdout, "validate") {
		t.Errorf("expected help listing show and validate, got:\n%s", result.Stdout)
	}
}

// T38 (R23, R24, finder E39, E41): an unknown or badly typed flag fails and prints nothing on stdout.
func TestIntentCommandsRejectUnknownFlags(t *testing.T) {
	testCases := []struct {
		name      string
		arguments []string
	}{
		{name: "show --yaml", arguments: []string{"show", "--yaml"}},
		{name: "show --json=maybe", arguments: []string{"show", "--json=maybe"}},
		{name: "validate --json", arguments: []string{"validate", "--json"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := fixtureStoreForCommandTest(t)

			result := clitest.RunCommand(t, intakecommands.NewIntentCommand(newTestIntentService(fileStore)), "", testCase.arguments...)

			if result.ExitCode == sharederrors.ExitCodeSuccess {
				t.Errorf("expected a non-zero exit code, got 0 with stdout %q", result.Stdout)
			}
			if result.Stdout != "" {
				t.Errorf("expected nothing on stdout, got %q", result.Stdout)
			}
		})
	}
}

// T39 (R26, finder E42): problem lines that quote user text never print control characters.
func TestIntentValidateReplacesControlCharactersInProblemLines(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	intent := testutil.NewJobSearchIntent()
	intent.Autonomy = intakemodels.AutonomyAutomatic
	intent.IrreversibleActions = []intakemodels.IrreversibleAction{{Action: "pay \x1b[31m\ninvoice", Financial: true}}
	intent.Assumptions = []intakemodels.Assumption{{Slot: intakemodels.IrreversibleActionsSlot, Value: "paying", Assumed: false}}
	if err := intakerepositories.NewIntentRepository(fileStore).SaveIntent(intent); err != nil {
		t.Fatalf("could not save the intent for the test: %v", err)
	}

	result := clitest.RunCommand(t, intakecommands.NewIntentCommand(newTestIntentService(fileStore)), "", "validate")

	if result.ExitCode != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInvalidInput, result.ExitCode)
	}
	if !strings.HasPrefix(result.Stdout, "autonomy: L3 is not allowed for irreversible financial actions") {
		t.Errorf("expected the V14 line, got %q", result.Stdout)
	}
	if strings.Contains(result.Stdout, "\x1b") || strings.Count(result.Stdout, "\n") != 1 {
		t.Errorf("expected one line with no control characters, got %q", result.Stdout)
	}
}

// rootedMemoryFileStore keeps files in memory but reports a chosen root folder.
type rootedMemoryFileStore struct {
	*storage.MemoryFileStore
	rootDirectory string
}

// RootDirectory returns the chosen root folder.
func (store rootedMemoryFileStore) RootDirectory() string {
	return store.rootDirectory
}

// T40 (R22, E31, finder E44): the location is printed exactly as the store gives it, spaces included.
func TestIntentShowPrintsTheLocationAsGiven(t *testing.T) {
	fileStore := rootedMemoryFileStore{MemoryFileStore: storage.NewMemoryFileStore(), rootDirectory: "/work/my forge/.forge"}
	writeIntentFileForCommandTest(t, fileStore, testutil.JobSearchIntentYAML)

	result := clitest.RunCommand(t, intakecommands.NewIntentCommand(newTestIntentService(fileStore)), "", "show")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected exit 0, got %d and %q", result.ExitCode, result.Stderr)
	}
	if !strings.HasPrefix(result.Stdout, "Intent:   /work/my forge/.forge/intent.yaml\n") {
		t.Errorf("expected the location with spaces as given, got:\n%s", result.Stdout)
	}
}
