package deployadapters

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/types"
)

// FakeSchedulerFile is where, inside the Forge folder, the fake deployer keeps its entries.
const FakeSchedulerFile = "deploy/fake_scheduler.json"

// fakeSchedulerSchemaVersion is the version of fake_scheduler.json this Forge reads and writes.
const fakeSchedulerSchemaVersion = 1

// fakeSchedulerFile is the content of fake_scheduler.json: entries keyed by id.
type fakeSchedulerFile struct {
	SchemaVersion int                             `json:"schema_version"`
	Entries       map[string]types.SchedulerEntry `json:"entries"`
}

// fakeDeployer keeps entries in the Forge store and runs no program. E2e tests and dry runs use it.
type fakeDeployer struct {
	fileStore types.FileStore
}

// NewFakeDeployer returns a Deployer that keeps its entries in deploy/fake_scheduler.json.
func NewFakeDeployer(fileStore types.FileStore) types.Deployer {
	return &fakeDeployer{fileStore: fileStore}
}

// Name returns "fake".
func (deployer *fakeDeployer) Name() string {
	return "fake"
}

// Install saves the entry, replacing an entry with the same id.
func (deployer *fakeDeployer) Install(ctx context.Context, entry types.SchedulerEntry) error {
	if err := CheckSchedulerEntry(entry); err != nil {
		return err
	}
	schedulerFile, err := deployer.readSchedulerFile()
	if err != nil {
		return err
	}
	schedulerFile.Entries[entry.ID] = entry
	return deployer.saveSchedulerFile(schedulerFile)
}

// Uninstall removes the entry; a missing entry is not an error.
func (deployer *fakeDeployer) Uninstall(ctx context.Context, entryID string) error {
	schedulerFile, err := deployer.readSchedulerFile()
	if err != nil {
		return err
	}
	if _, found := schedulerFile.Entries[entryID]; !found {
		return nil
	}
	delete(schedulerFile.Entries, entryID)
	return deployer.saveSchedulerFile(schedulerFile)
}

// readSchedulerFile loads fake_scheduler.json; a missing file is an empty one.
func (deployer *fakeDeployer) readSchedulerFile() (*fakeSchedulerFile, error) {
	data, err := deployer.fileStore.ReadFile(FakeSchedulerFile)
	if errors.Is(err, fs.ErrNotExist) {
		return &fakeSchedulerFile{SchemaVersion: fakeSchedulerSchemaVersion, Entries: map[string]types.SchedulerEntry{}}, nil
	}
	if err != nil {
		return nil, err
	}
	var schedulerFile fakeSchedulerFile
	if err := json.Unmarshal(data, &schedulerFile); err != nil {
		return nil, deployerrors.NewErrDeployFileCorrupt(FakeSchedulerFile, 0, err.Error())
	}
	if schedulerFile.SchemaVersion < 1 {
		return nil, deployerrors.NewErrDeployFileCorrupt(FakeSchedulerFile, 0, "schema_version is missing")
	}
	if schedulerFile.SchemaVersion > fakeSchedulerSchemaVersion {
		return nil, deployerrors.NewErrUnsupportedDeployFileVersion(FakeSchedulerFile, schedulerFile.SchemaVersion, fakeSchedulerSchemaVersion)
	}
	if schedulerFile.Entries == nil {
		schedulerFile.Entries = map[string]types.SchedulerEntry{}
	}
	return &schedulerFile, nil
}

// saveSchedulerFile writes fake_scheduler.json atomically through the store.
func (deployer *fakeDeployer) saveSchedulerFile(schedulerFile *fakeSchedulerFile) error {
	data, err := json.MarshalIndent(schedulerFile, "", "  ")
	if err != nil {
		return err
	}
	return deployer.fileStore.WriteFile(FakeSchedulerFile, data)
}
