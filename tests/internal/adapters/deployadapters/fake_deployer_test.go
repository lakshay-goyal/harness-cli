package deployadapters_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"harness_cli/internal/adapters/deployadapters"
	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// deployerFakeSchedulerFile is the §4.2 shape of deploy/fake_scheduler.json.
type deployerFakeSchedulerFile struct {
	SchemaVersion int                             `json:"schema_version"`
	Entries       map[string]types.SchedulerEntry `json:"entries"`
}

// deployerReadFakeScheduler reads deploy/fake_scheduler.json back from the store.
func deployerReadFakeScheduler(t *testing.T, fileStore types.FileStore) deployerFakeSchedulerFile {
	t.Helper()

	data, err := fileStore.ReadFile(deployadapters.FakeSchedulerFile)
	if err != nil {
		t.Fatalf("expected %s to exist, got %v", deployadapters.FakeSchedulerFile, err)
	}
	var schedulerFile deployerFakeSchedulerFile
	if err := json.Unmarshal(data, &schedulerFile); err != nil {
		t.Fatalf("expected valid JSON, got %v: %s", err, data)
	}
	return schedulerFile
}

// T13 (R38; finder E42): the fake deployer keeps entries keyed by id in deploy/fake_scheduler.json and runs no program;
// installing twice keeps one entry, uninstall removes it, a missing entry is not an error, and a corrupt file or one
// without schema_version is ErrDeployFileCorrupt.
func TestFakeDeployerKeepsEntriesInTheForgeStore(t *testing.T) {
	t.Run("install, replace, uninstall", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		deployer := deployadapters.NewFakeDeployer(fileStore)
		changedEntry := deployerExampleEntry()
		changedEntry.Schedule = "* * * * *"
		otherEntry := deployerExampleEntry()
		otherEntry.ID = "forge-000000000000"

		firstError := deployer.Install(context.Background(), deployerExampleEntry())
		secondError := deployer.Install(context.Background(), changedEntry)
		otherError := deployer.Install(context.Background(), otherEntry)
		afterInstalls := deployerReadFakeScheduler(t, fileStore)
		uninstallError := deployer.Uninstall(context.Background(), deployerExampleEntryID)
		missingError := deployer.Uninstall(context.Background(), "forge-ffffffffffff")
		afterUninstall := deployerReadFakeScheduler(t, fileStore)

		if firstError != nil || secondError != nil || otherError != nil || uninstallError != nil || missingError != nil {
			t.Fatalf("expected no errors, got %v %v %v %v %v", firstError, secondError, otherError, uninstallError, missingError)
		}
		if deployadapters.FakeSchedulerFile != "deploy/fake_scheduler.json" || deployer.Name() != "fake" {
			t.Errorf("expected deploy/fake_scheduler.json and the name fake, got %q and %q", deployadapters.FakeSchedulerFile, deployer.Name())
		}
		if afterInstalls.SchemaVersion != 1 || len(afterInstalls.Entries) != 2 {
			t.Fatalf("expected schema 1 and two entries, got %+v", afterInstalls)
		}
		if afterInstalls.Entries[deployerExampleEntryID].Schedule != "* * * * *" {
			t.Errorf("expected the second install to replace the first, got %+v", afterInstalls.Entries[deployerExampleEntryID])
		}
		if len(afterUninstall.Entries) != 1 {
			t.Errorf("expected one entry left, got %+v", afterUninstall.Entries)
		}
		if _, found := afterUninstall.Entries[otherEntry.ID]; !found {
			t.Errorf("expected the other entry to stay")
		}
	})

	corruptCases := []struct {
		name    string
		content string
	}{
		{name: "not JSON", content: "{"},
		{name: "no schema_version", content: `{"entries":{}}`},
	}
	for _, corruptCase := range corruptCases {
		t.Run(corruptCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if err := fileStore.WriteFile(deployadapters.FakeSchedulerFile, []byte(corruptCase.content)); err != nil {
				t.Fatalf("could not write the file: %v", err)
			}
			deployer := deployadapters.NewFakeDeployer(fileStore)

			err := deployer.Install(context.Background(), deployerExampleEntry())

			var corruptError *deployerrors.ErrDeployFileCorrupt
			if !errors.As(err, &corruptError) || corruptError.File != deployadapters.FakeSchedulerFile {
				t.Errorf("expected ErrDeployFileCorrupt naming %s, got %v", deployadapters.FakeSchedulerFile, err)
			}
		})
	}
}
