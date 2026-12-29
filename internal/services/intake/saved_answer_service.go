package intake

import (
	"errors"
	"io/fs"
	"log/slog"
	"strings"
	"time"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// savedAnswersLocation names the file in error messages.
const savedAnswersLocation = ".forge/config.json"

// errSavedAnswersNewerSchema is the reason a file written by a newer Forge is refused.
var errSavedAnswersNewerSchema = errors.New("the file was written by a newer Forge (schema_version is too high)")

type savedAnswerService struct {
	repository  types.SavedAnswersRepository
	config      types.ProjectConfigService
	logger      *slog.Logger
	currentTime func() time.Time
}

// NewSavedAnswerService builds the service on the answers.json repository.
func NewSavedAnswerService(repository types.SavedAnswersRepository, logger *slog.Logger, currentTime func() time.Time) types.SavedAnswerService {
	return &savedAnswerService{repository: repository, logger: logger, currentTime: currentTime}
}

// NewSavedAnswerServiceWithConfig builds the service on answers.json and mirrors every answer in .forge/config.json,
// which is read first when a question is asked again.
func NewSavedAnswerServiceWithConfig(repository types.SavedAnswersRepository, config types.ProjectConfigService, logger *slog.Logger, currentTime func() time.Time) types.SavedAnswerService {
	return &savedAnswerService{repository: repository, config: config, logger: logger, currentTime: currentTime}
}

// LoadSavedAnswers reads answers.json; a missing file is an empty list, a broken one an error.
func (service *savedAnswerService) LoadSavedAnswers() (*intakemodels.SavedAnswers, error) {
	answers, err := service.repository.FindSavedAnswers()
	if errors.Is(err, fs.ErrNotExist) {
		return &intakemodels.SavedAnswers{SchemaVersion: intakemodels.CurrentSavedAnswersSchemaVersion}, nil
	}
	if err != nil {
		service.logger.Error("loading saved answers failed", "error", err)
		return nil, intakeerrors.NewErrSavedAnswers("load", savedAnswersLocation, err)
	}
	// A newer file would lose its unknown fields when rewritten, so it is refused rather than read.
	if answers.SchemaVersion > intakemodels.CurrentSavedAnswersSchemaVersion {
		service.logger.Error("saved answers have a newer schema version", "schema_version", answers.SchemaVersion)
		return nil, intakeerrors.NewErrSavedAnswers("load", savedAnswersLocation, errSavedAnswersNewerSchema)
	}
	if service.config != nil {
		config, err := service.config.LoadConfig()
		if err != nil {
			return nil, err
		}
		answers.Answers = mergeConfigAnswers(answers.Answers, config.Answers)
	}
	return answers, nil
}

// mergeConfigAnswers adds the answers kept in config.json, which win over an earlier answers.json entry.
func mergeConfigAnswers(saved []intakemodels.SavedAnswer, configAnswers []sharedmodels.ConfigAnswer) []intakemodels.SavedAnswer {
	merged := append([]intakemodels.SavedAnswer{}, saved...)
	for _, configAnswer := range configAnswers {
		replacement := savedAnswerFromConfig(configAnswer)
		kept := []intakemodels.SavedAnswer{}
		for _, earlier := range merged {
			sameSlot := replacement.Slot != "" && earlier.Slot == replacement.Slot
			sameQuestion := replacement.Slot == "" && earlier.Slot == "" && normalizeQuestionText(earlier.Question) == normalizeQuestionText(replacement.Question)
			if sameSlot || sameQuestion {
				continue
			}
			kept = append(kept, earlier)
		}
		merged = append(append([]intakemodels.SavedAnswer{}, kept...), replacement)
	}
	return merged
}

// savedAnswerFromConfig turns one config answer into the intake saved-answer shape.
func savedAnswerFromConfig(answer sharedmodels.ConfigAnswer) intakemodels.SavedAnswer {
	return intakemodels.SavedAnswer{
		Slot: answer.Slot, Goal: answer.Goal, Question: answer.Question, Values: append([]string{}, answer.Values...),
		Assumed: answer.Assumed, AnsweredAt: answer.AnsweredAt,
	}
}

// configAnswerFromSaved turns one saved answer into the config.json shape.
func configAnswerFromSaved(answer intakemodels.SavedAnswer) sharedmodels.ConfigAnswer {
	return sharedmodels.ConfigAnswer{
		Slot: answer.Slot, Goal: answer.Goal, Question: answer.Question, Values: append([]string{}, answer.Values...),
		Assumed: answer.Assumed, AnsweredAt: answer.AnsweredAt,
	}
}

// RememberAnswer loads the answers, replaces or adds this one and saves them. An answer that holds a key is not saved.
func (service *savedAnswerService) RememberAnswer(answer intakemodels.SavedAnswer) error {
	if savedAnswerHoldsKey(answer) {
		service.logger.Warn("an answer that holds a key was not saved", "slot", answer.Slot)
		return service.forgetEarlierAnswer(answer)
	}
	answers, err := service.LoadSavedAnswers()
	if err != nil {
		return err
	}
	newAnswer := intakemodels.SavedAnswer{
		Slot:       answer.Slot,
		Goal:       answer.Goal,
		Question:   strings.TrimSpace(answer.Question),
		Values:     append([]string{}, answer.Values...),
		Assumed:    answer.Assumed,
		AnsweredAt: service.currentTime().UTC().Format(time.RFC3339),
	}
	answers.Answers = withoutMatchingAnswer(answers.Answers, newAnswer)
	answers.Answers = append(answers.Answers, newAnswer)
	if err := service.saveAnswers(answers); err != nil {
		return err
	}
	return service.mirrorAnswerToConfig(newAnswer)
}

// savedAnswerHoldsKey says whether the question or a value holds a key. A question that only mentions a password does
// not count: the accounts question tells the person never to type one, and its answers must be saved.
func savedAnswerHoldsKey(answer intakemodels.SavedAnswer) bool {
	for _, text := range append([]string{answer.Question}, answer.Values...) {
		if shared.HoldsKeyValue(text) {
			return true
		}
	}
	return false
}

// forgetEarlierAnswer drops the answer the person just replaced, so the old one does not come back.
func (service *savedAnswerService) forgetEarlierAnswer(replaced intakemodels.SavedAnswer) error {
	if replaced.Slot != "" {
		return service.ForgetSlotAnswers([]string{replaced.Slot})
	}
	answers, err := service.LoadSavedAnswers()
	if err != nil {
		return err
	}
	keptAnswers := withoutMatchingAnswer(answers.Answers, replaced)
	if len(keptAnswers) == len(answers.Answers) {
		return nil
	}
	answers.Answers = keptAnswers
	return service.saveAnswers(answers)
}

// mirrorAnswerToConfig keeps the same answer in .forge/config.json, the project's central configuration file.
func (service *savedAnswerService) mirrorAnswerToConfig(answer intakemodels.SavedAnswer) error {
	if service.config == nil {
		return nil
	}
	if err := service.config.RememberAnswer(configAnswerFromSaved(answer)); err != nil {
		service.logger.Error("saving the answer in the project config failed", "error", err)
		return intakeerrors.NewErrSavedAnswers("save", ".forge/config.json", err)
	}
	return nil
}

// ForgetSlotAnswers removes every answer whose slot is in the list and saves the rest.
func (service *savedAnswerService) ForgetSlotAnswers(slotIDs []string) error {
	if len(slotIDs) == 0 {
		return nil
	}
	answers, err := service.LoadSavedAnswers()
	if err != nil {
		return err
	}
	keptAnswers := []intakemodels.SavedAnswer{}
	for _, answer := range answers.Answers {
		if answer.Slot != "" && isOneOfIgnoringCase(answer.Slot, slotIDs) {
			continue
		}
		keptAnswers = append(keptAnswers, answer)
	}
	answers.Answers = keptAnswers
	if err := service.saveAnswers(answers); err != nil {
		return err
	}
	if service.config == nil {
		return nil
	}
	if err := service.config.ForgetAnswers(slotIDs); err != nil {
		return intakeerrors.NewErrSavedAnswers("save", ".forge/config.json", err)
	}
	return nil
}

// MoveAnswersToGoal sets the goal of every slot answer to this goal and saves them when one changed.
func (service *savedAnswerService) MoveAnswersToGoal(goal string) error {
	answers, err := service.LoadSavedAnswers()
	if err != nil {
		return err
	}
	changedCount := 0
	for index := range answers.Answers {
		if answers.Answers[index].Slot == "" || answers.Answers[index].Goal == goal {
			continue
		}
		answers.Answers[index].Goal = goal
		changedCount++
	}
	if changedCount == 0 {
		return nil
	}
	if err := service.saveAnswers(answers); err != nil {
		return err
	}
	if service.config == nil {
		return nil
	}
	if err := service.config.MoveAnswersToGoal(goal); err != nil {
		return intakeerrors.NewErrSavedAnswers("save", ".forge/config.json", err)
	}
	return nil
}

// FindAnswerToQuestion looks for a saved answer whose question text matches.
func (service *savedAnswerService) FindAnswerToQuestion(questionText string) (intakemodels.SavedAnswer, bool, error) {
	answers, err := service.LoadSavedAnswers()
	if err != nil {
		return intakemodels.SavedAnswer{}, false, err
	}
	wantedText := normalizeQuestionText(questionText)
	for _, answer := range answers.Answers {
		if wantedText != "" && normalizeQuestionText(answer.Question) == wantedText {
			return answer, true, nil
		}
	}
	return intakemodels.SavedAnswer{}, false, nil
}

// saveAnswers writes the answers with the current schema version.
func (service *savedAnswerService) saveAnswers(answers *intakemodels.SavedAnswers) error {
	answers.SchemaVersion = intakemodels.CurrentSavedAnswersSchemaVersion
	if err := service.repository.SaveSavedAnswers(answers); err != nil {
		service.logger.Error("saving answers failed", "error", err)
		return intakeerrors.NewErrSavedAnswers("save", savedAnswersLocation, err)
	}
	return nil
}

// withoutMatchingAnswer drops the earlier answer the new one replaces: the same slot, or for an answer
// without a slot, the same question text.
func withoutMatchingAnswer(answers []intakemodels.SavedAnswer, newAnswer intakemodels.SavedAnswer) []intakemodels.SavedAnswer {
	keptAnswers := []intakemodels.SavedAnswer{}
	for _, answer := range answers {
		sameSlot := newAnswer.Slot != "" && answer.Slot == newAnswer.Slot
		sameQuestion := newAnswer.Slot == "" && answer.Slot == "" && normalizeQuestionText(answer.Question) == normalizeQuestionText(newAnswer.Question)
		if sameSlot || sameQuestion {
			continue
		}
		keptAnswers = append(keptAnswers, answer)
	}
	return keptAnswers
}

// normalizeQuestionText lower-cases the text and squeezes every run of spaces into one.
func normalizeQuestionText(text string) string {
	return strings.ToLower(strings.Join(strings.Fields(text), " "))
}
