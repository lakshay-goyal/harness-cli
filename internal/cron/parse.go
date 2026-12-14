package cron

import (
	"fmt"
	"strings"
	"unicode"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// The first words a user types to choose a schedule form.
const (
	keywordDaily   = "daily"
	keywordWeekday = "weekday"
	keywordEvery   = "every"
)

// cronFieldCount is the number of fields in a classic cron expression.
const cronFieldCount = 5

// Parse reads a schedule expression: five cron fields, "daily HH:MM", "weekday HH:MM",
// or "every N minutes|hours". On a bad expression it returns an *apperrors.ErrInvalidSchedule.
func Parse(expression string) (types.Schedule, error) {
	// 1. Trim, then reject blank or too long input.
	trimmedExpression := strings.Trim(expression, " \t")
	if strings.TrimSpace(expression) == "" {
		return types.Schedule{}, sharederrors.NewErrInvalidSchedule(expression, FieldExpression, KindEmpty, "the schedule is blank")
	}
	if len(trimmedExpression) > maxExpressionLength {
		return types.Schedule{}, sharederrors.NewErrInvalidSchedule(trimmedExpression, FieldExpression, KindTooLong, fmt.Sprintf("the schedule is longer than %d bytes", maxExpressionLength))
	}

	// 2. Split into words; only spaces and tabs may separate them.
	if err := guardOnlySpacesAndTabsSeparate(trimmedExpression); err != nil {
		return types.Schedule{}, err
	}
	words := strings.FieldsFunc(trimmedExpression, isSpaceOrTab)
	joinedExpression := strings.Join(words, " ")

	// 3. Send the words to the reader that knows this form.
	firstWord := strings.ToLower(words[0])
	if firstWord == keywordDaily || firstWord == keywordWeekday {
		return parseDailyOrWeekday(joinedExpression, words)
	}
	if firstWord == keywordEvery {
		return parseEvery(joinedExpression, words)
	}
	if strings.HasPrefix(firstWord, "@") {
		reason := `macros like @daily are not supported; use "daily HH:MM"`
		return types.Schedule{}, sharederrors.NewErrInvalidSchedule(joinedExpression, FieldExpression, KindSyntax, reason)
	}
	if len(words) == cronFieldCount {
		return parseCronFields(joinedExpression, words)
	}
	reason := "expected 5 fields: minute hour day-of-month month day-of-week"
	return types.Schedule{}, sharederrors.NewErrInvalidSchedule(joinedExpression, FieldExpression, KindFieldCount, reason)
}

// isSpaceOrTab says whether a character separates words.
func isSpaceOrTab(character rune) bool {
	return character == ' ' || character == '\t'
}

// guardOnlySpacesAndTabsSeparate rejects newlines and other white space inside the expression.
func guardOnlySpacesAndTabsSeparate(expression string) error {
	for _, character := range expression {
		if unicode.IsSpace(character) && !isSpaceOrTab(character) {
			reason := "only spaces and tabs may separate fields"
			return sharederrors.NewErrInvalidSchedule(expression, FieldExpression, KindSyntax, reason)
		}
	}
	return nil
}
