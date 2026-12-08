package cli

import (
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"harness_cli/internal/adapters"
	"harness_cli/internal/models"
)

// optionDescriptionSeparator sits between an option label and its description.
const optionDescriptionSeparator = " — "

// recommendedMark follows an option the question recommends.
const recommendedMark = " (recommended)"

// renderQuestionBlock writes the question text, the why line, the options and the recommended line.
// The answer line is written separately, once per attempt.
func renderQuestionBlock(question models.Question) string {
	var block strings.Builder
	block.WriteString("? " + sanitizeTerminalText(question.Text) + "\n")
	if strings.TrimSpace(question.Why) != "" {
		block.WriteString("  " + sanitizeTerminalText(question.Why) + "\n")
	}
	if isChoiceQuestion(question) {
		block.WriteString(renderOptionLines(question))
	}
	if !isChoiceQuestion(question) && strings.TrimSpace(question.Recommended) != "" {
		block.WriteString("  Recommended: " + sanitizeTerminalText(question.Recommended) + "\n")
	}
	return block.String()
}

// renderOptionLines writes one numbered line per option.
func renderOptionLines(question models.Question) string {
	recommendedValues := adapters.RecommendedValues(question)
	var lines strings.Builder
	for index, option := range question.Options {
		line := "  " + strconv.Itoa(index+1) + ". " + optionLabel(option)
		if strings.TrimSpace(option.Description) != "" {
			line += optionDescriptionSeparator + option.Description
		}
		if containsText(recommendedValues, option.Value) {
			line += recommendedMark
		}
		lines.WriteString(sanitizeTerminalText(line) + "\n")
	}
	return lines.String()
}

// renderAnswerLine writes the prompt the user types after, with the default when there is one.
func renderAnswerLine(question models.Question) string {
	count := strconv.Itoa(len(question.Options))
	var start string
	switch question.Kind {
	case models.QuestionKindSingleChoice:
		start = "Choose 1-" + count
	case models.QuestionKindMultiChoice:
		start = "Choose one or more of 1-" + count + ", separated by commas"
	case models.QuestionKindConfirm:
		start = "Answer yes or no"
	default:
		start = "Answer"
	}
	return sanitizeTerminalText(start+renderDefaultHint(question)) + ": "
}

// renderDefaultHint returns " (Enter = <default>)" or nothing when the question has no default.
func renderDefaultHint(question models.Question) string {
	defaultAnswer, hasDefault := adapters.DefaultAnswer(question)
	if !hasDefault {
		return ""
	}
	if !isChoiceQuestion(question) {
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
	return sanitizeTerminalText("  "+capitaliseFirstLetter(reason)+". Try again.") + "\n"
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

// isChoiceQuestion says whether the question picks from options.
func isChoiceQuestion(question models.Question) bool {
	return question.Kind == models.QuestionKindSingleChoice || question.Kind == models.QuestionKindMultiChoice
}

// optionLabel returns the label the user sees, or the value when the label is blank.
func optionLabel(option models.QuestionOption) string {
	if strings.TrimSpace(option.Label) == "" {
		return option.Value
	}
	return option.Label
}

// labelOfOptionValue returns the label of the option that has this value.
func labelOfOptionValue(question models.Question, value string) string {
	for _, option := range question.Options {
		if option.Value == value {
			return optionLabel(option)
		}
	}
	return value
}

// containsText says whether the list holds the text.
func containsText(texts []string, wanted string) bool {
	for _, text := range texts {
		if text == wanted {
			return true
		}
	}
	return false
}

// capitaliseFirstLetter makes the first letter of text a capital.
func capitaliseFirstLetter(text string) string {
	firstCharacter, size := utf8.DecodeRuneInString(text)
	if size == 0 {
		return text
	}
	return string(unicode.ToUpper(firstCharacter)) + text[size:]
}
