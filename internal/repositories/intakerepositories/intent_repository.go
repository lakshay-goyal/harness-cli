package intakerepositories

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
)

// intentFileName is where the intent contract lives inside the forge folder.
const intentFileName = "intent.yaml"

// decodeReasonControlReplacement stands in for a control character in a decode reason, so text
// copied from intent.yaml (such as an unknown key) cannot drive the terminal (R26).
const decodeReasonControlReplacement = "?"

// judgeShorthandPattern matches the PRD §7.1 short form `judge(<rubric>)`; the outer parentheses hold the rubric.
var judgeShorthandPattern = regexp.MustCompile(`^judge\((.*)\)$`)

// IntentDecodeError says intent.yaml is not a valid intent document. Err is the decoder's or converter's reason.
type IntentDecodeError struct {
	Err error
}

// Error names the file and gives the reason, with control characters from the file replaced by "?".
func (decodeError *IntentDecodeError) Error() string {
	return intentFileName + ": " + printableDecodeReason(decodeError.Err)
}

// printableDecodeReason replaces every control character in the reason with "?". A yaml.TypeError puts
// each of its reasons on its own line, so each reason is cleaned on its own: the decoder's line breaks
// stay, but a newline copied from the file (inside a key) cannot start a line of its own.
func printableDecodeReason(reason error) string {
	var typeError *yaml.TypeError
	if !errors.As(reason, &typeError) {
		return replaceControlCharacters(reason.Error())
	}

	cleanedReasons := make([]string, 0, len(typeError.Errors))
	for _, typeReason := range typeError.Errors {
		cleanedReasons = append(cleanedReasons, replaceControlCharacters(typeReason))
	}
	cleanedTypeError := &yaml.TypeError{Errors: cleanedReasons}
	return cleanedTypeError.Error()
}

// replaceControlCharacters replaces every control character, the newline included, with "?".
func replaceControlCharacters(text string) string {
	var builder strings.Builder
	for _, character := range text {
		if unicode.IsControl(character) {
			builder.WriteString(decodeReasonControlReplacement)
			continue
		}
		builder.WriteRune(character)
	}
	return builder.String()
}

// Unwrap returns the decoder's or converter's reason.
func (decodeError *IntentDecodeError) Unwrap() error {
	return decodeError.Err
}

// intentFileDocument is the shape of intent.yaml on disk: the contract plus inputs and outputs written
// as one-key mappings (`- resume: file://resume.pdf`), which the model keeps as NamedSource values.
type intentFileDocument struct {
	intakemodels.IntentContract `yaml:",inline"`
	Inputs                      []map[string]any `yaml:"inputs,omitempty"`
	Outputs                     []map[string]any `yaml:"outputs,omitempty"`
}

type intentRepository struct {
	fileStore types.FileStore
}

// NewIntentRepository creates an IntentRepository on top of any FileStore.
func NewIntentRepository(fileStore types.FileStore) types.IntentRepository {
	return &intentRepository{fileStore: fileStore}
}

// SaveIntent writes the contract as YAML in one atomic write. Checks are always written in long form.
func (repository *intentRepository) SaveIntent(intent *intakemodels.IntentContract) error {
	inputs, err := fromNamedSources("inputs", intent.Inputs)
	if err != nil {
		return err
	}
	outputs, err := fromNamedSources("outputs", intent.Outputs)
	if err != nil {
		return err
	}

	document := intentFileDocument{IntentContract: *intent, Inputs: inputs, Outputs: outputs}
	data, err := sharedrepositories.EncodeYAML(document)
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(intentFileName, data)
}

// FindIntent reads intent.yaml and turns the PRD short forms into the model's long form.
func (repository *intentRepository) FindIntent() (*intakemodels.IntentContract, error) {
	data, err := repository.fileStore.ReadFile(intentFileName)
	if err != nil {
		return nil, err
	}

	intent, err := decodeIntentDocument(data)
	if err != nil {
		return nil, &IntentDecodeError{Err: err}
	}
	return intent, nil
}

// KeepPreviousIntent copies intent.yaml byte for byte to intent/previous/<contentHash>.yaml and returns the full
// location of the copy.
func (repository *intentRepository) KeepPreviousIntent(contentHash string) (string, error) {
	data, err := repository.fileStore.ReadFile(intentFileName)
	if err != nil {
		return "", err
	}
	copyPath := intakemodels.PreviousSignedIntentFolder + "/" + contentHash + ".yaml"
	if err := repository.fileStore.WriteFile(copyPath, data); err != nil {
		return "", err
	}
	return repository.fileStore.RootDirectory() + "/" + copyPath, nil
}

// IntentExists reports whether intent.yaml was saved before.
func (repository *intentRepository) IntentExists() (bool, error) {
	return repository.fileStore.FileExists(intentFileName)
}

// StorageLocation returns the full location of intent.yaml.
func (repository *intentRepository) StorageLocation() string {
	return repository.fileStore.RootDirectory() + "/" + intentFileName
}

// decodeIntentDocument decodes the YAML strictly and converts sources and judge shorthands.
func decodeIntentDocument(data []byte) (*intakemodels.IntentContract, error) {
	var document intentFileDocument
	if err := sharedrepositories.DecodeYAMLStrict(data, &document); err != nil {
		return nil, err
	}

	intent := document.IntentContract
	inputs, err := toNamedSources("inputs", document.Inputs)
	if err != nil {
		return nil, err
	}
	outputs, err := toNamedSources("outputs", document.Outputs)
	if err != nil {
		return nil, err
	}
	intent.Inputs = inputs
	intent.Outputs = outputs

	for index, criterion := range intent.SuccessCriteria {
		longFormCriterion, err := splitJudgeShorthand(index, criterion)
		if err != nil {
			return nil, err
		}
		intent.SuccessCriteria[index] = longFormCriterion
	}
	return &intent, nil
}

// toNamedSources turns one-key entries into NamedSource values: text becomes Value, a mapping becomes Settings.
func toNamedSources(listName string, entries []map[string]any) ([]intakemodels.NamedSource, error) {
	if entries == nil {
		return nil, nil
	}

	sources := []intakemodels.NamedSource{}
	for index, entry := range entries {
		if len(entry) != 1 {
			return nil, intakeerrors.NewErrIntentFileShape(fmt.Sprintf("%s[%d]: each entry needs exactly one name", listName, index))
		}
		for name, value := range entry {
			source, err := toNamedSource(listName, index, name, value)
			if err != nil {
				return nil, err
			}
			sources = append(sources, source)
		}
	}
	return sources, nil
}

// toNamedSource converts the value of one entry; anything other than text or a text-keyed mapping is an error.
func toNamedSource(listName string, index int, name string, value any) (intakemodels.NamedSource, error) {
	switch typedValue := value.(type) {
	case string:
		return intakemodels.NamedSource{Name: name, Value: typedValue}, nil
	case map[any]any:
		return intakemodels.NamedSource{}, intakeerrors.NewErrIntentFileShape(fmt.Sprintf("%s[%d]: the settings of %q must use text keys", listName, index, name))
	case map[string]any:
		if hasNonTextKeys(typedValue) {
			return intakemodels.NamedSource{}, intakeerrors.NewErrIntentFileShape(fmt.Sprintf("%s[%d]: the settings of %q must use text keys", listName, index, name))
		}
		return intakemodels.NamedSource{Name: name, Settings: typedValue}, nil
	default:
		return intakemodels.NamedSource{}, intakeerrors.NewErrIntentFileShape(fmt.Sprintf("%s[%d]: the value of %q must be text or a mapping", listName, index, name))
	}
}

// hasNonTextKeys reports whether a settings value holds a mapping with a non-text key (`{1: a}`) at any depth.
// Such a mapping cannot become JSON, so without this check it would fail later with a Go type name in the message.
func hasNonTextKeys(value any) bool {
	switch typedValue := value.(type) {
	case map[any]any:
		return true
	case map[string]any:
		for _, nestedValue := range typedValue {
			if hasNonTextKeys(nestedValue) {
				return true
			}
		}
	case []any:
		for _, item := range typedValue {
			if hasNonTextKeys(item) {
				return true
			}
		}
	}
	return false
}

// fromNamedSources turns NamedSource values back into one-key entries. A source with both a value
// and settings cannot be written in that form, so it is refused before anything is written.
func fromNamedSources(listName string, sources []intakemodels.NamedSource) ([]map[string]any, error) {
	if sources == nil {
		return nil, nil
	}

	entries := []map[string]any{}
	for index, source := range sources {
		if source.Value != "" && len(source.Settings) > 0 {
			return nil, intakeerrors.NewErrIntentFileShape(fmt.Sprintf("%s[%d] %q has both a value and settings", listName, index, source.Name))
		}
		if len(source.Settings) > 0 {
			entries = append(entries, map[string]any{source.Name: source.Settings})
			continue
		}
		entries = append(entries, map[string]any{source.Name: source.Value})
	}
	return entries, nil
}

// splitJudgeShorthand turns `check: judge(x)` into `check: judge` + `rubric: x`. An explicit rubric
// that names a different file is an error, because the file would say two things at once.
func splitJudgeShorthand(index int, criterion intakemodels.SuccessCriterion) (intakemodels.SuccessCriterion, error) {
	match := judgeShorthandPattern.FindStringSubmatch(criterion.Check)
	if match == nil {
		return criterion, nil
	}

	shorthandRubric := match[1]
	if criterion.Rubric != "" && criterion.Rubric != shorthandRubric {
		return criterion, intakeerrors.NewErrIntentFileShape(fmt.Sprintf("success_criteria[%d]: check names rubric %q but rubric is %q",
			index, shorthandRubric, criterion.Rubric))
	}
	criterion.Check = intakemodels.CriterionCheckJudge
	criterion.Rubric = shorthandRubric
	return criterion, nil
}
