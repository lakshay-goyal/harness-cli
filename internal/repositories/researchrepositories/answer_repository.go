package researchrepositories

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"

	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
)

// Answer file paths of the default run, relative to the forge folder.
const (
	ResearchAnswersFile    = "runs/current/work/research/answers.jsonl"
	ResearchUnansweredFile = "runs/current/work/research/unanswered.json"
)

type researchAnswerRepository struct {
	fileStore types.FileStore
	runID     string
}

// NewResearchAnswerRepository creates the repository on top of any FileStore.
func NewResearchAnswerRepository(fileStore types.FileStore, runID ...string) types.ResearchAnswerRepository {
	return &researchAnswerRepository{fileStore: fileStore, runID: firstRunID(runID)}
}

// answersPath is runs/<run-id>/work/research/answers.jsonl.
func (repository *researchAnswerRepository) answersPath() string {
	return sharedrepositories.RunWorkPath(repository.runID, "research/answers.jsonl")
}

// unansweredPath is runs/<run-id>/work/research/unanswered.json.
func (repository *researchAnswerRepository) unansweredPath() string {
	return sharedrepositories.RunWorkPath(repository.runID, "research/unanswered.json")
}

// FindAnswers reads research/answers.jsonl; a missing file returns an empty list.
func (repository *researchAnswerRepository) FindAnswers() ([]researchmodels.ResearchAnswer, error) {
	data, err := repository.fileStore.ReadFile(repository.answersPath())
	if errors.Is(err, fs.ErrNotExist) {
		return []researchmodels.ResearchAnswer{}, nil
	}
	if err != nil {
		return nil, err
	}
	answers := []researchmodels.ResearchAnswer{}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var answer researchmodels.ResearchAnswer
		if err := json.Unmarshal([]byte(line), &answer); err != nil {
			return nil, err
		}
		answers = append(answers, answer)
	}
	return answers, nil
}

// AppendAnswer appends one answer as a JSON line immediately.
func (repository *researchAnswerRepository) AppendAnswer(answer researchmodels.ResearchAnswer) error {
	data, err := json.Marshal(answer)
	if err != nil {
		return err
	}
	if err := sharedrepositories.RegisterRunID(repository.fileStore, repository.runID); err != nil {
		return err
	}
	return repository.fileStore.AppendFile(repository.answersPath(), append(data, '\n'))
}

// FindUnanswered reads research/unanswered.json; a missing file returns an empty list.
func (repository *researchAnswerRepository) FindUnanswered() ([]researchmodels.ResearchAnswer, error) {
	data, err := repository.fileStore.ReadFile(repository.unansweredPath())
	if errors.Is(err, fs.ErrNotExist) {
		return []researchmodels.ResearchAnswer{}, nil
	}
	if err != nil {
		return nil, err
	}
	var answers []researchmodels.ResearchAnswer
	if err := json.Unmarshal(data, &answers); err != nil {
		return nil, err
	}
	return answers, nil
}

// ClearAnswers deletes answers.jsonl and unanswered.json; missing files are fine.
func (repository *researchAnswerRepository) ClearAnswers() error {
	if err := repository.fileStore.DeleteFile(repository.answersPath()); err != nil {
		return err
	}
	return repository.fileStore.DeleteFile(repository.unansweredPath())
}

// SaveUnanswered replaces research/unanswered.json with the unknown items.
func (repository *researchAnswerRepository) SaveUnanswered(answers []researchmodels.ResearchAnswer) error {
	if answers == nil {
		answers = []researchmodels.ResearchAnswer{}
	}
	data, err := json.MarshalIndent(answers, "", "  ")
	if err != nil {
		return err
	}
	data = bytes.TrimSpace(data)
	if err := sharedrepositories.RegisterRunID(repository.fileStore, repository.runID); err != nil {
		return err
	}
	return repository.fileStore.WriteFile(repository.unansweredPath(), data)
}
