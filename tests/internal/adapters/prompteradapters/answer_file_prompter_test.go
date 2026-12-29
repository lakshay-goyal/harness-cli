package prompteradapters_test

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// prompterFileWriteAnswerFile writes an answer file into a temp folder and returns its path.
func prompterFileWriteAnswerFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "answers.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("could not write the answer file: %v", err)
	}
	return path
}

// prompterFileAnswersJSON wraps the given answers object text in a valid answer file.
func prompterFileAnswersJSON(answersObject string) string {
	return `{"schema_version": 1, "answers": ` + answersObject + `}`
}

// prompterFileLoad builds a prompter from file content and stops the test when it does not load.
func prompterFileLoad(t *testing.T, content string) *prompteradapters.AnswerFilePrompter {
	t.Helper()
	prompter, err := prompteradapters.NewAnswerFilePrompter(prompterFileWriteAnswerFile(t, content))
	if err != nil {
		t.Fatalf("expected the answer file to load, got %v", err)
	}
	return prompter
}

// T07 (R24): every prompter error reports its exit code, error code and message.
func TestPrompterErrorsReportTheirExitAndErrorCodes(t *testing.T) {
	cause := errors.New("disk on fire")
	testCases := []struct {
		name            string
		err             error
		expectedExit    int
		expectedCode    string
		expectedMessage string
		wrapsCause      bool
	}{
		{"invalid question", sharederrors.NewErrInvalidQuestion("q1", "id is blank"), 1, "invalid_question", `question "q1" is not valid: id is blank`, false},
		{"invalid answer", sharederrors.NewErrInvalidAnswer("q1", "x", "no way"), 2, "invalid_answer", `answer "x" to question "q1" is not valid: no way`, false},
		{"too many invalid answers", sharederrors.NewErrTooManyInvalidAnswers("q1", 4), 2, "too_many_invalid_answers", `question "q1" got 4 invalid answers; stopping`, false},
		{"input closed", sharederrors.NewErrPromptInputClosed("q1"), 10, "prompt_input_closed", `input ended before question "q1" was answered; answer it in the forge chat, or run forge -p with --answers <file>`, false},
		{"reading input", sharederrors.NewErrReadingPromptInput(cause), 1, "prompt_input_read_failed", "could not read the answer: disk on fire", true},
		{"writing prompt", sharederrors.NewErrWritingPrompt(cause), 1, "prompt_output_write_failed", "could not write the question: disk on fire", true},
		{"answer file not found", sharederrors.NewErrAnswerFileNotFound("a.json"), 3, "answer_file_not_found", `answer file "a.json" does not exist`, false},
		{"reading answer file", sharederrors.NewErrReadingAnswerFile("a.json", cause), 1, "answer_file_read_failed", `could not read answer file "a.json": disk on fire`, true},
		{"answer file invalid", sharederrors.NewErrAnswerFileInvalid("a.json", "has a blank answer key", cause), 2, "answer_file_invalid", `answer file "a.json" is not valid: has a blank answer key`, true},
		{"answer missing", sharederrors.NewErrAnswerMissing("q1", "slot1", "a.json"), 2, "answer_missing", `answer file "a.json" has no answer for question "q1" (slot "slot1") and the question has no default`, false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if actualExit := sharederrors.ExitCodeFor(testCase.err); actualExit != testCase.expectedExit {
				t.Fatalf("expected exit %d, got %d", testCase.expectedExit, actualExit)
			}
			errorCoder, isErrorCoder := testCase.err.(types.ErrorCoder)
			if !isErrorCoder || errorCoder.ErrorCode() != testCase.expectedCode {
				t.Fatalf("expected error code %q, got %v", testCase.expectedCode, testCase.err)
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Fatalf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
			if testCase.wrapsCause && !errors.Is(errors.Unwrap(testCase.err), cause) {
				t.Fatalf("expected Unwrap to return the cause, got %v", errors.Unwrap(testCase.err))
			}
		})
	}
}

// T08 (R17, E18, E20-E24, E28, E29): bad files give the right error and reason.
func TestNewAnswerFilePrompterRejectsBadFiles(t *testing.T) {
	notAnObject := "is not a JSON object (write it in JSON syntax, which is also valid YAML): "
	valueReason := "answers.x must be a string, a number, true/false or a non-empty list of strings"
	testCases := []struct {
		name          string
		content       string
		reasonPrefix  string
		expectedExact bool
	}{
		{"empty file (E20)", "", notAnObject, false},
		{"block style yaml (E21)", "answers:\n  autonomy: L1\n", notAnObject, false},
		{"utf-8 byte order mark (E22)", "\xef\xbb\xbf" + prompterFileAnswersJSON("{}"), notAnObject, false},
		{"unknown top-level key", `{"schema_version": 1, "answers": {}, "extra": 1}`, "has an unknown key: ", false},
		{"schema version 2 (E23)", `{"schema_version": 2, "answers": {}}`, "schema_version is 2, expected 1", true},
		{"schema version missing (E23)", `{"answers": {}}`, "schema_version is 0, expected 1", true},
		{"no answers object", `{"schema_version": 1}`, `has no "answers" object`, true},
		{"blank answer key", prompterFileAnswersJSON(`{"  ": "x"}`), "has a blank answer key", true},
		{"null value (E24)", prompterFileAnswersJSON(`{"x": null}`), valueReason, true},
		{"object value (E24)", prompterFileAnswersJSON(`{"x": {}}`), valueReason, true},
		{"empty list (E24)", prompterFileAnswersJSON(`{"x": []}`), valueReason, true},
		{"list of numbers (E24)", prompterFileAnswersJSON(`{"x": [1]}`), valueReason, true},
		{"data after the object (E29)", prompterFileAnswersJSON("{}") + `{"a": 1}`, "has data after the JSON object", true},
		{"larger than 1 MiB (E28)", prompterFileAnswersJSON("{}") + strings.Repeat(" ", prompteradapters.MaxAnswerFileBytes), "is larger than 1048576 bytes", true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			path := prompterFileWriteAnswerFile(t, testCase.content)

			_, err := prompteradapters.NewAnswerFilePrompter(path)

			var invalidFile *sharederrors.ErrAnswerFileInvalid
			if !errors.As(err, &invalidFile) {
				t.Fatalf("expected ErrAnswerFileInvalid, got %v", err)
			}
			if testCase.expectedExact && invalidFile.Reason != testCase.reasonPrefix {
				t.Fatalf("expected reason %q, got %q", testCase.reasonPrefix, invalidFile.Reason)
			}
			if !testCase.expectedExact && !strings.HasPrefix(invalidFile.Reason, testCase.reasonPrefix) {
				t.Fatalf("expected a reason starting with %q, got %q", testCase.reasonPrefix, invalidFile.Reason)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Fatalf("expected exit 2, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}
}

// T08 (R17, E18): a missing file gives ErrAnswerFileNotFound, exit 3.
func TestNewAnswerFilePrompterRejectsAMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nope.json")

	_, err := prompteradapters.NewAnswerFilePrompter(path)

	var notFound *sharederrors.ErrAnswerFileNotFound
	if !errors.As(err, &notFound) {
		t.Fatalf("expected ErrAnswerFileNotFound, got %v", err)
	}
	if notFound.Path != path || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeNotFound {
		t.Fatalf("expected path %q and exit 3, got %q and %d", path, notFound.Path, sharederrors.ExitCodeFor(err))
	}
}

// T09 (R17, E19): a directory gives ErrReadingAnswerFile, exit 1, with the cause kept.
func TestNewAnswerFilePrompterReturnsReadErrorForADirectory(t *testing.T) {
	directory := t.TempDir()

	_, err := prompteradapters.NewAnswerFilePrompter(directory)

	var readError *sharederrors.ErrReadingAnswerFile
	if !errors.As(err, &readError) {
		t.Fatalf("expected ErrReadingAnswerFile, got %v", err)
	}
	if errors.Unwrap(err) == nil {
		t.Fatal("expected the cause to be kept")
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Fatalf("expected exit 1, got %d", sharederrors.ExitCodeFor(err))
	}
}

// T10 (R18, R19, E40): every value type becomes the right texts and values.
func TestAnswerFilePrompterConvertsEachValueType(t *testing.T) {
	testCases := []struct {
		name           string
		question       sharedmodels.Question
		answerJSON     string
		expectedValues []string
	}{
		{"string", prompterRulesChoiceQuestion(), `"basic"`, []string{"basic"}},
		{"number is its json text", prompterRulesQuestionOfKind(sharedmodels.QuestionKindFreeText), `3`, []string{"3"}},
		{"decimal number", prompterRulesQuestionOfKind(sharedmodels.QuestionKindFreeText), `2.5`, []string{"2.5"}},
		{"number keeps its written form (E40)", prompterRulesQuestionOfKind(sharedmodels.QuestionKindFreeText), `2.50`, []string{"2.50"}},
		{"exponent number keeps its written form (E40)", prompterRulesQuestionOfKind(sharedmodels.QuestionKindFreeText), `1e3`, []string{"1e3"}},
		{"true is yes", prompterRulesQuestionOfKind(sharedmodels.QuestionKindConfirm), `true`, []string{"yes"}},
		{"false is no", prompterRulesQuestionOfKind(sharedmodels.QuestionKindConfirm), `false`, []string{"no"}},
		{"list of strings", prompterRulesQuestionOfKind(sharedmodels.QuestionKindMultiChoice), `["pro", "free"]`, []string{"free", "pro"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			prompter := prompterFileLoad(t, prompterFileAnswersJSON(`{"account_tier": `+testCase.answerJSON+`}`))

			answer, err := prompter.Ask(testCase.question)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			expected := sharedmodels.Answer{QuestionID: testCase.question.ID, Values: testCase.expectedValues, UsedDefault: false}
			if !reflect.DeepEqual(answer, expected) {
				t.Fatalf("expected %v, got %v", expected, answer)
			}
		})
	}
}

// T11 (R19, E25): the id is looked up first, then the slot.
func TestAnswerFilePrompterLooksUpByIDThenSlot(t *testing.T) {
	question := prompterRulesChoiceQuestion()

	slotOnly := prompterFileLoad(t, prompterFileAnswersJSON(`{"tier": "pro"}`))
	slotAnswer, err := slotOnly.Ask(question)
	if err != nil || !reflect.DeepEqual(slotAnswer.Values, []string{"pro"}) {
		t.Fatalf("expected the slot key to answer with pro, got %v and %v", slotAnswer, err)
	}

	both := prompterFileLoad(t, prompterFileAnswersJSON(`{"account_tier": "free", "tier": "pro"}`))
	bothAnswer, err := both.Ask(question)
	if err != nil || !reflect.DeepEqual(bothAnswer.Values, []string{"free"}) {
		t.Fatalf("expected the id key to win with free, got %v and %v", bothAnswer, err)
	}
	if unusedKeys := both.UnusedAnswerKeys(); !reflect.DeepEqual(unusedKeys, []string{"tier"}) {
		t.Fatalf("expected the slot key to stay unused, got %v", unusedKeys)
	}
}

// T12 (R20): a missing entry and a blank string both take the default.
func TestAnswerFilePrompterUsesDefaultWhenAnswerIsMissingOrBlank(t *testing.T) {
	question := prompterRulesChoiceQuestion()
	question.Default = "basic"

	for name, answersObject := range map[string]string{"missing": `{}`, "blank string": `{"account_tier": "  "}`} {
		t.Run(name, func(t *testing.T) {
			prompter := prompterFileLoad(t, prompterFileAnswersJSON(answersObject))

			answer, err := prompter.Ask(question)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			expected := sharedmodels.Answer{QuestionID: "account_tier", Values: []string{"basic"}, UsedDefault: true}
			if !reflect.DeepEqual(answer, expected) {
				t.Fatalf("expected %v, got %v", expected, answer)
			}
		})
	}
}

// T13 (R20): no answer and no default gives ErrAnswerMissing naming id, slot and file.
func TestAnswerFilePrompterWithoutAnswerOrDefaultReturnsAnswerMissing(t *testing.T) {
	path := prompterFileWriteAnswerFile(t, prompterFileAnswersJSON(`{}`))
	prompter, err := prompteradapters.NewAnswerFilePrompter(path)
	if err != nil {
		t.Fatalf("expected the file to load, got %v", err)
	}

	_, err = prompter.Ask(prompterRulesChoiceQuestion())

	var missing *sharederrors.ErrAnswerMissing
	if !errors.As(err, &missing) {
		t.Fatalf("expected ErrAnswerMissing, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Fatalf("expected exit 2, got %d", sharederrors.ExitCodeFor(err))
	}
	for _, part := range []string{"account_tier", "tier", path} {
		if !strings.Contains(err.Error(), part) {
			t.Fatalf("expected the message to name %q, got %q", part, err.Error())
		}
	}
}

// T14 (R21, E26): a wrong value gives ErrInvalidAnswer at once, exit 2.
func TestAnswerFilePrompterReturnsInvalidAnswerForAWrongValue(t *testing.T) {
	testCases := []struct {
		name           string
		question       sharedmodels.Question
		answerJSON     string
		expectedReason string
	}{
		{"maybe for confirm (E26)", prompterRulesQuestionOfKind(sharedmodels.QuestionKindConfirm), `"maybe"`, "answer yes or no"},
		{"not an option", prompterRulesChoiceQuestion(), `"gold"`, `"gold" is not one of the options`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			prompter := prompterFileLoad(t, prompterFileAnswersJSON(`{"account_tier": `+testCase.answerJSON+`}`))

			_, err := prompter.Ask(testCase.question)

			var invalidAnswer *sharederrors.ErrInvalidAnswer
			if !errors.As(err, &invalidAnswer) {
				t.Fatalf("expected ErrInvalidAnswer, got %v", err)
			}
			if invalidAnswer.Reason != testCase.expectedReason {
				t.Fatalf("expected reason %q, got %q", testCase.expectedReason, invalidAnswer.Reason)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Fatalf("expected exit 2, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}
}

// T15 (R02): an invalid question is rejected before any lookup, so the key stays unused.
func TestAnswerFilePrompterRejectsAnInvalidQuestion(t *testing.T) {
	prompter := prompterFileLoad(t, prompterFileAnswersJSON(`{"account_tier": "basic"}`))
	question := prompterRulesChoiceQuestion()
	question.Text = ""

	_, err := prompter.Ask(question)

	var invalidQuestion *sharederrors.ErrInvalidQuestion
	if !errors.As(err, &invalidQuestion) {
		t.Fatalf("expected ErrInvalidQuestion, got %v", err)
	}
	if unusedKeys := prompter.UnusedAnswerKeys(); !reflect.DeepEqual(unusedKeys, []string{"account_tier"}) {
		t.Fatalf("expected the key to stay unused, got %v", unusedKeys)
	}
}

// T16 (R22): unused keys are sorted and shrink as questions are asked.
func TestUnusedAnswerKeysListsKeysNoQuestionUsed(t *testing.T) {
	prompter := prompterFileLoad(t, prompterFileAnswersJSON(`{"zeta": "1", "account_tier": "basic", "alpha": "2"}`))

	if unusedKeys := prompter.UnusedAnswerKeys(); !reflect.DeepEqual(unusedKeys, []string{"account_tier", "alpha", "zeta"}) {
		t.Fatalf("expected all keys sorted, got %v", unusedKeys)
	}
	if _, err := prompter.Ask(prompterRulesChoiceQuestion()); err != nil {
		t.Fatalf("expected the question to be answered, got %v", err)
	}
	if unusedKeys := prompter.UnusedAnswerKeys(); !reflect.DeepEqual(unusedKeys, []string{"alpha", "zeta"}) {
		t.Fatalf("expected the used key to be gone, got %v", unusedKeys)
	}
}

// T36 (E27): a relative path with spaces is read as given, from the working directory.
func TestNewAnswerFilePrompterReadsARelativePathWithSpaces(t *testing.T) {
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, "my answers.json"), []byte(prompterFileAnswersJSON(`{"account_tier": "pro"}`)), 0o600); err != nil {
		t.Fatalf("could not write the answer file: %v", err)
	}
	t.Chdir(directory)

	prompter, err := prompteradapters.NewAnswerFilePrompter("my answers.json")
	if err != nil {
		t.Fatalf("expected the relative path to load, got %v", err)
	}
	answer, err := prompter.Ask(prompterRulesChoiceQuestion())
	if err != nil || !reflect.DeepEqual(answer.Values, []string{"pro"}) {
		t.Fatalf("expected pro, got %v and %v", answer, err)
	}
}

func TestAnswerFilePrompterAcceptsATypedAnswerThatIsNoOptionWhenTheQuestionAllowsIt(t *testing.T) {
	prompter := prompterFileLoad(t, prompterFileAnswersJSON(`{"account_tier": " enterprise plan "}`))
	question := sharedmodels.Question{ID: "account_tier", Text: "Which account tier?", Kind: sharedmodels.QuestionKindSingleChoice,
		Options: []sharedmodels.QuestionOption{{Value: "free"}, {Value: "pro"}}, AllowOther: true}

	answer, err := prompter.Ask(question)

	if err != nil || !reflect.DeepEqual(answer.Values, []string{"enterprise plan"}) || answer.UsedDefault {
		t.Fatalf("expected the typed text as the answer, got %+v (%v)", answer, err)
	}
}

func TestAnswerFilePrompterRefusesATextThatIsNoOptionWithoutTypedOther(t *testing.T) {
	prompter := prompterFileLoad(t, prompterFileAnswersJSON(`{"account_tier": "enterprise plan"}`))
	question := sharedmodels.Question{ID: "account_tier", Text: "Which account tier?", Kind: sharedmodels.QuestionKindSingleChoice,
		Options: []sharedmodels.QuestionOption{{Value: "free"}, {Value: "pro"}}}

	_, err := prompter.Ask(question)

	var invalidAnswer *sharederrors.ErrInvalidAnswer
	if !errors.As(err, &invalidAnswer) {
		t.Fatalf("expected ErrInvalidAnswer, got %v", err)
	}
}

// 013 HE-1: an answer the intake reads without a question counts as used; an unknown slot has no answer.
func TestAnswerForSlotUsesTheKey(t *testing.T) {
	prompter := prompterFileLoad(t, prompterFileAnswersJSON(`{"budget": "1", "owner_timezone": "Asia/Tokyo"}`))

	budget, isFound := prompteradapters.AnswerForSlot(prompter, "budget")
	_, isUnknownFound := prompteradapters.AnswerForSlot(prompter, "constraints")

	if !isFound || !reflect.DeepEqual(budget, []string{"1"}) || isUnknownFound {
		t.Errorf("budget = %q (found %v), unknown slot found %v", budget, isFound, isUnknownFound)
	}
	if unusedKeys := prompter.UnusedAnswerKeys(); !reflect.DeepEqual(unusedKeys, []string{"owner_timezone"}) {
		t.Errorf("unused = %v, want only the key nobody read", unusedKeys)
	}
}
