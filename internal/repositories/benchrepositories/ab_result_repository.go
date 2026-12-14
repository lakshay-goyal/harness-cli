package benchrepositories

import (
	"path"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
)

// abResultsFolderName is the folder under the bench output folder that holds every A/B run.
const abResultsFolderName = "ab"

// ABResultPath returns "<outputDirectory>/ab/<run-id>/ab_result.json" as a clean slash path.
func ABResultPath(outputDirectory string, runID string) string {
	return path.Join(outputDirectory, abResultsFolderName, runID, benchmodels.ABResultFileName)
}

type abResultRepository struct {
	projectFileStore types.FileStore
}

// NewABResultRepository stores A/B results in projectFileStore (root = FORGE_PROJECT_DIR), like S67's bench runs.
func NewABResultRepository(projectFileStore types.FileStore) types.ABResultRepository {
	return &abResultRepository{projectFileStore: projectFileStore}
}

// SaveABResult writes the result file; the FileStore makes the write atomic.
func (repository *abResultRepository) SaveABResult(outputDirectory string, result *benchmodels.ABResult) error {
	data, err := sharedrepositories.EncodePrettyJSON(result)
	if err != nil {
		return err
	}
	return repository.projectFileStore.WriteFile(ABResultPath(outputDirectory, result.RunID), data)
}
