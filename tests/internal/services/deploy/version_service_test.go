package deploy_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	deploy "harness_cli/internal/services/deploy"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/testutil"
)

// ---------------------------------------------------------------------------------------------
// RecordVersion
// ---------------------------------------------------------------------------------------------

// T11 (R04, R07, R12, D01, D20; finder E06, E14, E24): the first version is v1.0.0 with byte-equal copies, a meta
// with sorted file hashes, the D20 content hash and the clock time, and meta.json is the last file written.
func TestRecordFirstVersionStoresV100WithMetaLast(t *testing.T) {
	harness := newVersionTestHarness(t)
	specBytes := harness.readForgeFile(t, "spec.yaml")
	reportBytes := harness.readForgeFile(t, versionTestReportPath)

	meta, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if meta.SchemaVersion != 1 || meta.Version != "v1.0.0" || meta.ParentVersion != "" || meta.Bump != deploymodels.WorkflowVersionBumpInitial {
		t.Errorf("unexpected meta header %+v", meta)
	}
	if meta.Trigger != (deploymodels.VersionTrigger{Kind: deploymodels.VersionTriggerInitial, Detail: "voice score drifting"}) {
		t.Errorf("expected the trigger stored as given, got %+v", meta.Trigger)
	}
	if meta.SpecHash != harness.specHash || meta.Verdict != verifymodels.VerdictPass || !meta.CreatedAt.Equal(testutil.FixedTime) {
		t.Errorf("expected spec hash %s, verdict pass and the fixed time, got %+v", harness.specHash, meta)
	}
	if meta.LockHash != versionTestSHA256(versionTestLockContent) {
		t.Errorf("expected the lock hash of forge.lock, got %q", meta.LockHash)
	}
	sourceBytes := map[string][]byte{
		"forge.lock": versionTestLockContent, "prompts/draft.md": versionTestPromptContent, "report.json": reportBytes, "spec.yaml": specBytes,
	}
	if !reflect.DeepEqual(versionTestFilePaths(meta.Files), []string{"forge.lock", "prompts/draft.md", "report.json", "spec.yaml"}) {
		t.Fatalf("expected the four copies sorted by path, got %v", versionTestFilePaths(meta.Files))
	}
	contentLines := ""
	for _, file := range meta.Files {
		storedBytes := harness.readForgeFile(t, "versions/v1.0.0/"+file.Path)
		if !bytes.Equal(storedBytes, sourceBytes[file.Path]) {
			t.Errorf("%s: expected a byte-for-byte copy", file.Path)
		}
		if file.SHA256 != versionTestSHA256(sourceBytes[file.Path]) {
			t.Errorf("%s: expected sha256 %s, got %s", file.Path, versionTestSHA256(sourceBytes[file.Path]), file.SHA256)
		}
		contentLines += file.SHA256 + "  " + file.Path + "\n"
	}
	if meta.ContentHash != versionTestSHA256([]byte(contentLines)) {
		t.Errorf("expected the D20 content hash, got %q", meta.ContentHash)
	}
	if !reflect.DeepEqual(harness.indexedVersions(t), []string{"v1.0.0"}) {
		t.Errorf("expected index [v1.0.0], got %v", harness.indexedVersions(t))
	}
	writtenPaths := harness.forgeStore.writtenPaths
	if len(writtenPaths) == 0 || writtenPaths[len(writtenPaths)-1] != "versions/v1.0.0/meta.json" {
		t.Fatalf("expected meta.json written last, got %v", writtenPaths)
	}
	if len(writtenPaths) < 2 || writtenPaths[len(writtenPaths)-2] != "versions/index.json" {
		t.Errorf("expected index.json written just before meta.json, got %v", writtenPaths)
	}
	var storedMeta deploymodels.WorkflowVersionMeta
	if err := json.Unmarshal(harness.readForgeFile(t, "versions/v1.0.0/meta.json"), &storedMeta); err != nil || !reflect.DeepEqual(&storedMeta, meta) {
		t.Errorf("expected meta.json to hold the returned meta, got %+v (%v)", storedMeta, err)
	}
	if harness.forgeFileExists("versions/live.json") || len(harness.projectStore.writtenPaths) != 0 {
		t.Errorf("expected no live.json and no project write, got project writes %v", harness.projectStore.writtenPaths)
	}
}

// T12 (R04, R05; E01, E02; finder E22): a bump or trigger that does not fit the store is ErrInvalidInput and
// nothing under versions/ is written.
func TestRecordVersionRejectsBumpAndTriggerThatDoNotFitTheStore(t *testing.T) {
	testCases := []struct {
		name             string
		seedFirstVersion bool
		bump             string
		triggerKind      string
		wantField        string
	}{
		{name: "E01 empty store with minor", bump: deploymodels.WorkflowVersionBumpMinor, triggerKind: deploymodels.VersionTriggerInitial, wantField: "bump"},
		{name: "empty store with empty bump", bump: "", triggerKind: deploymodels.VersionTriggerInitial, wantField: "bump"},
		{name: "empty store with user trigger", bump: deploymodels.WorkflowVersionBumpInitial, triggerKind: deploymodels.VersionTriggerUserRequest, wantField: "trigger"},
		{name: "E02 initial bump on a non-empty store", seedFirstVersion: true, bump: deploymodels.WorkflowVersionBumpInitial, triggerKind: deploymodels.VersionTriggerUserRequest, wantField: "bump"},
		{name: "initial trigger on a non-empty store", seedFirstVersion: true, bump: deploymodels.WorkflowVersionBumpMinor, triggerKind: deploymodels.VersionTriggerInitial, wantField: "trigger"},
		{name: "unknown bump", seedFirstVersion: true, bump: "huge", triggerKind: deploymodels.VersionTriggerUserRequest, wantField: "bump"},
		{name: "none bump", seedFirstVersion: true, bump: "none", triggerKind: deploymodels.VersionTriggerUserRequest, wantField: "bump"},
		{name: "unknown trigger", seedFirstVersion: true, bump: deploymodels.WorkflowVersionBumpPatch, triggerKind: "cron", wantField: "trigger"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newVersionTestHarness(t)
			if testCase.seedFirstVersion {
				harness.recordVersion(t, deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial)
				harness.resetRecording()
			}

			_, err := harness.service.RecordVersion(versionTestRecordRequest(testCase.bump, testCase.triggerKind))

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) || invalidInputError.Field != testCase.wantField {
				t.Fatalf("expected ErrInvalidInput field %s, got %v", testCase.wantField, err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit code 2, got %d", sharederrors.ExitCodeFor(err))
			}
			versionTestRequireNoVersionWrites(t, harness)
		})
	}
}

// T13 (R05, D02; E03; finder E59): the next number comes from the highest indexed number, compared as numbers,
// even when that version is incomplete.
func TestRecordVersionNumbersFromHighestIndexedVersion(t *testing.T) {
	t.Run("E03 incomplete v1.9.4 plus minor", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		for _, version := range []string{"v1.0.0", "v1.1.0", "v1.2.0", "v1.9.0", "v1.9.4"} {
			harness.appendIndexEntry(t, version)
		}

		meta, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpMinor, deploymodels.VersionTriggerUserRequest))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if meta.Version != "v1.10.0" || !harness.forgeFileExists("versions/v1.10.0/meta.json") {
			t.Errorf("expected v1.10.0 with its meta.json, got %q", meta.Version)
		}
		wantIndex := []string{"v1.0.0", "v1.1.0", "v1.2.0", "v1.9.0", "v1.9.4", "v1.10.0"}
		if !reflect.DeepEqual(harness.indexedVersions(t), wantIndex) {
			t.Errorf("expected index %v, got %v", wantIndex, harness.indexedVersions(t))
		}
	})

	t.Run("numeric not string order", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.appendIndexEntry(t, "v1.10.0")
		harness.appendIndexEntry(t, "v1.9.4")

		meta, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpPatch, deploymodels.VersionTriggerResearchExpiry))

		if err != nil || meta.Version != "v1.10.1" {
			t.Fatalf("expected v1.10.1, got %+v (%v)", meta, err)
		}
	})
}

// T14 (R06; E04, E05; finder E06, E07, E08): bad paths and trigger text are refused before anything is read.
func TestRecordVersionRejectsBadPathsAndTriggerText(t *testing.T) {
	testCases := []struct {
		name       string
		specPath   string
		reportPath string
		detail     string
		wantField  string
	}{
		{name: "E04 detail of 501 characters", detail: strings.Repeat("a", 501), wantField: "trigger.detail"},
		{name: "detail of 501 emoji", detail: strings.Repeat("😀", 501), wantField: "trigger.detail"},
		{name: "E04 detail with a newline", detail: "line one\nline two", wantField: "trigger.detail"},
		{name: "E04 detail with escape", detail: "red \x1b[31m text", wantField: "trigger.detail"},
		{name: "detail with DEL", detail: "a\x7fb", wantField: "trigger.detail"},
		{name: "detail with C1 next line", detail: "a\u0085b", wantField: "trigger.detail"},
		{name: "E05 report path with ..", reportPath: "../reports/x.json", wantField: "report_path"},
		{name: "E05 absolute report path", reportPath: "/tmp/x.json", wantField: "report_path"},
		{name: "blank report path", reportPath: "", wantField: "report_path"},
		{name: "whitespace report path", reportPath: "   ", wantField: "report_path"},
		{name: "upper-case JSON suffix", reportPath: "reports/x.JSON", wantField: "report_path"},
		{name: "report path ending in a slash", reportPath: "reports/x.json/", wantField: "report_path"},
		{name: "report path with a backslash", reportPath: "reports\\..\\x.json", wantField: "report_path"},
		{name: "report path with NUL", reportPath: "reports/x\x00.json", wantField: "report_path"},
		{name: "spec path spec.txt", specPath: "spec.txt", wantField: "spec_path"},
		{name: "whitespace spec path", specPath: "   ", wantField: "spec_path"},
		{name: "upper-case YAML suffix", specPath: "spec.YAML", wantField: "spec_path"},
		{name: "spec path with ..", specPath: "../spec.yaml", wantField: "spec_path"},
		{name: "absolute spec path", specPath: "/etc/spec.yaml", wantField: "spec_path"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newVersionTestHarness(t)
			request := versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial)
			request.SpecPath = testCase.specPath
			if testCase.wantField == "report_path" {
				request.ReportPath = testCase.reportPath
			}
			if testCase.wantField == "trigger.detail" {
				request.Trigger.Detail = testCase.detail
			}

			_, err := harness.service.RecordVersion(request)

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) || invalidInputError.Field != testCase.wantField {
				t.Fatalf("expected ErrInvalidInput field %s, got %v", testCase.wantField, err)
			}
			if harness.forgeStore.readCount != 0 || harness.projectStore.readCount != 0 {
				t.Errorf("expected nothing read, got %d forge and %d project reads", harness.forgeStore.readCount, harness.projectStore.readCount)
			}
			if len(harness.forgeStore.writtenPaths) != 0 {
				t.Errorf("expected nothing written, got %v", harness.forgeStore.writtenPaths)
			}
		})
	}
}

// T15 (R08; E06; finder E13): a missing source is ErrVersionSourceNotFound naming the path; a source that cannot be
// read (including a prompts path that is a file) is ErrLoadingVersionSource keeping the cause; nothing is written.
func TestRecordVersionReportsMissingOrUnreadableSources(t *testing.T) {
	t.Run("E06 no spec", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.deleteForgeFile(t, "spec.yaml")

		_, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial))

		var notFoundError *deployerrors.ErrVersionSourceNotFound
		if !errors.As(err, &notFoundError) || notFoundError.Path != "spec.yaml" {
			t.Fatalf("expected ErrVersionSourceNotFound for spec.yaml, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeNotFound {
			t.Errorf("expected exit code 3, got %d", sharederrors.ExitCodeFor(err))
		}
		versionTestRequireNoVersionWrites(t, harness)
	})

	t.Run("no report", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.deleteForgeFile(t, versionTestReportPath)

		_, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial))

		var notFoundError *deployerrors.ErrVersionSourceNotFound
		if !errors.As(err, &notFoundError) || notFoundError.Path != versionTestReportPath {
			t.Fatalf("expected ErrVersionSourceNotFound for the report, got %v", err)
		}
		versionTestRequireNoVersionWrites(t, harness)
	})

	unreadableCases := []struct {
		name    string
		arrange func(t *testing.T, harness *versionTestHarness)
	}{
		{name: "lock unreadable", arrange: func(t *testing.T, harness *versionTestHarness) {
			t.Helper()
			harness.projectStore.failingReadPath = "forge.lock"
		}},
		{name: "spec unreadable", arrange: func(t *testing.T, harness *versionTestHarness) {
			t.Helper()
			harness.forgeStore.failingReadPath = "spec.yaml"
		}},
		{name: "prompt unreadable", arrange: func(t *testing.T, harness *versionTestHarness) {
			t.Helper()

			harness.projectStore.failingReadPath = "prompts/draft.md"
		}},
		{name: "prompts is a file", arrange: func(t *testing.T, harness *versionTestHarness) {
			t.Helper()

			harness.deleteProjectFile(t, "prompts/draft.md")
			harness.writeProjectFile(t, "prompts", []byte("not a folder"))
		}},
	}
	for _, testCase := range unreadableCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newVersionTestHarness(t)
			testCase.arrange(t, harness)

			_, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial))

			var loadingError *deployerrors.ErrLoadingVersionSource
			if !errors.As(err, &loadingError) {
				t.Fatalf("expected ErrLoadingVersionSource, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || errors.Unwrap(loadingError) == nil {
				t.Errorf("expected exit code 1 with the cause kept, got %d (%v)", sharederrors.ExitCodeFor(err), err)
			}
			if !strings.Contains(harness.logBuffer.String(), `"level":"ERROR"`) {
				t.Errorf("expected an error-level log line, got %s", harness.logBuffer.String())
			}
			versionTestRequireNoVersionWrites(t, harness)
		})
	}
}

// T16 (R09, D07, D08; E07, E08; finder E17): a stored report that did not pass or cannot be read is refused after
// the copies; index and meta are not written, and a retry reuses the number.
func TestRecordVersionRefusesReportThatDidNotPass(t *testing.T) {
	for _, verdict := range []string{verifymodels.VerdictFail, verifymodels.VerdictBlocked, verifymodels.VerdictError} {
		t.Run("verdict "+verdict, func(t *testing.T) {
			harness := newVersionTestHarness(t)
			harness.writeForgeFile(t, versionTestReportPath, versionTestReportBytes(t, harness.specHash, verdict, "0.92"))

			_, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial))

			var notVerifiedError *deployerrors.ErrVersionNotVerified
			if !errors.As(err, &notVerifiedError) || notVerifiedError.Verdict != verdict {
				t.Fatalf("expected ErrVersionNotVerified %s, got %v", verdict, err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeGateNotPassed {
				t.Errorf("expected exit code 5, got %d", sharederrors.ExitCodeFor(err))
			}
			if harness.forgeFileExists("versions/index.json") || harness.forgeFileExists("versions/v1.0.0/meta.json") {
				t.Error("expected no index.json and no meta.json")
			}
		})
	}

	invalidReports := []struct {
		name string
		data []byte
	}{
		{name: "E07 not JSON", data: []byte("not json {")},
		{name: "unknown schema version", data: []byte(`{"schema_version": 9, "verdict": "pass", "layers": {}}`)},
		{name: "created_at is not a time", data: []byte(`{"schema_version": 1, "created_at": "yesterday", "verdict": "pass", "layers": {}}`)},
		{name: "created_at is a number", data: []byte(`{"schema_version": 1, "created_at": 5, "verdict": "pass", "layers": {}}`)},
	}
	for _, testCase := range invalidReports {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newVersionTestHarness(t)
			harness.writeForgeFile(t, versionTestReportPath, testCase.data)

			_, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial))

			var invalidSourceError *deployerrors.ErrVersionSourceInvalid
			if !errors.As(err, &invalidSourceError) {
				t.Fatalf("expected ErrVersionSourceInvalid, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit code 2, got %d", sharederrors.ExitCodeFor(err))
			}
			if !harness.forgeFileExists("versions/v1.0.0/report.json") {
				t.Error("expected the copies to be written before the check (E07)")
			}
			if strings.Contains(harness.logBuffer.String(), "reading the version store failed") {
				t.Error("expected a bad report not to be logged as a storage failure")
			}
			if harness.forgeFileExists("versions/index.json") || harness.forgeFileExists("versions/v1.0.0/meta.json") {
				t.Error("expected no index.json and no meta.json")
			}
		})
	}

	t.Run("a retry reuses the number", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.writeForgeFile(t, versionTestReportPath, []byte("not json {"))
		_, _ = harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial))
		harness.writeForgeFile(t, versionTestReportPath, versionTestReportBytes(t, harness.specHash, verifymodels.VerdictPass, "0.92"))

		meta, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial))

		if err != nil || meta.Version != "v1.0.0" {
			t.Fatalf("expected the retry to record v1.0.0, got %+v (%v)", meta, err)
		}
	})
}

// T17 (R10, D07; E09; finder E19): a report for another spec is ErrVersionReportMismatch with both 12-hex prefixes;
// a short or differently cased hash is a mismatch too, never a crash.
func TestRecordVersionRefusesReportForAnotherSpec(t *testing.T) {
	t.Run("E09 report of an older spec", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		otherHash := versionTestSpecHash(t, "x_posting_v2_linkedin.yaml")
		harness.writeForgeFile(t, versionTestReportPath, versionTestReportBytes(t, otherHash, verifymodels.VerdictPass, "0.92"))

		_, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial))

		var mismatchError *deployerrors.ErrVersionReportMismatch
		if !errors.As(err, &mismatchError) {
			t.Fatalf("expected ErrVersionReportMismatch, got %v", err)
		}
		if mismatchError.SpecHash != harness.specHash || mismatchError.ReportSpecHash != otherHash {
			t.Errorf("expected both hashes kept, got %+v", mismatchError)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeGateNotPassed {
			t.Errorf("expected exit code 5, got %d", sharederrors.ExitCodeFor(err))
		}
		if !strings.Contains(err.Error(), otherHash[:12]) || !strings.Contains(err.Error(), harness.specHash[:12]) || strings.Contains(err.Error(), otherHash[:13]) {
			t.Errorf("expected both 12-hex prefixes in the message, got %q", err.Error())
		}
		if harness.forgeFileExists("versions/index.json") || harness.forgeFileExists("versions/v1.0.0/meta.json") {
			t.Error("expected no index.json and no meta.json")
		}
	})

	oddHashes := []struct {
		name       string
		reportHash func(specHash string) string
	}{
		{name: "empty hash", reportHash: func(string) string { return "" }},
		{name: "short hash", reportHash: func(string) string { return "abc" }},
		{name: "upper-case hash", reportHash: strings.ToUpper},
	}
	for _, testCase := range oddHashes {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newVersionTestHarness(t)
			harness.writeForgeFile(t, versionTestReportPath, versionTestReportBytes(t, testCase.reportHash(harness.specHash), verifymodels.VerdictPass, "0.92"))

			_, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial))

			var mismatchError *deployerrors.ErrVersionReportMismatch
			if !errors.As(err, &mismatchError) {
				t.Fatalf("expected ErrVersionReportMismatch, got %v", err)
			}
			if err.Error() == "" {
				t.Error("expected a message")
			}
		})
	}
}

// T18 (R11, D16; finder E31): with a live version the S52 differ gets the parent's stored spec and the new spec, and
// diff.json is saved and listed; with nothing live there is no parent and no diff.
func TestRecordVersionSavesDiffFromLiveParent(t *testing.T) {
	t.Run("live parent", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.seedPromotedVersions(t, 1)
		harness.useSpec(t, "x_posting_v2_linkedin.yaml", verifymodels.VerdictPass, "0.92")

		meta, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpMinor, deploymodels.VersionTriggerUserRequest))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if meta.Version != "v1.1.0" || meta.ParentVersion != "v1.0.0" {
			t.Errorf("expected v1.1.0 with parent v1.0.0, got %s parent %q", meta.Version, meta.ParentVersion)
		}
		if len(harness.differ.oldSpecs) != 1 {
			t.Fatalf("expected one diff, got %d", len(harness.differ.oldSpecs))
		}
		if !reflect.DeepEqual(harness.differ.oldSpecs[0], versionTestLoadSpec(t, "x_posting_valid.yaml")) {
			t.Error("expected the parent's stored spec as the old spec")
		}
		if !reflect.DeepEqual(harness.differ.newSpecs[0], versionTestLoadSpec(t, "x_posting_v2_linkedin.yaml")) {
			t.Error("expected the new stored spec as the new spec")
		}
		storedDiff := harness.readForgeFile(t, "versions/v1.1.0/diff.json")
		if !bytes.Equal(storedDiff, versionTestJSON(t, harness.differ.diff)) {
			t.Errorf("expected diff.json as two-space indented JSON of the diff, got %s", storedDiff)
		}
		if !reflect.DeepEqual(versionTestFilePaths(meta.Files), []string{"diff.json", "forge.lock", "prompts/draft.md", "report.json", "spec.yaml"}) {
			t.Errorf("expected diff.json listed in meta, got %v", versionTestFilePaths(meta.Files))
		}
	})

	t.Run("E31 empty diff is still written", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.differ.diff = designmodels.SpecDiff{}
		harness.seedPromotedVersions(t, 1)

		meta, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpPatch, deploymodels.VersionTriggerUserRequest))

		if err != nil || !harness.forgeFileExists("versions/v1.0.1/diff.json") {
			t.Fatalf("expected diff.json for v1.0.1, got %v", err)
		}
		if versionTestFilePaths(meta.Files)[0] != "diff.json" {
			t.Errorf("expected diff.json listed, got %v", versionTestFilePaths(meta.Files))
		}
	})

	t.Run("nothing live", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.recordVersion(t, deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial)

		meta, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpMinor, deploymodels.VersionTriggerUserRequest))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if meta.ParentVersion != "" || len(harness.differ.oldSpecs) != 0 || harness.forgeFileExists("versions/v1.1.0/diff.json") {
			t.Errorf("expected no parent and no diff, got parent %q and %d diffs", meta.ParentVersion, len(harness.differ.oldSpecs))
		}
	})
}

// T19 (R13, D01; finder E66): when meta.json of the allocated number already exists, nothing is written.
func TestRecordVersionNeverRewritesACompleteVersion(t *testing.T) {
	harness := newVersionTestHarness(t)
	harness.recordVersion(t, deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial)
	harness.writeForgeFile(t, "versions/index.json", []byte(`{"schema_version": 1, "versions": []}`))
	harness.useSpec(t, "x_posting_v2_linkedin.yaml", verifymodels.VerdictPass, "0.92")
	watchedPaths := []string{"versions/index.json", "versions/v1.0.0/spec.yaml", "versions/v1.0.0/report.json", "versions/v1.0.0/forge.lock", "versions/v1.0.0/prompts/draft.md", "versions/v1.0.0/meta.json"}
	bytesBefore := map[string][]byte{}
	for _, watchedPath := range watchedPaths {
		bytesBefore[watchedPath] = harness.readForgeFile(t, watchedPath)
	}
	harness.resetRecording()

	_, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial))

	var alreadyExistsError *deployerrors.ErrVersionAlreadyExists
	if !errors.As(err, &alreadyExistsError) || alreadyExistsError.Version != "v1.0.0" {
		t.Fatalf("expected ErrVersionAlreadyExists for v1.0.0, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeConflict {
		t.Errorf("expected exit code 4, got %d", sharederrors.ExitCodeFor(err))
	}
	if len(harness.forgeStore.writtenPaths) != 0 {
		t.Errorf("expected no write, got %v", harness.forgeStore.writtenPaths)
	}
	for _, watchedPath := range watchedPaths {
		if !bytes.Equal(harness.readForgeFile(t, watchedPath), bytesBefore[watchedPath]) {
			t.Errorf("%s changed", watchedPath)
		}
	}
}

// T20 (R14, D02; E12; finder E23): a failed write is ErrSavingVersion keeping the cause; after a meta.json failure the
// version is indexed and incomplete; a failure on a copy, diff.json or index.json leaves no index entry.
func TestRecordVersionWriteFailureLeavesIncompleteVersion(t *testing.T) {
	t.Run("E12 meta.json fails", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.forgeStore.failingWritePath = "versions/v1.0.0/meta.json"

		_, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial))

		var savingError *deployerrors.ErrSavingVersion
		if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) {
			t.Fatalf("expected ErrSavingVersion keeping the disk error, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
			t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
		}
		if !strings.Contains(harness.logBuffer.String(), `"level":"ERROR"`) {
			t.Error("expected an error-level log line")
		}
		if !reflect.DeepEqual(harness.indexedVersions(t), []string{"v1.0.0"}) {
			t.Errorf("expected v1.0.0 in the index, got %v", harness.indexedVersions(t))
		}
		history, err := harness.service.History()
		if err != nil || len(history.Entries) != 1 || history.Entries[0].Status != deploymodels.VersionStatusIncomplete {
			t.Errorf("expected History to show v1.0.0 incomplete, got %+v (%v)", history, err)
		}
		_, err = harness.service.Promote(deploy.PromoteRequest{Version: "v1.0.0", Evidence: promotionGoodEvidence()})
		versionTestRequireCode(t, err, "version_incomplete", sharederrors.ExitCodeNotFound)
	})

	failingPaths := []struct {
		name              string
		seedLiveVersion   bool
		failingWritePath  string
		wantIndexVersions []string
	}{
		{name: "a copy fails", failingWritePath: "versions/v1.0.0/spec.yaml", wantIndexVersions: []string{}},
		{name: "index.json fails", failingWritePath: "versions/index.json", wantIndexVersions: []string{}},
		{name: "diff.json fails", seedLiveVersion: true, failingWritePath: "versions/v1.1.0/diff.json", wantIndexVersions: []string{"v1.0.0"}},
	}
	for _, testCase := range failingPaths {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newVersionTestHarness(t)
			request := versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial)
			newVersion := "v1.0.0"
			if testCase.seedLiveVersion {
				harness.seedPromotedVersions(t, 1)
				request = versionTestRecordRequest(deploymodels.WorkflowVersionBumpMinor, deploymodels.VersionTriggerUserRequest)
				newVersion = "v1.1.0"
			}
			harness.forgeStore.failingWritePath = testCase.failingWritePath

			_, err := harness.service.RecordVersion(request)

			var savingError *deployerrors.ErrSavingVersion
			if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) {
				t.Fatalf("expected ErrSavingVersion keeping the disk error, got %v", err)
			}
			if !reflect.DeepEqual(harness.indexedVersions(t), testCase.wantIndexVersions) {
				t.Errorf("expected index %v, got %v", testCase.wantIndexVersions, harness.indexedVersions(t))
			}
			if harness.forgeFileExists("versions/" + newVersion + "/meta.json") {
				t.Error("expected no meta.json")
			}
		})
	}
}

// T21 (R15; E13, E14; finder E26, E54): a damaged index, live pointer or meta is ErrVersionStoreCorrupt naming the
// file for every method that reads it; a storage read failure is ErrLoadingVersionStore; nothing is written.
func TestVersionServiceRejectsDamagedStoreFiles(t *testing.T) {
	allMethods := []string{"record", "promote", "history", "rollback"}
	testCases := []struct {
		name            string
		damagedPath     string
		damagedContent  string
		failingReadPath string
		methods         []string
		wantCode        string
		wantPath        string
		wantReason      string
	}{
		{name: "E13 index is {", damagedPath: "versions/index.json", damagedContent: "{", methods: allMethods, wantCode: "version_store_corrupt", wantPath: "versions/index.json"},
		{name: "index is empty", damagedPath: "versions/index.json", damagedContent: "", methods: allMethods, wantCode: "version_store_corrupt", wantPath: "versions/index.json"},
		{name: "index schema 2", damagedPath: "versions/index.json", damagedContent: `{"schema_version": 2, "versions": []}`, methods: allMethods,
			wantCode: "version_store_corrupt", wantPath: "versions/index.json", wantReason: "schema_version 2 is not supported (want 1)"},
		{name: "E14 live schema 2", damagedPath: "versions/live.json", damagedContent: `{"schema_version": 2, "live_version": "v1.1.0", "changes": []}`, methods: allMethods,
			wantCode: "version_store_corrupt", wantPath: "versions/live.json", wantReason: "schema_version 2 is not supported (want 1)"},
		{name: "live is {", damagedPath: "versions/live.json", damagedContent: "{", methods: allMethods, wantCode: "version_store_corrupt", wantPath: "versions/live.json"},
		{name: "meta is {", damagedPath: "versions/v1.0.0/meta.json", damagedContent: "{", methods: []string{"history", "rollback"},
			wantCode: "version_store_corrupt", wantPath: "versions/v1.0.0/meta.json"},
		{name: "meta schema 2", damagedPath: "versions/v1.0.0/meta.json", damagedContent: `{"schema_version": 2, "version": "v1.0.0"}`, methods: []string{"history", "rollback"},
			wantCode: "version_store_corrupt", wantPath: "versions/v1.0.0/meta.json", wantReason: "schema_version 2 is not supported (want 1)"},
		{name: "meta names another version", damagedPath: "versions/v1.0.0/meta.json", damagedContent: `{"schema_version": 1, "version": "v9.9.9"}`, methods: []string{"history", "rollback"},
			wantCode: "version_store_corrupt", wantPath: "versions/v1.0.0/meta.json", wantReason: `it names version "v9.9.9"`},
		{name: "index unreadable", failingReadPath: "versions/index.json", methods: allMethods, wantCode: "version_store_load_failed"},
		{name: "live unreadable", failingReadPath: "versions/live.json", methods: allMethods, wantCode: "version_store_load_failed"},
	}
	for _, testCase := range testCases {
		for _, method := range testCase.methods {
			t.Run(testCase.name+" "+method, func(t *testing.T) {
				harness := newVersionTestHarness(t)
				harness.seedPromotedVersions(t, 2)
				if testCase.damagedPath != "" {
					harness.writeForgeFile(t, testCase.damagedPath, []byte(testCase.damagedContent))
				}
				harness.forgeStore.failingReadPath = testCase.failingReadPath

				err := versionTestCallMethod(harness, method)

				versionTestRequireCode(t, err, testCase.wantCode, sharederrors.ExitCodeInternalError)
				var corruptError *deployerrors.ErrVersionStoreCorrupt
				if testCase.wantPath != "" && (!errors.As(err, &corruptError) || corruptError.Path != testCase.wantPath) {
					t.Errorf("expected the damaged file %s named, got %v", testCase.wantPath, err)
				}
				if testCase.wantReason != "" && (corruptError == nil || corruptError.Reason != testCase.wantReason) {
					t.Errorf("expected reason %q, got %v", testCase.wantReason, err)
				}
				var loadingError *deployerrors.ErrLoadingVersionStore
				if testCase.failingReadPath != "" && (!errors.As(err, &loadingError) || !errors.Is(err, testutil.ErrDiskFull)) {
					t.Errorf("expected ErrLoadingVersionStore keeping the disk error, got %v", err)
				}
				if len(harness.forgeStore.writtenPaths) != 0 {
					t.Errorf("expected no write, got %v", harness.forgeStore.writtenPaths)
				}
			})
		}
	}
}

// versionTestCallMethod calls one service method on a store with v1.0.0 and v1.1.0 promoted and returns its error.
// Each call needs the index and the live pointer: record a minor bump, promote the older v1.0.0, list the history,
// roll back to v1.0.0.
func versionTestCallMethod(harness *versionTestHarness, method string) error {
	switch method {
	case "record":
		_, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpMinor, deploymodels.VersionTriggerUserRequest))
		return err
	case "promote":
		_, err := harness.service.Promote(deploy.PromoteRequest{Version: "v1.0.0", Evidence: promotionGoodEvidence()})
		return err
	case "history":
		_, err := harness.service.History()
		return err
	default:
		_, err := harness.service.Rollback(deploy.RollbackRequest{ToVersion: "v1.0.0", Cause: deploymodels.RollbackCauseUser})
		return err
	}
}

// T35 (R06, D06; finder E04, E06): a detail of exactly 500 characters (counted as characters, not bytes) and an
// empty detail are accepted and stored as given.
func TestRecordVersionAcceptsTriggerDetailAtTheLimit(t *testing.T) {
	details := []struct {
		name   string
		detail string
	}{
		{name: "500 ascii characters", detail: strings.Repeat("a", 500)},
		{name: "500 emoji", detail: strings.Repeat("😀", 500)},
		{name: "unicode text", detail: "Größe geändert — voice 🎙"},
		{name: "empty", detail: ""},
	}
	for _, testCase := range details {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newVersionTestHarness(t)
			request := versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial)
			request.Trigger.Detail = testCase.detail

			meta, err := harness.service.RecordVersion(request)

			if err != nil {
				t.Fatalf("expected the detail to be accepted, got %v", err)
			}
			if meta.Trigger.Detail != testCase.detail {
				t.Errorf("expected the detail stored as given, got %q", meta.Trigger.Detail)
			}
		})
	}
}

// T36 (R06, R07; finder E09): spec and report paths with spaces are copied byte for byte.
func TestRecordVersionCopiesSourcesWithSpacesInTheirPaths(t *testing.T) {
	harness := newVersionTestHarness(t)
	specBytes := testutil.SpecTestdata(t, "x_posting_valid.yaml")
	reportBytes := versionTestReportBytes(t, harness.specHash, verifymodels.VerdictPass, "0.92")
	harness.writeForgeFile(t, "specs/my spec.yaml", specBytes)
	harness.writeForgeFile(t, "reports/verify 2026.json", reportBytes)
	request := versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial)
	request.SpecPath = "specs/my spec.yaml"
	request.ReportPath = "reports/verify 2026.json"

	meta, err := harness.service.RecordVersion(request)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if meta.Version != "v1.0.0" {
		t.Errorf("expected v1.0.0, got %s", meta.Version)
	}
	if !bytes.Equal(harness.readForgeFile(t, "versions/v1.0.0/spec.yaml"), specBytes) || !bytes.Equal(harness.readForgeFile(t, "versions/v1.0.0/report.json"), reportBytes) {
		t.Error("expected byte-equal copies stored as spec.yaml and report.json")
	}
}

// T37 (R07, R12; E10, E11; finder E12): no forge.lock gives lock_hash "" and no lock copy; an empty forge.lock is a
// lock whose hash is the SHA-256 of empty input; no prompts folder gives no prompts entries.
func TestRecordVersionHandlesMissingOrEmptyLockAndPrompts(t *testing.T) {
	t.Run("E10 no forge.lock", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.deleteProjectFile(t, "forge.lock")

		meta, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if meta.LockHash != "" || harness.forgeFileExists("versions/v1.0.0/forge.lock") {
			t.Errorf("expected lock_hash \"\" and no lock copy, got %q", meta.LockHash)
		}
		if !reflect.DeepEqual(versionTestFilePaths(meta.Files), []string{"prompts/draft.md", "report.json", "spec.yaml"}) {
			t.Errorf("expected no forge.lock in files, got %v", versionTestFilePaths(meta.Files))
		}
	})

	t.Run("empty forge.lock", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.writeProjectFile(t, "forge.lock", []byte{})

		meta, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if meta.LockHash != versionTestSHA256([]byte{}) || !harness.forgeFileExists("versions/v1.0.0/forge.lock") {
			t.Errorf("expected the hash of empty input and a lock copy, got %q", meta.LockHash)
		}
	})

	t.Run("E11 no prompts folder", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.deleteProjectFile(t, "prompts/draft.md")

		meta, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if !reflect.DeepEqual(versionTestFilePaths(meta.Files), []string{"forge.lock", "report.json", "spec.yaml"}) {
			t.Errorf("expected no prompts entries, got %v", versionTestFilePaths(meta.Files))
		}
	})
}

// T38 (R10; finder E16): a stored spec that is not YAML gives S05's error unchanged, and the number is not indexed.
func TestRecordVersionReturnsSpecErrorsUnchanged(t *testing.T) {
	harness := newVersionTestHarness(t)
	harness.writeForgeFile(t, "spec.yaml", testutil.SpecTestdata(t, "broken_not_yaml.yaml"))

	_, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial))

	var malformedError *designerrors.ErrSpecMalformed
	if !errors.As(err, &malformedError) {
		t.Fatalf("expected S05's ErrSpecMalformed unchanged, got %v", err)
	}
	if harness.forgeFileExists("versions/index.json") || harness.forgeFileExists("versions/v1.0.0/meta.json") {
		t.Error("expected no index.json and no meta.json")
	}
}

// T39 (R07, R12, D02; finder E20, E21): a retry after a failed check reuses the number, and meta lists only the files
// of the last attempt (no stale prompt, no stale forge.lock).
func TestRecordVersionRetryListsOnlyFilesOfTheLastAttempt(t *testing.T) {
	harness := newVersionTestHarness(t)
	harness.writeProjectFile(t, "prompts/old.md", []byte("old prompt"))
	goodReport := harness.readForgeFile(t, versionTestReportPath)
	harness.writeForgeFile(t, versionTestReportPath, []byte("not json {"))
	_, firstError := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial))
	if firstError == nil {
		t.Fatal("expected the first attempt to fail")
	}
	harness.deleteProjectFile(t, "prompts/old.md")
	harness.deleteProjectFile(t, "forge.lock")
	harness.writeForgeFile(t, versionTestReportPath, goodReport)

	meta, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial))

	if err != nil || meta.Version != "v1.0.0" {
		t.Fatalf("expected v1.0.0 on the retry, got %+v (%v)", meta, err)
	}
	if !reflect.DeepEqual(versionTestFilePaths(meta.Files), []string{"prompts/draft.md", "report.json", "spec.yaml"}) {
		t.Errorf("expected only the files of the retry, got %v", versionTestFilePaths(meta.Files))
	}
	if meta.LockHash != "" {
		t.Errorf("expected lock_hash \"\" without a lock on the retry, got %q", meta.LockHash)
	}
}

// T40 (R15; finder E27): an index entry that is not a strict version, or a number listed twice, makes the index
// corrupt; nothing crashes and nothing is written.
func TestVersionServiceRejectsMalformedIndexEntries(t *testing.T) {
	indexes := []struct {
		name  string
		index string
	}{
		{name: "leading zero", index: `{"schema_version": 1, "versions": [{"version": "v01.0.0", "recorded_at": "2026-11-28T09:00:00Z"}]}`},
		{name: "not a version", index: `{"schema_version": 1, "versions": [{"version": "latest", "recorded_at": "2026-11-28T09:00:00Z"}]}`},
		{name: "duplicate", index: `{"schema_version": 1, "versions": [{"version": "v1.0.0", "recorded_at": "2026-11-28T09:00:00Z"}, {"version": "v1.0.0", "recorded_at": "2026-11-28T09:00:00Z"}]}`},
	}
	for _, testCase := range indexes {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newVersionTestHarness(t)
			harness.writeForgeFile(t, "versions/index.json", []byte(testCase.index))

			_, recordError := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpMinor, deploymodels.VersionTriggerUserRequest))
			_, historyError := harness.service.History()

			for _, err := range []error{recordError, historyError} {
				var corruptError *deployerrors.ErrVersionStoreCorrupt
				if !errors.As(err, &corruptError) || corruptError.Path != "versions/index.json" {
					t.Errorf("expected ErrVersionStoreCorrupt for versions/index.json, got %v", err)
				}
			}
			versionTestRequireNoVersionWrites(t, harness)
		})
	}
}

// T41 (R15, R27; finder E28, E29): a live pointer that names a version missing from the index, or no version at all,
// is ErrVersionStoreCorrupt for History and Rollback; nothing is written.
func TestVersionServiceRejectsLivePointerToUnknownVersion(t *testing.T) {
	pointers := []struct {
		name        string
		liveVersion string
	}{
		{name: "not in the index", liveVersion: "v9.9.9"},
		{name: "not a version", liveVersion: "latest"},
	}
	for _, testCase := range pointers {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newVersionTestHarness(t)
			harness.seedPromotedVersions(t, 2)
			pointer := harness.livePointer(t)
			pointer.LiveVersion = testCase.liveVersion
			harness.writeForgeFile(t, "versions/live.json", versionTestJSON(t, pointer))

			_, historyError := harness.service.History()
			_, rollbackError := harness.service.Rollback(deploy.RollbackRequest{Cause: deploymodels.RollbackCauseUser})

			for _, err := range []error{historyError, rollbackError} {
				var corruptError *deployerrors.ErrVersionStoreCorrupt
				if !errors.As(err, &corruptError) || corruptError.Path != "versions/live.json" {
					t.Errorf("expected ErrVersionStoreCorrupt for versions/live.json, got %v", err)
				}
			}
			if len(harness.forgeStore.writtenPaths) != 0 {
				t.Errorf("expected no write, got %v", harness.forgeStore.writtenPaths)
			}
		})
	}

	t.Run("a change names a version not in the index", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.seedPromotedVersions(t, 2)
		pointer := harness.livePointer(t)
		pointer.Changes[0].ToVersion = "v9.9.9"
		harness.writeForgeFile(t, "versions/live.json", versionTestJSON(t, pointer))

		_, historyError := harness.service.History()
		_, rollbackError := harness.service.Rollback(deploy.RollbackRequest{Cause: deploymodels.RollbackCauseUser})

		for _, err := range []error{historyError, rollbackError} {
			var corruptError *deployerrors.ErrVersionStoreCorrupt
			if !errors.As(err, &corruptError) || corruptError.Path != "versions/live.json" || !strings.Contains(corruptError.Reason, "v9.9.9") {
				t.Errorf("expected ErrVersionStoreCorrupt for versions/live.json naming v9.9.9, got %v", err)
			}
		}
		if len(harness.forgeStore.writtenPaths) != 0 {
			t.Errorf("expected no write, got %v", harness.forgeStore.writtenPaths)
		}
	})
}

// T42 (R11; finder E30): when the live parent's stored spec is gone, the record fails with a typed error and writes
// no diff, no index entry and no meta.
func TestRecordVersionFailsWhenParentSpecIsMissing(t *testing.T) {
	harness := newVersionTestHarness(t)
	harness.seedPromotedVersions(t, 1)
	harness.deleteForgeFile(t, "versions/v1.0.0/spec.yaml")

	_, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpMinor, deploymodels.VersionTriggerUserRequest))

	var exitCoder sharederrors.ExitCoder
	if err == nil || !errors.As(err, &exitCoder) {
		t.Fatalf("expected a typed error, got %v", err)
	}
	if len(harness.differ.oldSpecs) != 0 {
		t.Error("expected no diff against a missing parent spec")
	}
	if harness.forgeFileExists("versions/v1.1.0/diff.json") || harness.forgeFileExists("versions/v1.1.0/meta.json") {
		t.Error("expected no diff.json and no meta.json")
	}
	if !reflect.DeepEqual(harness.indexedVersions(t), []string{"v1.0.0"}) {
		t.Errorf("expected the index unchanged, got %v", harness.indexedVersions(t))
	}
}

// ---------------------------------------------------------------------------------------------
// Promote
// ---------------------------------------------------------------------------------------------

// T22 (R20, D03; finder E36): promoting with nothing live and then a newer version rewrites only live.json, with one
// appended promote change each and the clock time.
func TestPromoteMovesLivePointerWhenRuleAllows(t *testing.T) {
	harness := newVersionTestHarness(t)
	harness.recordVersion(t, deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial)
	harness.resetRecording()

	firstDecision, firstError := harness.service.Promote(deploy.PromoteRequest{Version: "v1.0.0", Evidence: promotionGoodEvidence()})

	if firstError != nil || !firstDecision.Allowed {
		t.Fatalf("expected v1.0.0 promoted, got %+v (%v)", firstDecision, firstError)
	}
	if !reflect.DeepEqual(harness.forgeStore.writtenPaths, []string{"versions/live.json"}) {
		t.Errorf("expected only live.json written, got %v", harness.forgeStore.writtenPaths)
	}
	if strings.Contains(string(harness.readForgeFile(t, "versions/live.json")), "from_version") {
		t.Error("expected no from_version on the first promote")
	}
	harness.recordVersion(t, deploymodels.WorkflowVersionBumpMinor, deploymodels.VersionTriggerUserRequest)

	secondDecision, secondError := harness.service.Promote(deploy.PromoteRequest{Version: "v1.1.0", Evidence: promotionGoodEvidence()})

	if secondError != nil || !secondDecision.Allowed {
		t.Fatalf("expected v1.1.0 promoted, got %+v (%v)", secondDecision, secondError)
	}
	pointer := harness.livePointer(t)
	wantChanges := []deploymodels.LiveVersionChange{
		{At: testutil.FixedTime, Kind: deploymodels.LiveVersionChangePromote, ToVersion: "v1.0.0"},
		{At: testutil.FixedTime, Kind: deploymodels.LiveVersionChangePromote, FromVersion: "v1.0.0", ToVersion: "v1.1.0"},
	}
	if pointer.SchemaVersion != 1 || pointer.LiveVersion != "v1.1.0" || !pointer.UpdatedAt.Equal(testutil.FixedTime) {
		t.Errorf("expected live v1.1.0 at the fixed time, got %+v", pointer)
	}
	if len(pointer.Changes) != 2 {
		t.Fatalf("expected two changes, got %+v", pointer.Changes)
	}
	for index, want := range wantChanges {
		got := pointer.Changes[index]
		if !got.At.Equal(want.At) || got.Kind != want.Kind || got.FromVersion != want.FromVersion || got.ToVersion != want.ToVersion || got.Cause != "" || got.Note != "" {
			t.Errorf("change %d: expected %+v, got %+v", index, want, got)
		}
	}
}

// T23 (R21; finder E34, E63): a refusal by the rule returns the decision with ErrPromotionRefused (exit 6) listing the
// rules, and live.json keeps its bytes.
func TestPromoteRefusedByRuleKeepsLivePointer(t *testing.T) {
	testCases := []struct {
		name       string
		rubricPass string
		evidence   deploymodels.PromotionEvidence
		wantRule   string
	}{
		{name: "lower rubric", rubricPass: "0.80", evidence: promotionGoodEvidence(), wantRule: deploymodels.PromotionRuleMetricRegressed},
		{name: "monitor tripped", rubricPass: "0.92", evidence: deploymodels.PromotionEvidence{RegressionTestsRun: 1, RegressionTestsPassed: 1, CanaryRunsRequired: 1, CanaryRunsSucceeded: 1, MonitorTripped: true},
			wantRule: deploymodels.PromotionRuleCanaryMonitorTripped},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newVersionTestHarness(t)
			harness.seedPromotedVersions(t, 1)
			harness.useSpec(t, "x_posting_valid.yaml", verifymodels.VerdictPass, testCase.rubricPass)
			harness.recordVersion(t, deploymodels.WorkflowVersionBumpMinor, deploymodels.VersionTriggerUserRequest)
			liveBytesBefore := harness.readForgeFile(t, "versions/live.json")
			harness.resetRecording()

			decision, err := harness.service.Promote(deploy.PromoteRequest{Version: "v1.1.0", Evidence: testCase.evidence})

			var refusedError *deployerrors.ErrPromotionRefused
			if !errors.As(err, &refusedError) || refusedError.Version != "v1.1.0" {
				t.Fatalf("expected ErrPromotionRefused for v1.1.0, got %v", err)
			}
			if !reflect.DeepEqual(refusedError.Rules, []string{testCase.wantRule}) || !strings.Contains(err.Error(), testCase.wantRule) {
				t.Errorf("expected the rule %s listed, got %v (%q)", testCase.wantRule, refusedError.Rules, err.Error())
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCheckFailed || sharederrors.ExitCodeCheckFailed != 6 {
				t.Errorf("expected exit code 6, got %d", sharederrors.ExitCodeFor(err))
			}
			if decision.Allowed || !reflect.DeepEqual(promotionReasonRules(decision), []string{testCase.wantRule}) {
				t.Errorf("expected the refusing decision returned, got %+v", decision)
			}
			if !bytes.Equal(harness.readForgeFile(t, "versions/live.json"), liveBytesBefore) || len(harness.forgeStore.writtenPaths) != 0 {
				t.Errorf("expected live.json unchanged and nothing written, got %v", harness.forgeStore.writtenPaths)
			}
		})
	}
}

// T24 (R01, R21; E23; finder E32, E33): unknown, incomplete, already-live, older and malformed versions are refused
// with their exit codes and live.json is unchanged.
func TestPromoteRejectsUnknownIncompleteLiveAndOlderVersions(t *testing.T) {
	testCases := []struct {
		name         string
		version      string
		wantCode     string
		wantExitCode int
	}{
		{name: "unknown", version: "v9.9.9", wantCode: "version_not_found", wantExitCode: sharederrors.ExitCodeNotFound},
		{name: "incomplete", version: "v1.4.0", wantCode: "version_incomplete", wantExitCode: sharederrors.ExitCodeNotFound},
		{name: "already live", version: "v1.3.0", wantCode: "version_already_live", wantExitCode: sharederrors.ExitCodeConflict},
		{name: "E23 older than live", version: "v1.2.0", wantCode: "version_not_newer", wantExitCode: sharederrors.ExitCodeConflict},
		{name: "leading zero", version: "v1.02.0", wantCode: "invalid_input", wantExitCode: sharederrors.ExitCodeInvalidInput},
		{name: "no v", version: "1.4.0", wantCode: "invalid_input", wantExitCode: sharederrors.ExitCodeInvalidInput},
		{name: "empty", version: "", wantCode: "invalid_input", wantExitCode: sharederrors.ExitCodeInvalidInput},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newVersionTestHarness(t)
			harness.seedPromotedVersions(t, 4)
			harness.appendIndexEntry(t, "v1.4.0")
			liveBytesBefore := harness.readForgeFile(t, "versions/live.json")

			_, err := harness.service.Promote(deploy.PromoteRequest{Version: testCase.version, Evidence: promotionGoodEvidence()})

			versionTestRequireCode(t, err, testCase.wantCode, testCase.wantExitCode)
			var invalidInputError *sharederrors.ErrInvalidInput
			if testCase.wantCode == "invalid_input" && (!errors.As(err, &invalidInputError) || invalidInputError.Field != "version") {
				t.Errorf("expected field version, got %v", err)
			}
			var notNewerError *deployerrors.ErrVersionNotNewer
			if testCase.wantCode == "version_not_newer" && (!errors.As(err, &notNewerError) || notNewerError.LiveVersion != "v1.3.0") {
				t.Errorf("expected the live version v1.3.0 named, got %v", err)
			}
			if !bytes.Equal(harness.readForgeFile(t, "versions/live.json"), liveBytesBefore) {
				t.Error("expected live.json unchanged")
			}
		})
	}
}

// T43 (R20, D15; finder E35): a damaged stored report of the candidate or of the live version stops the promotion with
// exit 1 and live.json keeps its bytes.
func TestPromoteFailsClosedWhenAStoredReportIsDamaged(t *testing.T) {
	t.Run("candidate report edited", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.seedPromotedVersions(t, 1)
		harness.recordVersion(t, deploymodels.WorkflowVersionBumpMinor, deploymodels.VersionTriggerUserRequest)
		harness.writeForgeFile(t, "versions/v1.1.0/report.json", []byte("{ damaged"))
		liveBytesBefore := harness.readForgeFile(t, "versions/live.json")

		_, err := harness.service.Promote(deploy.PromoteRequest{Version: "v1.1.0", Evidence: promotionGoodEvidence()})

		var corruptError *deployerrors.ErrVersionCorrupt
		if !errors.As(err, &corruptError) || corruptError.Version != "v1.1.0" || corruptError.Path != "report.json" {
			t.Fatalf("expected ErrVersionCorrupt for v1.1.0 report.json, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || !bytes.Equal(harness.readForgeFile(t, "versions/live.json"), liveBytesBefore) {
			t.Errorf("expected exit 1 and live.json unchanged, got %d", sharederrors.ExitCodeFor(err))
		}
	})

	badLiveReports := []struct {
		name string
		data []byte
	}{
		{name: "live report created_at is not a time", data: []byte(`{"schema_version": 1, "created_at": "yesterday", "verdict": "pass", "layers": {}}`)},
		{name: "live report created_at is a number", data: []byte(`{"schema_version": 1, "created_at": 5, "verdict": "pass", "layers": {}}`)},
	}
	for _, testCase := range badLiveReports {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newVersionTestHarness(t)
			harness.seedPromotedVersions(t, 1)
			harness.recordVersion(t, deploymodels.WorkflowVersionBumpMinor, deploymodels.VersionTriggerUserRequest)
			harness.writeForgeFile(t, "versions/v1.0.0/report.json", testCase.data)
			liveBytesBefore := harness.readForgeFile(t, "versions/live.json")

			_, err := harness.service.Promote(deploy.PromoteRequest{Version: "v1.1.0", Evidence: promotionGoodEvidence()})

			var corruptError *deployerrors.ErrVersionCorrupt
			if !errors.As(err, &corruptError) || corruptError.Version != "v1.0.0" || corruptError.Path != "report.json" {
				t.Fatalf("expected ErrVersionCorrupt for v1.0.0 report.json, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || !bytes.Equal(harness.readForgeFile(t, "versions/live.json"), liveBytesBefore) {
				t.Errorf("expected exit 1 and live.json unchanged, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}

	t.Run("live report missing", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.seedPromotedVersions(t, 1)
		harness.recordVersion(t, deploymodels.WorkflowVersionBumpMinor, deploymodels.VersionTriggerUserRequest)
		harness.deleteForgeFile(t, "versions/v1.0.0/report.json")
		liveBytesBefore := harness.readForgeFile(t, "versions/live.json")

		_, err := harness.service.Promote(deploy.PromoteRequest{Version: "v1.1.0", Evidence: promotionGoodEvidence()})

		if err == nil || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
			t.Fatalf("expected an exit-1 error, got %v", err)
		}
		if !bytes.Equal(harness.readForgeFile(t, "versions/live.json"), liveBytesBefore) {
			t.Error("expected live.json unchanged")
		}
	})
}

// T44 (R20, D14; finder E37): after a rollback to v1.1.0, the newer v1.2.0 may be promoted again and is judged
// against the live v1.1.0.
func TestPromoteAfterRollbackRollsForwardThroughTheRule(t *testing.T) {
	harness := newVersionTestHarness(t)
	harness.seedPromotedVersions(t, 3)
	if _, err := harness.service.Rollback(deploy.RollbackRequest{Cause: deploymodels.RollbackCauseUser}); err != nil {
		t.Fatalf("rollback failed: %v", err)
	}

	decision, err := harness.service.Promote(deploy.PromoteRequest{Version: "v1.2.0", Evidence: promotionGoodEvidence()})

	if err != nil || !decision.Allowed {
		t.Fatalf("expected v1.2.0 promoted again, got %+v (%v)", decision, err)
	}
	pointer := harness.livePointer(t)
	lastChange := pointer.Changes[len(pointer.Changes)-1]
	if pointer.LiveVersion != "v1.2.0" || lastChange.Kind != deploymodels.LiveVersionChangePromote || lastChange.FromVersion != "v1.1.0" {
		t.Errorf("expected a promote from v1.1.0 to v1.2.0, got %+v", lastChange)
	}
}

// ---------------------------------------------------------------------------------------------
// Rollback
// ---------------------------------------------------------------------------------------------

// T25 (R22, R26, D03, D14; E17; finder E56): without a target the newest earlier ever-live version is chosen, two
// rollbacks never toggle, and only live.json is written.
func TestRollbackWithoutTargetGoesToNewestEarlierLiveVersion(t *testing.T) {
	harness := newVersionTestHarness(t)
	harness.seedPromotedVersions(t, 4)

	firstChange, firstError := harness.service.Rollback(deploy.RollbackRequest{Cause: deploymodels.RollbackCauseUser})
	secondChange, secondError := harness.service.Rollback(deploy.RollbackRequest{Cause: deploymodels.RollbackCauseUser})

	if firstError != nil || secondError != nil {
		t.Fatalf("expected two rollbacks, got %v and %v", firstError, secondError)
	}
	wantFirst := deploymodels.LiveVersionChange{At: testutil.FixedTime, Kind: deploymodels.LiveVersionChangeRollback, FromVersion: "v1.3.0", ToVersion: "v1.2.0", Cause: deploymodels.RollbackCauseUser}
	if !firstChange.At.Equal(testutil.FixedTime) || firstChange.Kind != wantFirst.Kind || firstChange.FromVersion != wantFirst.FromVersion || firstChange.ToVersion != wantFirst.ToVersion || firstChange.Cause != wantFirst.Cause {
		t.Errorf("expected %+v, got %+v", wantFirst, firstChange)
	}
	if secondChange.FromVersion != "v1.2.0" || secondChange.ToVersion != "v1.1.0" {
		t.Errorf("expected the second rollback v1.2.0 → v1.1.0, got %+v", secondChange)
	}
	pointer := harness.livePointer(t)
	if pointer.LiveVersion != "v1.1.0" || len(pointer.Changes) != 6 {
		t.Errorf("expected live v1.1.0 with six changes, got %s with %d", pointer.LiveVersion, len(pointer.Changes))
	}
	for _, writtenPath := range harness.forgeStore.writtenPaths {
		if writtenPath != "versions/live.json" {
			t.Errorf("expected only live.json written, got %s", writtenPath)
		}
	}
}

// T26 (R22, R24; E15, E16; finder E29): nothing live, or nothing earlier ever live, is a not-found error.
func TestRollbackWithNothingToGoBackToReturnsNotFound(t *testing.T) {
	t.Run("E15 nothing live", func(t *testing.T) {
		harness := newVersionTestHarness(t)

		_, err := harness.service.Rollback(deploy.RollbackRequest{Cause: deploymodels.RollbackCauseUser})

		versionTestRequireCode(t, err, "no_live_version", sharederrors.ExitCodeNotFound)
		if err.Error() != "no version is live yet; deploy the workflow and let its canary pass first" {
			t.Errorf("unexpected message %q", err.Error())
		}
	})

	t.Run("empty live_version", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.recordVersion(t, deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial)
		harness.writeForgeFile(t, "versions/live.json", []byte(`{"schema_version": 1, "live_version": "", "updated_at": "2026-11-28T09:00:00Z", "changes": []}`))

		_, err := harness.service.Rollback(deploy.RollbackRequest{Cause: deploymodels.RollbackCauseUser})

		versionTestRequireCode(t, err, "no_live_version", sharederrors.ExitCodeNotFound)
	})

	t.Run("E16 only v1.0.0 was ever live", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.seedPromotedVersions(t, 1)

		_, err := harness.service.Rollback(deploy.RollbackRequest{Cause: deploymodels.RollbackCauseUser})

		var noEarlierError *deployerrors.ErrNoEarlierVersion
		if !errors.As(err, &noEarlierError) || noEarlierError.LiveVersion != "v1.0.0" {
			t.Fatalf("expected ErrNoEarlierVersion naming v1.0.0, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeNotFound {
			t.Errorf("expected exit code 3, got %d", sharederrors.ExitCodeFor(err))
		}
	})
}

// T27 (R23, D14; E18, E19, E20, E12; finder E47, E48, E49): a --to target is parsed first (nothing read when it is
// malformed) and must be known, complete, not live and ever live; a newer formerly-live version is allowed.
func TestRollbackToTargetChecksTheTarget(t *testing.T) {
	testCases := []struct {
		name         string
		toVersion    string
		wantCode     string
		wantExitCode int
	}{
		{name: "E18 leading zero", toVersion: "v1.02.0", wantCode: "invalid_input", wantExitCode: sharederrors.ExitCodeInvalidInput},
		{name: "E18 no v", toVersion: "1.2.0", wantCode: "invalid_input", wantExitCode: sharederrors.ExitCodeInvalidInput},
		{name: "E18 two parts", toVersion: "v1.2", wantCode: "invalid_input", wantExitCode: sharederrors.ExitCodeInvalidInput},
		{name: "a space", toVersion: " ", wantCode: "invalid_input", wantExitCode: sharederrors.ExitCodeInvalidInput},
		{name: "E19 never live", toVersion: "v1.3.0", wantCode: "version_never_live", wantExitCode: sharederrors.ExitCodeGateNotPassed},
		{name: "E20 the live version", toVersion: "v1.2.0", wantCode: "version_already_live", wantExitCode: sharederrors.ExitCodeConflict},
		{name: "unknown", toVersion: "v9.0.0", wantCode: "version_not_found", wantExitCode: sharederrors.ExitCodeNotFound},
		{name: "E12 incomplete", toVersion: "v1.4.0", wantCode: "version_incomplete", wantExitCode: sharederrors.ExitCodeNotFound},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := versionTestRollbackStore(t)
			liveBytesBefore := harness.readForgeFile(t, "versions/live.json")

			_, err := harness.service.Rollback(deploy.RollbackRequest{ToVersion: testCase.toVersion, Cause: deploymodels.RollbackCauseUser})

			versionTestRequireCode(t, err, testCase.wantCode, testCase.wantExitCode)
			if testCase.wantCode == "invalid_input" && harness.forgeStore.readCount != 0 {
				t.Errorf("expected nothing read for a malformed target, got %d reads", harness.forgeStore.readCount)
			}
			if !bytes.Equal(harness.readForgeFile(t, "versions/live.json"), liveBytesBefore) {
				t.Error("expected live.json unchanged")
			}
		})
	}

	t.Run("older formerly-live target", func(t *testing.T) {
		harness := versionTestRollbackStore(t)

		change, err := harness.service.Rollback(deploy.RollbackRequest{ToVersion: "v1.0.0", Cause: deploymodels.RollbackCauseUser})

		if err != nil || change.FromVersion != "v1.2.0" || change.ToVersion != "v1.0.0" {
			t.Fatalf("expected v1.2.0 → v1.0.0, got %+v (%v)", change, err)
		}
	})

	t.Run("D14 roll forward to a newer formerly-live version", func(t *testing.T) {
		harness := versionTestRollbackStore(t)
		if _, err := harness.service.Rollback(deploy.RollbackRequest{ToVersion: "v1.0.0", Cause: deploymodels.RollbackCauseUser}); err != nil {
			t.Fatalf("first rollback failed: %v", err)
		}

		change, err := harness.service.Rollback(deploy.RollbackRequest{ToVersion: "v1.2.0", Cause: deploymodels.RollbackCauseUser})

		if err != nil || change.FromVersion != "v1.0.0" || change.ToVersion != "v1.2.0" || harness.livePointer(t).LiveVersion != "v1.2.0" {
			t.Fatalf("expected v1.0.0 → v1.2.0, got %+v (%v)", change, err)
		}
	})
}

// versionTestRollbackStore has v1.0.0–v1.2.0 promoted (v1.2.0 live), v1.3.0 recorded but never promoted, and an
// incomplete v1.4.0 in the index.
func versionTestRollbackStore(t *testing.T) *versionTestHarness {
	t.Helper()

	harness := newVersionTestHarness(t)
	harness.seedPromotedVersions(t, 3)
	harness.recordVersion(t, deploymodels.WorkflowVersionBumpMinor, deploymodels.VersionTriggerUserRequest)
	harness.appendIndexEntry(t, "v1.4.0")
	return harness
}

// T28 (R25, D15; E21, E22; finder E50): an edited or missing listed file stops the swap with ErrVersionCorrupt and
// live.json unchanged; an extra unlisted file is ignored; Promote runs the same check.
func TestRollbackRefusesTamperedVersion(t *testing.T) {
	tamperCases := []struct {
		name       string
		tamper     func(t *testing.T, harness *versionTestHarness)
		wantPath   string
		wantReason string
	}{
		{name: "E21 spec edited", tamper: func(t *testing.T, harness *versionTestHarness) {
			t.Helper()

			harness.writeForgeFile(t, "versions/v1.1.0/spec.yaml", []byte("edited: true\n"))
		}, wantPath: "spec.yaml", wantReason: "sha256 differs"},
		{name: "E22 prompt deleted", tamper: func(t *testing.T, harness *versionTestHarness) {
			t.Helper()

			harness.deleteForgeFile(t, "versions/v1.1.0/prompts/draft.md")
		}, wantPath: "prompts/draft.md", wantReason: "is missing"},
	}
	for _, testCase := range tamperCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newVersionTestHarness(t)
			harness.seedPromotedVersions(t, 3)
			testCase.tamper(t, harness)
			liveBytesBefore := harness.readForgeFile(t, "versions/live.json")

			_, err := harness.service.Rollback(deploy.RollbackRequest{Cause: deploymodels.RollbackCauseUser})

			var corruptError *deployerrors.ErrVersionCorrupt
			if !errors.As(err, &corruptError) {
				t.Fatalf("expected ErrVersionCorrupt, got %v", err)
			}
			if corruptError.Version != "v1.1.0" || corruptError.Path != testCase.wantPath || corruptError.Reason != testCase.wantReason {
				t.Errorf("expected v1.1.0 %s %q, got %+v", testCase.wantPath, testCase.wantReason, corruptError)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || !bytes.Equal(harness.readForgeFile(t, "versions/live.json"), liveBytesBefore) {
				t.Errorf("expected exit 1 and live.json unchanged, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}

	t.Run("extra unlisted file is ignored", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.seedPromotedVersions(t, 3)
		harness.writeForgeFile(t, "versions/v1.1.0/notes.txt", []byte("added by hand"))

		change, err := harness.service.Rollback(deploy.RollbackRequest{Cause: deploymodels.RollbackCauseUser})

		if err != nil || change.ToVersion != "v1.1.0" {
			t.Fatalf("expected the rollback to v1.1.0, got %+v (%v)", change, err)
		}
	})

	t.Run("promote checks the files too", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.seedPromotedVersions(t, 1)
		harness.recordVersion(t, deploymodels.WorkflowVersionBumpMinor, deploymodels.VersionTriggerUserRequest)
		harness.writeForgeFile(t, "versions/v1.1.0/prompts/draft.md", []byte("tampered prompt"))
		liveBytesBefore := harness.readForgeFile(t, "versions/live.json")

		_, err := harness.service.Promote(deploy.PromoteRequest{Version: "v1.1.0", Evidence: promotionGoodEvidence()})

		var corruptError *deployerrors.ErrVersionCorrupt
		if !errors.As(err, &corruptError) || corruptError.Path != "prompts/draft.md" {
			t.Fatalf("expected ErrVersionCorrupt for prompts/draft.md, got %v", err)
		}
		if !bytes.Equal(harness.readForgeFile(t, "versions/live.json"), liveBytesBefore) {
			t.Error("expected live.json unchanged")
		}
	})
}

// T45 (R25, D15, D20; finder E51): a target meta.json whose file list holds an unsafe path or whose content hash does
// not match its list is refused with ErrVersionCorrupt, and live.json is unchanged.
func TestRollbackRefusesMetaWithUnsafeFileList(t *testing.T) {
	outsideContent := []byte("outside the version folder")
	testCases := []struct {
		name   string
		change func(meta *deploymodels.WorkflowVersionMeta)
	}{
		{name: "parent folder path", change: func(meta *deploymodels.WorkflowVersionMeta) {
			meta.Files = append(meta.Files, deploymodels.VersionFileRecord{Path: "../../outside.txt", SHA256: versionTestSHA256(outsideContent)})
		}},
		{name: "absolute path", change: func(meta *deploymodels.WorkflowVersionMeta) {
			meta.Files = append(meta.Files, deploymodels.VersionFileRecord{Path: "/outside.txt", SHA256: versionTestSHA256(outsideContent)})
		}},
		{name: "content hash does not match", change: func(meta *deploymodels.WorkflowVersionMeta) {
			meta.ContentHash = strings.Repeat("0", 64)
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newVersionTestHarness(t)
			harness.seedPromotedVersions(t, 2)
			harness.writeForgeFile(t, "outside.txt", outsideContent)
			var meta deploymodels.WorkflowVersionMeta
			if err := json.Unmarshal(harness.readForgeFile(t, "versions/v1.0.0/meta.json"), &meta); err != nil {
				t.Fatalf("meta.json is not JSON: %v", err)
			}
			testCase.change(&meta)
			harness.writeForgeFile(t, "versions/v1.0.0/meta.json", versionTestJSON(t, meta))
			liveBytesBefore := harness.readForgeFile(t, "versions/live.json")

			_, err := harness.service.Rollback(deploy.RollbackRequest{Cause: deploymodels.RollbackCauseUser})

			var corruptError *deployerrors.ErrVersionCorrupt
			if !errors.As(err, &corruptError) || corruptError.Version != "v1.0.0" {
				t.Fatalf("expected ErrVersionCorrupt for v1.0.0, got %v", err)
			}
			if !bytes.Equal(harness.readForgeFile(t, "versions/live.json"), liveBytesBefore) {
				t.Error("expected live.json unchanged")
			}
		})
	}
}

// T29 (R26, D06; finder E52): an unknown, empty or differently cased cause and a bad note are ErrInvalidInput; cause
// monitor_trip and its note are stored as given.
func TestRollbackRejectsUnknownCauseAndBadNote(t *testing.T) {
	testCases := []struct {
		name      string
		cause     string
		note      string
		wantField string
	}{
		{name: "cron cause", cause: "cron", wantField: "cause"},
		{name: "empty cause", cause: "", wantField: "cause"},
		{name: "upper-case cause", cause: "USER", wantField: "cause"},
		{name: "note of 501 characters", cause: deploymodels.RollbackCauseUser, note: strings.Repeat("n", 501), wantField: "note"},
		{name: "note with carriage return", cause: deploymodels.RollbackCauseUser, note: "a\rb", wantField: "note"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newVersionTestHarness(t)
			harness.seedPromotedVersions(t, 2)
			liveBytesBefore := harness.readForgeFile(t, "versions/live.json")

			_, err := harness.service.Rollback(deploy.RollbackRequest{Cause: testCase.cause, Note: testCase.note})

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) || invalidInputError.Field != testCase.wantField {
				t.Fatalf("expected ErrInvalidInput field %s, got %v", testCase.wantField, err)
			}
			if !bytes.Equal(harness.readForgeFile(t, "versions/live.json"), liveBytesBefore) {
				t.Error("expected live.json unchanged")
			}
		})
	}

	t.Run("monitor_trip stored with its note", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		harness.seedPromotedVersions(t, 2)

		change, err := harness.service.Rollback(deploy.RollbackRequest{Cause: deploymodels.RollbackCauseMonitorTrip, Note: "canary success rate 0.60 < 0.95"})

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		lastChange := harness.livePointer(t).Changes[2]
		if change.Cause != deploymodels.RollbackCauseMonitorTrip || lastChange.Cause != deploymodels.RollbackCauseMonitorTrip || lastChange.Note != "canary success rate 0.60 < 0.95" {
			t.Errorf("expected cause and note stored, got %+v", lastChange)
		}
	})
}

// T46 (R14, R26; finder E53): when live.json cannot be written the rollback is ErrSavingVersion and the old pointer stays.
func TestRollbackWriteFailureKeepsOldPointer(t *testing.T) {
	harness := newVersionTestHarness(t)
	harness.seedPromotedVersions(t, 2)
	liveBytesBefore := harness.readForgeFile(t, "versions/live.json")
	harness.forgeStore.failingWritePath = "versions/live.json"

	_, err := harness.service.Rollback(deploy.RollbackRequest{Cause: deploymodels.RollbackCauseUser})

	var savingError *deployerrors.ErrSavingVersion
	if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("expected ErrSavingVersion keeping the disk error, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
	}
	if !bytes.Equal(harness.readForgeFile(t, "versions/live.json"), liveBytesBefore) {
		t.Error("expected the old pointer to stay")
	}
}

// T22/T46 (R14, R20): when live.json cannot be written the promotion is ErrSavingVersion and the old pointer stays.
func TestPromoteWriteFailureKeepsOldPointer(t *testing.T) {
	harness := newVersionTestHarness(t)
	harness.seedPromotedVersions(t, 1)
	harness.recordVersion(t, deploymodels.WorkflowVersionBumpMinor, deploymodels.VersionTriggerUserRequest)
	liveBytesBefore := harness.readForgeFile(t, "versions/live.json")
	harness.forgeStore.failingWritePath = "versions/live.json"

	_, err := harness.service.Promote(deploy.PromoteRequest{Version: "v1.1.0", Evidence: promotionGoodEvidence()})

	var savingError *deployerrors.ErrSavingVersion
	if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("expected ErrSavingVersion keeping the disk error, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
	}
	if !bytes.Equal(harness.readForgeFile(t, "versions/live.json"), liveBytesBefore) {
		t.Error("expected the old pointer to stay")
	}
}

// T20/T28 (R14, R25): a storage failure while reading a stored version file is ErrLoadingVersionStore keeping the
// cause and logged at error level, never blamed on the file's bytes; live.json and meta.json are not written.
func TestVersionServiceStoreReadFailuresAreLoadingErrors(t *testing.T) {
	testCases := []struct {
		name            string
		seedCount       int
		recordCandidate bool
		failingReadPath string
		method          string
	}{
		{name: "record: meta.json existence check", failingReadPath: "versions/v1.0.0/meta.json", method: "record first"},
		{name: "record: stored report.json", failingReadPath: "versions/v1.0.0/report.json", method: "record first"},
		{name: "record: diff.json read-back", seedCount: 1, failingReadPath: "versions/v1.1.0/diff.json", method: "record minor"},
		{name: "promote: live version's report.json", seedCount: 1, recordCandidate: true, failingReadPath: "versions/v1.0.0/report.json", method: "promote"},
		{name: "promote: a listed file", seedCount: 1, recordCandidate: true, failingReadPath: "versions/v1.1.0/prompts/draft.md", method: "promote"},
		{name: "rollback: a listed file", seedCount: 3, failingReadPath: "versions/v1.1.0/spec.yaml", method: "rollback"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newVersionTestHarness(t)
			if testCase.seedCount > 0 {
				harness.seedPromotedVersions(t, testCase.seedCount)
			}
			if testCase.recordCandidate {
				harness.recordVersion(t, deploymodels.WorkflowVersionBumpMinor, deploymodels.VersionTriggerUserRequest)
				harness.resetRecording()
			}
			harness.forgeStore.failingReadPath = testCase.failingReadPath

			err := versionTestCallReadFailureMethod(harness, testCase.method)

			versionTestRequireCode(t, err, "version_store_load_failed", sharederrors.ExitCodeInternalError)
			if !errors.Is(err, testutil.ErrDiskFull) {
				t.Errorf("expected the disk error kept, got %v", err)
			}
			if !strings.Contains(harness.logBuffer.String(), `"level":"ERROR"`) {
				t.Error("expected an error-level log line")
			}
			for _, writtenPath := range harness.forgeStore.writtenPaths {
				if writtenPath == "versions/live.json" || strings.HasSuffix(writtenPath, "/meta.json") {
					t.Errorf("expected no live.json or meta.json write, got %s", writtenPath)
				}
			}
		})
	}
}

// versionTestCallReadFailureMethod runs one service call for TestVersionServiceStoreReadFailuresAreLoadingErrors.
func versionTestCallReadFailureMethod(harness *versionTestHarness, method string) error {
	switch method {
	case "record first":
		_, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial))
		return err
	case "record minor":
		_, err := harness.service.RecordVersion(versionTestRecordRequest(deploymodels.WorkflowVersionBumpMinor, deploymodels.VersionTriggerUserRequest))
		return err
	case "promote":
		_, err := harness.service.Promote(deploy.PromoteRequest{Version: "v1.1.0", Evidence: promotionGoodEvidence()})
		return err
	default:
		_, err := harness.service.Rollback(deploy.RollbackRequest{Cause: deploymodels.RollbackCauseUser})
		return err
	}
}

// ---------------------------------------------------------------------------------------------
// History and logging
// ---------------------------------------------------------------------------------------------

// T30 (R27; E12; finder E59, E60): History lists every indexed version newest first (by number) with its status,
// details and storage locations; an empty store gives no entries and no live version.
func TestHistoryListsVersionsNewestFirstWithStatus(t *testing.T) {
	t.Run("every status", func(t *testing.T) {
		harness := versionTestRollbackStore(t)
		if _, err := harness.service.Rollback(deploy.RollbackRequest{Cause: deploymodels.RollbackCauseUser}); err != nil {
			t.Fatalf("rollback failed: %v", err)
		}

		history, err := harness.service.History()

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if history.LiveVersion != "v1.1.0" {
			t.Errorf("expected live v1.1.0, got %q", history.LiveVersion)
		}
		wantStatuses := [][2]string{
			{"v1.4.0", deploymodels.VersionStatusIncomplete}, {"v1.3.0", deploymodels.VersionStatusCandidate}, {"v1.2.0", deploymodels.VersionStatusRetired},
			{"v1.1.0", deploymodels.VersionStatusLive}, {"v1.0.0", deploymodels.VersionStatusRetired},
		}
		if len(history.Entries) != len(wantStatuses) {
			t.Fatalf("expected %d entries, got %+v", len(wantStatuses), history.Entries)
		}
		for index, want := range wantStatuses {
			if history.Entries[index].Version != want[0] || history.Entries[index].Status != want[1] {
				t.Errorf("entry %d: expected %v, got %s %s", index, want, history.Entries[index].Version, history.Entries[index].Status)
			}
		}
		root := harness.forgeStore.RootDirectory()
		candidate := history.Entries[1]
		if candidate.Bump != deploymodels.WorkflowVersionBumpMinor || candidate.Trigger.Kind != deploymodels.VersionTriggerUserRequest || candidate.Trigger.Detail != "voice score drifting" {
			t.Errorf("unexpected candidate details %+v", candidate)
		}
		if candidate.ParentVersion != "v1.2.0" || candidate.Verdict != verifymodels.VerdictPass || !candidate.CreatedAt.Equal(testutil.FixedTime) {
			t.Errorf("unexpected candidate parent, verdict or time %+v", candidate)
		}
		if candidate.ReportLocation != root+"/versions/v1.3.0/report.json" || candidate.DiffLocation != root+"/versions/v1.3.0/diff.json" {
			t.Errorf("expected locations under %s, got %q and %q", root, candidate.ReportLocation, candidate.DiffLocation)
		}
		first := history.Entries[4]
		if first.Bump != deploymodels.WorkflowVersionBumpInitial || first.ParentVersion != "" || first.DiffLocation != "" || first.ReportLocation != root+"/versions/v1.0.0/report.json" {
			t.Errorf("unexpected v1.0.0 entry %+v", first)
		}
		incomplete := history.Entries[0]
		if incomplete.ReportLocation != "" || incomplete.DiffLocation != "" {
			t.Errorf("expected no locations for an incomplete version, got %+v", incomplete)
		}
	})

	t.Run("numeric order", func(t *testing.T) {
		harness := newVersionTestHarness(t)
		for _, version := range []string{"v1.9.0", "v1.10.0", "v1.2.0"} {
			harness.appendIndexEntry(t, version)
		}

		history, err := harness.service.History()

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		gotVersions := []string{}
		for _, entry := range history.Entries {
			gotVersions = append(gotVersions, entry.Version)
		}
		if !reflect.DeepEqual(gotVersions, []string{"v1.10.0", "v1.9.0", "v1.2.0"}) {
			t.Errorf("expected numeric newest-first order, got %v", gotVersions)
		}
	})

	t.Run("empty store", func(t *testing.T) {
		harness := newVersionTestHarness(t)

		history, err := harness.service.History()

		if err != nil || history.LiveVersion != "" || len(history.Entries) != 0 {
			t.Errorf("expected no entries and no live version, got %+v (%v)", history, err)
		}
	})
}

// T31 (R30, D06; E33; finder E64): record, promote and rollback log at info level with version numbers, and neither
// the trigger detail nor the rollback note reaches any log line, error lines included.
func TestVersionServiceNeverLogsTriggerDetailOrNote(t *testing.T) {
	harness := newVersionTestHarness(t)
	secretDetail := "DETAIL-TEXT-MUST-NOT-BE-LOGGED"
	secretNote := "NOTE-TEXT-MUST-NOT-BE-LOGGED"
	recordRequest := versionTestRecordRequest(deploymodels.WorkflowVersionBumpInitial, deploymodels.VersionTriggerInitial)
	recordRequest.Trigger.Detail = secretDetail

	if _, err := harness.service.RecordVersion(recordRequest); err != nil {
		t.Fatalf("record failed: %v", err)
	}
	harness.promote(t, "v1.0.0")
	recordRequest = versionTestRecordRequest(deploymodels.WorkflowVersionBumpMinor, deploymodels.VersionTriggerMonitorAlert)
	recordRequest.Trigger.Detail = secretDetail
	if _, err := harness.service.RecordVersion(recordRequest); err != nil {
		t.Fatalf("second record failed: %v", err)
	}
	harness.promote(t, "v1.1.0")
	if _, err := harness.service.Rollback(deploy.RollbackRequest{Cause: deploymodels.RollbackCauseMonitorTrip, Note: secretNote}); err != nil {
		t.Fatalf("rollback failed: %v", err)
	}
	harness.writeForgeFile(t, versionTestReportPath, versionTestReportBytes(t, harness.specHash, verifymodels.VerdictFail, "0.92"))
	recordRequest.Bump = deploymodels.WorkflowVersionBumpPatch
	_, _ = harness.service.RecordVersion(recordRequest)
	harness.forgeStore.failingWritePath = "versions/live.json"
	_, _ = harness.service.Rollback(deploy.RollbackRequest{ToVersion: "v1.1.0", Cause: deploymodels.RollbackCauseUser, Note: secretNote})

	logText := harness.logBuffer.String()

	if strings.Contains(logText, secretDetail) || strings.Contains(logText, secretNote) {
		t.Errorf("expected no detail or note in the log, got %s", logText)
	}
	for _, version := range []string{`"version":"v1.0.0"`, `"version":"v1.1.0"`} {
		if !strings.Contains(logText, version) {
			t.Errorf("expected a log line with %s, got %s", version, logText)
		}
	}
	if !strings.Contains(logText, `"level":"INFO"`) {
		t.Errorf("expected info-level lines, got %s", logText)
	}
}
