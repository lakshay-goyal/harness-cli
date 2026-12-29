package prompteradapters

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"sort"
	"strconv"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
)

// CurrentAnswerFileSchemaVersion is the only answer-file format version Forge reads.
const CurrentAnswerFileSchemaVersion = 1

// MaxAnswerFileBytes is the largest answer file Forge reads (1 MiB).
const MaxAnswerFileBytes = 1 << 20

// Reason texts for an answer file that is not valid.
const (
	answerFileReasonTooLarge     = "is larger than 1048576 bytes"
	answerFileReasonNotAnObject  = "is not a JSON object (write it in JSON syntax, which is also valid YAML): "
	answerFileReasonUnknownKey   = "has an unknown key: "
	answerFileReasonDataAfter    = "has data after the JSON object"
	answerFileReasonNoAnswers    = `has no "answers" object`
	answerFileReasonBlankKey     = "has a blank answer key"
	answerFileReasonBadValueTail = " must be a string, a number, true/false or a non-empty list of strings"
	answerFileUnknownFieldPrefix = "json: unknown field"
)

// AnswerFilePrompter answers typed questions from an answer file, for headless runs.
// It satisfies services.Prompter by its method set (adapters never import services).
type AnswerFilePrompter struct {
	path     string
	answers  map[string][]string // answer key → texts
	usedKeys map[string]bool
}

// answerFileDocument is the shape of the answer file, decoded with DisallowUnknownFields.
type answerFileDocument struct {
	SchemaVersion int                        `json:"schema_version"`
	Answers       map[string]json.RawMessage `json:"answers"`
}

// NewAnswerFilePrompter reads and checks the answer file at path (relative to the working directory).
func NewAnswerFilePrompter(path string) (*AnswerFilePrompter, error) {
	// 1. Read the whole file, never more than the size limit plus one byte.
	fileBytes, err := readAnswerFileBytes(path)
	if err != nil {
		return nil, err
	}
	// 2. Decode it strictly: one JSON object, no unknown keys, nothing after it.
	document, err := decodeAnswerFileDocument(path, fileBytes)
	if err != nil {
		return nil, err
	}
	// 3. Check the version and every answer value, and turn each value into texts.
	answers, err := convertAnswerFileAnswers(path, document)
	if err != nil {
		return nil, err
	}
	return &AnswerFilePrompter{path: path, answers: answers, usedKeys: map[string]bool{}}, nil
}

// AnswerFilePath returns the path of the file.
func (prompter *AnswerFilePrompter) AnswerFilePath() string { return prompter.path }

// AnswerForSlot returns the file's answer for a slot without a question, so a never-asked slot such as budget can
// still use the value the file supplied. The key counts as used.
func (prompter *AnswerFilePrompter) AnswerForSlot(slotID string) ([]string, bool) {
	for key, texts := range prompter.answers {
		if key == slotID && !isOneBlankText(texts) {
			prompter.usedKeys[key] = true
			return append([]string{}, texts...), true
		}
	}
	return nil, false
}

// Ask answers the question from the file, by question id first and slot second.
func (prompter *AnswerFilePrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	// 1. Check the question itself before looking anything up.
	if err := CheckQuestion(question); err != nil {
		return sharedmodels.Answer{}, err
	}
	// 2. Find the entry by id, then by slot, and remember that its key was used.
	texts, found := prompter.findAnswerTexts(question)
	// 3. No entry, or one blank string: take the default, or fail.
	if !found || isOneBlankText(texts) {
		return prompter.defaultAnswerOrError(question)
	}
	// 4. Check the texts against the question. A wrong value fails at once.
	values, err := ResolveAnswerTexts(question, texts)
	if err != nil {
		return sharedmodels.Answer{}, err
	}
	return sharedmodels.Answer{QuestionID: question.ID, Values: values, UsedDefault: false}, nil
}

// UnusedAnswerKeys lists, sorted, the answer keys nothing has read yet (callers may warn about typos).
func (prompter *AnswerFilePrompter) UnusedAnswerKeys() []string {
	unusedKeys := []string{}
	for key := range prompter.answers {
		if !prompter.usedKeys[key] {
			unusedKeys = append(unusedKeys, key)
		}
	}
	sort.Strings(unusedKeys)
	return unusedKeys
}

// readAnswerFileBytes opens and reads the file, turning each failure into a typed error.
func readAnswerFileBytes(path string) ([]byte, error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, sharederrors.NewErrAnswerFileNotFound(path)
	}
	if err != nil {
		return nil, sharederrors.NewErrReadingAnswerFile(path, err)
	}
	defer file.Close()

	fileBytes, err := io.ReadAll(io.LimitReader(file, MaxAnswerFileBytes+1))
	if err != nil {
		return nil, sharederrors.NewErrReadingAnswerFile(path, err)
	}
	if len(fileBytes) > MaxAnswerFileBytes {
		return nil, sharederrors.NewErrAnswerFileInvalid(path, answerFileReasonTooLarge, nil)
	}
	return fileBytes, nil
}

// decodeAnswerFileDocument decodes exactly one JSON object and rejects unknown keys and trailing data.
func decodeAnswerFileDocument(path string, fileBytes []byte) (answerFileDocument, error) {
	var document answerFileDocument
	decoder := json.NewDecoder(bytes.NewReader(fileBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&document); err != nil {
		if strings.HasPrefix(err.Error(), answerFileUnknownFieldPrefix) {
			return document, sharederrors.NewErrAnswerFileInvalid(path, answerFileReasonUnknownKey+err.Error(), err)
		}
		return document, sharederrors.NewErrAnswerFileInvalid(path, answerFileReasonNotAnObject+err.Error(), err)
	}
	var anythingAfter json.RawMessage
	if err := decoder.Decode(&anythingAfter); !errors.Is(err, io.EOF) {
		return document, sharederrors.NewErrAnswerFileInvalid(path, answerFileReasonDataAfter, nil)
	}
	return document, nil
}

// convertAnswerFileAnswers checks the version and the answers object and converts every value to texts.
func convertAnswerFileAnswers(path string, document answerFileDocument) (map[string][]string, error) {
	if document.SchemaVersion != CurrentAnswerFileSchemaVersion {
		reason := "schema_version is " + strconv.Itoa(document.SchemaVersion) + ", expected " + strconv.Itoa(CurrentAnswerFileSchemaVersion)
		return nil, sharederrors.NewErrAnswerFileInvalid(path, reason, nil)
	}
	if document.Answers == nil {
		return nil, sharederrors.NewErrAnswerFileInvalid(path, answerFileReasonNoAnswers, nil)
	}
	answers := map[string][]string{}
	for key, rawValue := range document.Answers {
		if strings.TrimSpace(key) == "" {
			return nil, sharederrors.NewErrAnswerFileInvalid(path, answerFileReasonBlankKey, nil)
		}
		texts, ok := answerValueToTexts(rawValue)
		if !ok {
			return nil, sharederrors.NewErrAnswerFileInvalid(path, "answers."+key+answerFileReasonBadValueTail, nil)
		}
		answers[key] = texts
	}
	return answers, nil
}

// answerValueToTexts turns one JSON value into texts: string, number, true/false or a list of strings.
func answerValueToTexts(rawValue json.RawMessage) ([]string, bool) {
	text := strings.TrimSpace(string(rawValue))
	switch {
	case text == "true":
		return []string{sharedmodels.ConfirmAnswerYes}, true
	case text == "false":
		return []string{sharedmodels.ConfirmAnswerNo}, true
	case strings.HasPrefix(text, `"`):
		return jsonStringToTexts(rawValue)
	case strings.HasPrefix(text, "["):
		return jsonStringListToTexts(rawValue)
	case strings.HasPrefix(text, "-") || (text != "" && text[0] >= '0' && text[0] <= '9'):
		return []string{text}, true // a number keeps the way it was written
	}
	return nil, false
}

// jsonStringToTexts decodes one JSON string into one text.
func jsonStringToTexts(rawValue json.RawMessage) ([]string, bool) {
	var text string
	if err := json.Unmarshal(rawValue, &text); err != nil {
		return nil, false
	}
	return []string{text}, true
}

// jsonStringListToTexts decodes a non-empty list of JSON strings into one text per item.
func jsonStringListToTexts(rawValue json.RawMessage) ([]string, bool) {
	var items []json.RawMessage
	if err := json.Unmarshal(rawValue, &items); err != nil || len(items) == 0 {
		return nil, false
	}
	texts := []string{}
	for _, item := range items {
		itemTexts, ok := jsonStringToTexts(item)
		if !ok || !strings.HasPrefix(strings.TrimSpace(string(item)), `"`) {
			return nil, false
		}
		texts = append(texts, itemTexts...)
	}
	return texts, true
}

// findAnswerTexts looks the question up by id, then by slot, and marks the found key as used.
func (prompter *AnswerFilePrompter) findAnswerTexts(question sharedmodels.Question) ([]string, bool) {
	for _, key := range []string{question.ID, question.Slot} {
		texts, found := prompter.answers[key]
		if key != "" && found {
			prompter.usedKeys[key] = true
			return texts, true
		}
	}
	return nil, false
}

// defaultAnswerOrError returns the question's default answer, or ErrAnswerMissing when it has none.
func (prompter *AnswerFilePrompter) defaultAnswerOrError(question sharedmodels.Question) (sharedmodels.Answer, error) {
	answer, hasDefault := DefaultAnswer(question)
	if !hasDefault {
		return sharedmodels.Answer{}, sharederrors.NewErrAnswerMissing(question.ID, question.Slot, prompter.path)
	}
	return answer, nil
}

// isOneBlankText says whether the entry is exactly one blank string.
func isOneBlankText(texts []string) bool {
	return len(texts) == 1 && strings.TrimSpace(texts[0]) == ""
}
