package deployrepositories

import (
	"encoding/json"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/types"
)

// liveProbeDirectory is the folder inside the Forge folder that holds one record per live read probe.
const liveProbeDirectory = "probes"

type liveProbeRepository struct {
	forgeFileStore types.FileStore
}

// NewLiveProbeRepository creates a LiveProbeRepository on the Forge folder's file store.
func NewLiveProbeRepository(forgeFileStore types.FileStore) types.LiveProbeRepository {
	return &liveProbeRepository{forgeFileStore: forgeFileStore}
}

// SaveLiveProbe writes the record as pretty JSON with a final newline (atomically, through the store).
func (repository *liveProbeRepository) SaveLiveProbe(record *deploymodels.LiveProbeRecord) error {
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return repository.forgeFileStore.WriteFile(repository.LiveProbePath(record.RunID), data)
}

// FindLiveProbe reads one record and checks its schema_version before decoding the rest.
func (repository *liveProbeRepository) FindLiveProbe(runID string) (*deploymodels.LiveProbeRecord, error) {
	recordPath := repository.LiveProbePath(runID)
	data, err := repository.forgeFileStore.ReadFile(recordPath)
	if err != nil {
		return nil, err
	}
	if err := checkLiveProbeVersion(data, recordPath); err != nil {
		return nil, err
	}
	var record deploymodels.LiveProbeRecord
	if err := json.Unmarshal(data, &record); err != nil {
		return nil, deployerrors.NewErrLiveProbeRecordCorrupt(recordPath)
	}
	return &record, nil
}

// LiveProbePath returns where the record of one run lives.
func (repository *liveProbeRepository) LiveProbePath(runID string) string {
	return liveProbeDirectory + "/" + runID + ".json"
}

// checkLiveProbeVersion reads only the schema_version: bad JSON or a missing version is corrupt, a newer one unsupported.
func checkLiveProbeVersion(data []byte, recordPath string) error {
	var versionOnly struct {
		SchemaVersion *int `json:"schema_version"`
	}
	if err := json.Unmarshal(data, &versionOnly); err != nil {
		return deployerrors.NewErrLiveProbeRecordCorrupt(recordPath)
	}
	if versionOnly.SchemaVersion == nil || *versionOnly.SchemaVersion < 1 {
		return deployerrors.NewErrLiveProbeRecordCorrupt(recordPath)
	}
	if *versionOnly.SchemaVersion > deploymodels.CurrentLiveProbeSchemaVersion {
		return deployerrors.NewErrUnsupportedLiveProbeVersion(*versionOnly.SchemaVersion, deploymodels.CurrentLiveProbeSchemaVersion)
	}
	return nil
}
