package researchrepositories

import (
	"errors"
	"io/fs"
	"sort"
	"strings"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
)

type earlierWorkflowRepository struct {
	fileStore types.FileStore
}

// NewEarlierWorkflowRepository reads the project's earlier workflows from the forge folder.
func NewEarlierWorkflowRepository(fileStore types.FileStore) types.EarlierWorkflowRepository {
	return &earlierWorkflowRepository{fileStore: fileStore}
}

// FindEarlierWorkflows returns the picked spec.yaml and every kept design/previous/*.yaml, in path order.
// Missing files mean there is no earlier workflow yet.
func (repository *earlierWorkflowRepository) FindEarlierWorkflows() ([]researchmodels.EarlierWorkflow, error) {
	paths := []string{designmodels.DefaultSpecPath}
	previousFiles, err := repository.fileStore.ListFiles("design/previous")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	sort.Strings(previousFiles)
	paths = append(paths, previousFiles...)
	workflows := []researchmodels.EarlierWorkflow{}
	for _, filePath := range paths {
		if !strings.HasSuffix(filePath, ".yaml") {
			continue
		}
		data, readErr := repository.fileStore.ReadFile(filePath)
		if errors.Is(readErr, fs.ErrNotExist) {
			continue
		}
		if readErr != nil {
			return nil, readErr
		}
		var spec designmodels.WorkflowSpec
		if decodeErr := sharedrepositories.DecodeYAMLStrict(data, &spec); decodeErr != nil {
			continue // an old or hand-edited spec is skipped, never a reason to stop research
		}
		workflows = append(workflows, researchmodels.EarlierWorkflow{ID: earlierWorkflowID(filePath, spec), Spec: &spec})
	}
	return workflows, nil
}

// earlierWorkflowID names an earlier workflow by its spec id or its file name.
func earlierWorkflowID(filePath string, spec designmodels.WorkflowSpec) string {
	if strings.TrimSpace(spec.ID) != "" {
		return strings.TrimSpace(spec.ID)
	}
	trimmed := strings.TrimPrefix(strings.TrimPrefix(filePath, "design/previous/"), "./")
	return strings.TrimSuffix(strings.TrimSuffix(trimmed, ".yaml"), ".yml")
}
