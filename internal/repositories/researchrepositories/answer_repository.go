package researchrepositories

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"slices"
	"strings"

	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
)

// Answer file paths of the default run, relative to the forge folder.
const (
	ResearchAnswersFile    = "runs/current/work/research/answers.jsonl"
	ResearchUnansweredFile = "runs/current/work/research/unanswered.json"
)

// Answer file paths inside a run's work folder.
const (
	answersWorkFile    = "research/answers.jsonl"
	unansweredWorkFile = "research/unanswered.json"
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
	return sharedrepositories.RunWorkPath(repository.runID, answersWorkFile)
}

// unansweredPath is runs/<run-id>/work/research/unanswered.json.
func (repository *researchAnswerRepository) unansweredPath() string {
	return sharedrepositories.RunWorkPath(repository.runID, unansweredWorkFile)
}

// FindAnswers reads research/answers.jsonl of this run, or of the newest earlier run that has one. Every Forge process
// is a run of its own, so research that stopped goes on in a later run. A missing file returns an empty list. A bad line is
// an error that names the file it is in.
func (repository *researchAnswerRepository) FindAnswers() ([]researchmodels.ResearchAnswer, error) {
	data, pathRead, err := sharedrepositories.ReadRunWorkFile(repository.fileStore, repository.runID, answersWorkFile, "")
	if errors.Is(err, fs.ErrNotExist) {
		return []researchmodels.ResearchAnswer{}, nil
	}
	if err != nil {
		return nil, err
	}
	answers := []researchmodels.ResearchAnswer{}
	for index, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var answer researchmodels.ResearchAnswer
		if err := json.Unmarshal([]byte(line), &answer); err != nil {
			return nil, researcherrors.NewErrResearchFileCorrupt(pathRead, index+1, "cannot decode: "+err.Error(), err)
		}
		answers = append(answers, answer)
	}
	return answers, nil
}

// AppendAnswer appends one answer as a JSON line immediately. The first answer of a run takes the lines of the newest
// earlier run with it, so the new file hides no earlier answer.
func (repository *researchAnswerRepository) AppendAnswer(answer researchmodels.ResearchAnswer) error {
	line, err := json.Marshal(answer)
	if err != nil {
		return err
	}
	if err := sharedrepositories.RegisterRunID(repository.fileStore, repository.runID); err != nil {
		return err
	}
	line = append(line, '\n')
	hasOwnFile, err := repository.fileStore.FileExists(repository.answersPath())
	if err != nil {
		return err
	}
	if hasOwnFile {
		return repository.fileStore.AppendFile(repository.answersPath(), line)
	}
	earlierLines, _, err := sharedrepositories.ReadRunWorkFile(repository.fileStore, repository.runID, answersWorkFile, "")
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return repository.fileStore.WriteFile(repository.answersPath(), slices.Concat(earlierLines, line))
}

// FindUnanswered reads research/unanswered.json of this run, or of the newest earlier run that has one. A missing file
// returns an empty list.
func (repository *researchAnswerRepository) FindUnanswered() ([]researchmodels.ResearchAnswer, error) {
	data, pathRead, err := sharedrepositories.ReadRunWorkFile(repository.fileStore, repository.runID, unansweredWorkFile, "")
	if errors.Is(err, fs.ErrNotExist) {
		return []researchmodels.ResearchAnswer{}, nil
	}
	if err != nil {
		return nil, err
	}
	var answers []researchmodels.ResearchAnswer
	if err := decodeWholeFile(pathRead, data, &answers); err != nil {
		return nil, err
	}
	return answers, nil
}

// ClearAnswers deletes answers.jsonl and unanswered.json of this run and of every earlier run, which a later run would
// read otherwise. Missing files are fine.
func (repository *researchAnswerRepository) ClearAnswers() error {
	runIDs, err := sharedrepositories.ListRunIDs(repository.fileStore)
	if err != nil {
		return err
	}
	for _, runID := range append(runIDs, repository.runID) {
		if err := repository.fileStore.DeleteFile(sharedrepositories.RunWorkPath(runID, answersWorkFile)); err != nil {
			return err
		}
		if err := repository.fileStore.DeleteFile(sharedrepositories.RunWorkPath(runID, unansweredWorkFile)); err != nil {
			return err
		}
	}
	return nil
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
