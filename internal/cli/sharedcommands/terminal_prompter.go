package sharedcommands

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"strconv"
	"strings"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
)

// maxTerminalReasks is how many times a question is asked again after an invalid answer.
const maxTerminalReasks = 3

// terminalPrompterInitialBufferBytes is the size the line scanner starts with.
const terminalPrompterInitialBufferBytes = 4096

// terminalPrompterLineEndingBytes is the room the scanner keeps for the line ending (CRLF) of a full-size line.
const terminalPrompterLineEndingBytes = 2

// TerminalPrompter asks typed questions on a terminal or on piped input. Not safe for concurrent use.
type TerminalPrompter struct {
	readNextLine func() (string, error) // waits for one line of the input, or for the end of the command
	output       io.Writer
	EchoAnswers  bool               // true when the input is not an interactive terminal
	markWaiting  func(waiting bool) // pauses the command heartbeat while an answer is read; nil for no heartbeat
}

// NewTerminalPrompter makes a prompter that reads lines from input and writes questions to output. While it waits
// for an answer it pauses the command heartbeat carried by ctx. When ctx ends, a waiting question ends with
// ErrPromptCancelled.
// Commands pass command.Context(), command.InOrStdin() and command.OutOrStdout().
func NewTerminalPrompter(ctx context.Context, input io.Reader, output io.Writer) *TerminalPrompter {
	lineScanner := bufio.NewScanner(input)
	lineScanner.Buffer(make([]byte, 0, terminalPrompterInitialBufferBytes), prompteradapters.MaxAnswerTextBytes+terminalPrompterLineEndingBytes)
	lineReader := NewLineReader(func() (string, error) { return scanNextLine(lineScanner) })
	return &TerminalPrompter{
		readNextLine: func() (string, error) { return lineReader.ReadLine(ctx) },
		output:       output,
		EchoAnswers:  !IsInteractiveInput(input),
		markWaiting:  func(waiting bool) { markCommandWaiting(ctx, waiting) },
	}
}

// scanNextLine returns the next line without its line ending, or io.EOF at the end of the input.
func scanNextLine(lineScanner *bufio.Scanner) (string, error) {
	if lineScanner.Scan() {
		return lineScanner.Text(), nil
	}
	if err := lineScanner.Err(); err != nil {
		return "", err
	}
	return "", io.EOF
}

// AsksPerson says that a person answers here: at the terminal, or with the answers they typed into the pipe.
func (prompter *TerminalPrompter) AsksPerson() bool { return true }

// Ask writes the question, reads answers until one is valid, and returns it.
func (prompter *TerminalPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	// 1. Check the question before writing or reading anything.
	if err := prompteradapters.CheckQuestion(question); err != nil {
		return sharedmodels.Answer{}, err
	}
	// 2. Show the question once, pausing the command heartbeat while the answer is read.
	if prompter.markWaiting != nil {
		prompter.markWaiting(true)
		defer prompter.markWaiting(false)
	}
	if err := prompter.writeText(renderQuestionBlock(question)); err != nil {
		return sharedmodels.Answer{}, err
	}
	// 3. Ask for an answer; after an invalid one write the reason and ask again.
	for attempt := 0; attempt <= maxTerminalReasks; attempt++ {
		answer, reason, err := prompter.askOnce(question)
		if err != nil {
			return sharedmodels.Answer{}, err
		}
		if reason == "" {
			return answer, nil
		}
		if err := prompter.reportInvalidAnswer(reason, attempt); err != nil {
			return sharedmodels.Answer{}, err
		}
	}
	return sharedmodels.Answer{}, sharederrors.NewErrTooManyInvalidAnswers(question.ID, maxTerminalReasks+1)
}

// reportInvalidAnswer writes the reason, except after the last attempt, where the caller gives up.
func (prompter *TerminalPrompter) reportInvalidAnswer(reason string, attempt int) error {
	if attempt == maxTerminalReasks {
		return nil
	}
	return prompter.writeText(renderReasonLine(reason))
}

// askOnce writes the answer line, reads one line and parses it.
// A non-empty reason means the line was not a valid answer.
func (prompter *TerminalPrompter) askOnce(question sharedmodels.Question) (sharedmodels.Answer, string, error) {
	if err := prompter.writeText(renderAnswerLine(question)); err != nil {
		return sharedmodels.Answer{}, "", err
	}
	line, err := prompter.readLine(question)
	if err != nil {
		return sharedmodels.Answer{}, "", err
	}
	if prompter.EchoAnswers {
		if err := prompter.writeText(sanitizeTerminalText(line) + "\n"); err != nil {
			return sharedmodels.Answer{}, "", err
		}
	}
	return parseTerminalLine(question, line)
}

// writeText writes text to the output and turns a failure into ErrWritingPrompt.
func (prompter *TerminalPrompter) writeText(text string) error {
	if _, err := io.WriteString(prompter.output, text); err != nil {
		return sharederrors.NewErrWritingPrompt(err)
	}
	return nil
}

// readLine reads the next line (without its line ending) and turns a failure into a typed error.
func (prompter *TerminalPrompter) readLine(question sharedmodels.Question) (string, error) {
	line, err := prompter.readNextLine()
	if errors.Is(err, io.EOF) {
		return "", sharederrors.NewErrPromptInputClosed(question.ID)
	}
	if errors.Is(err, bufio.ErrTooLong) || len(line) > prompteradapters.MaxAnswerTextBytes {
		return "", sharederrors.NewErrInvalidAnswer(question.ID, "", prompteradapters.ReasonTextIsTooLong)
	}
	if err != nil {
		return "", WrapInputError(err)
	}
	return line, nil
}

// parseTerminalLine turns one typed line into an answer, or into a reason it is not valid.
func parseTerminalLine(question sharedmodels.Question, line string) (sharedmodels.Answer, string, error) {
	if strings.TrimSpace(line) == "" {
		defaultAnswer, hasDefault := prompteradapters.DefaultAnswer(question)
		if hasDefault {
			return defaultAnswer, "", nil
		}
	}
	texts := prompteradapters.SplitQuestionText(question, line)
	if prompteradapters.IsChoiceQuestionKind(question.Kind) {
		numberedTexts, reason := turnOptionNumbersIntoValues(question, texts)
		if reason != "" {
			return sharedmodels.Answer{}, reason, nil
		}
		texts = numberedTexts
	}
	values, err := prompteradapters.ResolvePersonAnswerTexts(question, texts)
	if err != nil {
		return sharedmodels.Answer{}, prompteradapters.InvalidAnswerReason(err), nil
	}
	return sharedmodels.Answer{QuestionID: question.ID, Values: values, UsedDefault: false}, "", nil
}

// turnOptionNumbersIntoValues replaces each digits-only token by the option at that 1-based position, with the
// rule of prompteradapters.OptionAtTypedPosition. A token that matches an option value or label is kept as it is,
// and so is any other number when the question also takes a typed answer (AllowOther).
func turnOptionNumbersIntoValues(question sharedmodels.Question, texts []string) ([]string, string) {
	convertedTexts := make([]string, 0, len(texts))
	for _, text := range texts {
		if optionValue, isPosition := prompteradapters.OptionAtTypedPosition(question, text); isPosition {
			convertedTexts = append(convertedTexts, optionValue)
			continue
		}
		_, matchesOption := prompteradapters.MatchQuestionOption(question, text)
		if matchesOption || question.AllowOther || !isPromptOptionNumber(strings.TrimSpace(text)) {
			convertedTexts = append(convertedTexts, text)
			continue
		}
		return nil, "pick a number from 1 to " + strconv.Itoa(len(question.Options))
	}
	return convertedTexts, ""
}

// isPromptOptionNumber says whether text is one or more characters 0 to 9.
func isPromptOptionNumber(text string) bool {
	if text == "" {
		return false
	}
	for _, character := range text {
		if character < '0' || character > '9' {
			return false
		}
	}
	return true
}

// IsInteractiveInput says whether input is a terminal: an *os.File with the character-device mode.
func IsInteractiveInput(input io.Reader) bool {
	file, isFile := input.(*os.File)
	if !isFile {
		return false
	}
	fileInfo, err := file.Stat()
	if err != nil {
		return false
	}
	return fileInfo.Mode()&os.ModeCharDevice != 0
}
