package verifyrepositories

import (
	"path"

	"harness_cli/internal/storage"
)

// HolisticJudgeRecordDirectory is the judge record folder inside FORGE_DIR (06-contracts.md §2).
const HolisticJudgeRecordDirectory = "judge/holistic"

// holisticJudgeRecordExtension is the file extension of one judge record.
const holisticJudgeRecordExtension = ".json"

// HolisticJudgeRepository saves holistic judge records. Simulation files are read with S44's SimulationOutputReader.
type HolisticJudgeRepository interface {
	// SaveVerdictRecord writes the record bytes to judge/holistic/<id>.json and returns a raw store error unchanged.
	SaveVerdictRecord(simulationRunID string, record []byte) error
}

type holisticJudgeRepository struct {
	fileStore storage.FileStore
}

// NewHolisticJudgeRepository creates a HolisticJudgeRepository on the FORGE_DIR file store.
func NewHolisticJudgeRepository(fileStore storage.FileStore) HolisticJudgeRepository {
	return &holisticJudgeRepository{fileStore: fileStore}
}

// SaveVerdictRecord writes the given bytes atomically. The service has already checked the run id (R01).
func (repository *holisticJudgeRepository) SaveVerdictRecord(simulationRunID string, record []byte) error {
	recordPath := path.Join(HolisticJudgeRecordDirectory, simulationRunID+holisticJudgeRecordExtension)
	return repository.fileStore.WriteFile(recordPath, record)
}
