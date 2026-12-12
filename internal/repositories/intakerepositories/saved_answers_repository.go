package intakerepositories

import (
	"encoding/json"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/storage"
)

// savedAnswersFileName is where the user's answers live inside the forge folder.
const savedAnswersFileName = "answers.json"

// SavedAnswersRepository saves and loads answers.json (pretty JSON, atomic WriteFile).
type SavedAnswersRepository interface {
	SaveSavedAnswers(answers *intakemodels.SavedAnswers) error
	// FindSavedAnswers returns the saved answers; a missing file is an error matching fs.ErrNotExist.
	FindSavedAnswers() (*intakemodels.SavedAnswers, error)
}

type savedAnswersRepository struct {
	fileStore storage.FileStore
}

// NewSavedAnswersRepository creates a SavedAnswersRepository on top of any FileStore.
func NewSavedAnswersRepository(fileStore storage.FileStore) SavedAnswersRepository {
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
