package deployrepositories_test

import (
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"

	deployrepositories "harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/storage"
)

// deployApprovalRunID is the run id of the S27 §4.6 example.
const deployApprovalRunID = "run-20261201T180000-0a1b2c"

// deployApprovalPath is approvals/<run id>.json of the S27 example.
const deployApprovalPath = "approvals/" + deployApprovalRunID + ".json"

// deployS27ApprovalExample is the S27 §4.6 approvals file example, byte for byte.
const deployS27ApprovalExample = `{ "schema_version": 1, "run_id": "run-20261201T180000-0a1b2c",
  "entries": [ { "node_id": "approve", "status": "pending", "channel": "cli",
    "summary": "would post to x: \"Shipping notes for week 49\"",
    "payload": { "text": "Shipping notes for week 49" },
    "requested_at": "2026-12-01T18:00:03.000Z", "timeout_at": "2026-12-02T18:00:03.000Z" } ] }`

// deployWriteApprovalText writes raw text to approvals/<run id>.json.
func deployWriteApprovalText(t *testing.T, fileStore types.FileStore, runID string, text string) {
	t.Helper()

	if err := fileStore.WriteFile("approvals/"+runID+".json", []byte(text)); err != nil {
		t.Fatalf("could not write the approval file: %v", err)
	}
}

// T04 (R27, R28, R34; E35): the S27 example parses; saving sorts entries by node_id; listing returns run ids of *.json
// files only, sorted; a missing file is fs.ErrNotExist and a missing folder lists empty; version 2 is
// ErrUnsupportedDeployFileVersion.
func TestApprovalRepositoryReadsS27FilesAndSavesSorted(t *testing.T) {
	t.Run("S27 example parses", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		deployWriteApprovalText(t, fileStore, deployApprovalRunID, deployS27ApprovalExample)

		approvalFile, err := deployrepositories.NewApprovalRepository(fileStore).FindApprovalFile(deployApprovalRunID)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if approvalFile.RunID != deployApprovalRunID || len(approvalFile.Entries) != 1 {
			t.Fatalf("expected one entry of the run, got %+v", approvalFile)
		}
		entry := approvalFile.Entries[0]
		if entry.NodeID != "approve" || entry.Status != deploymodels.ApprovalStatusPending || entry.Channel != "cli" ||
			entry.Summary != `would post to x: "Shipping notes for week 49"` || entry.TimeoutAt != "2026-12-02T18:00:03.000Z" ||
			!strings.Contains(string(entry.Payload), "Shipping notes for week 49") {
			t.Errorf("unexpected entry %+v", entry)
		}
	})

	t.Run("save sorts by node_id", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		repository := deployrepositories.NewApprovalRepository(fileStore)
		approvalFile := &deploymodels.ApprovalFile{SchemaVersion: 1, RunID: deployApprovalRunID, Entries: []deploymodels.ApprovalEntry{
			{NodeID: "approve_li", Status: deploymodels.ApprovalStatusPending, Channel: "cli", Payload: []byte(`{"a":1}`), RequestedAt: "2026-12-01T18:00:04.000Z", TimeoutAt: "2026-12-02T18:00:04.000Z"},
			{NodeID: "approve", Status: deploymodels.ApprovalStatusApproved, Channel: "cli", Payload: []byte(`{"a":2}`), RequestedAt: "2026-12-01T18:00:03.000Z", TimeoutAt: "2026-12-02T18:00:03.000Z",
				DecidedAt: "2026-12-01T18:10:00.000Z", DecidedBy: deploymodels.ApprovalDeciderCLI},
		}}

		saveError := repository.SaveApprovalFile(approvalFile)
		foundFile, findError := repository.FindApprovalFile(deployApprovalRunID)

		if saveError != nil || findError != nil {
			t.Fatalf("expected no errors, got %v and %v", saveError, findError)
		}
		nodeIDs := []string{foundFile.Entries[0].NodeID, foundFile.Entries[1].NodeID}
		if !reflect.DeepEqual(nodeIDs, []string{"approve", "approve_li"}) {
			t.Errorf("expected entries sorted by node_id, got %v", nodeIDs)
		}
		if foundFile.Entries[0].DecidedBy != "cli" || foundFile.Entries[0].DecidedAt != "2026-12-01T18:10:00.000Z" {
			t.Errorf("expected the decision kept, got %+v", foundFile.Entries[0])
		}
	})

	t.Run("list run ids", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		repository := deployrepositories.NewApprovalRepository(fileStore)
		emptyIDs, emptyError := repository.ListApprovalRunIDs()
		deployWriteApprovalText(t, fileStore, "run-20261202T090000-bbbbbb", `{"schema_version":1,"run_id":"run-20261202T090000-bbbbbb","entries":[]}`)
		deployWriteApprovalText(t, fileStore, deployApprovalRunID, deployS27ApprovalExample)
		if err := fileStore.WriteFile("approvals/notes.txt", []byte("not an approval")); err != nil {
			t.Fatalf("could not write notes.txt: %v", err)
		}

		runIDs, err := repository.ListApprovalRunIDs()

		if emptyError != nil || len(emptyIDs) != 0 {
			t.Errorf("expected a missing folder to list empty, got %v (%v)", emptyIDs, emptyError)
		}
		if err != nil || !reflect.DeepEqual(runIDs, []string{deployApprovalRunID, "run-20261202T090000-bbbbbb"}) {
			t.Errorf("expected the two run ids sorted, got %v (%v)", runIDs, err)
		}
	})

	t.Run("missing file", func(t *testing.T) {
		_, err := deployrepositories.NewApprovalRepository(storage.NewMemoryFileStore()).FindApprovalFile(deployApprovalRunID)

		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("expected fs.ErrNotExist, got %v", err)
		}
	})

	t.Run("newer version (E35)", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		deployWriteApprovalText(t, fileStore, deployApprovalRunID, strings.Replace(deployS27ApprovalExample, `"schema_version": 1`, `"schema_version": 2`, 1))

		_, err := deployrepositories.NewApprovalRepository(fileStore).FindApprovalFile(deployApprovalRunID)

		var versionError *deployerrors.ErrUnsupportedDeployFileVersion
		if !errors.As(err, &versionError) || versionError.File != deployApprovalPath || versionError.Found != 2 {
			t.Errorf("expected ErrUnsupportedDeployFileVersion naming %s, got %v", deployApprovalPath, err)
		}
	})
}

// T62 (R27, R30, R34, §4.1; finder E37): an approval file Forge cannot trust fails closed as ErrDeployFileCorrupt naming
// it: a run_id other than the file name, two entries for one node, an unknown status, or a time that does not parse.
// An entry without a payload still saves as valid JSON.
func TestApprovalRepositoryRejectsInconsistentApprovalFiles(t *testing.T) {
	pendingEntry := `{"node_id":"approve","status":"pending","channel":"cli","summary":"s","payload":{},"requested_at":"2026-12-01T18:00:03.000Z","timeout_at":"2026-12-02T18:00:03.000Z"}`
	testCases := []struct {
		name    string
		content string
	}{
		{name: "run_id differs from the file name", content: `{"schema_version":1,"run_id":"run-20261201T180000-ffffff","entries":[` + pendingEntry + `]}`},
		{name: "duplicate node ids", content: `{"schema_version":1,"run_id":"` + deployApprovalRunID + `","entries":[` + pendingEntry + `,` + pendingEntry + `]}`},
		{name: "unknown status", content: `{"schema_version":1,"run_id":"` + deployApprovalRunID + `","entries":[` + strings.Replace(pendingEntry, `"pending"`, `"maybe"`, 1) + `]}`},
		{name: "timeout_at does not parse", content: `{"schema_version":1,"run_id":"` + deployApprovalRunID + `","entries":[` + strings.Replace(pendingEntry, `"2026-12-02T18:00:03.000Z"`, `"tomorrow"`, 1) + `]}`},
		{name: "requested_at does not parse", content: `{"schema_version":1,"run_id":"` + deployApprovalRunID + `","entries":[` + strings.Replace(pendingEntry, `"2026-12-01T18:00:03.000Z"`, `""`, 1) + `]}`},
		{name: "no schema_version", content: `{"run_id":"` + deployApprovalRunID + `","entries":[]}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			deployWriteApprovalText(t, fileStore, deployApprovalRunID, testCase.content)

			_, err := deployrepositories.NewApprovalRepository(fileStore).FindApprovalFile(deployApprovalRunID)

			var corruptError *deployerrors.ErrDeployFileCorrupt
			if !errors.As(err, &corruptError) || corruptError.File != deployApprovalPath {
				t.Errorf("expected ErrDeployFileCorrupt naming %s, got %v", deployApprovalPath, err)
			}
		})
	}

	t.Run("entry without payload saves", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		repository := deployrepositories.NewApprovalRepository(fileStore)
		approvalFile := &deploymodels.ApprovalFile{SchemaVersion: 1, RunID: deployApprovalRunID, Entries: []deploymodels.ApprovalEntry{
			{NodeID: "approve", Status: deploymodels.ApprovalStatusPending, Channel: "cli", Payload: []byte{}, RequestedAt: "2026-12-01T18:00:03.000Z", TimeoutAt: "2026-12-02T18:00:03.000Z"},
		}}

		saveError := repository.SaveApprovalFile(approvalFile)
		_, findError := repository.FindApprovalFile(deployApprovalRunID)

		if saveError != nil || findError != nil {
			t.Errorf("expected an empty payload to save and read back, got %v and %v", saveError, findError)
		}
	})
}
