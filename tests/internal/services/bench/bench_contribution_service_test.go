package bench_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	bench "harness_cli/internal/services/bench"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/testutil"
)

// benchContributionTestFixturePath is where S55 keeps the fixture of the test run.
const benchContributionTestFixturePath = "regressions/" + benchContributionTestRunID + ".json"

// benchContributionTestReviewNotes are the four fixed review notes of S76 §4.2, in order.
var benchContributionTestReviewNotes = []string{
	"Names and other personal details inside free text are not found automatically: read every text field of every file.",
	"reference_spec.yaml is the workflow that failed in production, not an expert reference: correct it before use.",
	"persona.yaml answers come from your intent: rewrite any answer that still identifies you or your accounts.",
	"Nothing was sent anywhere. To use this task, copy the folder into a task directory and run forge bench run --tasks <dir>.",
}

// benchContributionRequireExitCode fails the test unless err has the exit code.
func benchContributionRequireExitCode(t *testing.T, err error, expectedExitCode int) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected an error with exit code %d, got nil", expectedExitCode)
	}
	if sharederrors.ExitCodeFor(err) != expectedExitCode {
		t.Errorf("expected exit code %d, got %d (%v)", expectedExitCode, sharederrors.ExitCodeFor(err), err)
	}
}

// benchContributionRequireNothingWritten fails the test when the service wrote or deleted any file.
func benchContributionRequireNothingWritten(t *testing.T, harness *benchContributionHarness) {
	t.Helper()
	if harness.store.writeCount() != 0 {
		t.Errorf("expected no write, got calls %v", harness.store.calls)
	}
	if files := harness.draftFiles(t); len(files) != 0 {
		t.Errorf("expected no draft file, got %v", files)
	}
}

// benchContributionRequireDraftInvalid fails the test unless err is ErrBenchContributionDraftInvalid holding the reason.
func benchContributionRequireDraftInvalid(t *testing.T, err error, reasonPart string) {
	t.Helper()
	benchContributionRequireExitCode(t, err, sharederrors.ExitCodeCheckFailed)
	var invalidError *bencherrors.ErrBenchContributionDraftInvalid
	if !errors.As(err, &invalidError) {
		t.Fatalf("expected ErrBenchContributionDraftInvalid, got %v", err)
	}
	if invalidError.TaskID != benchContributionTestTaskID || !strings.Contains(invalidError.Reason, reasonPart) {
		t.Errorf("expected task %s and a reason with %q, got %q / %q", benchContributionTestTaskID, reasonPart, invalidError.TaskID, invalidError.Reason)
	}
}

// T17 (R01, R22, E01, E02): without consent the service refuses before any FileStore, scanner or clock call and
// logs exactly one refusal line with no fields.
func TestContributeWithoutConsentReadsAndWritesNothing(t *testing.T) {
	harness := newBenchContributionHarness()
	harness.seedFailedRun(t)
	request := benchContributionTestRequest()
	request.Consent = false

	result, err := harness.service().ContributeProductionFailure(request)

	benchContributionRequireExitCode(t, err, sharederrors.ExitCodeGateNotPassed)
	var consentError *bencherrors.ErrBenchContributionConsentRequired
	if !errors.As(err, &consentError) || consentError.RunID != benchContributionTestRunID {
		t.Errorf("expected ErrBenchContributionConsentRequired for the run, got %v", err)
	}
	if result != nil {
		t.Errorf("expected no result, got %#v", result)
	}
	if len(harness.store.calls) != 0 || harness.scanner.calls != 0 || harness.clock.calls != 0 {
		t.Errorf("expected 0 store, scanner and clock calls, got %v, %d, %d", harness.store.calls, harness.scanner.calls, harness.clock.calls)
	}
	records := harness.logRecords(t)
	if len(records) != 1 || records[0]["msg"] != "bench contribution refused: no consent" || len(records[0]) != 3 {
		t.Errorf("expected one refusal line with only time, level and msg, got %v", records)
	}
	benchContributionRequireNothingWritten(t, harness)
}

// T18 (R03, R07, E07–E11, finder E19, E20): the last index line of the run decides; a missing run is exit 3, a run
// that is not failed is exit 2 naming its status, a corrupt index is S51's error unchanged; nothing is written.
func TestContributeRejectsMissingOrUnfailedRuns(t *testing.T) {
	otherRun := benchContributionTestRunEntry(deploymodels.RunStatusFailed)
	otherRun.RunID = "run-20261128T130000-ffffff"
	testCases := []struct {
		name           string
		entries        []deploymodels.RunIndexEntry
		rawIndex       string // used instead of entries when set
		expectedExit   int
		expectedStatus string // for ErrBenchContributionRunNotFailed
	}{
		{"no run index (no forge init)", nil, "", sharederrors.ExitCodeNotFound, ""},
		{"only another run", []deploymodels.RunIndexEntry{otherRun}, "", sharederrors.ExitCodeNotFound, ""},
		{"corrupt line 3", nil, "", sharederrors.ExitCodeInternalError, ""},
		{"failed then succeeded", []deploymodels.RunIndexEntry{benchContributionTestRunEntry("failed"), benchContributionTestRunEntry("succeeded")}, "", sharederrors.ExitCodeInvalidInput, "succeeded"},
		{"waiting approval", []deploymodels.RunIndexEntry{benchContributionTestRunEntry("waiting_approval")}, "", sharederrors.ExitCodeInvalidInput, "waiting_approval"},
		{"refused", []deploymodels.RunIndexEntry{benchContributionTestRunEntry("refused")}, "", sharederrors.ExitCodeInvalidInput, "refused"},
		{"skipped", []deploymodels.RunIndexEntry{benchContributionTestRunEntry("skipped")}, "", sharederrors.ExitCodeInvalidInput, "skipped"},
		{"unknown status", []deploymodels.RunIndexEntry{benchContributionTestRunEntry("exploded")}, "", sharederrors.ExitCodeInvalidInput, "exploded"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newBenchContributionHarness()
			specHash := harness.seedSpec(t, benchContributionTestSpec(t))
			harness.seedFixture(t, benchContributionTestFixture(specHash))
			harness.seedIntent(t, benchContributionTestIntent())
			harness.seedRunEntries(t, testCase.entries...)
			if testCase.name == "corrupt line 3" {
				validLine, err := json.Marshal(benchContributionTestRunEntry(deploymodels.RunStatusFailed))
				if err != nil {
					t.Fatalf("could not encode a run line: %v", err)
				}
				harness.writeRaw(t, "deploy/runs.jsonl", string(validLine)+"\n"+string(validLine)+"\n{not json\n")
			}

			_, err := harness.contribute()

			benchContributionRequireExitCode(t, err, testCase.expectedExit)
			var notFound *bencherrors.ErrBenchContributionRunNotFound
			var notFailed *bencherrors.ErrBenchContributionRunNotFailed
			var corrupt *deployerrors.ErrDeployFileCorrupt
			switch {
			case testCase.expectedExit == sharederrors.ExitCodeNotFound && (!errors.As(err, &notFound) || notFound.RunID != benchContributionTestRunID):
				t.Errorf("expected ErrBenchContributionRunNotFound for the run, got %v", err)
			case testCase.expectedStatus != "" && (!errors.As(err, &notFailed) || notFailed.Status != testCase.expectedStatus):
				t.Errorf("expected ErrBenchContributionRunNotFailed naming %q, got %v", testCase.expectedStatus, err)
			case testCase.expectedExit == sharederrors.ExitCodeInternalError && !errors.As(err, &corrupt):
				t.Errorf("expected S51's ErrDeployFileCorrupt unchanged, got %v", err)
			}
			benchContributionRequireNothingWritten(t, harness)
		})
	}
}

// T18 (R03, E09): a run whose last line is failed (after running) is contributed.
func TestContributeUsesTheLastIndexLineOfTheRun(t *testing.T) {
	harness := newBenchContributionHarness()
	harness.seedFailedRun(t)
	harness.seedRunEntries(t, benchContributionTestRunEntry(deploymodels.RunStatusRunning), benchContributionTestRunEntry(deploymodels.RunStatusFailed))

	result, err := harness.contribute()

	if err != nil || result == nil {
		t.Fatalf("expected the run to be contributed, got %v", err)
	}
}

// T19 (R04, R05, R06, R07, E12–E16): a missing fixture, intent or spec gives its not-found error (exit 3); a
// corrupt fixture is S55's error unchanged; a malformed or unreadable intent is ErrLoadingBenchContributionInput
// naming intent.yaml and wrapping the cause, logged once; nothing is written.
func TestContributeRejectsMissingOrBrokenInputs(t *testing.T) {
	testCases := []struct {
		name         string
		breakInput   func(t *testing.T, harness *benchContributionHarness)
		expectedExit int
		checkError   func(t *testing.T, err error)
		loggedOnce   bool
	}{
		{"fixture missing", func(t *testing.T, harness *benchContributionHarness) {
			t.Helper()

			harness.deleteRaw(t, benchContributionTestFixturePath)
		}, sharederrors.ExitCodeNotFound, func(t *testing.T, err error) {
			t.Helper()

			var missing *bencherrors.ErrBenchContributionFixtureMissing
			if !errors.As(err, &missing) || missing.RunID != benchContributionTestRunID {
				t.Errorf("expected ErrBenchContributionFixtureMissing, got %v", err)
			}
		}, false},
		{"fixture schema version 2", func(t *testing.T, harness *benchContributionHarness) {
			t.Helper()

			harness.writeRaw(t, benchContributionTestFixturePath, `{"schema_version":2,"run_id":"`+benchContributionTestRunID+`"}`)
		}, sharederrors.ExitCodeInternalError, func(t *testing.T, err error) {
			t.Helper()

			var corrupt *monitorerrors.ErrRegressionFixtureCorrupt
			if !errors.As(err, &corrupt) {
				t.Errorf("expected S55's ErrRegressionFixtureCorrupt unchanged, got %v", err)
			}
		}, false},
		{"fixture bad json", func(t *testing.T, harness *benchContributionHarness) {
			t.Helper()

			harness.writeRaw(t, benchContributionTestFixturePath, `{not json`)
		}, sharederrors.ExitCodeInternalError, func(t *testing.T, err error) {
			t.Helper()

			var corrupt *monitorerrors.ErrRegressionFixtureCorrupt
			if !errors.As(err, &corrupt) {
				t.Errorf("expected S55's ErrRegressionFixtureCorrupt unchanged, got %v", err)
			}
		}, false},
		{"intent missing", func(t *testing.T, harness *benchContributionHarness) {
			t.Helper()

			harness.deleteRaw(t, "intent.yaml")
		}, sharederrors.ExitCodeNotFound, func(t *testing.T, err error) {
			t.Helper()

			var missing *bencherrors.ErrBenchContributionInputMissing
			if !errors.As(err, &missing) || missing.Artifact != "intent.yaml" {
				t.Errorf("expected ErrBenchContributionInputMissing for intent.yaml, got %v", err)
			}
		}, false},
		{"intent malformed", func(t *testing.T, harness *benchContributionHarness) {
			t.Helper()

			harness.writeRaw(t, "intent.yaml", "schema_version: 1\ngoal: [unclosed\n")
		}, sharederrors.ExitCodeInternalError, func(t *testing.T, err error) {
			t.Helper()

			var loading *bencherrors.ErrLoadingBenchContributionInput
			var decodeError *intakerepositories.IntentDecodeError
			if !errors.As(err, &loading) || loading.Artifact != "intent.yaml" || !errors.As(err, &decodeError) {
				t.Errorf("expected ErrLoadingBenchContributionInput for intent.yaml wrapping the decode error, got %v", err)
			}
		}, true},
		{"intent unreadable", func(t *testing.T, harness *benchContributionHarness) {
			t.Helper()

			harness.store.failReadPath = "intent.yaml"
		}, sharederrors.ExitCodeInternalError, func(t *testing.T, err error) {
			t.Helper()

			var loading *bencherrors.ErrLoadingBenchContributionInput
			if !errors.As(err, &loading) || loading.Artifact != "intent.yaml" || !errors.Is(err, testutil.ErrDiskFull) {
				t.Errorf("expected ErrLoadingBenchContributionInput for intent.yaml wrapping the disk error, got %v", err)
			}
		}, true},
		{"spec missing", func(t *testing.T, harness *benchContributionHarness) {
			t.Helper()

			harness.deleteRaw(t, designmodels.DefaultSpecPath)
		}, sharederrors.ExitCodeNotFound, func(t *testing.T, err error) {
			t.Helper()

			var missing *designerrors.ErrSpecNotFound
			if !errors.As(err, &missing) {
				t.Errorf("expected S05's ErrSpecNotFound unchanged, got %v", err)
			}
		}, false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newBenchContributionHarness()
			harness.seedFailedRun(t)
			testCase.breakInput(t, harness)

			_, err := harness.contribute()

			benchContributionRequireExitCode(t, err, testCase.expectedExit)
			testCase.checkError(t, err)
			if records := harness.logRecords(t); testCase.loggedOnce && len(records) != 1 {
				t.Errorf("expected the load error logged once, got %v", records)
			}
			benchContributionRequireNothingWritten(t, harness)
		})
	}
}

// T41 (R07, finder E21): a disk error on deploy/runs.jsonl or the fixture is ErrLoadingBenchContributionInput naming
// that file and wrapping the cause, logged once; a disk error on spec.yaml is S05's typed error unchanged.
func TestContributeReportsUnreadableInputsByName(t *testing.T) {
	testCases := []struct {
		name             string
		unreadablePath   string
		expectedArtifact string // "" = S05's ErrLoadingSpec
	}{
		{"run index", "deploy/runs.jsonl", "deploy/runs.jsonl"},
		{"fixture", benchContributionTestFixturePath, benchContributionTestFixturePath},
		{"spec", designmodels.DefaultSpecPath, ""},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newBenchContributionHarness()
			harness.seedFailedRun(t)
			harness.store.failReadPath = testCase.unreadablePath

			_, err := harness.contribute()

			benchContributionRequireExitCode(t, err, sharederrors.ExitCodeInternalError)
			if testCase.expectedArtifact == "" {
				var loadingSpec *designerrors.ErrLoadingSpec
				if !errors.As(err, &loadingSpec) {
					t.Errorf("expected S05's ErrLoadingSpec unchanged, got %v", err)
				}
			} else {
				var loading *bencherrors.ErrLoadingBenchContributionInput
				if !errors.As(err, &loading) || loading.Artifact != testCase.expectedArtifact || !errors.Is(err, testutil.ErrDiskFull) {
					t.Errorf("expected ErrLoadingBenchContributionInput for %s wrapping the disk error, got %v", testCase.expectedArtifact, err)
				}
				if records := harness.logRecords(t); len(records) != 1 {
					t.Errorf("expected the load error logged once, got %v", records)
				}
			}
			benchContributionRequireNothingWritten(t, harness)
		})
	}
}

// T20 (R06, E17): a spec edited after the run is refused with exit 4 naming the first 12 hex of both hashes;
// nothing is written.
func TestContributeRefusesWhenTheSpecChangedSinceTheRun(t *testing.T) {
	harness := newBenchContributionHarness()
	harness.seedFailedRun(t)
	originalHash := harness.seedSpec(t, benchContributionTestSpec(t))
	editedSpec := benchContributionTestSpec(t)
	editedSpec.Trigger.Cron = "0 10 * * 1-5"
	editedHash := harness.seedSpec(t, editedSpec)

	_, err := harness.contribute()

	benchContributionRequireExitCode(t, err, sharederrors.ExitCodeConflict)
	var changed *bencherrors.ErrBenchContributionSpecChanged
	if !errors.As(err, &changed) || changed.FixtureSpecHash != originalHash || changed.CurrentSpecHash != editedHash {
		t.Fatalf("expected ErrBenchContributionSpecChanged %s → %s, got %v", originalHash, editedHash, err)
	}
	if !strings.Contains(err.Error(), originalHash[:12]+" → "+editedHash[:12]) {
		t.Errorf("expected the first 12 hex of both hashes in %q", err.Error())
	}
	benchContributionRequireNothingWritten(t, harness)
}

// T42 (R06, finder E22): a blank fixture hash, or one in another format ("sha256:" prefix), never matches the
// bare hex SpecHash returns: exit 4, nothing written, no panic.
func TestContributeRefusesFixtureHashesThatAreBlankOrPrefixed(t *testing.T) {
	testCases := map[string]func(specHash string) string{
		"blank":           func(specHash string) string { return "" },
		"sha256: prefix":  func(specHash string) string { return "sha256:" + specHash },
		"upper-case hash": strings.ToUpper,
	}

	for name, fixtureHash := range testCases {
		t.Run(name, func(t *testing.T) {
			harness := newBenchContributionHarness()
			harness.seedRunEntries(t, benchContributionTestRunEntry(deploymodels.RunStatusFailed))
			specHash := harness.seedSpec(t, benchContributionTestSpec(t))
			harness.seedFixture(t, benchContributionTestFixture(fixtureHash(specHash)))
			harness.seedIntent(t, benchContributionTestIntent())

			_, err := harness.contribute()

			benchContributionRequireExitCode(t, err, sharederrors.ExitCodeConflict)
			var changed *bencherrors.ErrBenchContributionSpecChanged
			if !errors.As(err, &changed) {
				t.Errorf("expected ErrBenchContributionSpecChanged, got %v", err)
			}
			benchContributionRequireNothingWritten(t, harness)
		})
	}
}

// T21 (R08, D13, D14, E18, E19): a second call for the same run is exit 4 naming the folder and changes no byte;
// a crashed attempt (task.yaml without contribution.json) is not "exists" and is rewritten.
func TestContributeTwiceReturnsExistsAndChangesNothing(t *testing.T) {
	t.Run("second call", func(t *testing.T) {
		harness := newBenchContributionHarness()
		harness.seedFailedRun(t)
		if _, err := harness.contribute(); err != nil {
			t.Fatalf("first call failed: %v", err)
		}
		filesAfterFirstCall := harness.draftFiles(t)
		harness.store.calls = nil

		_, err := harness.contribute()

		benchContributionRequireExitCode(t, err, sharederrors.ExitCodeConflict)
		var exists *bencherrors.ErrBenchContributionExists
		expectedFolder := harness.dependencies.BenchContributionRepository.ContributionFolder(benchContributionTestTaskID)
		if !errors.As(err, &exists) || exists.TaskID != benchContributionTestTaskID || exists.Folder != expectedFolder {
			t.Errorf("expected ErrBenchContributionExists for %s in %s, got %v", benchContributionTestTaskID, expectedFolder, err)
		}
		if len(filesAfterFirstCall) != 4 || !reflect.DeepEqual(harness.draftFiles(t), filesAfterFirstCall) {
			t.Errorf("expected the four files byte-identical after the second call")
		}
		for _, call := range harness.store.calls {
			if call.method == "WriteFile" || call.method == "AppendFile" || call.method == "DeleteFile" {
				t.Errorf("expected no write or delete on the second call, got %v", call)
			}
		}
	})

	t.Run("crashed attempt is rewritten", func(t *testing.T) {
		harness := newBenchContributionHarness()
		harness.seedFailedRun(t)
		harness.writeRaw(t, benchrepositories.BenchContributionFilePath(benchContributionTestTaskID, "task.yaml"), "stale: true\n")
		harness.writeRaw(t, benchrepositories.BenchContributionFilePath(benchContributionTestTaskID, "persona.yaml"), "stale: true\n")

		result, err := harness.contribute()

		if err != nil || result == nil {
			t.Fatalf("expected the crashed draft to be rewritten, got %v", err)
		}
		files := harness.draftFiles(t)
		if len(files) != 4 || strings.Contains(files["task.yaml"], "stale") || strings.Contains(files["persona.yaml"], "stale") {
			t.Errorf("expected four fresh files, got %v", files)
		}
	})
}

// T22 (R12, R13, R14, R15, R17, R19, R23, E39): a failed run with personal data in its intent becomes four files
// that S59's FindTask loads and that pass the task checks; no seeded value reaches any file; the record equals §4.2
// with the clock read once.
func TestContributeWritesAnAnonymizedDraftThatPassesTheTaskChecks(t *testing.T) {
	harness := newBenchContributionHarness()
	harness.seedFailedRun(t)

	result, err := harness.contribute()

	if err != nil || result == nil {
		t.Fatalf("expected a draft, got %v", err)
	}
	record := result.Record
	expectedConsent := benchmodels.BenchContributionConsent{Given: true, Method: "--consent flag", GivenAt: testutil.FixedTime}
	if record.SchemaVersion != 1 || record.TaskID != benchContributionTestTaskID || record.Status != "draft" || record.Source != "production_failure" {
		t.Errorf("unexpected record header %#v", record)
	}
	if record.Consent != expectedConsent || !record.CreatedAt.Equal(testutil.FixedTime) || harness.clock.calls != 1 {
		t.Errorf("expected consent and created_at from one clock read, got %#v / %v / %d reads", record.Consent, record.CreatedAt, harness.clock.calls)
	}
	if !reflect.DeepEqual(record.Files, []string{"task.yaml", "persona.yaml", "reference_spec.yaml"}) || !record.ReviewRequired {
		t.Errorf("unexpected files or review flag %v / %v", record.Files, record.ReviewRequired)
	}
	if !reflect.DeepEqual(record.ReviewNotes, benchContributionTestReviewNotes) || !reflect.DeepEqual(benchmodels.BenchContributionReviewNotes(), benchContributionTestReviewNotes) {
		t.Errorf("unexpected review notes %q", record.ReviewNotes)
	}
	expectedRules := []string{"secret", "known_term", "url", "email", "phone"}
	if len(record.Anonymization) != 5 {
		t.Fatalf("expected five counts, got %v", record.Anonymization)
	}
	for ruleIndex, count := range record.Anonymization {
		if count.Rule != expectedRules[ruleIndex] || count.Count < 1 {
			t.Errorf("expected rule %s with a count of at least 1, got %v", expectedRules[ruleIndex], count)
		}
	}
	if result.Folder != harness.dependencies.BenchContributionRepository.ContributionFolder(benchContributionTestTaskID) {
		t.Errorf("unexpected folder %q", result.Folder)
	}
	files := harness.draftFiles(t)
	if len(files) != 4 {
		t.Fatalf("expected four files, got %v", files)
	}
	var savedRecord benchmodels.BenchContribution
	if err := json.Unmarshal([]byte(files["contribution.json"]), &savedRecord); err != nil || !reflect.DeepEqual(savedRecord, record) {
		t.Errorf("contribution.json differs from the returned record (%v):\n%s", err, files["contribution.json"])
	}
	for fileName, content := range files {
		benchContributionRequireNoSeededValue(t, fileName, content)
	}
	loadedTask, err := harness.dependencies.OpenContributionTasks().FindTask(benchContributionTestTaskID)
	if err != nil {
		t.Fatalf("expected S59 FindTask to load the draft, got %v", err)
	}
	if err := bench.CheckContributionDraft(loadedTask, harness.dependencies.SpecService); err != nil {
		t.Errorf("expected the loaded draft to pass the task checks, got %v", err)
	}
	if !reflect.DeepEqual(loadedTask.MustCatchGaps[0].Keywords, []string{"unauthorized", "publish"}) || len(loadedTask.StateOracle.Checks) != 1 {
		t.Errorf("unexpected gap or oracle %#v / %#v", loadedTask.MustCatchGaps, loadedTask.StateOracle)
	}
	if len(loadedTask.Persona.HiddenRequirements) != 5 || loadedTask.ReferenceSpec.ID != benchContributionTestTaskID {
		t.Errorf("expected 5 hidden requirements and the task id on the reference spec, got %d / %q",
			len(loadedTask.Persona.HiddenRequirements), loadedTask.ReferenceSpec.ID)
	}
}

// T23 (R16, E20, E21, E22, E25): a draft that breaks a §4.6 rule is exit 6 with the rule's reason and no write.
func TestContributeWithAnInvalidDraftWritesNothing(t *testing.T) {
	testCases := []struct {
		name          string
		changeIntent  func(intent *intakemodels.IntentContract)
		changeFixture func(fixture *monitormodels.RegressionFixture)
		plainSpec     bool // true = the x-posting spec without the ledger assert
		reason        string
	}{
		{"no constraint and no stated assumption", func(intent *intakemodels.IntentContract) {
			intent.Constraints, intent.Assumptions = nil, nil
		}, func(fixture *monitormodels.RegressionFixture) {}, false,
			`persona: persona "prod-157f0f67e47d-user" is not valid: a persona needs at least one hidden requirement`},
		{"no failed node and no error code", func(intent *intakemodels.IntentContract) {}, func(fixture *monitormodels.RegressionFixture) {
			fixture.FailedNode, fixture.ErrorCode = "", ""
		}, false, "must-catch gap MG1 has no keyword (the failed run names no failed node and no error code)"},
		{"no ledger assert and no covering criterion", func(intent *intakemodels.IntentContract) {}, func(fixture *monitormodels.RegressionFixture) {}, true,
			"the state oracle has no check: no write node has a ledger: assertion or a simulated-clock criterion"},
		{"a constraint longer than 65536 bytes", func(intent *intakemodels.IntentContract) {
			intent.Constraints = append([]string{strings.Repeat("a", 65537)}, intent.Constraints...)
		}, func(fixture *monitormodels.RegressionFixture) {}, false,
			`persona: persona "prod-157f0f67e47d-user" is not valid: H1.answer is longer than 65536 bytes`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newBenchContributionHarness()
			harness.seedRunEntries(t, benchContributionTestRunEntry(deploymodels.RunStatusFailed))
			spec := benchContributionTestSpec(t)
			if testCase.plainSpec {
				spec.Nodes[4].Verify.Assert = nil
			}
			fixture := benchContributionTestFixture(harness.seedSpec(t, spec))
			testCase.changeFixture(fixture)
			harness.seedFixture(t, fixture)
			intent := benchContributionTestIntent()
			testCase.changeIntent(intent)
			harness.seedIntent(t, intent)

			_, err := harness.contribute()

			benchContributionRequireDraftInvalid(t, err, testCase.reason)
			benchContributionRequireNothingWritten(t, harness)
		})
	}
}

// T24 (R17, R18, E29): when the written draft does not reload through S59, or the reloaded draft fails the checks,
// the draft files are deleted and the call is exit 6.
func TestContributeRemovesTheDraftWhenItDoesNotReload(t *testing.T) {
	reloadedWithoutPersona := &benchmodels.BenchTask{
		SchemaVersion: 1, ID: benchContributionTestTaskID, Request: "Post my content calendar",
		Category: benchmodels.BenchCategorySocialPosting, Difficulty: benchmodels.BenchDifficultyMedium, Feasibility: benchmodels.BenchFeasibilityFeasible,
		MustCatchGaps: []benchmodels.BenchGap{{ID: "MG1", Text: "failed", Keywords: []string{"publish"}}},
		StateOracle:   benchmodels.BenchStateOracle{Window: "7d", Checks: []benchmodels.BenchOracleCheck{{ID: "O1", Connector: "x", Operation: "create_post", Rule: "at most 3 posts per day"}}},
	}
	testCases := []struct {
		name       string
		repository *benchContributionFailingTaskRepository
		reasonPart string
	}{
		{"reload fails", &benchContributionFailingTaskRepository{
			err: bencherrors.NewErrBenchTaskFileInvalid(benchContributionTestTaskID+"/task.yaml", "is not valid YAML: boom", nil)}, "is not valid YAML: boom"},
		{"reloaded draft fails the checks", &benchContributionFailingTaskRepository{task: reloadedWithoutPersona}, "persona is missing"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newBenchContributionHarness()
			harness.seedFailedRun(t)
			failingRepository := testCase.repository
			harness.dependencies.OpenContributionTasks = func() types.BenchTaskRepository { return failingRepository }

			_, err := harness.contribute()

			benchContributionRequireDraftInvalid(t, err, testCase.reasonPart)
			if files := harness.draftFiles(t); len(files) != 0 {
				t.Errorf("expected every draft file deleted, got %v", files)
			}
		})
	}
}

// T25 (R18, E26, E27, E28, finder E29): a failed write deletes this draft's files and returns
// ErrSavingBenchContribution wrapping the write error; a failed delete is logged with Warn and the write error
// is still the one returned.
func TestContributeRemovesPartialFilesWhenSavingFails(t *testing.T) {
	for _, failingFile := range []string{"task.yaml", "persona.yaml", "reference_spec.yaml", "contribution.json"} {
		t.Run("write of "+failingFile+" fails", func(t *testing.T) {
			harness := newBenchContributionHarness()
			harness.seedFailedRun(t)
			harness.store.failWriteSuffix = "/" + failingFile

			_, err := harness.contribute()

			benchContributionRequireExitCode(t, err, sharederrors.ExitCodeInternalError)
			var saving *bencherrors.ErrSavingBenchContribution
			if !errors.As(err, &saving) || saving.TaskID != benchContributionTestTaskID || !errors.Is(err, testutil.ErrDiskFull) {
				t.Errorf("expected ErrSavingBenchContribution wrapping the disk error, got %v", err)
			}
			if files := harness.draftFiles(t); len(files) != 0 {
				t.Errorf("expected no draft file left, got %v", files)
			}
		})
	}

	t.Run("delete fails too", func(t *testing.T) {
		harness := newBenchContributionHarness()
		harness.seedFailedRun(t)
		harness.store.failWriteSuffix = "/contribution.json"
		harness.store.failDelete = true

		_, err := harness.contribute()

		var saving *bencherrors.ErrSavingBenchContribution
		if !errors.As(err, &saving) || !errors.Is(err, testutil.ErrDiskFull) || errors.Is(err, errBenchContributionTestDeleteError) {
			t.Errorf("expected the write error returned, not the delete error, got %v", err)
		}
		warnedAboutDelete := false
		for _, record := range harness.logRecords(t) {
			recordJSON := requireMarshalJSON(t, record)
			if record["level"] == "WARN" && strings.Contains(string(recordJSON), "delete refused") {
				warnedAboutDelete = true
			}
		}
		if !warnedAboutDelete {
			t.Errorf("expected a Warn log line with the delete error, got %s", harness.logBuffer.String())
		}
	})
}

// T26 (R20, R21, R22, E38): the service reads only runs.jsonl, the fixture, intent.yaml, spec.yaml and its own
// folder, writes only inside contributions/bench/<task-id>/, never touches run traces, output or approvals, never
// copies a span's output_text, and logs no seeded value. It is built from the §4.7 dependencies only.
func TestContributeReadsOnlyItsInputsAndWritesOnlyItsFolder(t *testing.T) {
	harness := newBenchContributionHarness()
	harness.seedFailedRun(t)
	allowedInputs := map[string]bool{"deploy/runs.jsonl": true, benchContributionTestFixturePath: true, "intent.yaml": true, "spec.yaml": true}
	draftFolder := benchrepositories.BenchContributionsDirectory + "/" + benchContributionTestTaskID + "/"

	_, err := harness.contribute()

	if err != nil {
		t.Fatalf("expected a draft, got %v", err)
	}
	for _, call := range harness.store.calls {
		isInDraftFolder := strings.HasPrefix(call.path, draftFolder) || call.path+"/" == draftFolder
		if !allowedInputs[call.path] && !isInDraftFolder {
			t.Errorf("unexpected %s of %q", call.method, call.path)
		}
		isWrite := call.method == "WriteFile" || call.method == "AppendFile" || call.method == "DeleteFile"
		if isWrite && !isInDraftFolder {
			t.Errorf("write outside the draft folder: %s %q", call.method, call.path)
		}
		for _, forbidden := range []string{"trace.jsonl", "output.log", "approvals", "runs/" + benchContributionTestRunID} {
			if strings.Contains(call.path, forbidden) {
				t.Errorf("the service must never touch %q, got %s %q", forbidden, call.method, call.path)
			}
		}
	}
	benchContributionRequireNoSeededValue(t, "the log", harness.logBuffer.String())
	draftedLines := 0
	for _, record := range harness.logRecords(t) {
		if record["msg"] == "bench contribution drafted" {
			draftedLines++
			if record["run_id"] != benchContributionTestRunID || record["task_id"] != benchContributionTestTaskID {
				t.Errorf("expected run_id and task_id on the drafted line, got %v", record)
			}
		}
	}
	if draftedLines != 1 {
		t.Errorf("expected one \"bench contribution drafted\" line, got %d", draftedLines)
	}
}

// T34 (R09, §4.3, §4.9, finder E01, E02): when the known terms cannot be compiled (a 16 MiB intent output value),
// the service returns ErrBenchContributionAnonymizerFailed (exit 1) and writes nothing.
func TestContributeReportsAnAnonymizerThatCannotBeBuilt(t *testing.T) {
	harness := newBenchContributionHarness()
	harness.seedFailedRun(t)
	hugeIntent := benchContributionTestIntent()
	hugeIntent.Outputs = []intakemodels.NamedSource{{Name: "archive", Value: strings.Repeat("ab", 8<<20)}}
	harness.dependencies.IntentRepository = &benchContributionFindIntentRepository{IntentRepository: harness.dependencies.IntentRepository, intent: hugeIntent}

	_, err := harness.contribute()

	benchContributionRequireExitCode(t, err, sharederrors.ExitCodeInternalError)
	var anonymizerError *bencherrors.ErrBenchContributionAnonymizerFailed
	if !errors.As(err, &anonymizerError) || errors.Unwrap(err) == nil {
		t.Errorf("expected ErrBenchContributionAnonymizerFailed wrapping the compile error, got %v", err)
	}
	benchContributionRequireNothingWritten(t, harness)
}

// T43 (R08, finder E25): when checking for an earlier record fails, the service returns
// ErrLoadingBenchContributionInput naming contribution.json (exit 1) and writes nothing.
func TestContributeReportsAFailedExistsCheck(t *testing.T) {
	harness := newBenchContributionHarness()
	harness.seedFailedRun(t)
	harness.store.failExistsSuffix = "/contribution.json"

	_, err := harness.contribute()

	benchContributionRequireExitCode(t, err, sharederrors.ExitCodeInternalError)
	var loading *bencherrors.ErrLoadingBenchContributionInput
	expectedArtifact := benchrepositories.BenchContributionFilePath(benchContributionTestTaskID, benchrepositories.BenchContributionRecordFileName)
	if !errors.As(err, &loading) || loading.Artifact != expectedArtifact || !errors.Is(err, testutil.ErrDiskFull) {
		t.Errorf("expected ErrLoadingBenchContributionInput for %s wrapping the disk error, got %v", expectedArtifact, err)
	}
	benchContributionRequireNothingWritten(t, harness)
}
