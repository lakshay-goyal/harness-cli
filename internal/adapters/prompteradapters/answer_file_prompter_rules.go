package prompteradapters

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
)

// MaxAnswerTextBytes is the longest single answer text (and terminal line) Forge accepts.
const MaxAnswerTextBytes = 65536

// Reason texts shown to the user when an answer is not valid.
const (
	reasonNeedsAnAnswer         = "this question needs an answer"
	reasonPickOneOptionOnly     = "pick one option only"
	reasonLeaveNoEmptyItem      = "leave no empty item between commas"
	reasonAnswerYesOrNo         = "answer yes or no"
	reasonGiveOneAnswerOnly     = "give one answer only"
	ReasonTextIsTooLong         = "is longer than 65536 bytes"
	reasonChoiceNeedsOption     = "a choice question needs at least one option"
	reasonNotOneOfTheOptions    = "\"%s\" is not one of the options"
	reasonKindIsNotKnown        = "kind %q is not single_choice, multi_choice, free_text or confirm"
	reasonOptionHasBlankValue   = "option %d has a blank value"
	reasonOptionValueTwice      = "option value %q appears twice"
	reasonOptionValueComma      = "option value %q contains a comma"
	reasonKindCannotHaveOpts    = "a %s question cannot have options"
	reasonDefaultNotValid       = "default %q is not a valid answer: %s"
	reasonRecommendedNotValid   = "recommended %q is not a valid answer: %s"
	reasonOnlySingleChoiceTyped = "allow_other is only for a single_choice question, not a %s question"
)

// CheckQuestion returns ErrInvalidQuestion when the question breaks a rule of the spec (§4.4).
func CheckQuestion(question sharedmodels.Question) error {
	reason := firstBrokenQuestionRule(question)
	if reason == "" {
		return nil
	}
	return sharederrors.NewErrInvalidQuestion(question.ID, reason)
}

// MatchQuestionOption returns the Value of the option whose value, then label, equals text (trimmed, any case).
func MatchQuestionOption(question sharedmodels.Question, text string) (string, bool) {
	trimmedText := strings.TrimSpace(text)
	if trimmedText == "" {
		return "", false
	}
	for _, option := range question.Options {
		if strings.EqualFold(strings.TrimSpace(option.Value), trimmedText) {
			return option.Value, true
		}
	}
	for _, option := range question.Options {
		if strings.EqualFold(OptionLabel(option), trimmedText) {
			return option.Value, true
		}
	}
	return "", false
}

// OptionAtTypedPosition returns the option that a typed whole number picks by its position (1 to the number of
// options), and true. A text that matches an option value or label is that option, not a position. When an option
// value is itself a whole number (3, 5, 10 days) and the question takes a typed answer, a typed number is never a
// position: the person means the value. A closed question keeps reading a number no value matches as a position.
func OptionAtTypedPosition(question sharedmodels.Question, text string) (string, bool) {
	trimmed := strings.TrimSpace(text)
	if _, matches := MatchQuestionOption(question, trimmed); matches || (question.AllowOther && hasWholeNumberOption(question)) {
		return "", false
	}
	position, err := strconv.Atoi(trimmed)
	if err != nil || position < 1 || position > len(question.Options) {
		return "", false
	}
	return question.Options[position-1].Value, true
}

// hasWholeNumberOption reports whether one option value is a whole number.
func hasWholeNumberOption(question sharedmodels.Question) bool {
	for _, option := range question.Options {
		if _, err := strconv.Atoi(strings.TrimSpace(option.Value)); err == nil {
			return true
		}
	}
	return false
}

// ResolveAnswerTexts turns typed texts into normalised answer values, or returns ErrInvalidAnswer.
// It is the non-person answer path, so a confirm question accepts only yes or no.
func ResolveAnswerTexts(question sharedmodels.Question, texts []string) ([]string, error) {
	if err := guardAnswerTextLengths(question, texts); err != nil {
		return nil, err
	}
	switch question.Kind {
	case sharedmodels.QuestionKindSingleChoice:
		return resolveSingleChoiceTexts(question, texts)
	case sharedmodels.QuestionKindMultiChoice:
		return resolveMultiChoiceTexts(question, texts)
	case sharedmodels.QuestionKindConfirm:
		return resolveConfirmTexts(question, texts)
	case sharedmodels.QuestionKindFreeText:
		return resolveFreeTexts(question, texts)
	}
	return nil, sharederrors.NewErrInvalidQuestion(question.ID, fmt.Sprintf(reasonKindIsNotKnown, question.Kind))
}

// ResolvePersonAnswerTexts resolves a person's typed answer: like ResolveAnswerTexts, but a confirm question
// also accepts "use N" so Go can read a difficulty change typed at the signing question.
func ResolvePersonAnswerTexts(question sharedmodels.Question, texts []string) ([]string, error) {
	if err := guardAnswerTextLengths(question, texts); err != nil {
		return nil, err
	}
	if question.Kind == sharedmodels.QuestionKindConfirm && len(texts) == 1 {
		fields := strings.Fields(strings.ToLower(strings.TrimSpace(texts[0])))
		if len(fields) == 2 && fields[0] == "use" {
			if number, err := strconv.Atoi(fields[1]); err == nil && number >= 1 && number <= 5 {
				return []string{"use " + strconv.Itoa(number)}, nil
			}
		}
	}
	return ResolveAnswerTexts(question, texts)
}

// guardAnswerTextLengths refuses any answer text over the size limit.
func guardAnswerTextLengths(question sharedmodels.Question, texts []string) error {
	for _, text := range texts {
		if len(text) > MaxAnswerTextBytes {
			return sharederrors.NewErrInvalidAnswer(question.ID, text, ReasonTextIsTooLong)
		}
	}
	return nil
}

// DefaultAnswer returns the default answer and true, or false when the question has no default.
func DefaultAnswer(question sharedmodels.Question) (sharedmodels.Answer, bool) {
	if strings.TrimSpace(question.Default) == "" {
		return sharedmodels.Answer{}, false
	}
	values, err := ResolveAnswerTexts(question, SplitQuestionText(question, question.Default))
	if err != nil {
		// CheckQuestion proves the default resolves, so this only happens for an unchecked question.
		return sharedmodels.Answer{}, false
	}
	return sharedmodels.Answer{QuestionID: question.ID, Values: values, UsedDefault: true}, true
}

// SplitQuestionText splits a default, recommended or typed text into the texts of its kind:
// split on commas for multi_choice, one text for every other kind.
func SplitQuestionText(question sharedmodels.Question, text string) []string {
	if question.Kind == sharedmodels.QuestionKindMultiChoice {
		return strings.Split(text, sharedmodels.MultiChoiceSeparator)
	}
	return []string{text}
}

// RecommendedValues returns the option values the question recommends, or nil when it has none.
func RecommendedValues(question sharedmodels.Question) []string {
	if strings.TrimSpace(question.Recommended) == "" {
		return nil
	}
	values, err := ResolveAnswerTexts(question, SplitQuestionText(question, question.Recommended))
	if err != nil {
		return nil
	}
	return values
}

// firstBrokenQuestionRule returns the reason of the first broken rule, or "" when all hold.
func firstBrokenQuestionRule(question sharedmodels.Question) string {
	if strings.TrimSpace(question.ID) == "" {
		return "id is blank"
	}
	if strings.TrimSpace(question.Text) == "" {
		return "text is blank"
	}
	if !isQuestionKindKnown(question.Kind) {
		return fmt.Sprintf(reasonKindIsNotKnown, question.Kind)
	}
	if question.AllowOther && question.Kind != sharedmodels.QuestionKindSingleChoice {
		return fmt.Sprintf(reasonOnlySingleChoiceTyped, question.Kind)
	}
	if reason := brokenOptionRule(question); reason != "" {
		return reason
	}
	return brokenDefaultOrRecommendedRule(question)
}

// isQuestionKindKnown says whether the kind is one of the four kinds.
func isQuestionKindKnown(kind string) bool {
	return kind == sharedmodels.QuestionKindSingleChoice || kind == sharedmodels.QuestionKindMultiChoice ||
		kind == sharedmodels.QuestionKindFreeText || kind == sharedmodels.QuestionKindConfirm
}

// IsChoiceQuestionKind says whether the kind picks from options.
func IsChoiceQuestionKind(kind string) bool {
	return kind == sharedmodels.QuestionKindSingleChoice || kind == sharedmodels.QuestionKindMultiChoice
}

// brokenOptionRule checks rules 4 to 8, the rules about options.
func brokenOptionRule(question sharedmodels.Question) string {
	if !IsChoiceQuestionKind(question.Kind) {
		if len(question.Options) > 0 {
			return fmt.Sprintf(reasonKindCannotHaveOpts, question.Kind)
		}
		return ""
	}
	if len(question.Options) == 0 {
		return reasonChoiceNeedsOption
	}
	seenValues := map[string]bool{}
	for index, option := range question.Options {
		value := strings.TrimSpace(option.Value)
		if value == "" {
			return fmt.Sprintf(reasonOptionHasBlankValue, index+1)
		}
		if seenValues[strings.ToLower(value)] {
			return fmt.Sprintf(reasonOptionValueTwice, option.Value)
		}
		seenValues[strings.ToLower(value)] = true
		if question.Kind == sharedmodels.QuestionKindMultiChoice && strings.Contains(option.Value, sharedmodels.MultiChoiceSeparator) {
			return fmt.Sprintf(reasonOptionValueComma, option.Value)
		}
	}
	return ""
}

// brokenDefaultOrRecommendedRule checks rules 9 and 10. A single_choice question with AllowOther takes any
// non-blank text as an answer, so its default and recommendation need not be options.
func brokenDefaultOrRecommendedRule(question sharedmodels.Question) string {
	if strings.TrimSpace(question.Default) != "" {
		_, err := ResolveAnswerTexts(question, SplitQuestionText(question, question.Default))
		if err != nil {
			return fmt.Sprintf(reasonDefaultNotValid, question.Default, InvalidAnswerReason(err))
		}
	}
	if strings.TrimSpace(question.Recommended) != "" {
		_, err := ResolveAnswerTexts(question, SplitQuestionText(question, question.Recommended))
		if err != nil {
			return fmt.Sprintf(reasonRecommendedNotValid, question.Recommended, InvalidAnswerReason(err))
		}
	}
	return ""
}

// InvalidAnswerReason returns the reason text of an ErrInvalidAnswer, or the error text for any other error.
func InvalidAnswerReason(err error) string {
	var invalidAnswer *sharederrors.ErrInvalidAnswer
	if errors.As(err, &invalidAnswer) {
		return invalidAnswer.Reason
	}
	return err.Error()
}

// OptionLabel returns the label the user sees, or the value when the label is blank.
func OptionLabel(option sharedmodels.QuestionOption) string {
	label := strings.TrimSpace(option.Label)
	if label == "" {
		return strings.TrimSpace(option.Value)
	}
	return label
}

// resolveSingleChoiceTexts checks one text against the options. A text that matches an option gives that option's
// value; any other text is refused, unless the question allows a typed answer (AllowOther): then the trimmed text
// itself is the value.
func resolveSingleChoiceTexts(question sharedmodels.Question, texts []string) ([]string, error) {
	if len(texts) > 1 {
		return nil, sharederrors.NewErrInvalidAnswer(question.ID, strings.Join(texts, ", "), reasonPickOneOptionOnly)
	}
	if len(texts) == 0 || strings.TrimSpace(texts[0]) == "" {
		return nil, sharederrors.NewErrInvalidAnswer(question.ID, "", reasonNeedsAnAnswer)
	}
	value, found := MatchQuestionOption(question, texts[0])
	if found {
		return []string{value}, nil
	}
	if question.AllowOther {
		return []string{strings.TrimSpace(texts[0])}, nil
	}
	return nil, questionNotOneOfTheOptions(question, texts[0])
}

// resolveMultiChoiceTexts checks several texts against the options and returns them in option order.
func resolveMultiChoiceTexts(question sharedmodels.Question, texts []string) ([]string, error) {
	pickedValues := map[string]bool{}
	blankCount := 0
	for _, text := range texts {
		if strings.TrimSpace(text) == "" {
			blankCount++
			continue
		}
		value, found := MatchQuestionOption(question, text)
		if !found {
			return nil, questionNotOneOfTheOptions(question, text)
		}
		pickedValues[value] = true
	}
	if blankCount == len(texts) {
		return nil, sharederrors.NewErrInvalidAnswer(question.ID, "", reasonNeedsAnAnswer)
	}
	if blankCount > 0 {
		return nil, sharederrors.NewErrInvalidAnswer(question.ID, strings.Join(texts, sharedmodels.MultiChoiceSeparator), reasonLeaveNoEmptyItem)
	}
	return pickedValuesInOptionOrder(question, pickedValues), nil
}

// pickedValuesInOptionOrder lists the picked option values in the order the options are defined.
func pickedValuesInOptionOrder(question sharedmodels.Question, pickedValues map[string]bool) []string {
	orderedValues := []string{}
	for _, option := range question.Options {
		if pickedValues[option.Value] {
			orderedValues = append(orderedValues, option.Value)
		}
	}
	return orderedValues
}

// resolveConfirmTexts turns y, yes, n or no into yes or no.
func resolveConfirmTexts(question sharedmodels.Question, texts []string) ([]string, error) {
	if len(texts) > 1 {
		return nil, sharederrors.NewErrInvalidAnswer(question.ID, strings.Join(texts, ", "), reasonGiveOneAnswerOnly)
	}
	if len(texts) == 0 || strings.TrimSpace(texts[0]) == "" {
		return nil, sharederrors.NewErrInvalidAnswer(question.ID, "", reasonNeedsAnAnswer)
	}
	lowerText := strings.ToLower(strings.TrimSpace(texts[0]))
	switch lowerText {
	case "y", "yes":
		return []string{sharedmodels.ConfirmAnswerYes}, nil
	case "n", "no":
		return []string{sharedmodels.ConfirmAnswerNo}, nil
	}
	return nil, sharederrors.NewErrInvalidAnswer(question.ID, texts[0], reasonAnswerYesOrNo)
}

// resolveFreeTexts accepts exactly one non-blank text and trims it.
func resolveFreeTexts(question sharedmodels.Question, texts []string) ([]string, error) {
	if len(texts) > 1 {
		return nil, sharederrors.NewErrInvalidAnswer(question.ID, strings.Join(texts, ", "), reasonGiveOneAnswerOnly)
	}
	if len(texts) == 0 || strings.TrimSpace(texts[0]) == "" {
		return nil, sharederrors.NewErrInvalidAnswer(question.ID, "", reasonNeedsAnAnswer)
	}
	return []string{strings.TrimSpace(texts[0])}, nil
}

// questionNotOneOfTheOptions builds the error for a text that matches no option.
func questionNotOneOfTheOptions(question sharedmodels.Question, text string) error {
	return sharederrors.NewErrInvalidAnswer(question.ID, text, fmt.Sprintf(reasonNotOneOfTheOptions, strings.TrimSpace(text)))
}
