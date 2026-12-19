package sharedcommands

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/models/sharedmodels"
)

// promptOptionDescriptionSeparator sits between an option label and its description.
const promptOptionDescriptionSeparator = " — "

// promptRecommendedMark follows an option the question recommends.
const promptRecommendedMark = " (recommended)"

// promptTypeYourOwnLine follows the options of a single_choice question that also takes a typed answer.
const promptTypeYourOwnLine = "  Or type your own answer.\n"

// renderQuestionBlock writes the question text, the why line, the options and the recommended line.
// The answer line is written separately, once per attempt.
func renderQuestionBlock(question sharedmodels.Question) string {
	var block strings.Builder
	block.WriteString("? " + sanitizeTerminalText(question.Text) + "\n")
	if strings.TrimSpace(question.Why) != "" {
		block.WriteString("  " + sanitizeTerminalText(question.Why) + "\n")
	}
	if prompteradapters.IsChoiceQuestionKind(question.Kind) {
		block.WriteString(renderOptionLines(question))
	}
	if question.AllowOther {
		block.WriteString(promptTypeYourOwnLine)
	}
	if shouldWriteRecommendedLine(question) {
		block.WriteString("  Recommended: " + sanitizeTerminalText(question.Recommended) + "\n")
	}
	return block.String()
}

// shouldWriteRecommendedLine says whether the recommendation needs its own line: always for a question without
// options, and for a typed-answer choice question whose recommendation is not one of its options.
func shouldWriteRecommendedLine(question sharedmodels.Question) bool {
	if strings.TrimSpace(question.Recommended) == "" {
		return false
	}
	if !prompteradapters.IsChoiceQuestionKind(question.Kind) {
		return true
	}
	_, isAnOption := prompteradapters.MatchQuestionOption(question, question.Recommended)
	return question.AllowOther && !isAnOption
}

// renderOptionLines writes one numbered line per option.
func renderOptionLines(question sharedmodels.Question) string {
	recommendedValues := prompteradapters.RecommendedValues(question)
	var lines strings.Builder
	for index, option := range question.Options {
		line := "  " + strconv.Itoa(index+1) + ". " + prompteradapters.OptionLabel(option)
		if strings.TrimSpace(option.Description) != "" {
			line += promptOptionDescriptionSeparator + option.Description
		}
		if promptTextContains(recommendedValues, option.Value) {
			line += promptRecommendedMark
		}
		lines.WriteString(sanitizeTerminalText(line) + "\n")
	}
	return lines.String()
}

// renderAnswerLine writes the prompt the user types after, with the default when there is one.
func renderAnswerLine(question sharedmodels.Question) string {
	count := strconv.Itoa(len(question.Options))
	var start string
	switch question.Kind {
	case sharedmodels.QuestionKindSingleChoice:
		start = "Choose 1-" + count
	case sharedmodels.QuestionKindMultiChoice:
		start = "Choose one or more of 1-" + count + ", separated by commas"
	case sharedmodels.QuestionKindConfirm:
		start = "Answer yes or no"
	default:
		start = "Answer"
	}
	return sanitizeTerminalText(start+renderDefaultHint(question)) + ": "
}

// renderDefaultHint returns " (Enter = <default>)" or nothing when the question has no default.
func renderDefaultHint(question sharedmodels.Question) string {
	defaultAnswer, hasDefault := prompteradapters.DefaultAnswer(question)
	if !hasDefault {
		return ""
	}
	if !prompteradapters.IsChoiceQuestionKind(question.Kind) {
		return " (Enter = " + question.Default + ")"
	}
	labels := []string{}
	for _, value := range defaultAnswer.Values {
		labels = append(labels, labelOfOptionValue(question, value))
	}
	return " (Enter = " + strings.Join(labels, ", ") + ")"
}

// renderReasonLine writes why the last line was not a valid answer.
func renderReasonLine(reason string) string {
	return sanitizeTerminalText("  "+capitalisePromptReason(reason)+". Try again.") + "\n"
}

// sanitizeTerminalText replaces every control and bidirectional control character with one space.
func sanitizeTerminalText(text string) string {
	cleaned := []rune{}
	for _, character := range text {
		if unicode.IsControl(character) || isBidirectionalControl(character) {
			character = ' '
		}
		cleaned = append(cleaned, character)
	}
	return string(cleaned)
}

// isBidirectionalControl says whether the rune is U+202A to U+202E or U+2066 to U+2069.
func isBidirectionalControl(character rune) bool {
	return (character >= 0x202A && character <= 0x202E) || (character >= 0x2066 && character <= 0x2069)
}

// labelOfOptionValue returns the label of the option that has this value.
func labelOfOptionValue(question sharedmodels.Question, value string) string {
	for _, option := range question.Options {
		if option.Value == value {
			return prompteradapters.OptionLabel(option)
		}
	}
	return value
}

// promptTextContains says whether the list holds the text.
func promptTextContains(texts []string, wanted string) bool {
	for _, text := range texts {
		if text == wanted {
			return true
		}
	}
	return false
}

// capitalisePromptReason makes the first letter of text a capital.
func capitalisePromptReason(text string) string {
	firstCharacter, size := utf8.DecodeRuneInString(text)
	if size == 0 {
		return text
	}
	return string(unicode.ToUpper(firstCharacter)) + text[size:]
}
