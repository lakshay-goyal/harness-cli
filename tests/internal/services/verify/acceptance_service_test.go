package verify_test

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	verify "harness_cli/internal/services/verify"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/simulaterepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// acceptanceQuestionIDs returns the id of every question the prompter was asked.
func acceptanceQuestionIDs(prompter *acceptanceScriptedPrompter) []string {
	ids := []string{}
	for _, question := range prompter.questions {
		ids = append(ids, question.ID)
	}
	return ids
}

// acceptanceExpectNothingChanged checks that no question, label, gate or phase change happened.
func acceptanceExpectNothingChanged(t *testing.T, setup *acceptanceSetup) {
	t.Helper()
	if len(setup.prompter.questions) != 0 {
		t.Errorf("expected nothing asked, got %v", acceptanceQuestionIDs(setup.prompter))
	}
	if setup.labelStore.appendCalls != 0 || len(setup.phase.gates) != 0 {
		t.Errorf("expected no labels and no gate, got %d appends and %d gates", setup.labelStore.appendCalls, len(setup.phase.gates))
	}
	for _, call := range setup.phase.calls {
		if call != "CurrentState" {
			t.Errorf("expected no phase change, got call %s", call)
		}
	}
}

// acceptanceExpectExitCode checks the exit code of an error.
func acceptanceExpectExitCode(t *testing.T, err error, expectedExitCode int) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected an error with exit code %d, got nil", expectedExitCode)
	}
	if got := sharederrors.ExitCodeFor(err); got != expectedExitCode {
		t.Errorf("expected exit code %d, got %d (%v)", expectedExitCode, got, err)
	}
}

// acceptanceExpectInvalidInput checks an ErrInvalidInput for one field with exit code 2.
func acceptanceExpectInvalidInput(t *testing.T, err error, expectedField string) {
	t.Helper()
	var invalidInput *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInput) || invalidInput.Field != expectedField {
		t.Errorf("expected ErrInvalidInput for field %q, got %v", expectedField, err)
	}
	acceptanceExpectExitCode(t, err, sharederrors.ExitCodeInvalidInput)
}

// acceptanceSimulationReads counts the reads of sim/<run>/summary.json made through the output reader.
func acceptanceSimulationReads(setup *acceptanceSetup, runID string) int {
	count := 0
	for _, path := range setup.readerStore.readPaths {
		if path == "sim/"+runID+"/summary.json" {
			count++
		}
	}
	return count
}

// T01 (R05, R08, E04, E07): the run is read only through the S44 reader, once; a missing summary is not found;
// a missing ledger gives only the failure edge.
func TestCollectAcceptanceReadsTheRunOnlyThroughTheSimulationOutputReader(t *testing.T) {
	missingSetup := newAcceptanceSetup(t)

	_, missingErr := missingSetup.collect("run-20261201T000000-ffffff")

	var notFound *verifyerrors.ErrSimulationRunNotFound
	if !errors.As(missingErr, &notFound) || notFound.RunID != "run-20261201T000000-ffffff" {
		t.Errorf("expected ErrSimulationRunNotFound, got %v", missingErr)
	}
	acceptanceExpectExitCode(t, missingErr, sharederrors.ExitCodeNotFound)

	noLedgerSetup := newAcceptanceSetup(t)
	outputs := acceptanceDefaultOutputs()
	outputs.Ledger = nil
	acceptanceWriteRun(t, noLedgerSetup.memoryStore, acceptanceTestRunID, outputs)
	_ = noLedgerSetup.memoryStore.DeleteFile("sim/" + acceptanceTestRunID + "/ledger.jsonl")

	result, err := noLedgerSetup.collect(acceptanceTestRunID)

	if err != nil || result.RepresentativeCount != 0 || result.EdgeCount != 1 {
		t.Fatalf("E07: expected 0 representatives and 1 edge, got %+v and %v", result, err)
	}
	if got := acceptanceQuestionIDs(noLedgerSetup.prompter); len(got) != 3 || got[0] != "acceptance.S01.verdict" {
		t.Errorf("expected the failure to be asked about, got %v", got)
	}

	threeSetup := newAcceptanceSetup(t)
	threeOutputs := acceptanceDefaultOutputs()
	threeOutputs.Ledger = acceptanceSelectorEntries(3)
	threeOutputs.Ledger[2].Payload = json.RawMessage(`{"text":"third"}`)
	threeOutputs.Summary.Failures = nil
	acceptanceWriteRun(t, threeSetup.memoryStore, acceptanceTestRunID, threeOutputs)
	if _, err := threeSetup.collect(acceptanceTestRunID); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	labels := threeSetup.savedLabels(t)
	if len(labels) < 3 || labels[2].OutputID != "ledger:3" || !strings.Contains(labels[2].Output, "third") {
		t.Errorf("expected ledger:3 to be Ledger[2], got %+v", labels)
	}
	if got := acceptanceSimulationReads(threeSetup, acceptanceTestRunID); got != 1 {
		t.Errorf("expected one read of summary.json, got %d", got)
	}
	for _, path := range threeSetup.labelStore.readPaths {
		if strings.HasPrefix(path, "sim/") {
			t.Errorf("the acceptance repository must never read %s", path)
		}
	}
}

// T14 (R04): a nil prompter is invalid input before any read.
func TestCollectAcceptanceWithNilPrompterReturnsInvalidInput(t *testing.T) {
	setup := newAcceptanceSetup(t)

	_, err := setup.service.CollectAcceptance(context.Background(), acceptanceTestRunID, nil)

	acceptanceExpectInvalidInput(t, err, "prompter")
	if setup.reports.calls != 0 || len(setup.readerStore.readPaths) != 0 || len(setup.labelStore.readPaths) != 0 {
		t.Errorf("expected no repository call")
	}
}

// T15 (R03, E01, E-A02): malformed run ids are invalid input before any file is read.
func TestCollectAcceptanceRejectsMalformedRunIDs(t *testing.T) {
	malformedRunIDs := []string{
		"../../etc", "run-1", "run-20261130T000000-A1B2C3", "run-20261130T000000-a1b2c3 ",
		"run-２０２６1130T000000-a1b2c3", strings.Repeat("run-20261130T000000-a1b2c3", 400),
	}
	for _, runID := range malformedRunIDs {
		setup := newAcceptanceSetup(t)

		_, err := setup.collect(runID)

		acceptanceExpectInvalidInput(t, err, "run_id")
		if len(setup.readerStore.readPaths) != 0 || len(setup.labelStore.readPaths) != 0 || setup.reports.calls != 0 {
			t.Errorf("run id %q: expected no file read", runID)
		}
	}
}

// T16 (R01, R02, E02, E03, E-A01): a blank or whitespace-only run id uses the L3 run of the latest report.
func TestCollectAcceptanceUsesTheL3RunOfTheLatestReport(t *testing.T) {
	for _, blankRunID := range []string{"", "   "} {
		setup := newAcceptanceSetup(t)

		result, err := setup.collect(blankRunID)

		if err != nil || result.SimulationRunID != acceptanceTestRunID {
			t.Errorf("run id %q: expected run %s, got %+v and %v", blankRunID, acceptanceTestRunID, result, err)
		}
		if setup.reports.calls != 1 {
			t.Errorf("run id %q: expected one report lookup, got %d", blankRunID, setup.reports.calls)
		}
	}

	explicitSetup := newAcceptanceSetup(t)
	if _, err := explicitSetup.collect(acceptanceTestRunID); err != nil || explicitSetup.reports.calls != 0 {
		t.Errorf("an explicit run id must not look at the report; err %v, lookups %d", err, explicitSetup.reports.calls)
	}

	noSimulation := &verifymodels.VerifyReport{Layers: map[string]verifymodels.LayerResult{verifymodels.LayerL3: {Simulation: nil}}}
	testCases := []struct {
		name   string
		report *verifymodels.VerifyReport
		err    error
	}{
		{name: "no report", err: fs.ErrNotExist},
		{name: "L3 without simulation", report: noSimulation},
	}
	for _, testCase := range testCases {
		setup := newAcceptanceSetup(t)
		setup.reports.report, setup.reports.err = testCase.report, testCase.err

		_, err := setup.collect("")

		var noRun *verifyerrors.ErrNoSimulationRun
		if !errors.As(err, &noRun) {
			t.Errorf("%s: expected ErrNoSimulationRun, got %v", testCase.name, err)
		}
		acceptanceExpectExitCode(t, err, sharederrors.ExitCodeNotFound)
		acceptanceExpectNothingChanged(t, setup)
	}
}

// T38 (E-A03): a run id from the report that is itself malformed is invalid input, exit 2.
func TestCollectAcceptanceRejectsAMalformedRunIDFromTheReport(t *testing.T) {
	setup := newAcceptanceSetup(t)
	setup.reports.report = acceptanceReportWithRun("../../etc")

	_, err := setup.collect("")

	acceptanceExpectInvalidInput(t, err, "run_id")
	if len(setup.readerStore.readPaths) != 0 {
		t.Errorf("expected no simulation file read")
	}
}

// T39 (E-A04, E-A05): a report that cannot be loaded (corrupt, old schema, unreadable) is a loading error, exit 1,
// and not "no simulation run".
func TestCollectAcceptanceReportsAnUnreadableVerifyReportAsLoadingError(t *testing.T) {
	setup := newAcceptanceSetup(t)
	setup.reports.report, setup.reports.err = nil, errors.New("report is corrupt: schema_version 9")

	_, err := setup.collect("")

	var loadingError *verifyerrors.ErrLoadingAcceptanceInput
	if !errors.As(err, &loadingError) || loadingError.What != "verify report" {
		t.Fatalf("expected ErrLoadingAcceptanceInput for the verify report, got %v", err)
	}
	if !errors.Is(err, loadingError.Err) || !strings.Contains(err.Error(), "schema_version 9") {
		t.Errorf("expected the cause to be kept, got %v", err)
	}
	acceptanceExpectExitCode(t, err, sharederrors.ExitCodeInternalError)
	var noRun *verifyerrors.ErrNoSimulationRun
	if errors.As(err, &noRun) {
		t.Errorf("must not be ErrNoSimulationRun")
	}
}

// T40 (E-A06, E-A07): a report with a nil layers map, no L3 key or a blank run id has no simulation run.
func TestCollectAcceptanceTreatsReportsWithoutAUsableL3RunAsNoSimulationRun(t *testing.T) {
	reports := map[string]*verifymodels.VerifyReport{
		"nil layers map": {Layers: nil},
		"no L3 key":      {Layers: map[string]verifymodels.LayerResult{verifymodels.LayerL0: {Rules: 14}}},
		"blank run id":   acceptanceReportWithRun("   "),
		"empty run id":   acceptanceReportWithRun(""),
	}
	for name, report := range reports {
		setup := newAcceptanceSetup(t)
		setup.reports.report = report

		_, err := setup.collect("")

		var noRun *verifyerrors.ErrNoSimulationRun
		if !errors.As(err, &noRun) {
			t.Errorf("%s: expected ErrNoSimulationRun, got %v", name, err)
		}
		acceptanceExpectNothingChanged(t, setup)
	}
}

// T41 (E-A08): with both a nil prompter and a malformed run id, the run id error wins, and neither reads a file.
func TestCollectAcceptanceChecksTheRunIDBeforeThePrompter(t *testing.T) {
	setup := newAcceptanceSetup(t)

	_, err := setup.service.CollectAcceptance(context.Background(), "../../etc", nil)

	acceptanceExpectInvalidInput(t, err, "run_id")
}

// T17 (R05, R06, R07, E04, E05, E06): missing, mismatched, corrupt and aborted runs are refused and change nothing.
func TestCollectAcceptanceRefusesMissingCorruptOrAbortedRuns(t *testing.T) {
	abortedOutputs := acceptanceDefaultOutputs()
	abortedOutputs.Summary.Status, abortedOutputs.Summary.Error = verifymodels.SimulationStatusAborted, "disk full"
	otherRunOutputs := acceptanceDefaultOutputs()
	otherRunOutputs.Summary.RunID = "run-20261130T000000-ffffff"
	testCases := []struct {
		name         string
		summaryText  string
		outputs      *verifymodels.SimulationOutputs
		expectedExit int
		check        func(t *testing.T, err error)
	}{
		{name: "aborted", outputs: &abortedOutputs, expectedExit: sharederrors.ExitCodeCheckFailed, check: func(t *testing.T, err error) {
			t.Helper()

			var incomplete *verifyerrors.ErrAcceptanceRunIncomplete
			if !errors.As(err, &incomplete) || incomplete.RunID != acceptanceTestRunID || incomplete.Status != "aborted" || incomplete.Message != "disk full" {
				t.Errorf("expected ErrAcceptanceRunIncomplete with the message, got %v", err)
			}
		}},
		{name: "run id differs from the folder", outputs: &otherRunOutputs, expectedExit: sharederrors.ExitCodeInternalError, check: func(t *testing.T, err error) {
			t.Helper()

			var unreadable *simulateerrors.ErrSimulationOutputUnreadable
			if !errors.As(err, &unreadable) || unreadable.File != "sim/"+acceptanceTestRunID+"/summary.json" || unreadable.Line != 0 || unreadable.Reason != "run_id is run-20261130T000000-ffffff" {
				t.Errorf("expected the run_id mismatch error, got %v", err)
			}
		}},
		{name: "summary is not json", summaryText: "{bad", expectedExit: sharederrors.ExitCodeInternalError, check: func(t *testing.T, err error) {
			t.Helper()

			var unreadable *simulateerrors.ErrSimulationOutputUnreadable
			if !errors.As(err, &unreadable) {
				t.Errorf("expected ErrSimulationOutputUnreadable, got %v", err)
			}
		}},
		{name: "schema version 2", summaryText: `{"schema_version":2,"run_id":"` + acceptanceTestRunID + `","status":"completed"}`, expectedExit: sharederrors.ExitCodeInternalError},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			setup := newAcceptanceSetup(t)
			if testCase.outputs != nil {
				acceptanceWriteRun(t, setup.memoryStore, acceptanceTestRunID, *testCase.outputs)
			} else {
				acceptanceWriteRunFile(t, setup.memoryStore, acceptanceTestRunID, "summary.json", testCase.summaryText)
			}

			_, err := setup.collect(acceptanceTestRunID)

			acceptanceExpectExitCode(t, err, testCase.expectedExit)
			if testCase.check != nil {
				testCase.check(t, err)
			}
			acceptanceExpectNothingChanged(t, setup)
		})
	}
}

// T42 (E-A09, E-A10): any status other than completed gives exit 6; an empty error text still reads well.
func TestCollectAcceptanceRefusesEveryNonCompletedStatus(t *testing.T) {
	for _, status := range []string{"", "running", "aborted", "COMPLETED"} {
		setup := newAcceptanceSetup(t)
		outputs := acceptanceDefaultOutputs()
		outputs.Summary.Status, outputs.Summary.Error = status, ""
		acceptanceWriteRun(t, setup.memoryStore, acceptanceTestRunID, outputs)

		_, err := setup.collect(acceptanceTestRunID)

		var incomplete *verifyerrors.ErrAcceptanceRunIncomplete
		if !errors.As(err, &incomplete) {
			t.Errorf("status %q: expected ErrAcceptanceRunIncomplete, got %v", status, err)
			continue
		}
		acceptanceExpectExitCode(t, err, sharederrors.ExitCodeCheckFailed)
		if strings.Contains(err.Error(), ": ;") || strings.Contains(err.Error(), ": ; run") {
			t.Errorf("status %q: an empty error text must not leave \": ;\" in %q", status, err.Error())
		}
	}
}

// T18 (R09, R10, E08, E24): a bad ledger line, corrupt labels and a failing store map to their typed errors.
func TestCollectAcceptanceMapsDecodeAndReadErrors(t *testing.T) {
	badLedgerSetup := newAcceptanceSetup(t)
	ledgerText := acceptanceRawLedgerLine(0, `"payload":{},`) + "\n" + acceptanceRawLedgerLine(1, `"payload":{},`) + "\n{bad\n"
	acceptanceWriteRunFile(t, badLedgerSetup.memoryStore, acceptanceTestRunID, "ledger.jsonl", ledgerText)

	_, ledgerErr := badLedgerSetup.collect(acceptanceTestRunID)

	var unreadable *simulateerrors.ErrSimulationOutputUnreadable
	if !errors.As(ledgerErr, &unreadable) || unreadable.Line != 3 {
		t.Errorf("E08: expected ErrSimulationOutputUnreadable on line 3, got %v", ledgerErr)
	}
	acceptanceExpectExitCode(t, ledgerErr, sharederrors.ExitCodeInternalError)
	acceptanceExpectNothingChanged(t, badLedgerSetup)

	corruptLabelsSetup := newAcceptanceSetup(t)
	if err := corruptLabelsSetup.memoryStore.WriteFile(verifymodels.AcceptanceLabelsFile, []byte(`{"schema_version":1,"surprise":1}`+"\n")); err != nil {
		t.Fatalf("could not prepare labels: %v", err)
	}

	_, labelsErr := corruptLabelsSetup.collect(acceptanceTestRunID)

	var corrupt *verifyerrors.ErrAcceptanceLabelsCorrupt
	if !errors.As(labelsErr, &corrupt) || corrupt.Line != 1 {
		t.Errorf("E24: expected ErrAcceptanceLabelsCorrupt on line 1, got %v", labelsErr)
	}
	acceptanceExpectExitCode(t, labelsErr, sharederrors.ExitCodeInternalError)
	acceptanceExpectNothingChanged(t, corruptLabelsSetup)

	failingSetup := newAcceptanceSetup(t)
	failingSetup.labelStore.readError = testutil.ErrDiskFull

	_, failingErr := failingSetup.collect(acceptanceTestRunID)

	var loading *verifyerrors.ErrLoadingAcceptanceInput
	if !errors.As(failingErr, &loading) || !errors.Is(failingErr, testutil.ErrDiskFull) {
		t.Errorf("expected ErrLoadingAcceptanceInput keeping the cause, got %v", failingErr)
	}
	acceptanceExpectExitCode(t, failingErr, sharederrors.ExitCodeInternalError)

	readerFailsSetup := newAcceptanceSetup(t)
	readerFailsSetup.readerStore.readError = testutil.ErrDiskFull
	_, readerErr := readerFailsSetup.collect(acceptanceTestRunID)
	if !errors.As(readerErr, &loading) || !errors.Is(readerErr, testutil.ErrDiskFull) {
		t.Errorf("expected ErrLoadingAcceptanceInput keeping the cause for the reader, got %v", readerErr)
	}
}

// T19 (R16, E10): a run with nothing to review returns ErrNoAcceptanceSamples and changes nothing.
func TestCollectAcceptanceWithNothingToReviewReturnsNoSamples(t *testing.T) {
	setup := newAcceptanceSetup(t)
	outputs := acceptanceDefaultOutputs()
	outputs.Ledger, outputs.Summary.Failures = nil, nil
	acceptanceWriteRun(t, setup.memoryStore, acceptanceTestRunID, outputs)
	_ = setup.memoryStore.DeleteFile("sim/" + acceptanceTestRunID + "/ledger.jsonl")

	_, err := setup.collect(acceptanceTestRunID)

	var noSamples *verifyerrors.ErrNoAcceptanceSamples
	if !errors.As(err, &noSamples) || noSamples.RunID != acceptanceTestRunID {
		t.Errorf("expected ErrNoAcceptanceSamples, got %v", err)
	}
	acceptanceExpectExitCode(t, err, sharederrors.ExitCodeBlocked)
	acceptanceExpectNothingChanged(t, setup)
}

// T20 (R17, R19, E19, E-A30, E-A32): the "would happen" lines use the run's time zone, or UTC when it cannot load.
func TestCollectAcceptanceShowsWhatWouldHappenInTheRunTimeZone(t *testing.T) {
	testCases := []struct {
		name          string
		timeZone      string
		entryAt       string
		expectedEntry string
		expectedFail  string
	}{
		{name: "London in winter", timeZone: "Europe/London", entryAt: "2026-12-04T13:00:00Z",
			expectedEntry: `Fri 2026-12-04 13:00 GMT · publish would call x.create_post: {"text":"hello"}`,
			expectedFail:  "Wed 2026-12-02 13:00 GMT · fire 7 would fail: retry_exhausted: gave up after 4 attempts"},
		{name: "London in summer", timeZone: "Europe/London", entryAt: "2026-07-04T13:00:00Z",
			expectedEntry: `Sat 2026-07-04 14:00 BST · publish would call x.create_post: {"text":"hello"}`,
			expectedFail:  "Wed 2026-12-02 13:00 GMT · fire 7 would fail: retry_exhausted: gave up after 4 attempts"},
		{name: "unknown zone falls back to UTC", timeZone: "Mars/Base", entryAt: "2026-12-04T13:00:00Z",
			expectedEntry: `Fri 2026-12-04 13:00 UTC · publish would call x.create_post: {"text":"hello"}`,
			expectedFail:  "Wed 2026-12-02 13:00 UTC · fire 7 would fail: retry_exhausted: gave up after 4 attempts"},
		{name: "blank zone falls back to UTC", timeZone: "", entryAt: "2026-12-04T13:00:00Z",
			expectedEntry: `Fri 2026-12-04 13:00 UTC · publish would call x.create_post: {"text":"hello"}`,
			expectedFail:  "Wed 2026-12-02 13:00 UTC · fire 7 would fail: retry_exhausted: gave up after 4 attempts"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			setup := newAcceptanceSetup(t)
			outputs := acceptanceDefaultOutputs()
			outputs.Summary.TimeZone = testCase.timeZone
			acceptanceWriteRun(t, setup.memoryStore, acceptanceTestRunID, outputs)
			ledgerLine := strings.Replace(acceptanceRawLedgerLine(0, `"payload":{"text":"hello"},`), "2026-12-04T13:00:00Z", testCase.entryAt, 1)
			acceptanceWriteRunFile(t, setup.memoryStore, acceptanceTestRunID, "ledger.jsonl", ledgerLine+"\n")

			if _, err := setup.collect(acceptanceTestRunID); err != nil {
				t.Fatalf("expected no error, got %v", err)
			}

			labels := setup.savedLabels(t)
			if len(labels) != 2 || labels[0].Shown != testCase.expectedEntry || labels[1].Shown != testCase.expectedFail {
				t.Errorf("expected shown lines\n%q\n%q\ngot %+v", testCase.expectedEntry, testCase.expectedFail, labels)
			}
		})
	}
}

// acceptanceSavedOutputsOf runs a one-entry simulation with the given raw payload field and returns the saved labels.
func acceptanceSavedOutputsOf(t *testing.T, payloadField string) []verifymodels.AcceptanceLabel {
	t.Helper()
	setup := newAcceptanceSetup(t)
	outputs := acceptanceDefaultOutputs()
	outputs.Summary.Failures = nil
	acceptanceWriteRun(t, setup.memoryStore, acceptanceTestRunID, outputs)
	acceptanceWriteRunFile(t, setup.memoryStore, acceptanceTestRunID, "ledger.jsonl", acceptanceRawLedgerLine(0, payloadField)+"\n")
	if _, err := setup.collect(acceptanceTestRunID); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	return setup.savedLabels(t)
}

// T21 (R18, E17, E18, E-A26): secrets are redacted in shown text, saved output and reason; huge text is capped.
func TestCollectAcceptanceRedactsAndCapsShownAndSavedText(t *testing.T) {
	setup := newAcceptanceSetup(t)
	setup.prompter.answers = map[string]string{"acceptance.S01.reason": acceptanceTestSecret + " leaked"}
	secretPayload := `"payload":{"text":"token ` + acceptanceTestSecret + ` here"},`
	outputs := acceptanceDefaultOutputs()
	outputs.Summary.Failures = []verifymodels.SimulationFailure{{Fire: 7, FireRunID: "fire-7", Reason: "workflow_failed", Message: "boom " + acceptanceTestSecret}}
	acceptanceWriteRun(t, setup.memoryStore, acceptanceTestRunID, outputs)
	acceptanceWriteRunFile(t, setup.memoryStore, acceptanceTestRunID, "ledger.jsonl", acceptanceRawLedgerLine(0, secretPayload)+"\n")

	if _, err := setup.collect(acceptanceTestRunID); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	labels := setup.savedLabels(t)
	for _, label := range labels {
		for _, text := range []string{label.Shown, label.Output, label.Reason} {
			if strings.Contains(text, acceptanceTestSecret) {
				t.Errorf("secret left in %q", text)
			}
		}
	}
	if !strings.Contains(labels[0].Output, "[REDACTED]") || !strings.Contains(labels[0].Shown, "[REDACTED]") || labels[0].Reason != "[REDACTED] leaked" {
		t.Errorf("expected [REDACTED] in output, shown and reason, got %+v", labels[0])
	}
	for _, question := range setup.prompter.questions {
		if strings.Contains(question.Text, acceptanceTestSecret) {
			t.Errorf("secret shown to the user in %q", question.Text)
		}
	}

	hugeText := strings.Repeat("日", 1<<19)
	hugeLabels := acceptanceSavedOutputsOf(t, `"payload":{"text":"`+hugeText+`"},`)
	output := hugeLabels[0].Output
	if !utf8.ValidString(output) || !strings.HasSuffix(output, verify.TruncationSuffix) || len(strings.TrimSuffix(output, verify.TruncationSuffix)) > verify.MaximumStoredOutputBytes {
		t.Errorf("expected valid UTF-8 of at most %d bytes plus the suffix, got %d bytes", verify.MaximumStoredOutputBytes, len(output))
	}
	preview := hugeLabels[0].Shown[strings.Index(hugeLabels[0].Shown, "create_post: ")+len("create_post: "):]
	if !strings.HasSuffix(preview, verify.TruncationSuffix) || utf8.RuneCountInString(strings.TrimSuffix(preview, verify.TruncationSuffix)) != verify.MaximumPreviewRunes {
		t.Errorf("expected a preview of exactly %d runes plus the suffix", verify.MaximumPreviewRunes)
	}
}

// T49 (E-A21, E-A22): an empty or null payload does not break the text; a spaced payload is shown compact.
func TestCollectAcceptanceHandlesEmptyNullAndSpacedPayloads(t *testing.T) {
	testCases := []struct {
		name           string
		payloadField   string
		expectedOutput string
	}{
		{name: "payload missing", payloadField: ``, expectedOutput: ""},
		{name: "payload null", payloadField: `"payload":null,`, expectedOutput: "null"},
		{name: "payload with spaces", payloadField: `"payload":{ "text" :  "x" },`, expectedOutput: `{"text":"x"}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			labels := acceptanceSavedOutputsOf(t, testCase.payloadField)

			if labels[0].Output != testCase.expectedOutput {
				t.Errorf("expected output %q, got %q", testCase.expectedOutput, labels[0].Output)
			}
			if !strings.HasPrefix(labels[0].Shown, "Fri 2026-12-04 13:00 UTC · publish would call x.create_post:") {
				t.Errorf("unexpected shown line %q", labels[0].Shown)
			}
		})
	}
}

// T51 (E-A24): the 500-rune preview never cuts a multi-byte character or an emoji in half.
func TestCollectAcceptancePreviewStaysValidUTF8ForMultiByteText(t *testing.T) {
	for _, character := range []string{"é", "日", "😀"} {
		labels := acceptanceSavedOutputsOf(t, `"payload":{"text":"`+strings.Repeat(character, 700)+`"},`)

		shown := labels[0].Shown
		preview := shown[strings.Index(shown, "create_post: ")+len("create_post: "):]
		if !utf8.ValidString(shown) || !utf8.ValidString(labels[0].Output) {
			t.Errorf("%q: text is not valid UTF-8", character)
		}
		if utf8.RuneCountInString(strings.TrimSuffix(preview, verify.TruncationSuffix)) != verify.MaximumPreviewRunes {
			t.Errorf("%q: expected %d runes in the preview", character, verify.MaximumPreviewRunes)
		}
	}
}

// T52 (E-A25): redaction happens before cutting, so a secret across the cut point is fully gone.
func TestCollectAcceptanceRedactsBeforeTruncating(t *testing.T) {
	previewPayload := `{"text":"` + strings.Repeat("a", 480) + acceptanceTestSecret + strings.Repeat("b", 100) + `"}`
	storedPayload := `{"text":"` + strings.Repeat("a", verify.MaximumStoredOutputBytes-12) + acceptanceTestSecret + strings.Repeat("b", 100) + `"}`
	for name, payload := range map[string]string{"preview cut": previewPayload, "stored cut": storedPayload} {
		labels := acceptanceSavedOutputsOf(t, `"payload":`+payload+`,`)

		for _, text := range []string{labels[0].Shown, labels[0].Output} {
			for _, piece := range []string{"FAKE", "SECRET", "VALUE"} {
				if strings.Contains(text, piece) {
					t.Errorf("%s: part of the secret (%s) survived the cut", name, piece)
				}
			}
		}
	}
}

// T22 (R19, E28, E29, E-A39, E-A40): the simulate phase is started only when it is not running.
func TestCollectAcceptanceStartsTheSimulatePhaseOnlyWhenNotRunning(t *testing.T) {
	testCases := []struct {
		status         sharedmodels.PhaseStatus
		expectedStarts int
	}{
		{status: sharedmodels.PhaseStatusPending, expectedStarts: 1},
		{status: sharedmodels.PhaseStatusRunning, expectedStarts: 0},
		{status: sharedmodels.PhaseStatusBlocked, expectedStarts: 1},
		{status: sharedmodels.PhaseStatusPassed, expectedStarts: 1},
	}
	for _, testCase := range testCases {
		setup := newAcceptanceSetup(t)
		setup.phase.simulateStatus = testCase.status

		_, err := setup.collect(acceptanceTestRunID)

		starts := 0
		for _, call := range setup.phase.calls {
			if call == "StartPhase(simulate)" {
				starts++
			}
		}
		if err != nil || starts != testCase.expectedStarts {
			t.Errorf("status %s: expected %d starts and no error, got %d and %v", testCase.status, testCase.expectedStarts, starts, err)
		}
	}

	orderError := sharederrors.NewErrPhaseOutOfOrder("simulate", "verify", "pending")
	failingSetup := newAcceptanceSetup(t)
	failingSetup.phase.startError = orderError
	_, startErr := failingSetup.collect(acceptanceTestRunID)
	if !errors.Is(startErr, orderError) {
		t.Errorf("expected the phase error unchanged, got %v", startErr)
	}
	acceptanceExpectExitCode(t, startErr, sharederrors.ExitCodeGateNotPassed)
	if len(failingSetup.prompter.questions) != 0 || failingSetup.labelStore.appendCalls != 0 {
		t.Errorf("expected nothing asked or saved")
	}

	stateSetup := newAcceptanceSetup(t)
	stateSetup.phase.stateError = sharederrors.NewErrProjectNotFound("/tmp/x")
	_, stateErr := stateSetup.collect(acceptanceTestRunID)
	acceptanceExpectExitCode(t, stateErr, sharederrors.ExitCodeNotFound)
}

// T23 (R20, R21): the verdict, reason and decision questions have the §4.4 shape.
func TestCollectAcceptanceAsksVerdictReasonAndDecisionQuestions(t *testing.T) {
	allPassSetup := newAcceptanceSetup(t)
	if _, err := allPassSetup.collect(acceptanceTestRunID); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	questions := allPassSetup.prompter.questions
	if len(questions) != 7*2+1 {
		t.Fatalf("expected 15 questions, got %d", len(questions))
	}
	verdict, reason, decision := questions[0], questions[1], questions[14]
	if verdict.ID != "acceptance.S01.verdict" || verdict.Slot != verdict.ID || verdict.Kind != sharedmodels.QuestionKindSingleChoice || verdict.Default != "" || verdict.Recommended != "" {
		t.Errorf("unexpected verdict question %+v", verdict)
	}
	wantOptions := []sharedmodels.QuestionOption{
		{Value: "pass", Label: "Thumbs up", Description: "this is what I want"},
		{Value: "fail", Label: "Thumbs down", Description: "this is not what I want"},
	}
	if !reflect.DeepEqual(verdict.Options, wantOptions) || !strings.HasPrefix(verdict.Text, "S01 (1 of 7, representative): ") {
		t.Errorf("unexpected verdict options or text: %+v", verdict)
	}
	if verdict.Why != "Your rating becomes a labeled example that calibrates the judge." {
		t.Errorf("unexpected why %q", verdict.Why)
	}
	if reason.ID != "acceptance.S01.reason" || reason.Slot != reason.ID || reason.Kind != sharedmodels.QuestionKindFreeText || reason.Text != "Why? One sentence about S01." || reason.Default != "" {
		t.Errorf("unexpected reason question %+v", reason)
	}
	if !strings.Contains(questions[10].Text, "edge, failed_fire") {
		t.Errorf("expected the edge question to name its reason, got %q", questions[10].Text)
	}
	wantDecisionText := "Accept simulation " + acceptanceTestRunID + " (7 of 7 thumbs up) and allow deploy?"
	if decision.ID != "acceptance.decision" || decision.Slot != decision.ID || decision.Kind != sharedmodels.QuestionKindConfirm ||
		decision.Default != "no" || decision.Recommended != "yes" || decision.Text != wantDecisionText {
		t.Errorf("unexpected decision question %+v", decision)
	}

	oneFailSetup := newAcceptanceSetup(t)
	oneFailSetup.prompter.answers = map[string]string{"acceptance.S02.verdict": "fail"}
	if _, err := oneFailSetup.collect(acceptanceTestRunID); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	failedDecision := oneFailSetup.prompter.questions[14]
	if failedDecision.Recommended != "no" || failedDecision.Default != "no" {
		t.Errorf("expected recommended no after a thumbs down, got %+v", failedDecision)
	}
}

// T24 (R20, R22, E20, E21, E22): a prompt error or a cancelled context stops the run with nothing saved.
func TestCollectAcceptanceStopsWithoutSavingWhenCancelledOrPromptFails(t *testing.T) {
	closedError := sharederrors.NewErrPromptInputClosed("acceptance.S04.verdict")
	missingError := sharederrors.NewErrAnswerMissing("acceptance.S03.reason", "acceptance.S03.reason", "answers.json")
	for _, scriptedError := range []error{closedError, missingError} {
		setup := newAcceptanceSetup(t)
		setup.prompter.errors = map[string]error{"acceptance.S03.reason": scriptedError, "acceptance.S04.verdict": scriptedError}

		_, err := setup.collect(acceptanceTestRunID)

		if !errors.Is(err, scriptedError) {
			t.Errorf("expected the prompter error unchanged, got %v", err)
		}
		if setup.labelStore.appendCalls != 0 || len(setup.phase.gates) != 0 {
			t.Errorf("expected nothing saved")
		}
		for _, call := range setup.phase.calls {
			if strings.HasPrefix(call, "CompletePhase") || strings.HasPrefix(call, "BlockPhase") {
				t.Errorf("expected the phase to stay running, got %s", call)
			}
		}
	}

	cancelSetup := newAcceptanceSetup(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancelSetup.prompter.afterAsk = func(questionID string) {
		if questionID == "acceptance.S01.reason" {
			cancel()
		}
	}

	_, err := cancelSetup.service.CollectAcceptance(ctx, acceptanceTestRunID, cancelSetup.prompter)

	var cancelled *verifyerrors.ErrAcceptanceCancelled
	if !errors.As(err, &cancelled) {
		t.Errorf("expected ErrAcceptanceCancelled, got %v", err)
	}
	acceptanceExpectExitCode(t, err, sharederrors.ExitCodeCancelled)
	if len(cancelSetup.prompter.questions) != 2 || cancelSetup.labelStore.appendCalls != 0 || len(cancelSetup.phase.gates) != 0 {
		t.Errorf("expected two questions and nothing saved, got %d questions", len(cancelSetup.prompter.questions))
	}
}

// T63 (E-A42): cancelling after the last sample but before the decision question still stops with nothing saved.
func TestCollectAcceptanceCancelledBeforeTheDecisionSavesNothing(t *testing.T) {
	setup := newAcceptanceSetup(t)
	ctx, cancel := context.WithCancel(context.Background())
	setup.prompter.afterAsk = func(questionID string) {
		if questionID == "acceptance.S07.reason" {
			cancel()
		}
	}

	_, err := setup.service.CollectAcceptance(ctx, acceptanceTestRunID, setup.prompter)

	var cancelled *verifyerrors.ErrAcceptanceCancelled
	if !errors.As(err, &cancelled) {
		t.Fatalf("expected ErrAcceptanceCancelled, got %v", err)
	}
	for _, id := range acceptanceQuestionIDs(setup.prompter) {
		if id == "acceptance.decision" {
			t.Errorf("the decision must not be asked after cancel")
		}
	}
	if setup.labelStore.appendCalls != 0 || len(setup.phase.gates) != 0 {
		t.Errorf("expected nothing saved")
	}
}

// T25 (R23, E25, E-A31): one append with every label of the session, shaped like §4.2.
func TestCollectAcceptanceSavesEveryLabelOfTheSessionOnce(t *testing.T) {
	setup := newAcceptanceSetup(t)
	setup.prompter.answers = map[string]string{"acceptance.S06.verdict": "fail", "acceptance.S06.reason": "  needs work  "}

	result, err := setup.collect(acceptanceTestRunID)

	if err != nil || setup.labelStore.appendCalls != 1 {
		t.Fatalf("expected no error and one append, got %v and %d appends", err, setup.labelStore.appendCalls)
	}
	labels := setup.savedLabels(t)
	if len(labels) != 7 || result.Session != 1 {
		t.Fatalf("expected 7 labels in session 1, got %d and session %d", len(labels), result.Session)
	}
	expectedFailureLabel := verifymodels.AcceptanceLabel{
		SchemaVersion: 1, SimulationRunID: acceptanceTestRunID, Session: 1, Workflow: "x_posting", WorkflowVersion: "v0.1.0",
		SampleID: "S06", OutputID: "failure:fire-7", Kind: verifymodels.AcceptanceSampleKindEdge, EdgeReason: verifymodels.AcceptanceEdgeReasonFailedFire,
		FireRunID: "fire-7", At: acceptanceDate(2026, 12, 2, 13),
		Shown:   "Wed 2026-12-02 13:00 UTC · fire 7 would fail: retry_exhausted: gave up after 4 attempts",
		Verdict: "fail", Accepted: false, Reason: "needs work", LabeledAt: testutil.FixedTime, LabeledBy: "user",
	}
	if !reflect.DeepEqual(labels[5], expectedFailureLabel) {
		t.Errorf("expected\n%+v\ngot\n%+v", expectedFailureLabel, labels[5])
	}
	if labels[0].OutputID != "ledger:1" || labels[0].Kind != "representative" || !labels[0].Accepted || labels[0].Verdict != "pass" {
		t.Errorf("unexpected first label %+v", labels[0])
	}
}

// T60 (R23, E25, E-A36, E-A37): the new session is one more than the highest session of this run only; sessions of
// other runs, zero and negative sessions do not count.
func TestCollectAcceptanceNumbersTheSessionFromThisRunOnly(t *testing.T) {
	testCases := []struct {
		name            string
		existing        []verifymodels.AcceptanceLabel
		expectedSession int
	}{
		{name: "none", expectedSession: 1},
		{name: "session one of this run", existing: []verifymodels.AcceptanceLabel{{SimulationRunID: acceptanceTestRunID, Session: 1}}, expectedSession: 2},
		{name: "other run has a higher session", existing: []verifymodels.AcceptanceLabel{
			{SimulationRunID: acceptanceTestRunID, Session: 1}, {SimulationRunID: "run-20261129T000000-aaaaaa", Session: 9}}, expectedSession: 2},
		{name: "zero and negative sessions", existing: []verifymodels.AcceptanceLabel{
			{SimulationRunID: acceptanceTestRunID, Session: 0}, {SimulationRunID: acceptanceTestRunID, Session: -3}}, expectedSession: 1},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			setup := newAcceptanceSetup(t)
			previousText := ""
			if len(testCase.existing) > 0 {
				for index := range testCase.existing {
					testCase.existing[index].SchemaVersion = verifymodels.CurrentAcceptanceLabelSchemaVersion
				}
				if err := verifyrepositories.NewAcceptanceRepository(setup.memoryStore).AppendAcceptanceLabels(testCase.existing); err != nil {
					t.Fatalf("could not prepare labels: %v", err)
				}
				previousBytes, _ := setup.memoryStore.ReadFile(verifymodels.AcceptanceLabelsFile)
				previousText = string(previousBytes)
			}

			result, err := setup.collect(acceptanceTestRunID)

			if err != nil || result.Session != testCase.expectedSession {
				t.Errorf("expected session %d, got %+v and %v", testCase.expectedSession, result, err)
			}
			allBytes, _ := setup.memoryStore.ReadFile(verifymodels.AcceptanceLabelsFile)
			if !strings.HasPrefix(string(allBytes), previousText) {
				t.Errorf("old lines must stay untouched")
			}
		})
	}
}

// T53 (E-A27): a blank reason from a prompter that does not refuse it is invalid input; nothing is saved.
func TestCollectAcceptanceRefusesABlankReason(t *testing.T) {
	setup := newAcceptanceSetup(t)
	setup.prompter.answers = map[string]string{"acceptance.S02.reason": "   "}

	_, err := setup.collect(acceptanceTestRunID)

	acceptanceExpectInvalidInput(t, err, "reason")
	if setup.labelStore.appendCalls != 0 || len(setup.phase.gates) != 0 {
		t.Errorf("expected nothing saved")
	}
}

// T54 (E-A28, E-A29): an unknown verdict or decision value is invalid input; nothing is saved.
func TestCollectAcceptanceRefusesUnknownVerdictAndDecisionValues(t *testing.T) {
	testCases := []struct {
		questionID    string
		value         string
		expectedField string
	}{
		{questionID: "acceptance.S03.verdict", value: "maybe", expectedField: "verdict"},
		{questionID: "acceptance.S03.verdict", value: "PASS", expectedField: "verdict"},
		{questionID: "acceptance.decision", value: "maybe", expectedField: "decision"},
		{questionID: "acceptance.decision", value: "", expectedField: "decision"},
	}
	for _, testCase := range testCases {
		setup := newAcceptanceSetup(t)
		setup.prompter.answers = map[string]string{testCase.questionID: testCase.value}

		_, err := setup.collect(acceptanceTestRunID)

		acceptanceExpectInvalidInput(t, err, testCase.expectedField)
		if setup.labelStore.appendCalls != 0 || len(setup.phase.gates) != 0 {
			t.Errorf("%s=%q: expected nothing saved", testCase.questionID, testCase.value)
		}
	}
}

// T26 (R23, R26, E23): an append failure is typed, keeps the cause, is logged and records no gate.
func TestCollectAcceptanceReturnsSavingErrorWhenAppendFails(t *testing.T) {
	setup := newAcceptanceSetup(t)
	setup.labelStore.appendError = testutil.ErrDiskFull

	_, err := setup.collect(acceptanceTestRunID)

	var savingError *verifyerrors.ErrSavingAcceptanceLabels
	if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) {
		t.Errorf("expected ErrSavingAcceptanceLabels keeping the cause, got %v", err)
	}
	acceptanceExpectExitCode(t, err, sharederrors.ExitCodeInternalError)
	if len(setup.phase.gates) != 0 {
		t.Errorf("expected no gate")
	}
	if !strings.Contains(setup.logBuffer.String(), "level=ERROR") {
		t.Errorf("expected an error log line, got %q", setup.logBuffer.String())
	}
}

// T27 (R24, E26): decision yes records the approved gate, completes the phase and returns the counts.
func TestCollectAcceptanceApprovesTheGateAndCompletesTheSimulatePhase(t *testing.T) {
	setup := newAcceptanceSetup(t)
	setup.prompter.answers = map[string]string{"acceptance.S03.verdict": "fail", "acceptance.decision": "yes"}

	result, err := setup.collect(acceptanceTestRunID)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	wantCalls := []string{"CurrentState", "StartPhase(simulate)", "RecordGate", "CompletePhase(simulate)"}
	if !reflect.DeepEqual(setup.phase.calls, wantCalls) {
		t.Errorf("expected calls %v, got %v", wantCalls, setup.phase.calls)
	}
	wantGate := sharedmodels.GateRecord{
		Gate: sharedmodels.GateSimulationAccepted, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser,
		Note: "6 of 7 samples passed; run " + acceptanceTestRunID,
	}
	if len(setup.phase.gates) != 1 || setup.phase.gates[0].Gate != wantGate.Gate || setup.phase.gates[0].Decision != wantGate.Decision ||
		setup.phase.gates[0].DecidedBy != wantGate.DecidedBy || setup.phase.gates[0].Note != wantGate.Note {
		t.Errorf("expected gate %+v, got %+v", wantGate, setup.phase.gates)
	}
	wantResult := verifymodels.AcceptanceResult{
		SimulationRunID: acceptanceTestRunID, Session: 1, Decision: "approved", RepresentativeCount: 5, EdgeCount: 2,
		PassedCount: 6, FailedCount: 1, LabelsPath: verifymodels.AcceptanceLabelsFile,
	}
	if result != wantResult {
		t.Errorf("expected %+v, got %+v", wantResult, result)
	}
	if labels := setup.savedLabels(t); len(labels) != 7 || labels[2].Verdict != "fail" || labels[2].Reason == "" {
		t.Errorf("expected the thumbs-down label saved with its reason")
	}
}

// T28 (R25, E27): decision no records a rejected gate, blocks the phase and returns the result with exit 7.
func TestCollectAcceptanceRejectedReturnsResultAndSimulationRejected(t *testing.T) {
	setup := newAcceptanceSetup(t)
	setup.prompter.answers = map[string]string{"acceptance.decision": "no"}

	result, err := setup.collect(acceptanceTestRunID)

	var rejected *verifyerrors.ErrSimulationRejected
	if !errors.As(err, &rejected) || rejected.RunID != acceptanceTestRunID || rejected.PassedCount != 7 || rejected.TotalCount != 7 {
		t.Fatalf("expected ErrSimulationRejected (7 of 7), got %v", err)
	}
	acceptanceExpectExitCode(t, err, sharederrors.ExitCodeBlocked)
	if result.Decision != "rejected" || result.SimulationRunID != acceptanceTestRunID || result.Session != 1 || result.PassedCount != 7 {
		t.Errorf("expected the rejected result with counts, got %+v", result)
	}
	wantCalls := []string{"CurrentState", "StartPhase(simulate)", "RecordGate", "BlockPhase(simulate)"}
	if !reflect.DeepEqual(setup.phase.calls, wantCalls) {
		t.Errorf("expected calls %v, got %v", wantCalls, setup.phase.calls)
	}
	if len(setup.phase.gates) != 1 || setup.phase.gates[0].Decision != sharedmodels.GateDecisionRejected || setup.phase.gates[0].Note != "7 of 7 samples passed; run "+acceptanceTestRunID {
		t.Errorf("expected a rejected gate with the note, got %+v", setup.phase.gates)
	}
	wantReason := "user rejected simulation " + acceptanceTestRunID + ": 0 of 7 samples failed"
	if len(setup.phase.blockReasons) != 1 || setup.phase.blockReasons[0] != wantReason {
		t.Errorf("expected block reason %q, got %v", wantReason, setup.phase.blockReasons)
	}
}

// T29 (R24, E30): a gate error is returned unchanged, and the labels stay.
func TestCollectAcceptanceReturnsGateErrorsUnchangedAfterSaving(t *testing.T) {
	gateError := errors.New("gate store is broken")
	setup := newAcceptanceSetup(t)
	setup.phase.gateError = gateError

	_, err := setup.collect(acceptanceTestRunID)

	if !errors.Is(err, gateError) {
		t.Errorf("expected the gate error unchanged, got %v", err)
	}
	if len(setup.savedLabels(t)) != 7 {
		t.Errorf("expected the labels to stay saved")
	}
}

// T62 (E-A41): CompletePhase and BlockPhase errors are returned unchanged after the gate; the labels stay.
func TestCollectAcceptanceReturnsPhaseErrorsAfterTheGateWasRecorded(t *testing.T) {
	phaseError := errors.New("phase store is broken")

	completeSetup := newAcceptanceSetup(t)
	completeSetup.phase.completeError = phaseError
	_, completeErr := completeSetup.collect(acceptanceTestRunID)
	if !errors.Is(completeErr, phaseError) || len(completeSetup.phase.gates) != 1 || len(completeSetup.savedLabels(t)) != 7 {
		t.Errorf("complete: expected the error unchanged, one gate and 7 labels, got %v", completeErr)
	}

	blockSetup := newAcceptanceSetup(t)
	blockSetup.phase.blockError = phaseError
	blockSetup.prompter.answers = map[string]string{"acceptance.decision": "no"}
	_, blockErr := blockSetup.collect(acceptanceTestRunID)
	if !errors.Is(blockErr, phaseError) || len(blockSetup.phase.gates) != 1 || len(blockSetup.savedLabels(t)) != 7 {
		t.Errorf("block: expected the error unchanged, one gate and 7 labels, got %v", blockErr)
	}
}

// T30 (R26): logs carry the run id and counts but no payload, reason or secret.
func TestCollectAcceptanceLogsCountsButNoOutputText(t *testing.T) {
	setup := newAcceptanceSetup(t)
	setup.prompter.answers = map[string]string{"acceptance.S01.reason": "very private reason " + acceptanceTestSecret}
	acceptanceWriteRunFile(t, setup.memoryStore, acceptanceTestRunID, "ledger.jsonl",
		acceptanceRawLedgerLine(0, `"payload":{"text":"payload-text-marker `+acceptanceTestSecret+`"},`)+"\n")

	if _, err := setup.collect(acceptanceTestRunID); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	logText := setup.logBuffer.String()
	if !strings.Contains(logText, acceptanceTestRunID) || strings.Count(logText, "level=INFO") < 3 {
		t.Errorf("expected at least three info lines with the run id, got %q", logText)
	}
	for _, forbidden := range []string{"payload-text-marker", "very private reason", acceptanceTestSecret} {
		if strings.Contains(logText, forbidden) {
			t.Errorf("log must not contain %q: %q", forbidden, logText)
		}
	}
}

// TestAcceptanceErrorsHaveExitCodeCodeAndMessage checks the exit code, error code and text of all nine acceptance errors.
func TestAcceptanceErrorsHaveExitCodeCodeAndMessage(t *testing.T) {
	cause := errors.New("boom")
	cases := []struct {
		name         string
		err          error
		wantExitCode int
		wantCode     string
		wantMessage  string
	}{
		{"no run", verifyerrors.NewErrNoSimulationRun(), 3, "no_simulation_run",
			"no simulation run to accept: the latest verify report has no L3 simulation; run the verify first (run_verify), or rate a simulation run by its id (collect_acceptance with simulation_run_id)"},
		{"run not found", verifyerrors.NewErrSimulationRunNotFound("sim-1"), 3, "simulation_run_not_found",
			`simulation run "sim-1" not found (no sim/sim-1/summary.json)`},
		{"incomplete", verifyerrors.NewErrAcceptanceRunIncomplete("sim-1", "failed", "bad"), 6, "acceptance_run_incomplete",
			`simulation run "sim-1" did not complete (status "failed"): bad; run the simulation again (run_simulation)`},
		{"no samples", verifyerrors.NewErrNoAcceptanceSamples("sim-1"), 7, "no_acceptance_samples",
			`simulation run "sim-1" produced no outputs or failures to review`},
		{"loading", verifyerrors.NewErrLoadingAcceptanceInput("verify report", cause), 1, "loading_acceptance_input_failed",
			"could not read verify report: boom"},
		{"corrupt", verifyerrors.NewErrAcceptanceLabelsCorrupt("labels.jsonl", 2, cause), 1, "acceptance_labels_corrupt",
			"acceptance labels labels.jsonl are not valid (line 2): boom"},
		{"saving", verifyerrors.NewErrSavingAcceptanceLabels(cause), 1, "saving_acceptance_labels_failed",
			"could not save acceptance labels: boom"},
		{"rejected", verifyerrors.NewErrSimulationRejected("sim-1", 1, 4), 7, "simulation_rejected",
			`simulation run "sim-1" was not accepted (1 of 4 samples passed); fix the workflow (repair_spec, or run_build to build it again), then run the simulation again (run_simulation)`},
		{"cancelled", verifyerrors.NewErrAcceptanceCancelled(cause), 10, "acceptance_cancelled", ""},
	}
	for _, testCase := range cases {
		exitCoder, isExitCoder := testCase.err.(types.ExitCoder)
		errorCoder, isErrorCoder := testCase.err.(types.ErrorCoder)
		if !isExitCoder || !isErrorCoder {
			t.Fatalf("%s: error must have an exit code and an error code", testCase.name)
		}
		if exitCoder.ExitCode() != testCase.wantExitCode {
			t.Errorf("%s: exit code %d, want %d", testCase.name, exitCoder.ExitCode(), testCase.wantExitCode)
		}
		if errorCoder.ErrorCode() != testCase.wantCode {
			t.Errorf("%s: error code %q, want %q", testCase.name, errorCoder.ErrorCode(), testCase.wantCode)
		}
		if testCase.wantMessage != "" && testCase.err.Error() != testCase.wantMessage {
			t.Errorf("%s: message %q, want %q", testCase.name, testCase.err.Error(), testCase.wantMessage)
		}
		if testCase.wantMessage == "" && !strings.Contains(testCase.err.Error(), "boom") {
			t.Errorf("%s: message %q should mention the cause", testCase.name, testCase.err.Error())
		}
	}
}

// The trial run: an n8n run is proved in the pinned container and writes no sim/<run>/summary.json, so
// collect_acceptance failed with "simulation run not found" and the simulate phase could never pass. The person now
// accepts the proof in one question and the simulation_accepted gate is recorded as for any run.
func TestCollectAcceptanceAcceptsAnN8nRunFromItsProofSheet(t *testing.T) {
	const n8nRunID = "run-20261219T123919-9af722"
	setup := newAcceptanceSetup(t)
	target := &sharedmodels.ProductTarget{Framework: "n8n"}
	proof := &verifymodels.ProofSheet{Rows: []verifymodels.ProofRow{
		{ID: "full_run", Status: verifymodels.ProofStatusPassed},
		{ID: "source_fails", Status: verifymodels.ProofStatusPassed},
		{ID: "real_email", Status: verifymodels.ProofStatusNotDone},
	}}
	run := &verifymodels.SimulationRun{SchemaVersion: verifymodels.CurrentSimulationSchemaVersion, RunID: n8nRunID, Target: target,
		Layer: verifymodels.LayerResult{Simulation: &verifymodels.SimulationResult{RunID: n8nRunID, Target: target, Proof: proof}}}
	if err := simulaterepositories.NewSimulationRepository(setup.memoryStore, setup.memoryStore).SaveRun(run); err != nil {
		t.Fatalf("could not save the n8n run: %v", err)
	}

	result, err := setup.collect(n8nRunID)

	if err != nil || result.Decision != verifymodels.AcceptanceDecisionApproved {
		t.Fatalf("result = %+v, err = %v; want the proof accepted", result, err)
	}
	if len(setup.prompter.questions) != 1 || !strings.Contains(setup.prompter.questions[0].Text, "2 of 2 proof checks passed") {
		t.Errorf("questions = %+v, want one question naming the proof", setup.prompter.questions)
	}
	if len(setup.phase.gates) != 1 || setup.phase.gates[0].Gate != sharedmodels.GateSimulationAccepted {
		t.Errorf("gates = %+v, want the simulation_accepted gate", setup.phase.gates)
	}

	otherSetup := newAcceptanceSetup(t)
	if _, err := otherSetup.collect("run-20261219T123919-aaaaaa"); err == nil {
		t.Errorf("a missing run that is not an n8n proof run must still be refused")
	}
}
