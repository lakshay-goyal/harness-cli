package intake

import (
	"errors"
	"io/fs"
	"log/slog"
	"strings"
	"time"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/repositories/intakerepositories"
)

// savedAnswersLocation names the file in error messages.
const savedAnswersLocation = ".forge/answers.json"

// errSavedAnswersNewerSchema is the reason a file written by a newer Forge is refused.
var errSavedAnswersNewerSchema = errors.New("the file was written by a newer Forge (schema_version is too high)")

// SavedAnswerService remembers every answer the user gives in .forge/answers.json, so the interview and the
// agent never ask the same question twice. The intake and the agent's ask_user tool both use it.
type SavedAnswerService interface {
	// LoadSavedAnswers returns every saved answer; no file yet means no answers.
	LoadSavedAnswers() (*intakemodels.SavedAnswers, error)
	// RememberAnswer saves the answer with the current time, replacing an earlier answer to the same slot (or,
	// without a slot, the same question text).
	RememberAnswer(answer intakemodels.SavedAnswer) error
	// ForgetSlotAnswers removes the answers of these slots, so the interview asks them again.
	ForgetSlotAnswers(slotIDs []string) error
	// FindAnswerToQuestion finds an earlier answer to the same question text (case and spacing ignored).
	FindAnswerToQuestion(questionText string) (intakemodels.SavedAnswer, bool, error)
	// MoveAnswersToGoal records every slot answer as given for this goal: the user reworded the goal of the same
	// automation, so the answers still hold.
	MoveAnswersToGoal(goal string) error
}

type savedAnswerService struct {
	repository  intakerepositories.SavedAnswersRepository
	logger      *slog.Logger
	currentTime func() time.Time
}

// NewSavedAnswerService builds the service on the answers.json repository.
func NewSavedAnswerService(repository intakerepositories.SavedAnswersRepository, logger *slog.Logger, currentTime func() time.Time) SavedAnswerService {
	return &savedAnswerService{repository: repository, logger: logger, currentTime: currentTime}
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
	return answers, nil
}

// RememberAnswer loads the answers, replaces or adds this one and saves them.
func (service *savedAnswerService) RememberAnswer(answer intakemodels.SavedAnswer) error {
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
	return service.saveAnswers(answers)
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
	return service.saveAnswers(answers)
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
	return service.saveAnswers(answers)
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
