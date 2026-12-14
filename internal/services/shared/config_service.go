package shared

import (
	"errors"
	"io/fs"
	"log/slog"
	"strings"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

type projectConfigService struct {
	repository  types.ProjectConfigRepository
	logger      *slog.Logger
	currentTime func() time.Time
}

// NewProjectConfigService builds the service on top of config.json in the forge folder.
func NewProjectConfigService(repository types.ProjectConfigRepository, logger *slog.Logger, currentTime func() time.Time) types.ProjectConfigService {
	return &projectConfigService{repository: repository, logger: logger, currentTime: currentTime}
}

// LoadConfig returns the saved config. A missing file is an empty config, so callers can read it before it exists.
func (service *projectConfigService) LoadConfig() (*sharedmodels.ProjectConfig, error) {
	config, err := service.repository.FindProjectConfig()
	if errors.Is(err, fs.ErrNotExist) {
		return emptyProjectConfig(), nil
	}
	if err != nil {
		service.logger.Error("loading the project config failed", "error", err)
		return nil, sharederrors.NewErrLoadingConfig(service.repository.StorageLocation(), err)
	}
	normalizeProjectConfig(config)
	return config, nil
}

// SaveConfig writes the config with the current schema version.
func (service *projectConfigService) SaveConfig(config *sharedmodels.ProjectConfig) error {
	if config == nil {
		config = emptyProjectConfig()
	}
	normalizeProjectConfig(config)
	config.SchemaVersion = sharedmodels.CurrentProjectConfigSchemaVersion
	if err := service.repository.SaveProjectConfig(config); err != nil {
		service.logger.Error("saving the project config failed", "error", err)
		return sharederrors.NewErrSavingConfig(err)
	}
	return nil
}

// EnsureConfig creates config.json when the project does not have one yet; an existing file is kept.
func (service *projectConfigService) EnsureConfig() error {
	exists, err := service.repository.ProjectConfigExists()
	if err != nil {
		return sharederrors.NewErrLoadingConfig(service.repository.StorageLocation(), err)
	}
	if exists {
		return nil
	}
	return service.SaveConfig(emptyProjectConfig())
}

// SetPreferences saves login and persistent inputs, creating the file if needed.
func (service *projectConfigService) SetPreferences(preferences map[string]string) error {
	return service.updateConfig(func(config *sharedmodels.ProjectConfig) error {
		if len(preferences) > 0 && config.Preferences == nil {
			config.Preferences = map[string]string{}
		}
		for key, value := range preferences {
			normalizedKey := strings.ToLower(strings.TrimSpace(key))
			normalizedValue := strings.TrimSpace(value)
			if normalizedKey == "" || normalizedValue == "" {
				continue
			}
			config.Preferences[normalizedKey] = normalizedValue
			switch normalizedKey {
			case intakemodels.FrameworkSlot:
				config.Framework = strings.ToLower(normalizedValue)
			case "model":
				config.Model = normalizedValue
			}
		}
		return nil
	})
}

// RememberAnswer saves one answer, replacing the earlier answer for the same slot or question text.
func (service *projectConfigService) RememberAnswer(answer sharedmodels.ConfigAnswer) error {
	return service.updateConfig(func(config *sharedmodels.ProjectConfig) error {
		remembered := normalizeConfigAnswer(answer)
		if remembered.AnsweredAt == "" {
			remembered.AnsweredAt = service.currentTime().UTC().Format(time.RFC3339)
		}
		config.Answers = withoutMatchingConfigAnswer(config.Answers, remembered)
		config.Answers = append(config.Answers, remembered)
		if remembered.Slot == intakemodels.FrameworkSlot && len(remembered.Values) > 0 {
			config.Framework = strings.ToLower(strings.TrimSpace(remembered.Values[0]))
		}
		return nil
	})
}

// ForgetAnswers removes the saved answers of these slots.
func (service *projectConfigService) ForgetAnswers(slotIDs []string) error {
	if len(slotIDs) == 0 {
		return nil
	}
	return service.updateConfig(func(config *sharedmodels.ProjectConfig) error {
		kept := []sharedmodels.ConfigAnswer{}
		for _, answer := range config.Answers {
			if answer.Slot != "" && IsOneOf(strings.ToLower(answer.Slot), slotIDs) {
				continue
			}
			kept = append(kept, answer)
		}
		config.Answers = kept
		return nil
	})
}

// FindAnswerForSlot returns the saved answer for one slot. A top-level framework or preference also counts.
func (service *projectConfigService) FindAnswerForSlot(slotID string) (sharedmodels.ConfigAnswer, bool, error) {
	config, err := service.LoadConfig()
	if err != nil {
		return sharedmodels.ConfigAnswer{}, false, err
	}
	normalizedSlot := strings.ToLower(strings.TrimSpace(slotID))
	for _, answer := range config.Answers {
		if strings.EqualFold(answer.Slot, normalizedSlot) && len(answer.Values) > 0 {
			return answer, true, nil
		}
	}
	if normalizedSlot == intakemodels.FrameworkSlot && strings.TrimSpace(config.Framework) != "" {
		return sharedmodels.ConfigAnswer{Slot: intakemodels.FrameworkSlot, Values: []string{strings.ToLower(strings.TrimSpace(config.Framework))}}, true, nil
	}
	if value, found := config.Preferences[normalizedSlot]; found && strings.TrimSpace(value) != "" {
		return sharedmodels.ConfigAnswer{Slot: normalizedSlot, Values: []string{strings.TrimSpace(value)}}, true, nil
	}
	return sharedmodels.ConfigAnswer{}, false, nil
}

// FindAnswerToQuestion finds a saved answer whose question text matches.
func (service *projectConfigService) FindAnswerToQuestion(questionText string) (sharedmodels.ConfigAnswer, bool, error) {
	config, err := service.LoadConfig()
	if err != nil {
		return sharedmodels.ConfigAnswer{}, false, err
	}
	wantedText := normalizeConfigQuestion(questionText)
	for _, answer := range config.Answers {
		if wantedText != "" && normalizeConfigQuestion(answer.Question) == wantedText {
			return answer, true, nil
		}
	}
	return sharedmodels.ConfigAnswer{}, false, nil
}

// MoveAnswersToGoal updates the goal of every saved slot answer.
func (service *projectConfigService) MoveAnswersToGoal(goal string) error {
	return service.updateConfig(func(config *sharedmodels.ProjectConfig) error {
		for index := range config.Answers {
			if config.Answers[index].Slot != "" {
				config.Answers[index].Goal = goal
			}
		}
		return nil
	})
}

// RecordDecision adds a stage question and answer to config.json, replacing the same question id and text.
func (service *projectConfigService) RecordDecision(decision sharedmodels.ConfigDecision) error {
	return service.updateConfig(func(config *sharedmodels.ProjectConfig) error {
		recorded := decision
		recorded.ID = strings.TrimSpace(recorded.ID)
		recorded.Question = strings.TrimSpace(recorded.Question)
		recorded.Values = append([]string{}, decision.Values...)
		if recorded.ID == "" {
			recorded.ID = recorded.Slot
		}
		if recorded.ID == "" {
			recorded.ID = recorded.Question
		}
		if recorded.AnsweredAt == "" {
			recorded.AnsweredAt = service.currentTime().UTC().Format(time.RFC3339)
		}
		kept := []sharedmodels.ConfigDecision{}
		for _, earlier := range config.Decisions {
			sameQuestion := earlier.ID == recorded.ID && earlier.Question == recorded.Question
			if sameQuestion {
				continue
			}
			kept = append(kept, earlier)
		}
		config.Decisions = append(append([]sharedmodels.ConfigDecision{}, kept...), recorded)
		return nil
	})
}

// updateConfig reads the current config, lets mutate change it and saves it.
func (service *projectConfigService) updateConfig(mutate func(*sharedmodels.ProjectConfig) error) error {
	config, err := service.LoadConfig()
	if err != nil {
		return err
	}
	if err := mutate(config); err != nil {
		return err
	}
	return service.SaveConfig(config)
}

// emptyProjectConfig is the config of a project that has not saved one yet.
func emptyProjectConfig() *sharedmodels.ProjectConfig {
	return &sharedmodels.ProjectConfig{
		SchemaVersion: sharedmodels.CurrentProjectConfigSchemaVersion,
		Preferences:   map[string]string{},
		Answers:       []sharedmodels.ConfigAnswer{},
		Decisions:     []sharedmodels.ConfigDecision{},
	}
}

// normalizeProjectConfig makes nil slices and maps safe to use and write.
func normalizeProjectConfig(config *sharedmodels.ProjectConfig) {
	if config.Preferences == nil {
		config.Preferences = map[string]string{}
	}
	if config.Answers == nil {
		config.Answers = []sharedmodels.ConfigAnswer{}
	}
	if config.Decisions == nil {
		config.Decisions = []sharedmodels.ConfigDecision{}
	}
}

// normalizeConfigAnswer trims the answer's texts and copies its values.
func normalizeConfigAnswer(answer sharedmodels.ConfigAnswer) sharedmodels.ConfigAnswer {
	normalized := sharedmodels.ConfigAnswer{
		Slot:       strings.ToLower(strings.TrimSpace(answer.Slot)),
		Goal:       strings.TrimSpace(answer.Goal),
		Question:   strings.TrimSpace(answer.Question),
		Values:     append([]string{}, answer.Values...),
		Assumed:    answer.Assumed,
		AnsweredAt: strings.TrimSpace(answer.AnsweredAt),
	}
	return normalized
}

// withoutMatchingConfigAnswer drops the earlier answer the new one replaces.
func withoutMatchingConfigAnswer(answers []sharedmodels.ConfigAnswer, replacement sharedmodels.ConfigAnswer) []sharedmodels.ConfigAnswer {
	kept := []sharedmodels.ConfigAnswer{}
	for _, answer := range answers {
		sameSlot := replacement.Slot != "" && strings.EqualFold(answer.Slot, replacement.Slot)
		sameQuestion := replacement.Slot == "" && answer.Slot == "" && normalizeConfigQuestion(answer.Question) == normalizeConfigQuestion(replacement.Question)
		if sameSlot || sameQuestion {
			continue
		}
		kept = append(kept, answer)
	}
	return kept
}

// normalizeConfigQuestion lower-cases the text and squeezes whitespace runs into one space.
func normalizeConfigQuestion(text string) string {
	return strings.ToLower(strings.Join(strings.Fields(text), " "))
}
