package sharedcommands_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	sharedcommands "harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
)

// Compile-time proof that both prompters can be used as services.Prompter (T30, R23).
var _ types.Prompter = (*sharedcommands.TerminalPrompter)(nil)
var _ types.Prompter = (*prompteradapters.AnswerFilePrompter)(nil)

// prompterTestFailingReader fails every read with the given error.
type prompterTestFailingReader struct {
	err error
}

func (reader *prompterTestFailingReader) Read(buffer []byte) (int, error) {
	return 0, reader.err
}

// prompterTestCountingReader counts how often the prompter reads from it.
type prompterTestCountingReader struct {
	readCalls int
}

func (reader *prompterTestCountingReader) Read(buffer []byte) (int, error) {
	reader.readCalls++
	return 0, errors.New("the input must not be read")
}

// prompterTestFailingWriter fails every write with the given error.
type prompterTestFailingWriter struct {
	err error
}

func (writer *prompterTestFailingWriter) Write(data []byte) (int, error) {
	return 0, writer.err
}

// prompterTestTierQuestion is the account tier question of the spec's example.
func prompterTestTierQuestion() sharedmodels.Question {
	return sharedmodels.Question{
		ID:   "account_tier",
		Text: "Which account tier?",
		Why:  "Forge needs this before it can design the workflow.",
		Kind: sharedmodels.QuestionKindSingleChoice,
		Options: []sharedmodels.QuestionOption{
			{Value: "free"},
			{Value: "basic", Description: "3,000 posts a month"},
			{Value: "pro"},
			{Value: "not sure"},
		},
		Default:     "basic",
		Recommended: "basic",
	}
}

// prompterTestSimpleQuestion is a question with only the required fields for the kind.
func prompterTestSimpleQuestion(kind string) sharedmodels.Question {
	question := sharedmodels.Question{ID: "q1", Text: "Pick", Kind: kind}
	if kind == sharedmodels.QuestionKindSingleChoice || kind == sharedmodels.QuestionKindMultiChoice {
		question.Options = []sharedmodels.QuestionOption{{Value: "a"}, {Value: "b"}, {Value: "c"}}
	}
	return question
}

// prompterTestAsk asks one question on the given input text and returns the answer, the output and the error.
func prompterTestAsk(question sharedmodels.Question, input string) (sharedmodels.Answer, string, error) {
	var output bytes.Buffer
	prompter := sharedcommands.NewTerminalPrompter(context.Background(), strings.NewReader(input), &output)
	answer, err := prompter.Ask(question)
	return answer, output.String(), err
}

// T17 (R07, R14): the question block has the exact format for each kind.
func TestTerminalPrompterWritesTheQuestionBlockForEachKind(t *testing.T) {
	withDefaultSingle := prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice)
	withDefaultSingle.Default = "b"
	withDefaultSingle.Recommended = "c"
	withDefaultSingle.Why = "Because."
	withDefaultSingle.Options[0].Label = "Alpha"
	withDefaultSingle.Options[0].Description = "the first"

	multiWithDefault := prompterTestSimpleQuestion(sharedmodels.QuestionKindMultiChoice)
	multiWithDefault.Default = "a,c"
	multiWithDefault.Recommended = "a,b"

	confirmWithDefault := prompterTestSimpleQuestion(sharedmodels.QuestionKindConfirm)
	confirmWithDefault.Default = "yes"
	confirmWithDefault.Recommended = "no"

	freeWithDefault := prompterTestSimpleQuestion(sharedmodels.QuestionKindFreeText)
	freeWithDefault.Default = "hello"
	freeWithDefault.Recommended = "world"

	testCases := []struct {
		name           string
		question       sharedmodels.Question
		input          string
		expectedOutput string
	}{
		{"single plain", prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice), "1\n",
			"? Pick\n  1. a\n  2. b\n  3. c\nChoose 1-3: 1\n"},
		{"single with why, label, description, recommended and default", withDefaultSingle, "1\n",
			"? Pick\n  Because.\n  1. Alpha — the first\n  2. b\n  3. c (recommended)\nChoose 1-3 (Enter = b): 1\n"},
		{"multi plain", prompterTestSimpleQuestion(sharedmodels.QuestionKindMultiChoice), "1\n",
			"? Pick\n  1. a\n  2. b\n  3. c\nChoose one or more of 1-3, separated by commas: 1\n"},
		{"multi with default and recommended", multiWithDefault, "1\n",
			"? Pick\n  1. a (recommended)\n  2. b (recommended)\n  3. c\nChoose one or more of 1-3, separated by commas (Enter = a, c): 1\n"},
		{"confirm plain", prompterTestSimpleQuestion(sharedmodels.QuestionKindConfirm), "y\n",
			"? Pick\nAnswer yes or no: y\n"},
		{"confirm with default and recommended", confirmWithDefault, "y\n",
			"? Pick\n  Recommended: no\nAnswer yes or no (Enter = yes): y\n"},
		{"free text plain", prompterTestSimpleQuestion(sharedmodels.QuestionKindFreeText), "bob\n",
			"? Pick\nAnswer: bob\n"},
		{"free text with default and recommended", freeWithDefault, "bob\n",
			"? Pick\n  Recommended: world\nAnswer (Enter = hello): bob\n"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, actualOutput, err := prompterTestAsk(testCase.question, testCase.input)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if actualOutput != testCase.expectedOutput {
				t.Fatalf("expected output %q, got %q", testCase.expectedOutput, actualOutput)
			}
		})
	}
}

// T18 (R08, E02): Enter or a blank line takes the default.
func TestTerminalPrompterEnterTakesTheDefault(t *testing.T) {
	for _, input := range []string{"\n", "   \n"} {
		answer, _, err := prompterTestAsk(prompterTestTierQuestion(), input)

		if err != nil {
			t.Fatalf("expected no error for %q, got %v", input, err)
		}
		expected := sharedmodels.Answer{QuestionID: "account_tier", Values: []string{"basic"}, UsedDefault: true}
		if !reflect.DeepEqual(answer, expected) {
			t.Fatalf("expected %v, got %v", expected, answer)
		}
	}
}

// T19 (R09, E04, E05, E06, E08, E09): numbers, values and labels all pick options.
func TestTerminalPrompterAcceptsNumbersValuesAndLabels(t *testing.T) {
	digitValues := prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice)
	digitValues.Options = []sharedmodels.QuestionOption{{Value: "5"}, {Value: "1"}}
	unicodeLabel := prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice)
	unicodeLabel.Options = []sharedmodels.QuestionOption{{Value: "en", Label: "English"}, {Value: "jp", Label: "日本語"}}
	multi := prompterTestSimpleQuestion(sharedmodels.QuestionKindMultiChoice)

	testCases := []struct {
		name           string
		question       sharedmodels.Question
		input          string
		expectedValues []string
	}{
		{"number", prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice), "2\n", []string{"b"}},
		{"number with a leading zero (E04)", prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice), "02\n", []string{"b"}},
		{"value wins over position (E05)", digitValues, "1\n", []string{"1"}},
		{"position when no value matches (E05)", digitValues, "2\n", []string{"1"}},
		{"upper-case value (E08)", prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice), "C\n", []string{"c"}},
		{"unicode label (E09)", unicodeLabel, "日本語\n", []string{"jp"}},
		{"multi out of order with a repeat (E06)", multi, "3, 1, 3\n", []string{"a", "c"}},
		{"multi mixing numbers and values", multi, "b,3\n", []string{"b", "c"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			answer, _, err := prompterTestAsk(testCase.question, testCase.input)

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

// T20 (R10): the example of the spec, written exactly.
func TestTerminalPrompterReasksAfterAnInvalidAnswer(t *testing.T) {
	expectedOutput := "? Which account tier?\n" +
		"  Forge needs this before it can design the workflow.\n" +
		"  1. free\n" +
		"  2. basic — 3,000 posts a month (recommended)\n" +
		"  3. pro\n" +
		"  4. not sure\n" +
		"Choose 1-4 (Enter = basic): 7\n" +
		"  Pick a number from 1 to 4. Try again.\n" +
		"Choose 1-4 (Enter = basic): 2\n"

	answer, actualOutput, err := prompterTestAsk(prompterTestTierQuestion(), "7\n2\n")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if actualOutput != expectedOutput {
		t.Fatalf("expected output:\n%s\ngot:\n%s", expectedOutput, actualOutput)
	}
	expected := sharedmodels.Answer{QuestionID: "account_tier", Values: []string{"basic"}, UsedDefault: false}
	if !reflect.DeepEqual(answer, expected) {
		t.Fatalf("expected %v, got %v", expected, answer)
	}
}

// T20 (R10, E01, E03, E07): each invalid line writes its reason line, then the next line answers.
func TestTerminalPrompterWritesTheReasonForEachInvalidLine(t *testing.T) {
	noDefault := prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice)
	noDefault.Options = append(noDefault.Options, sharedmodels.QuestionOption{Value: "d"})
	multi := prompterTestSimpleQuestion(sharedmodels.QuestionKindMultiChoice)

	testCases := []struct {
		name           string
		question       sharedmodels.Question
		input          string
		expectedReason string
	}{
		{"Enter without a default (E01)", noDefault, "\n1\n", "  This question needs an answer. Try again.\n"},
		{"number zero (E03)", noDefault, "0\n1\n", "  Pick a number from 1 to 4. Try again.\n"},
		{"number too high (E03)", noDefault, "5\n1\n", "  Pick a number from 1 to 4. Try again.\n"},
		{"negative number (E03)", noDefault, "-1\n1\n", "  \"-1\" is not one of the options. Try again.\n"},
		{"unknown word", noDefault, "zzz\n1\n", "  \"zzz\" is not one of the options. Try again.\n"},
		{"empty item between commas (E07)", multi, "1,,2\n1\n", "  Leave no empty item between commas. Try again.\n"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, actualOutput, err := prompterTestAsk(testCase.question, testCase.input)

			if err != nil {
				t.Fatalf("expected the second line to answer, got %v", err)
			}
			if !strings.Contains(actualOutput, testCase.expectedReason) {
				t.Fatalf("expected the output to contain %q, got %q", testCase.expectedReason, actualOutput)
			}
		})
	}
}

// T21 (R10, E11): the fourth invalid line stops with ErrTooManyInvalidAnswers after three reason lines.
func TestTerminalPrompterStopsAfterThreeReasks(t *testing.T) {
	_, actualOutput, err := prompterTestAsk(prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice), "x\nx\nx\nx\nA\n")

	var tooMany *sharederrors.ErrTooManyInvalidAnswers
	if !errors.As(err, &tooMany) {
		t.Fatalf("expected ErrTooManyInvalidAnswers, got %v", err)
	}
	if tooMany.Attempts != 4 || tooMany.QuestionID != "q1" {
		t.Fatalf("expected 4 attempts for q1, got %d for %q", tooMany.Attempts, tooMany.QuestionID)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Fatalf("expected exit 2, got %d", sharederrors.ExitCodeFor(err))
	}
	if reasonLines := strings.Count(actualOutput, "Try again."); reasonLines != 3 {
		t.Fatalf("expected 3 reason lines, got %d in %q", reasonLines, actualOutput)
	}
}

// T22 (R11, E12, E13): end of input gives exit 10 naming --answers; a last line without newline counts.
func TestTerminalPrompterReturnsInputClosedAtEndOfInput(t *testing.T) {
	t.Run("end of input", func(t *testing.T) {
		question := prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice)

		_, _, err := prompterTestAsk(question, "")

		var inputClosed *sharederrors.ErrPromptInputClosed
		if !errors.As(err, &inputClosed) {
			t.Fatalf("expected ErrPromptInputClosed, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled {
			t.Fatalf("expected exit 10, got %d", sharederrors.ExitCodeFor(err))
		}
		if !strings.Contains(err.Error(), "--answers <file>") || !strings.Contains(err.Error(), "q1") {
			t.Fatalf("expected the message to name the question and --answers <file>, got %q", err.Error())
		}
	})
	t.Run("last line without newline", func(t *testing.T) {
		question := prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice)

		answer, _, err := prompterTestAsk(question, "2")

		if err != nil || !reflect.DeepEqual(answer.Values, []string{"b"}) {
			t.Fatalf("expected the last line without a newline to answer b, got %v and %v", answer, err)
		}
	})
}

// T23 (R12): a failing input gives ErrReadingPromptInput with the cause kept.
func TestTerminalPrompterReturnsReadErrorWhenInputFails(t *testing.T) {
	cause := errors.New("the keyboard broke")
	var output bytes.Buffer
	prompter := sharedcommands.NewTerminalPrompter(context.Background(), &prompterTestFailingReader{err: cause}, &output)

	_, err := prompter.Ask(prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice))

	var readError *sharederrors.ErrReadingPromptInput
	if !errors.As(err, &readError) {
		t.Fatalf("expected ErrReadingPromptInput, got %v", err)
	}
	if !errors.Is(err, cause) {
		t.Fatalf("expected the cause to be kept, got %v", err)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Fatalf("expected exit 1, got %d", sharederrors.ExitCodeFor(err))
	}
}

// T24 (R12, E14): a line over 65536 bytes gives ErrInvalidAnswer, exit 2.
func TestTerminalPrompterRejectsATooLongLine(t *testing.T) {
	tooLongLine := strings.Repeat("a", 70000) + "\n"

	_, _, err := prompterTestAsk(prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice), tooLongLine)

	var invalidAnswer *sharederrors.ErrInvalidAnswer
	if !errors.As(err, &invalidAnswer) {
		t.Fatalf("expected ErrInvalidAnswer, got %v", err)
	}
	if invalidAnswer.Reason != "is longer than 65536 bytes" {
		t.Fatalf("expected the too-long reason, got %q", invalidAnswer.Reason)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Fatalf("expected exit 2, got %d", sharederrors.ExitCodeFor(err))
	}
}

// T24 (R05, R12): a line of exactly 65536 bytes is accepted, with LF or CRLF; 65537 bytes is rejected.
func TestTerminalPrompterAcceptsALineOfExactlyTheLimit(t *testing.T) {
	limitText := strings.Repeat("a", prompteradapters.MaxAnswerTextBytes)
	testCases := []struct {
		name  string
		input string
	}{
		{"with LF", limitText + "\n"},
		{"with CRLF", limitText + "\r\n"},
		{"at end of input", limitText},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			question := prompterTestSimpleQuestion(sharedmodels.QuestionKindFreeText)

			answer, _, err := prompterTestAsk(question, testCase.input)

			if err != nil || len(answer.Values) != 1 || answer.Values[0] != limitText {
				t.Fatalf("expected the full line as the answer, got an error %v", err)
			}
		})
	}
}

// T24 (R12): one byte over the limit is rejected at once, with or without a line ending.
func TestTerminalPrompterRejectsALineOneByteOverTheLimit(t *testing.T) {
	overText := strings.Repeat("a", prompteradapters.MaxAnswerTextBytes+1)
	for _, input := range []string{overText + "\n", overText + "\r\n", overText} {
		question := prompterTestSimpleQuestion(sharedmodels.QuestionKindFreeText)

		_, _, err := prompterTestAsk(question, input)

		var invalidAnswer *sharederrors.ErrInvalidAnswer
		if !errors.As(err, &invalidAnswer) || invalidAnswer.Reason != prompteradapters.ReasonTextIsTooLong {
			t.Fatalf("expected the too-long ErrInvalidAnswer, got %v", err)
		}
	}
}

// prompterTestWriterFailingAfterWrites accepts allowedWrites writes, then fails every write.
type prompterTestWriterFailingAfterWrites struct {
	allowedWrites int
	err           error
	writeCalls    int
}

func (writer *prompterTestWriterFailingAfterWrites) Write(data []byte) (int, error) {
	writer.writeCalls++
	if writer.writeCalls > writer.allowedWrites {
		return 0, writer.err
	}
	return len(data), nil
}

// prompterTestLineReader gives one line per Read and counts the reads, so a test sees how many lines were consumed.
type prompterTestLineReader struct {
	lines     []string
	readCalls int
}

func (reader *prompterTestLineReader) Read(buffer []byte) (int, error) {
	if reader.readCalls >= len(reader.lines) {
		return 0, io.EOF
	}
	line := reader.lines[reader.readCalls]
	reader.readCalls++
	return copy(buffer, line), nil
}

// T25 (R13): a write that fails after the question block still gives ErrWritingPrompt, and no more input is read.
func TestTerminalPrompterReturnsWriteErrorWhenALaterWriteFails(t *testing.T) {
	testCases := []struct {
		name              string
		lines             []string
		allowedWrites     int
		expectedReadCalls int
	}{
		{"the answer line", []string{"1\n"}, 1, 0},
		{"the echo", []string{"1\n"}, 2, 1},
		{"the reason line", []string{"x\n", "1\n"}, 3, 1},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			cause := errors.New("the pipe broke")
			input := &prompterTestLineReader{lines: testCase.lines}
			writer := &prompterTestWriterFailingAfterWrites{allowedWrites: testCase.allowedWrites, err: cause}
			prompter := sharedcommands.NewTerminalPrompter(context.Background(), input, writer)

			_, err := prompter.Ask(prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice))

			var writeError *sharederrors.ErrWritingPrompt
			if !errors.As(err, &writeError) || !errors.Is(err, cause) {
				t.Fatalf("expected ErrWritingPrompt with the cause, got %v", err)
			}
			if input.readCalls != testCase.expectedReadCalls {
				t.Fatalf("expected %d reads, got %d", testCase.expectedReadCalls, input.readCalls)
			}
		})
	}
}

// T27 (R14): a terminal input is not echoed; piped input is.
func TestNewTerminalPrompterEchoesOnlyNonInteractiveInput(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("/dev/null is not available on Windows")
	}
	characterDevice, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatalf("could not open %s: %v", os.DevNull, err)
	}
	defer characterDevice.Close()

	terminalPrompter := sharedcommands.NewTerminalPrompter(context.Background(), characterDevice, &bytes.Buffer{})
	pipedPrompter := sharedcommands.NewTerminalPrompter(context.Background(), strings.NewReader("1\n"), &bytes.Buffer{})

	if terminalPrompter.EchoAnswers {
		t.Fatal("expected no echo on an interactive terminal")
	}
	if !pipedPrompter.EchoAnswers {
		t.Fatal("expected an echo on piped input")
	}
}

// T25 (R13, E15): a failing output gives ErrWritingPrompt and the input is never read.
func TestTerminalPrompterReturnsWriteErrorWhenOutputFails(t *testing.T) {
	cause := errors.New("the screen broke")
	input := &prompterTestCountingReader{}
	prompter := sharedcommands.NewTerminalPrompter(context.Background(), input, &prompterTestFailingWriter{err: cause})

	_, err := prompter.Ask(prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice))

	var writeError *sharederrors.ErrWritingPrompt
	if !errors.As(err, &writeError) {
		t.Fatalf("expected ErrWritingPrompt, got %v", err)
	}
	if !errors.Is(err, cause) {
		t.Fatalf("expected the cause to be kept, got %v", err)
	}
	if input.readCalls != 0 {
		t.Fatalf("expected no read, got %d", input.readCalls)
	}
}

// T26 (R02, E17): an invalid question writes and reads nothing.
func TestTerminalPrompterRejectsAnInvalidQuestionWithoutWriting(t *testing.T) {
	input := &prompterTestCountingReader{}
	var output bytes.Buffer
	prompter := sharedcommands.NewTerminalPrompter(context.Background(), input, &output)
	question := prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice)
	question.Options = nil

	_, err := prompter.Ask(question)

	var invalidQuestion *sharederrors.ErrInvalidQuestion
	if !errors.As(err, &invalidQuestion) {
		t.Fatalf("expected ErrInvalidQuestion, got %v", err)
	}
	if output.Len() != 0 || input.readCalls != 0 {
		t.Fatalf("expected nothing written or read, got %q and %d reads", output.String(), input.readCalls)
	}
}

// T27 (R14): only a character device counts as an interactive terminal.
func TestIsInteractiveInputDetectsCharacterDevices(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("/dev/null is not available on Windows")
	}
	characterDevice, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatalf("could not open %s: %v", os.DevNull, err)
	}
	defer characterDevice.Close()
	regularFile, err := os.Create(filepath.Join(t.TempDir(), "input.txt"))
	if err != nil {
		t.Fatalf("could not create a file: %v", err)
	}
	defer regularFile.Close()

	if !sharedcommands.IsInteractiveInput(characterDevice) {
		t.Fatal("expected a character device to be interactive")
	}
	if sharedcommands.IsInteractiveInput(regularFile) {
		t.Fatal("expected a regular file not to be interactive")
	}
	if sharedcommands.IsInteractiveInput(strings.NewReader("1\n")) {
		t.Fatal("expected a string reader not to be interactive")
	}
}

// T28 (R15, E10): shown text is cleaned of control characters; the returned value is kept as typed.
func TestTerminalPrompterCleansControlCharactersFromShownText(t *testing.T) {
	question := prompterTestSimpleQuestion(sharedmodels.QuestionKindFreeText)
	question.Text = "Hi\x1b[2J\u202eevil"
	question.Why = "why\x07here"
	question.Recommended = "rec\u2066x"
	question.Default = "def\x00ault"

	answer, actualOutput, err := prompterTestAsk(question, "typed\x01text\n")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	for _, expectedPart := range []string{"? Hi [2J evil\n", "  why here\n", "  Recommended: rec x\n", "(Enter = def ault)"} {
		if !strings.Contains(actualOutput, expectedPart) {
			t.Fatalf("expected the output to contain %q, got %q", expectedPart, actualOutput)
		}
	}
	if strings.ContainsAny(actualOutput, "\x1b\x07\x00\x01\u202e\u2066") {
		t.Fatalf("expected no control characters in the output, got %q", actualOutput)
	}
	if !reflect.DeepEqual(answer.Values, []string{"typed\x01text"}) {
		t.Fatalf("expected the value as typed, got %q", answer.Values)
	}
}

// T29 (R16, E16): two questions read two lines from one input.
func TestTerminalPrompterReadsSuccessiveQuestionsFromOneInput(t *testing.T) {
	var output bytes.Buffer
	prompter := sharedcommands.NewTerminalPrompter(context.Background(), strings.NewReader("1\n2\n"), &output)
	question := prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice)

	firstAnswer, firstError := prompter.Ask(question)
	secondAnswer, secondError := prompter.Ask(question)

	if firstError != nil || secondError != nil {
		t.Fatalf("expected no errors, got %v and %v", firstError, secondError)
	}
	if !reflect.DeepEqual(firstAnswer.Values, []string{"a"}) || !reflect.DeepEqual(secondAnswer.Values, []string{"b"}) {
		t.Fatalf("expected a then b, got %v and %v", firstAnswer.Values, secondAnswer.Values)
	}
}

// T30 (R23): both prompters answer with the question id (the compile-time checks are at the top of this file).
func TestBothPromptersSatisfyThePrompterPort(t *testing.T) {
	question := prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice)
	answerFilePath := filepath.Join(t.TempDir(), "answers.json")
	if err := os.WriteFile(answerFilePath, []byte(`{"schema_version": 1, "answers": {"q1": "a"}}`), 0o600); err != nil {
		t.Fatalf("could not write the answer file: %v", err)
	}
	answerFilePrompter, err := prompteradapters.NewAnswerFilePrompter(answerFilePath)
	if err != nil {
		t.Fatalf("expected the answer file to load, got %v", err)
	}
	var output bytes.Buffer
	var prompters = []types.Prompter{sharedcommands.NewTerminalPrompter(context.Background(), strings.NewReader("1\n"), &output), answerFilePrompter}

	for _, prompter := range prompters {
		answer, err := prompter.Ask(question)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if answer.QuestionID != "q1" {
			t.Fatalf("expected question id q1, got %q", answer.QuestionID)
		}
	}
}

// T33 (E30): a Windows line ending is stripped; a lone carriage return inside a line stays in the value.
func TestTerminalPrompterHandlesWindowsLineEndings(t *testing.T) {
	t.Run("CRLF is stripped", func(t *testing.T) {
		question := prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice)

		answer, _, err := prompterTestAsk(question, "2\r\n")

		if err != nil || !reflect.DeepEqual(answer.Values, []string{"b"}) {
			t.Fatalf("expected b for a CRLF line, got %v and %v", answer, err)
		}
	})
	t.Run("inner carriage return stays in the value", func(t *testing.T) {
		question := prompterTestSimpleQuestion(sharedmodels.QuestionKindFreeText)

		answer, actualOutput, err := prompterTestAsk(question, "a\rb\r\n")

		if err != nil || !reflect.DeepEqual(answer.Values, []string{"a\rb"}) {
			t.Fatalf("expected the inner carriage return to stay in the value, got %q and %v", answer.Values, err)
		}
		if strings.Contains(actualOutput, "\r") {
			t.Fatalf("expected no carriage return in the output, got %q", actualOutput)
		}
	})
}

// T34 (R14, R15, E31): the echoed line is the cleaned line, never the raw one.
func TestTerminalPrompterEchoesTheCleanedLine(t *testing.T) {
	question := prompterTestSimpleQuestion(sharedmodels.QuestionKindFreeText)

	_, actualOutput, err := prompterTestAsk(question, "red\x1b[31mtext\n")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !strings.HasSuffix(actualOutput, "Answer: red [31mtext\n") {
		t.Fatalf("expected the cleaned echo at the end, got %q", actualOutput)
	}
	if strings.Contains(actualOutput, "\x1b") {
		t.Fatalf("expected no escape byte in the output, got %q", actualOutput)
	}
}

// T35 (R15, E32): text the user typed is cleaned inside the reason line too.
func TestTerminalPrompterCleansTheUserTextInTheReasonLine(t *testing.T) {
	question := prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice)

	_, actualOutput, err := prompterTestAsk(question, "x\x1b[2J\n1\n")

	if err != nil {
		t.Fatalf("expected the second line to answer, got %v", err)
	}
	if strings.Contains(actualOutput, "\x1b") {
		t.Fatalf("expected no escape byte in the output, got %q", actualOutput)
	}
	if !strings.Contains(actualOutput, "  \"x [2J\" is not one of the options. Try again.\n") {
		t.Fatalf("expected the cleaned reason line, got %q", actualOutput)
	}
}

// prompterTestTypedOtherQuestion is a single choice that also takes a typed answer.
func prompterTestTypedOtherQuestion() sharedmodels.Question {
	question := prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice)
	question.AllowOther = true
	return question
}

func TestTerminalPrompterPrintsTheTypeYourOwnHintForATypedOtherQuestion(t *testing.T) {
	_, output, err := prompterTestAsk(prompterTestTypedOtherQuestion(), "2\n")
	if err != nil || !strings.Contains(output, "  3. c\n  Or type your own answer.\n") {
		t.Fatalf("expected the hint line under the options, got %q (%v)", output, err)
	}
	_, plainOutput, err := prompterTestAsk(prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice), "2\n")
	if err != nil || strings.Contains(plainOutput, "Or type your own answer.") {
		t.Fatalf("expected no hint without allow_other, got %q (%v)", plainOutput, err)
	}
}

func TestTerminalPrompterTypedOtherQuestionTakesNumbersAndTypedText(t *testing.T) {
	testCases := map[string]string{"2\n": "b", "C\n": "c", "  my own way \n": "my own way", "7\n": "7"}
	for input, expectedValue := range testCases {
		answer, _, err := prompterTestAsk(prompterTestTypedOtherQuestion(), input)
		if err != nil || !reflect.DeepEqual(answer.Values, []string{expectedValue}) {
			t.Fatalf("input %q: expected [%s], got %v (%v)", input, expectedValue, answer.Values, err)
		}
	}
}

func TestTerminalPrompterTypedOtherQuestionShowsARecommendationThatIsNoOption(t *testing.T) {
	question := prompterTestTypedOtherQuestion()
	question.Recommended = "my own way"

	_, output, err := prompterTestAsk(question, "1\n")

	if err != nil || !strings.Contains(output, "  Recommended: my own way\n") {
		t.Fatalf("expected the recommendation line, got %q (%v)", output, err)
	}
}

func TestTerminalPrompterReadsATypedNumberAsTheValueWhenATypedAnswerIsAllowed(t *testing.T) {
	testCases := []struct {
		name   string
		values []string
		input  string
		want   string
	}{
		{name: "the value 3, not the third option", values: []string{"3", "5", "10"}, input: "3\n", want: "3"},
		{name: "a number that is no option", values: []string{"3", "4"}, input: "1\n", want: "1"},
		{name: "a position when no value is a number", values: []string{"hourly", "daily"}, input: "2\n", want: "daily"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			question := sharedmodels.Question{ID: "q1", Text: "How many?", Kind: sharedmodels.QuestionKindSingleChoice, AllowOther: true}
			for _, value := range testCase.values {
				question.Options = append(question.Options, sharedmodels.QuestionOption{Value: value})
			}

			answer, _, err := prompterTestAsk(question, testCase.input)

			if err != nil || strings.Join(answer.Values, ",") != testCase.want {
				t.Fatalf("answer = %+v, err = %v; want %q", answer, err, testCase.want)
			}
		})
	}
}

// 013 HE-3: a question that waits for an answer ends soon after Ctrl-C or SIGTERM, although the input stays open.
func TestTerminalPrompterStopsWaitingWhenTheContextEnds(t *testing.T) {
	silentInput, inputWriter := io.Pipe()
	defer inputWriter.Close()
	ctx, cancel := context.WithCancel(context.Background())
	prompter := sharedcommands.NewTerminalPrompter(ctx, silentInput, io.Discard)
	askError := make(chan error, 1)
	go func() {
		_, err := prompter.Ask(prompterTestSimpleQuestion(sharedmodels.QuestionKindSingleChoice))
		askError <- err
	}()
	time.Sleep(20 * time.Millisecond) // let the question reach its blocking read

	cancel()

	select {
	case err := <-askError:
		var cancelled *sharederrors.ErrPromptCancelled
		if !errors.As(err, &cancelled) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled {
			t.Fatalf("expected ErrPromptCancelled with exit 10, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the question still waits 2 seconds after the cancel")
	}
}
