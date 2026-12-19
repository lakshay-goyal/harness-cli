package monitorrepositories_test

import (
	"encoding/json"
	"errors"
	"io/fs"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	monitorrepositories "harness_cli/internal/repositories/monitorrepositories"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Paths of spec S63 §4.2 and §4.3, written out so the tests pin the file layout.
const (
	updateWorkspaceTestCurrentPath      = "updates/current/update.json"
	updateWorkspaceTestHistoryDirectory = "updates/history"
	updateWorkspaceTestCandidateProject = "updates/current/candidate/project"
	updateWorkspaceTestCandidateForge   = "updates/current/candidate/project/.forge"
	updateWorkspaceTestUpdateID         = "upd-20261128T090000-0a1b2c"
	updateWorkspaceTestReportPath       = "reports/verify-2026-11-28T09-00.json"
	updateWorkspaceTestReportHTMLPath   = "reports/verify-2026-11-28T09-00.html"
)

// updateWorkspaceTestCandidate is the empty candidate workspace the service hands to CopyLive.
func updateWorkspaceTestCandidate() monitormodels.UpdateWorkspace {
	return monitormodels.UpdateWorkspace{
		Name:             "candidate",
		ForgeDirectory:   updateWorkspaceTestCandidateForge,
		ProjectDirectory: updateWorkspaceTestCandidateProject,
	}
}

// updateWorkspaceTestRecord is a small canary record (spec §4.1 example, shortened).
func updateWorkspaceTestRecord() *monitormodels.UpdateRecord {
	return &monitormodels.UpdateRecord{
		SchemaVersion: monitormodels.CurrentUpdateRecordSchemaVersion,
		UpdateID:      updateWorkspaceTestUpdateID,
		Status:        monitormodels.UpdateStatusCanary,
		Mode:          monitormodels.UpdateModeChange,
		Change:        "also post to LinkedIn",
		Trigger:       monitormodels.UpdateTrigger{Kind: "user_request", Detail: "also post to LinkedIn"},
		LiveVersion:   "v1.2.0",
		LiveSpecHash:  strings.Repeat("9f", 32),
		DeployTarget:  deploymodels.DeployTargetLocalCron,
		Baseline:      monitormodels.UpdateWorkspace{Name: "baseline", Files: []string{}},
		Candidate:     monitormodels.UpdateWorkspace{Name: "candidate", Files: []string{}},
		StartedAt:     testutil.FixedTime,
		UpdatedAt:     testutil.FixedTime,
	}
}

// updateWorkspaceTestWrite writes one file or stops the test.
func updateWorkspaceTestWrite(t *testing.T, fileStore types.FileStore, path string, content string) {
	t.Helper()

	if err := fileStore.WriteFile(path, []byte(content)); err != nil {
		t.Fatalf("could not write %s: %v", path, err)
	}
}

// updateWorkspaceTestRead reads one file, or returns "<missing>" when it does not exist.
func updateWorkspaceTestRead(t *testing.T, fileStore types.FileStore, path string) string {
	t.Helper()

	data, err := fileStore.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "<missing>"
	}
	if err != nil {
		t.Fatalf("could not read %s: %v", path, err)
	}
	return string(data)
}

// T02 (R39; finder E08, E09): a saved record round-trips as 2-space JSON with a final newline; a missing record is
// fs.ErrNotExist; "{", "", "null", a missing, zero or text schema_version are ErrUpdateRecordCorrupt naming the path;
// version 2 is ErrUnsupportedUpdateRecordVersion; a store that cannot read gives its raw error (never "no update").
func TestUpdateWorkspaceRepositoryFindCurrentUpdateRejectsCorruptAndNewerRecords(t *testing.T) {
	t.Run("round trip", func(t *testing.T) {
		forgeStore := storage.NewMemoryFileStore()
		repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, storage.NewMemoryFileStore())

		saveError := repository.SaveCurrentUpdate(updateWorkspaceTestRecord())
		foundRecord, findError := repository.FindCurrentUpdate()

		if saveError != nil || findError != nil {
			t.Fatalf("expected no errors, got %v and %v", saveError, findError)
		}
		if !reflect.DeepEqual(foundRecord, updateWorkspaceTestRecord()) {
			t.Errorf("expected the saved record back, got %+v", foundRecord)
		}
		savedText := updateWorkspaceTestRead(t, forgeStore, updateWorkspaceTestCurrentPath)
		if !strings.HasPrefix(savedText, "{\n  \"schema_version\": 1,") || !strings.HasSuffix(savedText, "}\n") {
			t.Errorf("expected 2-space indented JSON ending in a newline, got %q", savedText)
		}
	})

	t.Run("missing", func(t *testing.T) {
		repository := monitorrepositories.NewUpdateWorkspaceRepository(storage.NewMemoryFileStore(), storage.NewMemoryFileStore())

		_, err := repository.FindCurrentUpdate()

		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("expected fs.ErrNotExist, got %v", err)
		}
	})

	corruptCases := []struct {
		name    string
		content string
	}{
		{name: "E37 open brace", content: "{"},
		{name: "zero bytes", content: ""},
		{name: "json null", content: "null"},
		{name: "no schema_version", content: `{"update_id":"upd-20261128T090000-0a1b2c","status":"canary"}`},
		{name: "schema_version 0", content: `{"schema_version":0,"status":"canary"}`},
		{name: "schema_version as text", content: `{"schema_version":"1","status":"canary"}`},
	}
	for _, testCase := range corruptCases {
		t.Run(testCase.name, func(t *testing.T) {
			forgeStore := storage.NewMemoryFileStore()
			updateWorkspaceTestWrite(t, forgeStore, updateWorkspaceTestCurrentPath, testCase.content)
			repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, storage.NewMemoryFileStore())

			_, err := repository.FindCurrentUpdate()

			var corruptError *monitorerrors.ErrUpdateRecordCorrupt
			if !errors.As(err, &corruptError) {
				t.Fatalf("expected ErrUpdateRecordCorrupt, got %v", err)
			}
			if !strings.Contains(corruptError.Path, updateWorkspaceTestCurrentPath) {
				t.Errorf("expected the path to name %s, got %q", updateWorkspaceTestCurrentPath, corruptError.Path)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
				t.Errorf("expected exit 1, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}

	t.Run("E38 newer schema_version", func(t *testing.T) {
		forgeStore := storage.NewMemoryFileStore()
		updateWorkspaceTestWrite(t, forgeStore, updateWorkspaceTestCurrentPath, `{"schema_version":2,"status":"canary"}`)
		repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, storage.NewMemoryFileStore())

		_, err := repository.FindCurrentUpdate()

		var versionError *monitorerrors.ErrUnsupportedUpdateRecordVersion
		if !errors.As(err, &versionError) || versionError.Version != 2 {
			t.Fatalf("expected ErrUnsupportedUpdateRecordVersion with version 2, got %v", err)
		}
	})

	t.Run("E09 unreadable store", func(t *testing.T) {
		repository := monitorrepositories.NewUpdateWorkspaceRepository(testutil.FailingFileStore{}, storage.NewMemoryFileStore())

		_, err := repository.FindCurrentUpdate()

		if !errors.Is(err, testutil.ErrDiskFull) || errors.Is(err, fs.ErrNotExist) {
			t.Errorf("expected the raw store error, never fs.ErrNotExist, got %v", err)
		}
	})
}

// updateWorkspaceTestSeedLive writes a live Forge folder and project with every kind of file of the §4.3 copy lists,
// plus files that must never be copied.
func updateWorkspaceTestSeedLive(t *testing.T) (*storage.MemoryFileStore, *storage.MemoryFileStore) {
	t.Helper()

	forgeStore := storage.NewMemoryFileStore()
	forgeFiles := map[string]string{
		"state.json":                           `{"schema_version":2}`,
		"intent.yaml":                          "intent: live",
		"spec.yaml":                            "id: x-scheduled-posts",
		"traceability.json":                    `{}`,
		"research/claims.jsonl":                `{"id":"C7"}` + "\n",
		"acceptance/labels.jsonl":              `{"label":1}` + "\n",
		"profiles/architect.yaml":              "name: architect",
		"judge/calibration.json":               `{}`,
		"regressions/run-1.json":               `{"schema_version":1}`,
		"reports/verify-2026-11-01T09-00.json": `{"verdict":"pass"}`,
		"reports/verify-2026-11-01T09-00.html": "<html></html>",
		"reports/other.json":                   `{}`,
		"audit.jsonl":                          "{}\n",
		"deploy/deployment.json":               `{"schema_version":1}`,
	}
	for path, content := range forgeFiles {
		updateWorkspaceTestWrite(t, forgeStore, path, content)
	}

	projectStore := storage.NewMemoryFileStore()
	projectFiles := map[string]string{
		"package.json":                   `{"name":"x"}`,
		"forge.lock":                     "schema_version: 1",
		"src/main.ts":                    "main",
		"src/empty.ts":                   "",
		"src/forge/runtime.ts":           "forge",
		"src/runtime/clock.ts":           "clock",
		"src/runtime/sim/ledger.ts":      "ledger",
		"prompts/draft.md":               "draft prompt",
		"tests/nodes/draft.test.ts":      "test",
		"tests/fixtures/calendar.csv":    "a,b",
		"src/nodes/draft/index.ts":       "draft node",
		"src/nodes/draft/logo.bin":       "\x00\x01\xff\xfe",
		"src/nodes/other/index.ts":       "other node",
		"evals/draft/cases.jsonl":        "{}\n",
		"tests/fixtures/draft/case.json": `{}`,
		"node_modules/left-pad/index.js": "pad",
		"notes/user.md":                  "user notes",
	}
	for path, content := range projectFiles {
		updateWorkspaceTestWrite(t, projectStore, path, content)
	}
	return forgeStore, projectStore
}

// T03 (R07, R08, §4.3; spec E08; finder E52): CopyLive copies exactly the listed files, Forge files under
// <project>/.forge and project files under the project folder, byte for byte (zero-byte and binary included), skips
// missing optional files and folders, fills Files sorted, and a missing required file is ErrUpdateSourceMissing.
func TestUpdateWorkspaceRepositoryCopyLiveCopiesListedFilesAndSkipsMissing(t *testing.T) {
	t.Run("copies the lists", func(t *testing.T) {
		forgeStore, projectStore := updateWorkspaceTestSeedLive(t)
		repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, projectStore)

		workspace, err := repository.CopyLive(updateWorkspaceTestCandidate(), []string{"draft"})

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		forgePrefix := updateWorkspaceTestCandidateForge + "/"
		projectPrefix := updateWorkspaceTestCandidateProject + "/"
		expectedFiles := []string{
			forgePrefix + "acceptance/labels.jsonl",
			forgePrefix + "intent.yaml",
			forgePrefix + "judge/calibration.json",
			forgePrefix + "profiles/architect.yaml",
			forgePrefix + "regressions/run-1.json",
			forgePrefix + "reports/verify-2026-11-01T09-00.json",
			forgePrefix + "research/claims.jsonl",
			forgePrefix + "spec.yaml",
			forgePrefix + "state.json",
			forgePrefix + "traceability.json",
			projectPrefix + "evals/draft/cases.jsonl",
			projectPrefix + "forge.lock",
			projectPrefix + "package.json",
			projectPrefix + "prompts/draft.md",
			projectPrefix + "src/empty.ts",
			projectPrefix + "src/forge/runtime.ts",
			projectPrefix + "src/main.ts",
			projectPrefix + "src/nodes/draft/index.ts",
			projectPrefix + "src/nodes/draft/logo.bin",
			projectPrefix + "src/runtime/clock.ts",
			projectPrefix + "src/runtime/sim/ledger.ts",
			projectPrefix + "tests/fixtures/calendar.csv",
			projectPrefix + "tests/fixtures/draft/case.json",
			projectPrefix + "tests/nodes/draft.test.ts",
		}
		sort.Strings(expectedFiles)
		if !reflect.DeepEqual(workspace.Files, expectedFiles) {
			t.Errorf("expected Files\n%v\ngot\n%v", expectedFiles, workspace.Files)
		}
		if !sort.StringsAreSorted(workspace.Files) {
			t.Errorf("expected Files sorted, got %v", workspace.Files)
		}
		if workspace.Name != "candidate" || workspace.ForgeDirectory != updateWorkspaceTestCandidateForge {
			t.Errorf("expected the workspace names kept, got %+v", workspace)
		}
		byteChecks := map[string]string{
			forgePrefix + "state.json":                 `{"schema_version":2}`,
			projectPrefix + "src/nodes/draft/logo.bin": "\x00\x01\xff\xfe",
			projectPrefix + "src/empty.ts":             "",
		}
		for path, expected := range byteChecks {
			if got := updateWorkspaceTestRead(t, forgeStore, path); got != expected {
				t.Errorf("expected %s to hold %q, got %q", path, expected, got)
			}
		}
		neverCopied := []string{
			forgePrefix + "audit.jsonl",
			forgePrefix + "deploy/deployment.json",
			forgePrefix + "reports/other.json",
			forgePrefix + "reports/verify-2026-11-01T09-00.html",
			projectPrefix + "src/nodes/other/index.ts",
			projectPrefix + "node_modules/left-pad/index.js",
			projectPrefix + "notes/user.md",
		}
		for _, path := range neverCopied {
			if updateWorkspaceTestRead(t, forgeStore, path) != "<missing>" {
				t.Errorf("expected %s not to be copied", path)
			}
		}
	})

	t.Run("config.json is copied, so the candidate knows the fixed framework", func(t *testing.T) {
		forgeStore, projectStore := updateWorkspaceTestSeedLive(t)
		updateWorkspaceTestWrite(t, forgeStore, "config.json", `{"framework":"n8n"}`)

		_, err := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, projectStore).CopyLive(updateWorkspaceTestCandidate(), []string{"draft"})

		if got := updateWorkspaceTestRead(t, forgeStore, updateWorkspaceTestCandidateForge+"/config.json"); err != nil || got != `{"framework":"n8n"}` {
			t.Errorf("candidate config.json = %q, err = %v; want the live one", got, err)
		}
	})

	t.Run("E08 research and other optional files missing", func(t *testing.T) {
		forgeStore := storage.NewMemoryFileStore()
		for _, path := range []string{"state.json", "intent.yaml", "spec.yaml"} {
			updateWorkspaceTestWrite(t, forgeStore, path, "x")
		}
		repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, storage.NewMemoryFileStore())

		workspace, err := repository.CopyLive(updateWorkspaceTestCandidate(), []string{"draft"})

		if err != nil {
			t.Fatalf("expected missing optional files to be skipped, got %v", err)
		}
		if len(workspace.Files) != 3 {
			t.Errorf("expected the three required files only, got %v", workspace.Files)
		}
	})

	for _, requiredPath := range []string{"state.json", "intent.yaml", "spec.yaml"} {
		t.Run("required "+requiredPath+" missing", func(t *testing.T) {
			forgeStore, projectStore := updateWorkspaceTestSeedLive(t)
			if err := forgeStore.DeleteFile(requiredPath); err != nil {
				t.Fatalf("could not delete %s: %v", requiredPath, err)
			}
			repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, projectStore)

			_, err := repository.CopyLive(updateWorkspaceTestCandidate(), []string{"draft"})

			var missingError *monitorerrors.ErrUpdateSourceMissing
			if !errors.As(err, &missingError) || !strings.Contains(missingError.Path, requiredPath) {
				t.Fatalf("expected ErrUpdateSourceMissing naming %s, got %v", requiredPath, err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeNotFound {
				t.Errorf("expected exit 3, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}
}

// updateWorkspaceTestSeedInstall writes a candidate workspace and a live folder that differ in every way §4.3 cares about.
func updateWorkspaceTestSeedInstall(t *testing.T) (*storage.MemoryFileStore, *storage.MemoryFileStore, monitormodels.UpdateWorkspace) {
	t.Helper()

	forgeStore := storage.NewMemoryFileStore()
	projectStore := storage.NewMemoryFileStore()
	liveForge := map[string]string{
		"spec.yaml":               "live spec",
		"state.json":              "live state",
		"traceability.json":       "live traceability",
		"intent.yaml":             "LIVE INTENT",
		"research/claims.jsonl":   "live claims",
		"profiles/architect.yaml": "live profile",
		"regressions/run-1.json":  "live regression",
	}
	for path, content := range liveForge {
		updateWorkspaceTestWrite(t, forgeStore, path, content)
	}
	liveProject := map[string]string{
		"src/main.ts":              "live main",
		"src/nodes/draft/index.ts": "live draft",
		"src/nodes/draft/stale.ts": "live only file in a listed folder",
		"src/nodes/old/index.ts":   "removed node",
		"prompts/draft.md":         "live prompt",
		"prompts/old.md":           "prompt the candidate dropped",
		"forge.lock":               "live lock",
		"notes/user.md":            "user notes outside every list",
	}
	for path, content := range liveProject {
		updateWorkspaceTestWrite(t, projectStore, path, content)
	}

	forgePrefix := updateWorkspaceTestCandidateForge + "/"
	projectPrefix := updateWorkspaceTestCandidateProject + "/"
	candidateFiles := map[string]string{
		forgePrefix + "spec.yaml":                             "candidate spec",
		forgePrefix + "state.json":                            "candidate state",
		forgePrefix + "intent.yaml":                           "CANDIDATE INTENT",
		forgePrefix + "research/claims.jsonl":                 "candidate claims",
		forgePrefix + "profiles/architect.yaml":               "candidate profile",
		forgePrefix + "regressions/run-1.json":                "candidate regression",
		forgePrefix + updateWorkspaceTestReportPath:           `{"verdict":"pass"}`,
		forgePrefix + updateWorkspaceTestReportHTMLPath:       "<html>report</html>",
		projectPrefix + "src/main.ts":                         "candidate main",
		projectPrefix + "src/nodes/draft/index.ts":            "candidate draft",
		projectPrefix + "src/nodes/publish_linkedin/index.ts": "candidate linkedin",
		projectPrefix + "prompts/draft.md":                    "candidate prompt",
		projectPrefix + "forge.lock":                          "candidate lock",
	}
	workspace := updateWorkspaceTestCandidate()
	for path, content := range candidateFiles {
		updateWorkspaceTestWrite(t, forgeStore, path, content)
		workspace.Files = append(workspace.Files, path)
	}
	sort.Strings(workspace.Files)
	return forgeStore, projectStore, workspace
}

// T04 (R27, R28, §4.3; finder E53): InstallIntoLive copies spec.yaml and state.json, deletes a traceability.json the
// source lacks, copies the report and its .html, mirrors every listed project folder for source ∪ other nodes
// (removed node files and live-only files in listed folders deleted), and never writes research/, intent.yaml,
// profiles/ or regressions/, nor files outside the lists.
func TestUpdateWorkspaceRepositoryInstallIntoLiveMirrorsDirectoriesAndKeepsResearch(t *testing.T) {
	forgeStore, projectStore, workspace := updateWorkspaceTestSeedInstall(t)
	repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, projectStore)

	err := repository.InstallIntoLive(workspace, []string{"draft", "publish_linkedin"}, []string{"draft", "old"}, updateWorkspaceTestReportPath)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	forgeExpectations := map[string]string{
		"spec.yaml":                       "candidate spec",
		"state.json":                      "candidate state",
		"traceability.json":               "<missing>",
		"intent.yaml":                     "LIVE INTENT",
		"research/claims.jsonl":           "live claims",
		"profiles/architect.yaml":         "live profile",
		"regressions/run-1.json":          "live regression",
		updateWorkspaceTestReportPath:     `{"verdict":"pass"}`,
		updateWorkspaceTestReportHTMLPath: "<html>report</html>",
	}
	for path, expected := range forgeExpectations {
		if got := updateWorkspaceTestRead(t, forgeStore, path); got != expected {
			t.Errorf("live Forge file %s: expected %q, got %q", path, expected, got)
		}
	}
	projectExpectations := map[string]string{
		"src/main.ts":                         "candidate main",
		"src/nodes/draft/index.ts":            "candidate draft",
		"src/nodes/draft/stale.ts":            "<missing>",
		"src/nodes/old/index.ts":              "<missing>",
		"src/nodes/publish_linkedin/index.ts": "candidate linkedin",
		"prompts/draft.md":                    "candidate prompt",
		"prompts/old.md":                      "<missing>",
		"forge.lock":                          "candidate lock",
		"notes/user.md":                       "user notes outside every list",
	}
	for path, expected := range projectExpectations {
		if got := updateWorkspaceTestRead(t, projectStore, path); got != expected {
			t.Errorf("live project file %s: expected %q, got %q", path, expected, got)
		}
	}
}

// T05 (R30, R35, R36): ArchiveCurrentUpdate writes updates/history/<id>.json with the final record and deletes
// updates/current/update.json; DeleteWorkspace deletes every path in Files and a missing file is not an error.
func TestUpdateWorkspaceRepositoryArchiveMovesRecordToHistory(t *testing.T) {
	t.Run("archive", func(t *testing.T) {
		forgeStore := storage.NewMemoryFileStore()
		repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, storage.NewMemoryFileStore())
		record := updateWorkspaceTestRecord()
		if err := repository.SaveCurrentUpdate(record); err != nil {
			t.Fatalf("could not save the record: %v", err)
		}
		finishedAt := testutil.FixedTime.Add(time.Hour)
		record.Status = monitormodels.UpdateStatusPromoted
		record.FinishedAt = &finishedAt

		err := repository.ArchiveCurrentUpdate(record)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		historyPath := updateWorkspaceTestHistoryDirectory + "/" + updateWorkspaceTestUpdateID + ".json"
		var archived monitormodels.UpdateRecord
		if err := json.Unmarshal([]byte(updateWorkspaceTestRead(t, forgeStore, historyPath)), &archived); err != nil {
			t.Fatalf("expected %s to hold the record, got %v", historyPath, err)
		}
		if archived.Status != monitormodels.UpdateStatusPromoted || archived.FinishedAt == nil {
			t.Errorf("expected the final record in history, got %+v", archived)
		}
		if updateWorkspaceTestRead(t, forgeStore, updateWorkspaceTestCurrentPath) != "<missing>" {
			t.Error("expected updates/current/update.json to be deleted")
		}
		if _, err := repository.FindCurrentUpdate(); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("expected no current update after the archive, got %v", err)
		}
	})

	t.Run("delete workspace", func(t *testing.T) {
		forgeStore := storage.NewMemoryFileStore()
		repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, storage.NewMemoryFileStore())
		workspace := updateWorkspaceTestCandidate()
		keptPath := "spec.yaml"
		updateWorkspaceTestWrite(t, forgeStore, keptPath, "live spec")
		for _, path := range []string{updateWorkspaceTestCandidateForge + "/spec.yaml", updateWorkspaceTestCandidateProject + "/src/main.ts"} {
			updateWorkspaceTestWrite(t, forgeStore, path, "x")
			workspace.Files = append(workspace.Files, path)
		}
		workspace.Files = append(workspace.Files, updateWorkspaceTestCandidateProject+"/never-written.ts")

		err := repository.DeleteWorkspace(workspace)

		if err != nil {
			t.Fatalf("expected a missing file to be no error, got %v", err)
		}
		for _, path := range workspace.Files {
			if updateWorkspaceTestRead(t, forgeStore, path) != "<missing>" {
				t.Errorf("expected %s deleted", path)
			}
		}
		if updateWorkspaceTestRead(t, forgeStore, keptPath) != "live spec" {
			t.Error("expected files outside Files to stay")
		}
	})
}

// T37 (R46; spec E47): RestoreVersionFiles writes spec.yaml into the workspace Forge folder and forge.lock and prompts/*
// into its project folder, deletes prompts the version lacks and a forge.lock it lacks, and adds what it wrote to Files.
func TestUpdateWorkspaceRepositoryRestoreVersionFilesReplacesPrompts(t *testing.T) {
	forgePrefix := updateWorkspaceTestCandidateForge + "/"
	projectPrefix := updateWorkspaceTestCandidateProject + "/"

	t.Run("with a lock", func(t *testing.T) {
		forgeStore := storage.NewMemoryFileStore()
		workspace := updateWorkspaceTestCandidate()
		for path, content := range map[string]string{
			forgePrefix + "spec.yaml":          "candidate spec",
			projectPrefix + "forge.lock":       "candidate lock",
			projectPrefix + "prompts/draft.md": "candidate prompt",
			projectPrefix + "prompts/stale.md": "prompt the version lacks",
		} {
			updateWorkspaceTestWrite(t, forgeStore, path, content)
			workspace.Files = append(workspace.Files, path)
		}
		sort.Strings(workspace.Files)
		repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, storage.NewMemoryFileStore())
		files := []deploymodels.VersionSourceFile{
			{Path: "spec.yaml", Data: []byte("stored spec")},
			{Path: "forge.lock", Data: []byte("stored lock")},
			{Path: "prompts/draft.md", Data: []byte("stored prompt")},
			{Path: "prompts/extra.md", Data: []byte("stored extra prompt")},
		}

		restored, err := repository.RestoreVersionFiles(workspace, files)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		expectations := map[string]string{
			forgePrefix + "spec.yaml":          "stored spec",
			projectPrefix + "forge.lock":       "stored lock",
			projectPrefix + "prompts/draft.md": "stored prompt",
			projectPrefix + "prompts/extra.md": "stored extra prompt",
			projectPrefix + "prompts/stale.md": "<missing>",
			projectPrefix + "spec.yaml":        "<missing>",
		}
		for path, expected := range expectations {
			if got := updateWorkspaceTestRead(t, forgeStore, path); got != expected {
				t.Errorf("%s: expected %q, got %q", path, expected, got)
			}
		}
		if !updateWorkspaceTestContains(restored.Files, projectPrefix+"prompts/extra.md") {
			t.Errorf("expected the new prompt in Files, got %v", restored.Files)
		}
	})

	t.Run("E47 version without a lock", func(t *testing.T) {
		forgeStore := storage.NewMemoryFileStore()
		workspace := updateWorkspaceTestCandidate()
		for path, content := range map[string]string{
			forgePrefix + "spec.yaml":    "candidate spec",
			projectPrefix + "forge.lock": "candidate lock",
		} {
			updateWorkspaceTestWrite(t, forgeStore, path, content)
			workspace.Files = append(workspace.Files, path)
		}
		repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, storage.NewMemoryFileStore())

		_, err := repository.RestoreVersionFiles(workspace, []deploymodels.VersionSourceFile{{Path: "spec.yaml", Data: []byte("stored spec")}})

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if updateWorkspaceTestRead(t, forgeStore, projectPrefix+"forge.lock") != "<missing>" {
			t.Error("expected the candidate forge.lock deleted when the version has none")
		}
	})
}

// T43 (R46; finder E46): a stored file path that could leave the workspace ("..", an absolute path, or a name that is
// not spec.yaml, forge.lock or prompts/<name>) is refused with an error and nothing is written or deleted.
func TestUpdateWorkspaceRepositoryRestoreVersionFilesRefusesUnsafePaths(t *testing.T) {
	unsafePaths := []string{"prompts/../../../state.json", "/etc/passwd", "../spec.yaml", "src/main.ts", "prompts/../spec.yaml"}
	for _, unsafePath := range unsafePaths {
		t.Run(unsafePath, func(t *testing.T) {
			forgeStore := storage.NewMemoryFileStore()
			workspace := updateWorkspaceTestCandidate()
			candidateSpecPath := updateWorkspaceTestCandidateForge + "/spec.yaml"
			updateWorkspaceTestWrite(t, forgeStore, candidateSpecPath, "candidate spec")
			updateWorkspaceTestWrite(t, forgeStore, "state.json", "live state")
			workspace.Files = []string{candidateSpecPath}
			repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, storage.NewMemoryFileStore())
			files := []deploymodels.VersionSourceFile{
				{Path: unsafePath, Data: []byte("hostile")},
				{Path: "spec.yaml", Data: []byte("stored spec")},
			}

			_, err := repository.RestoreVersionFiles(workspace, files)

			if err == nil {
				t.Fatal("expected an unsafe path to be refused")
			}
			if updateWorkspaceTestRead(t, forgeStore, "state.json") != "live state" {
				t.Error("expected the live state.json untouched")
			}
			if updateWorkspaceTestRead(t, forgeStore, candidateSpecPath) != "candidate spec" {
				t.Error("expected nothing written when one path is unsafe")
			}
		})
	}
}

// updateWorkspaceTestContains reports whether a list holds a value.
func updateWorkspaceTestContains(values []string, wanted string) bool {
	for _, value := range values {
		if value == wanted {
			return true
		}
	}
	return false
}

// F02 (R30): DeleteWorkspace deletes the files the build and the verification generated, not only Files: the fixed
// project and Forge folders and the per-node folders of the workspace's nodes. Live files stay.
func TestUpdateWorkspaceRepositoryDeleteWorkspaceSweepsGeneratedFiles(t *testing.T) {
	forgeStore, projectStore := updateWorkspaceTestSeedLive(t)
	repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, projectStore)
	workspace, err := repository.CopyLive(updateWorkspaceTestCandidate(), []string{"draft"})
	if err != nil {
		t.Fatalf("could not copy the live folders: %v", err)
	}
	workspace.NodeIDs = append(workspace.NodeIDs, "publish_linkedin")
	projectPrefix := updateWorkspaceTestCandidateProject + "/"
	forgePrefix := updateWorkspaceTestCandidateForge + "/"
	generatedPaths := []string{
		projectPrefix + "prompts/publish_linkedin.md",
		projectPrefix + "tests/nodes/publish_linkedin.test.ts",
		projectPrefix + "tests/edges/draft__publish_linkedin.test.ts",
		projectPrefix + "src/nodes/publish_linkedin/index.ts",
		projectPrefix + "tsconfig.json",
		forgePrefix + "reports/verify-2026-11-28T09-00.json",
		forgePrefix + "judge/publish_linkedin/run/case-1.json",
		forgePrefix + "evals/publish_linkedin/results.json",
		forgePrefix + "audit.jsonl",
		forgePrefix + "sessions/ses-1.json",
		forgePrefix + "judge/holistic/run-1.json",
		projectPrefix + "exports/crewai/main.py",
		projectPrefix + "exports/crewai/.venv/lib/python3.12/site-packages/crewai/agents/agent.py", // V11: no list names it
	}
	for _, generatedPath := range generatedPaths {
		updateWorkspaceTestWrite(t, forgeStore, generatedPath, "generated")
	}

	err = repository.DeleteWorkspace(workspace)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	for _, deletedPath := range append(append([]string{}, workspace.Files...), generatedPaths...) {
		if updateWorkspaceTestRead(t, forgeStore, deletedPath) != "<missing>" {
			t.Errorf("expected %s deleted", deletedPath)
		}
	}
	for _, livePath := range []string{"spec.yaml", "reports/verify-2026-11-01T09-00.json", "audit.jsonl"} {
		if updateWorkspaceTestRead(t, forgeStore, livePath) == "<missing>" {
			t.Errorf("expected the live %s kept", livePath)
		}
	}
	if updateWorkspaceTestRead(t, projectStore, "prompts/draft.md") != "draft prompt" {
		t.Error("expected the live project untouched")
	}
}

// F02: CopyLive empties the workspace folders before copying, so a file an earlier update left behind never reaches
// the new candidate; it records the node ids it copied for.
func TestUpdateWorkspaceRepositoryCopyLiveSweepsLeftoverFiles(t *testing.T) {
	forgeStore, projectStore := updateWorkspaceTestSeedLive(t)
	repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, projectStore)
	leftoverPaths := []string{
		updateWorkspaceTestCandidateProject + "/prompts/publish_linkedin.md",
		updateWorkspaceTestCandidateProject + "/tests/edges/draft__publish_linkedin.test.ts",
		updateWorkspaceTestCandidateProject + "/src/nodes/draft/stale.ts",
		updateWorkspaceTestCandidateForge + "/reports/verify-2026-11-27T09-00.json",
	}
	for _, leftoverPath := range leftoverPaths {
		updateWorkspaceTestWrite(t, forgeStore, leftoverPath, "left behind")
	}

	workspace, err := repository.CopyLive(updateWorkspaceTestCandidate(), []string{"draft"})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	for _, leftoverPath := range leftoverPaths {
		if updateWorkspaceTestRead(t, forgeStore, leftoverPath) != "<missing>" {
			t.Errorf("expected the leftover %s deleted", leftoverPath)
		}
	}
	if updateWorkspaceTestRead(t, forgeStore, updateWorkspaceTestCandidateProject+"/prompts/draft.md") != "draft prompt" {
		t.Error("expected the live prompt copied after the sweep")
	}
	if !reflect.DeepEqual(workspace.NodeIDs, []string{"draft"}) {
		t.Errorf("expected NodeIDs [draft], got %v", workspace.NodeIDs)
	}
}

// F02: a workspace whose folders or node ids point outside updates/current/ is refused before anything is deleted.
func TestUpdateWorkspaceRepositoryDeleteWorkspaceRefusesFoldersOutsideCurrent(t *testing.T) {
	badWorkspaces := []struct {
		name   string
		change func(workspace *monitormodels.UpdateWorkspace)
	}{
		{name: "empty project folder", change: func(workspace *monitormodels.UpdateWorkspace) { workspace.ProjectDirectory = "" }},
		{name: "Forge folder outside", change: func(workspace *monitormodels.UpdateWorkspace) { workspace.ForgeDirectory = "updates/history" }},
		{name: "node id climbs out", change: func(workspace *monitormodels.UpdateWorkspace) {
			workspace.NodeIDs = []string{"../../../../../../prompts"}
		}},
	}
	for _, testCase := range badWorkspaces {
		t.Run(testCase.name, func(t *testing.T) {
			forgeStore := storage.NewMemoryFileStore()
			projectStore := storage.NewMemoryFileStore()
			repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, projectStore)
			candidateSpecPath := updateWorkspaceTestCandidateForge + "/spec.yaml"
			updateWorkspaceTestWrite(t, forgeStore, candidateSpecPath, "candidate spec")
			updateWorkspaceTestWrite(t, forgeStore, "src/main.ts", "live-looking file")
			updateWorkspaceTestWrite(t, forgeStore, "prompts/draft.md", "live-looking prompt")
			workspace := updateWorkspaceTestCandidate()
			workspace.Files = []string{candidateSpecPath}
			testCase.change(&workspace)

			err := repository.DeleteWorkspace(workspace)

			var corruptError *monitorerrors.ErrUpdateRecordCorrupt
			if !errors.As(err, &corruptError) {
				t.Fatalf("expected ErrUpdateRecordCorrupt, got %v", err)
			}
			for _, keptPath := range []string{candidateSpecPath, "src/main.ts", "prompts/draft.md"} {
				if updateWorkspaceTestRead(t, forgeStore, keptPath) == "<missing>" {
					t.Errorf("expected %s kept", keptPath)
				}
			}
		})
	}
}

// updateWorkspaceFaultyFileStore wraps a store and fails one kind of call ("read", "write", "list" or "delete") on one
// path with testutil.ErrDiskFull; every other call goes to the wrapped store.
type updateWorkspaceFaultyFileStore struct {
	types.FileStore
	failKind string
	failPath string
}

func (store updateWorkspaceFaultyFileStore) fails(kind string, filePath string) bool {
	return store.failKind == kind && store.failPath == filePath
}

func (store updateWorkspaceFaultyFileStore) ReadFile(filePath string) ([]byte, error) {
	if store.fails("read", filePath) {
		return nil, testutil.ErrDiskFull
	}
	return store.FileStore.ReadFile(filePath)
}

func (store updateWorkspaceFaultyFileStore) WriteFile(filePath string, data []byte) error {
	if store.fails("write", filePath) {
		return testutil.ErrDiskFull
	}
	return store.FileStore.WriteFile(filePath, data)
}

func (store updateWorkspaceFaultyFileStore) ListFiles(directory string) ([]string, error) {
	if store.fails("list", directory) {
		return nil, testutil.ErrDiskFull
	}
	return store.FileStore.ListFiles(directory)
}

func (store updateWorkspaceFaultyFileStore) DeleteFile(filePath string) error {
	if store.fails("delete", filePath) {
		return testutil.ErrDiskFull
	}
	return store.FileStore.DeleteFile(filePath)
}

// updateWorkspaceTestLeftoverPath is a file an earlier update left in the candidate, for the CopyLive sweep cases.
const updateWorkspaceTestLeftoverPath = updateWorkspaceTestCandidateProject + "/prompts/left_behind.md"

// updateWorkspaceTestRunWithFault seeds the stores for one operation, makes one call of one side fail, and runs it.
func updateWorkspaceTestRunWithFault(t *testing.T, operation string, side string, failKind string, failPath string) error {
	t.Helper()

	forgeMemory, projectMemory, workspace := updateWorkspaceTestSeedInstall(t)
	if operation == "copy" {
		forgeMemory, projectMemory = updateWorkspaceTestSeedLive(t)
		updateWorkspaceTestWrite(t, forgeMemory, updateWorkspaceTestLeftoverPath, "left behind")
		workspace = updateWorkspaceTestCandidate()
	}
	var forgeStore types.FileStore = forgeMemory
	var projectStore types.FileStore = projectMemory
	if side == "forge" {
		forgeStore = updateWorkspaceFaultyFileStore{FileStore: forgeMemory, failKind: failKind, failPath: failPath}
	} else {
		projectStore = updateWorkspaceFaultyFileStore{FileStore: projectMemory, failKind: failKind, failPath: failPath}
	}
	repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, projectStore)

	switch operation {
	case "copy":
		_, err := repository.CopyLive(workspace, []string{"draft"})
		return err
	case "install":
		return repository.InstallIntoLive(workspace, []string{"draft", "publish_linkedin"}, []string{"draft", "old"}, updateWorkspaceTestReportPath)
	case "restore":
		files := []deploymodels.VersionSourceFile{{Path: "spec.yaml", Data: []byte("stored spec")}, {Path: "prompts/draft.md", Data: []byte("stored prompt")}}
		_, err := repository.RestoreVersionFiles(workspace, files)
		return err
	default:
		return repository.DeleteWorkspace(workspace)
	}
}

// F09 (R27, R28, R30; spec E28): every store failure inside CopyLive, InstallIntoLive, RestoreVersionFiles and
// DeleteWorkspace comes back as the raw store error, so the service can recover live instead of reporting success
// after a half-written install.
func TestUpdateWorkspaceRepositoryReturnsStoreErrors(t *testing.T) {
	forgePrefix := updateWorkspaceTestCandidateForge + "/"
	projectPrefix := updateWorkspaceTestCandidateProject + "/"
	testCases := []struct {
		name      string
		operation string
		side      string
		failKind  string
		failPath  string
	}{
		{name: "copy reads a required file", operation: "copy", side: "forge", failKind: "read", failPath: "state.json"},
		{name: "copy writes a required file", operation: "copy", side: "forge", failKind: "write", failPath: forgePrefix + "state.json"},
		{name: "copy reads an optional file", operation: "copy", side: "forge", failKind: "read", failPath: "traceability.json"},
		{name: "copy lists a Forge folder", operation: "copy", side: "forge", failKind: "list", failPath: "profiles"},
		{name: "copy lists the reports", operation: "copy", side: "forge", failKind: "list", failPath: "reports"},
		{name: "copy writes a report", operation: "copy", side: "forge", failKind: "write", failPath: forgePrefix + "reports/verify-2026-11-01T09-00.json"},
		{name: "copy reads a project file", operation: "copy", side: "project", failKind: "read", failPath: "package.json"},
		{name: "copy lists a node folder", operation: "copy", side: "project", failKind: "list", failPath: "src/nodes/draft"},
		{name: "copy sweep lists a folder", operation: "copy", side: "forge", failKind: "list", failPath: projectPrefix + "prompts"},
		{name: "copy sweep deletes a leftover", operation: "copy", side: "forge", failKind: "delete", failPath: updateWorkspaceTestLeftoverPath},
		{name: "install reads the candidate spec", operation: "install", side: "forge", failKind: "read", failPath: forgePrefix + "spec.yaml"},
		{name: "install writes the live spec", operation: "install", side: "forge", failKind: "write", failPath: "spec.yaml"},
		{name: "install deletes a file the candidate lacks", operation: "install", side: "forge", failKind: "delete", failPath: "traceability.json"},
		{name: "install reads the report", operation: "install", side: "forge", failKind: "read", failPath: forgePrefix + updateWorkspaceTestReportPath},
		{name: "install writes the report", operation: "install", side: "forge", failKind: "write", failPath: updateWorkspaceTestReportPath},
		{name: "install reads the report page", operation: "install", side: "forge", failKind: "read", failPath: forgePrefix + updateWorkspaceTestReportHTMLPath},
		{name: "install writes the report page", operation: "install", side: "forge", failKind: "write", failPath: updateWorkspaceTestReportHTMLPath},
		{name: "install lists a candidate folder", operation: "install", side: "forge", failKind: "list", failPath: projectPrefix + "prompts"},
		{name: "install reads a candidate project file", operation: "install", side: "forge", failKind: "read", failPath: projectPrefix + "src/main.ts"},
		{name: "install writes a live project file", operation: "install", side: "project", failKind: "write", failPath: "src/main.ts"},
		{name: "install lists a live folder", operation: "install", side: "project", failKind: "list", failPath: "prompts"},
		{name: "install deletes a live-only file", operation: "install", side: "project", failKind: "delete", failPath: "prompts/old.md"},
		{name: "restore writes the spec", operation: "restore", side: "forge", failKind: "write", failPath: forgePrefix + "spec.yaml"},
		{name: "restore lists the prompts", operation: "restore", side: "forge", failKind: "list", failPath: projectPrefix + "prompts"},
		{name: "restore deletes the lock the version lacks", operation: "restore", side: "forge", failKind: "delete", failPath: projectPrefix + "forge.lock"},
		{name: "delete deletes a listed file", operation: "delete", side: "forge", failKind: "delete", failPath: forgePrefix + "spec.yaml"},
		{name: "delete sweep lists a folder", operation: "delete", side: "forge", failKind: "list", failPath: forgePrefix + "reports"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := updateWorkspaceTestRunWithFault(t, testCase.operation, testCase.side, testCase.failKind, testCase.failPath)

			if !errors.Is(err, testutil.ErrDiskFull) {
				t.Fatalf("expected the raw store error, got %v", err)
			}
		})
	}
}

// TestUpdateWorkspaceRepositoryCopyLiveCopiesNestedFixturesEvalsAndRubrics checks the folders a listing would skip:
// tests/fixtures/<node>/recorded and /mutants, tests/evals and rubrics.
func TestUpdateWorkspaceRepositoryCopyLiveCopiesNestedFixturesEvalsAndRubrics(t *testing.T) {
	forgeStore, projectStore := updateWorkspaceTestSeedLive(t)
	nestedPaths := []string{"tests/fixtures/draft/cases/good_example.json", "tests/fixtures/draft/recorded/calendar.json", "tests/fixtures/draft/mutants/dead_link.json",
		"tests/evals/draft.jsonl", "rubrics/voice.md"}
	for _, nestedPath := range nestedPaths {
		updateWorkspaceTestWrite(t, projectStore, nestedPath, "live")
	}
	repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, projectStore)

	workspace, err := repository.CopyLive(updateWorkspaceTestCandidate(), []string{"draft"})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	for _, nestedPath := range nestedPaths {
		if !updateWorkspaceTestContains(workspace.Files, updateWorkspaceTestCandidateProject+"/"+nestedPath) {
			t.Errorf("expected %s in the candidate files, got %v", nestedPath, workspace.Files)
		}
	}
}
