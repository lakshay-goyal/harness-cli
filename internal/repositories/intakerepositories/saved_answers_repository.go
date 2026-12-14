package intakerepositories

import (
	"encoding/json"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/types"
)

// savedAnswersFileName is where the user's answers live inside the forge folder.
const savedAnswersFileName = "answers.json"

type savedAnswersRepository struct {
	fileStore types.FileStore
}

// NewSavedAnswersRepository creates a SavedAnswersRepository on top of any FileStore.
func NewSavedAnswersRepository(fileStore types.FileStore) types.SavedAnswersRepository {
	return &savedAnswersRepository{fileStore: fileStore}
}

// SaveSavedAnswers writes the answers as pretty JSON to answers.json.
func (repository *savedAnswersRepository) SaveSavedAnswers(answers *intakemodels.SavedAnswers) error {
	data, err := json.MarshalIndent(answers, "", "  ")
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(savedAnswersFileName, data)
}

// FindSavedAnswers reads and decodes answers.json.
func (repository *savedAnswersRepository) FindSavedAnswers() (*intakemodels.SavedAnswers, error) {
	data, err := repository.fileStore.ReadFile(savedAnswersFileName)
	if err != nil {
		return nil, err
	}

	var answers intakemodels.SavedAnswers
	if err := json.Unmarshal(data, &answers); err != nil {
		return nil, err
	}
	return &answers, nil
}
