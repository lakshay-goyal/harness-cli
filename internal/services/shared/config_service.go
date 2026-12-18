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

// modelPreference is the preference key that also fills the top-level model.
const modelPreference = "model"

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
// Loading never writes a file, and never fills a blank framework: the FrameworkFinder decides that (D75).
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
	config.Framework = strings.ToLower(strings.TrimSpace(config.Framework))
	return config, nil
}

// SaveConfig writes the config with the current schema version. It never writes a second copy of the framework.
func (service *projectConfigService) SaveConfig(config *sharedmodels.ProjectConfig) error {
	if config == nil {
		config = emptyProjectConfig()
	}
	normalizeProjectConfig(config)
	if config.Framework != "" {
		removeFrameworkCopies(config) // a copy is deleted only once the framework itself is saved
	}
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

// SetPreferences saves login and persistent inputs, creating the file if needed. A saved framework is fixed:
// another value is refused and then nothing of the call is saved.
func (service *projectConfigService) SetPreferences(preferences map[string]string) error {
	return service.updateConfig(func(config *sharedmodels.ProjectConfig) error {
		for key, value := range preferences {
			if err := setPreference(config, strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)); err != nil {
				return err
			}
		}
		return nil
	})
}

// setPreference saves one preference; a blank key or value is skipped, and the framework is fixed once it is saved.
func setPreference(config *sharedmodels.ProjectConfig, key string, value string) error {
	if key == "" {
		return nil
	}
	if setModelPreference(config, key, value) {
		return nil
	}
	if value == "" {
		return nil
	}
	if key == intakemodels.FrameworkSlot {
		return fixFramework(config, value)
	}
	config.Preferences[key] = value
	if key == modelPreference {
		config.Model = value
	}
	return nil
}

// RememberAnswer saves one answer, replacing the earlier answer for the same slot or question text. The framework is
// never saved here: only login, signing and the check before a stage write it (D75). A different framework than the
// saved one is still refused.
func (service *projectConfigService) RememberAnswer(answer sharedmodels.ConfigAnswer) error {
	return service.updateConfig(func(config *sharedmodels.ProjectConfig) error {
		remembered := normalizeConfigAnswer(answer)
		if remembered.Slot == intakemodels.FrameworkSlot {
			if config.Framework == "" {
				return nil
			}
			return fixFramework(config, firstConfigAnswerValue(remembered))
		}
		if remembered.AnsweredAt == "" {
			remembered.AnsweredAt = service.currentTime().UTC().Format(time.RFC3339)
		}
		config.Answers = withoutMatchingConfigAnswer(config.Answers, remembered)
		config.Answers = append(config.Answers, remembered)
		config.Decisions = withoutDecisionsMatchingAnswers(config.Decisions, config.Answers)
		return nil
	})
}

// ForgetAnswers removes the saved answers of these slots. The saved framework cannot be forgotten.
func (service *projectConfigService) ForgetAnswers(slotIDs []string) error {
	if len(slotIDs) == 0 {
		return nil
	}
	return service.updateConfig(func(config *sharedmodels.ProjectConfig) error {
		if config.Framework != "" && IsOneOf(intakemodels.FrameworkSlot, normalizedSlotIDs(slotIDs)) {
			return sharederrors.NewErrFrameworkIsFixed(config.Framework, intakemodels.FrameworkOptions())
		}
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

// FindAnswerForSlot returns the saved answer for one slot. A preference also counts. The framework is read only from
// the top-level framework key.
func (service *projectConfigService) FindAnswerForSlot(slotID string) (sharedmodels.ConfigAnswer, bool, error) {
	config, err := service.LoadConfig()
	if err != nil {
		return sharedmodels.ConfigAnswer{}, false, err
	}
	normalizedSlot := strings.ToLower(strings.TrimSpace(slotID))
	if normalizedSlot == intakemodels.FrameworkSlot {
		return frameworkAnswer(config), config.Framework != "", nil
	}
	for _, answer := range config.Answers {
		if strings.EqualFold(answer.Slot, normalizedSlot) && len(answer.Values) > 0 {
			return answer, true, nil
		}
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
// A decision that repeats an answer already kept in config.Answers updates that answer instead of adding a second copy.
func (service *projectConfigService) RecordDecision(decision sharedmodels.ConfigDecision) error {
	return service.updateConfig(func(config *sharedmodels.ProjectConfig) error {
		recorded := normalizeConfigDecision(decision)
		if recorded.AnsweredAt == "" {
			recorded.AnsweredAt = service.currentTime().UTC().Format(time.RFC3339)
		}
		if answerIndex := matchingConfigAnswerIndex(config.Answers, recorded); answerIndex >= 0 {
			config.Answers[answerIndex].Question = recorded.Question
			config.Answers[answerIndex].Values = recorded.Values
			config.Answers[answerIndex].AnsweredAt = recorded.AnsweredAt
			config.Decisions = withoutDecisionsMatchingAnswers(config.Decisions, config.Answers)
			return nil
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

// normalizeConfigDecision trims a decision, copies its values and fills an id when none is given.
func normalizeConfigDecision(decision sharedmodels.ConfigDecision) sharedmodels.ConfigDecision {
	recorded := decision
	recorded.ID = strings.TrimSpace(recorded.ID)
	recorded.Slot = strings.ToLower(strings.TrimSpace(recorded.Slot))
	recorded.Question = strings.TrimSpace(recorded.Question)
	recorded.Values = append([]string{}, decision.Values...)
	recorded.AnsweredAt = strings.TrimSpace(recorded.AnsweredAt)
	if recorded.ID == "" {
		recorded.ID = recorded.Slot
	}
	if recorded.ID == "" {
		recorded.ID = recorded.Question
	}
	return recorded
}

// matchingConfigAnswerForDecision finds an answer for the decision's slot or question text, in place.
func matchingConfigAnswerIndex(answers []sharedmodels.ConfigAnswer, decision sharedmodels.ConfigDecision) int {
	for index := range answers {
		sameSlot := decision.Slot != "" && strings.EqualFold(answers[index].Slot, decision.Slot)
		sameQuestion := decision.Question != "" && normalizeConfigQuestion(answers[index].Question) == normalizeConfigQuestion(decision.Question)
		if sameSlot || sameQuestion {
			return index
		}
	}
	return -1
}

// withoutDecisionsMatchingAnswers drops every decision that repeats an answer already in config.Answers, so an
// answer lives once. Old config files that kept both load with the duplicate removed.
func withoutDecisionsMatchingAnswers(decisions []sharedmodels.ConfigDecision, answers []sharedmodels.ConfigAnswer) []sharedmodels.ConfigDecision {
	kept := []sharedmodels.ConfigDecision{}
	for _, decision := range decisions {
		if matchingConfigAnswerIndex(answers, decision) >= 0 {
			continue
		}
		kept = append(kept, decision)
	}
	return kept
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

// fixFramework saves the project's framework when none is saved yet. Another framework than the saved one is refused.
func fixFramework(config *sharedmodels.ProjectConfig, requestedFramework string) error {
	framework := strings.ToLower(strings.TrimSpace(requestedFramework))
	if framework == "" || framework == config.Framework {
		return nil
	}
	if config.Framework != "" {
		return sharederrors.NewErrFrameworkIsFixed(config.Framework, intakemodels.FrameworkOptions())
	}
	if err := guardFrameworkIsKnown(framework); err != nil {
		return err
	}
	config.Framework = framework
	return nil
}

// guardFrameworkIsKnown refuses a framework name Forge cannot build and lists the names it can.
func guardFrameworkIsKnown(framework string) error {
	if IsOneOf(framework, intakemodels.FrameworkOptions()) {
		return nil
	}
	return sharederrors.NewErrUnknownFramework(framework, intakemodels.FrameworkOptions())
}

// FindFrameworkCopy returns the framework an old config kept in its preferences or answers, or "". Only the
// FrameworkFinder uses it, and only when no contract exists.
func FindFrameworkCopy(config *sharedmodels.ProjectConfig) string {
	if copied := strings.ToLower(strings.TrimSpace(config.Preferences[intakemodels.FrameworkSlot])); copied != "" {
		return copied
	}
	for _, answer := range config.Answers {
		copied := strings.ToLower(strings.TrimSpace(firstConfigAnswerValue(answer)))
		if strings.EqualFold(answer.Slot, intakemodels.FrameworkSlot) && copied != "" {
			return copied
		}
	}
	return ""
}

// removeFrameworkCopies drops the framework from the preferences and the answers: its only place is the top level.
func removeFrameworkCopies(config *sharedmodels.ProjectConfig) {
	delete(config.Preferences, intakemodels.FrameworkSlot)
	config.Answers = withoutMatchingConfigAnswer(config.Answers, sharedmodels.ConfigAnswer{Slot: intakemodels.FrameworkSlot})
}

// frameworkAnswer is the saved framework in the shape of a slot answer.
func frameworkAnswer(config *sharedmodels.ProjectConfig) sharedmodels.ConfigAnswer {
	return sharedmodels.ConfigAnswer{Slot: intakemodels.FrameworkSlot, Values: []string{config.Framework}}
}

// firstConfigAnswerValue returns the first value of an answer, or "".
func firstConfigAnswerValue(answer sharedmodels.ConfigAnswer) string {
	if len(answer.Values) == 0 {
		return ""
	}
	return answer.Values[0]
}

// normalizedSlotIDs returns the slot ids lower-cased and trimmed.
func normalizedSlotIDs(slotIDs []string) []string {
	normalized := []string{}
	for _, slotID := range slotIDs {
		normalized = append(normalized, strings.ToLower(strings.TrimSpace(slotID)))
	}
	return normalized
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
	config.Model = strings.TrimSpace(config.Model)
	config.Models = sharedmodels.ProjectModels{
		Default:  strings.TrimSpace(config.Models.Default),
		Design:   strings.TrimSpace(config.Models.Design),
		Build:    strings.TrimSpace(config.Models.Build),
		Review:   strings.TrimSpace(config.Models.Review),
		Stronger: strings.TrimSpace(config.Models.Stronger),
	}
	config.Answers = uniqueConfigAnswers(config.Answers)
	config.Decisions = uniqueConfigDecisions(withoutDecisionsMatchingAnswers(config.Decisions, config.Answers))
}

// setModelPreference saves preferences named "models.<job>" into the models block. It reports whether handled.
func setModelPreference(config *sharedmodels.ProjectConfig, key string, value string) bool {
	const prefix = "models."
	if !strings.HasPrefix(key, prefix) {
		return false
	}
	switch strings.TrimPrefix(key, prefix) {
	case ModelJobDefault:
		config.Models.Default = value
	case ModelJobDesign:
		config.Models.Design = value
	case ModelJobBuild:
		config.Models.Build = value
	case ModelJobReview:
		config.Models.Review = value
	case ModelJobStronger:
		config.Models.Stronger = value
	default:
		return false
	}
	return true
}

// uniqueConfigAnswers keeps the last answer for each slot or question text, in answer order.
func uniqueConfigAnswers(answers []sharedmodels.ConfigAnswer) []sharedmodels.ConfigAnswer {
	kept := []sharedmodels.ConfigAnswer{}
	for _, answer := range answers {
		normalized := normalizeConfigAnswer(answer)
		kept = withoutMatchingConfigAnswer(kept, normalized)
		kept = append(kept, normalized)
	}
	return kept
}

// uniqueConfigDecisions keeps the last decision for each id and question pair, in decision order.
func uniqueConfigDecisions(decisions []sharedmodels.ConfigDecision) []sharedmodels.ConfigDecision {
	kept := []sharedmodels.ConfigDecision{}
	for _, decision := range decisions {
		normalized := normalizeConfigDecision(decision)
		filtered := []sharedmodels.ConfigDecision{}
		for _, earlier := range kept {
			if earlier.ID == normalized.ID && earlier.Question == normalized.Question {
				continue
			}
			filtered = append(filtered, earlier)
		}
		filtered = append(filtered, normalized)
		kept = filtered
	}
	return kept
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
