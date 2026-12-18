package intakerepositories

import (
	"encoding/json"
	"errors"
	"io/fs"
	"strings"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// savedAnswersFileName is the old answers.json path, still read for two releases.
const savedAnswersFileName = "answers.json"

// configFileName is the new home of saved answers: .forge/config.json.
const configFileName = "config.json"

type savedAnswersRepository struct {
	fileStore types.FileStore
}

// NewSavedAnswersRepository creates a SavedAnswersRepository on top of any FileStore.
func NewSavedAnswersRepository(fileStore types.FileStore) types.SavedAnswersRepository {
	return &savedAnswersRepository{fileStore: fileStore}
}

// SaveSavedAnswers writes the answers into the answers list of config.json, keeping every other config field.
// The old answers.json is never written again.
func (repository *savedAnswersRepository) SaveSavedAnswers(answers *intakemodels.SavedAnswers) error {
	config, err := repository.readOrEmptyConfig()
	if err != nil {
		return err
	}
	config.Answers = make([]sharedmodels.ConfigAnswer, 0, len(answers.Answers))
	for _, answer := range answers.Answers {
		config.Answers = append(config.Answers, sharedmodels.ConfigAnswer{
			Slot: answer.Slot, Goal: answer.Goal, Question: answer.Question,
			Values: append([]string{}, answer.Values...), Assumed: answer.Assumed, AnsweredAt: answer.AnsweredAt,
		})
	}
	config.Decisions = withoutDecisionsMatchingSavedAnswers(config.Decisions, config.Answers)
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(configFileName, append(data, '\n'))
}

// FindSavedAnswers reads config.json first, then the old answers.json, and returns every answer once. When
// config.json holds an answers list, it is authoritative, so a forgotten slot never comes back from answers.json.
func (repository *savedAnswersRepository) FindSavedAnswers() (*intakemodels.SavedAnswers, error) {
	answers := newEmptySavedAnswers()
	config, configErr := repository.readConfig()
	if configErr != nil && !errors.Is(configErr, fs.ErrNotExist) {
		return nil, configErr
	}
	configHasAnswersList := configErr == nil && config.Answers != nil
	legacyFound := false
	if !configHasAnswersList {
		legacyAnswers, found, err := repository.readLegacySavedAnswers()
		if err != nil {
			return nil, err
		}
		if found {
			answers = legacyAnswers
			legacyFound = true
		}
	}
	if configErr == nil {
		answers = applyConfigSavedAnswers(answers, config.Answers, configHasAnswersList)
	}
	if configErr != nil && !legacyFound {
		return nil, fs.ErrNotExist
	}
	return answers, nil
}

func newEmptySavedAnswers() *intakemodels.SavedAnswers {
	return &intakemodels.SavedAnswers{SchemaVersion: intakemodels.CurrentSavedAnswersSchemaVersion, Answers: []intakemodels.SavedAnswer{}}
}

func (repository *savedAnswersRepository) readLegacySavedAnswers() (*intakemodels.SavedAnswers, bool, error) {
	oldData, oldErr := repository.fileStore.ReadFile(savedAnswersFileName)
	if errors.Is(oldErr, fs.ErrNotExist) {
		return nil, false, nil
	}
	if oldErr != nil {
		return nil, false, oldErr
	}
	var oldAnswers intakemodels.SavedAnswers
	if err := json.Unmarshal(oldData, &oldAnswers); err != nil {
		return nil, false, err
	}
	if oldAnswers.Answers == nil {
		oldAnswers.Answers = []intakemodels.SavedAnswer{}
	}
	return &oldAnswers, true, nil
}

func applyConfigSavedAnswers(answers *intakemodels.SavedAnswers, configAnswers []sharedmodels.ConfigAnswer, replace bool) *intakemodels.SavedAnswers {
	if replace {
		answers.Answers = []intakemodels.SavedAnswer{}
	}
	for _, answer := range configAnswers {
		replacement := intakemodels.SavedAnswer{
			Slot: answer.Slot, Goal: answer.Goal, Question: answer.Question,
			Values: append([]string{}, answer.Values...), Assumed: answer.Assumed, AnsweredAt: answer.AnsweredAt,
		}
		answers.Answers = withoutMatchingSavedAnswer(answers.Answers, replacement)
		answers.Answers = append(answers.Answers, replacement)
	}
	return answers
}

// readConfig reads and decodes config.json.
func (repository *savedAnswersRepository) readConfig() (*sharedmodels.ProjectConfig, error) {
	data, err := repository.fileStore.ReadFile(configFileName)
	if err != nil {
		return nil, err
	}
	var config sharedmodels.ProjectConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, err
	}
	return &config, nil
}

// readOrEmptyConfig reads config.json, or returns a fresh version-1 config when it does not exist yet.
func (repository *savedAnswersRepository) readOrEmptyConfig() (*sharedmodels.ProjectConfig, error) {
	config, err := repository.readConfig()
	if errors.Is(err, fs.ErrNotExist) {
		return &sharedmodels.ProjectConfig{
			SchemaVersion: sharedmodels.CurrentProjectConfigSchemaVersion,
			Preferences:   map[string]string{}, Answers: []sharedmodels.ConfigAnswer{}, Decisions: []sharedmodels.ConfigDecision{},
		}, nil
	}
	if err != nil {
		return nil, err
	}
	if config.Preferences == nil {
		config.Preferences = map[string]string{}
	}
	if config.Decisions == nil {
		config.Decisions = []sharedmodels.ConfigDecision{}
	}
	return config, nil
}

// withoutMatchingSavedAnswer drops an earlier answer to the same slot or question text.
func withoutMatchingSavedAnswer(answers []intakemodels.SavedAnswer, replacement intakemodels.SavedAnswer) []intakemodels.SavedAnswer {
	kept := []intakemodels.SavedAnswer{}
	for _, answer := range answers {
		sameSlot := replacement.Slot != "" && answer.Slot == replacement.Slot
		sameQuestion := replacement.Slot == "" && answer.Slot == "" && answer.Question == replacement.Question
		if sameSlot || sameQuestion {
			continue
		}
		kept = append(kept, answer)
	}
	return kept
}

// withoutDecisionsMatchingSavedAnswers drops decisions that repeat a saved answer, as the config service does.
func withoutDecisionsMatchingSavedAnswers(decisions []sharedmodels.ConfigDecision, answers []sharedmodels.ConfigAnswer) []sharedmodels.ConfigDecision {
	kept := []sharedmodels.ConfigDecision{}
	for _, decision := range decisions {
		if decisionRepeatsSavedAnswer(decision, answers) {
			continue
		}
		kept = append(kept, decision)
	}
	return kept
}

// decisionRepeatsSavedAnswer reports whether an answer has the same slot or the same question text.
func decisionRepeatsSavedAnswer(decision sharedmodels.ConfigDecision, answers []sharedmodels.ConfigAnswer) bool {
	decisionSlot := strings.ToLower(strings.TrimSpace(decision.Slot))
	decisionQuestion := strings.ToLower(strings.Join(strings.Fields(decision.Question), " "))
	for _, answer := range answers {
		answerSlot := strings.ToLower(strings.TrimSpace(answer.Slot))
		answerQuestion := strings.ToLower(strings.Join(strings.Fields(answer.Question), " "))
		if decisionSlot != "" && answerSlot == decisionSlot {
			return true
		}
		if decisionQuestion != "" && answerQuestion == decisionQuestion {
			return true
		}
	}
	return false
}
