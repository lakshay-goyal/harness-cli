package benchrepositories

import (
	"encoding/json"
	"path"
	"path/filepath"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
)

// BenchContributionsDirectory is the folder under FORGE_DIR that holds every draft contribution.
const BenchContributionsDirectory = "contributions/bench"

// BenchContributionRecordFileName is the file written last; its presence marks a complete draft.
const BenchContributionRecordFileName = "contribution.json"

// BenchContributionFilePath is "contributions/bench/<taskID>/<fileName>".
func BenchContributionFilePath(taskID string, fileName string) string {
	return path.Join(BenchContributionsDirectory, taskID, fileName)
}

type benchContributionRepository struct {
	fileStore types.FileStore
}

// NewBenchContributionRepository creates a BenchContributionRepository on top of any FileStore.
func NewBenchContributionRepository(fileStore types.FileStore) types.BenchContributionRepository {
	return &benchContributionRepository{fileStore: fileStore}
}

// ContributionRecordExists reports whether contribution.json of the draft is on disk.
func (repository *benchContributionRepository) ContributionRecordExists(taskID string) (bool, error) {
	return repository.fileStore.FileExists(BenchContributionFilePath(taskID, BenchContributionRecordFileName))
}

// SaveTaskFile writes task.yaml. The persona and reference spec file names stay blank, so their defaults apply.
func (repository *benchContributionRepository) SaveTaskFile(task *benchmodels.BenchTask) error {
	data, err := sharedrepositories.EncodeYAML(task)
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(BenchContributionFilePath(task.ID, benchmodels.BenchTaskFileName), data)
}

// SavePersonaFile writes persona.yaml of the draft.
func (repository *benchContributionRepository) SavePersonaFile(taskID string, persona *sharedmodels.Persona) error {
	data, err := sharedrepositories.EncodeYAML(persona)
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(BenchContributionFilePath(taskID, benchmodels.DefaultPersonaFileName), data)
}

// SaveContributionRecord writes contribution.json as 2-space-indented JSON with a trailing newline.
func (repository *benchContributionRepository) SaveContributionRecord(record *benchmodels.BenchContribution) error {
	data, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return repository.fileStore.WriteFile(BenchContributionFilePath(record.TaskID, BenchContributionRecordFileName), data)
}

// DeleteDraftFiles removes every file a draft can have. A missing file is fine. It tries every file and
// returns the first error, so one failure never leaves the other files behind.
func (repository *benchContributionRepository) DeleteDraftFiles(taskID string) error {
	draftFileNames := []string{
		benchmodels.BenchTaskFileName,
		benchmodels.DefaultPersonaFileName,
		benchmodels.DefaultReferenceSpecFileName,
		BenchContributionRecordFileName,
	}
	var firstError error
	for _, draftFileName := range draftFileNames {
		err := repository.fileStore.DeleteFile(BenchContributionFilePath(taskID, draftFileName))
		if err != nil && firstError == nil {
			firstError = err
		}
	}
	return firstError
}

// ContributionFolder is the store root joined with contributions/bench/<taskID>, for messages only.
func (repository *benchContributionRepository) ContributionFolder(taskID string) string {
	return filepath.Join(repository.fileStore.RootDirectory(), filepath.FromSlash(BenchContributionsDirectory), taskID)
}
