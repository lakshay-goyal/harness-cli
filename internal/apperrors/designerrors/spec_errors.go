package designerrors

import (
	"fmt"
	"strings"
	"unicode"

	"harness_cli/internal/apperrors/sharederrors"
)

// decoderReasonListStart is how the YAML decoder starts its list of reasons ("unmarshal errors:" then a line break).
const decoderReasonListStart = ":\n  "

// decoderReasonListStartReplacement replaces decoderReasonListStart, so the first reason follows the colon on one line.
const decoderReasonListStartReplacement = ": "

// decoderLineBreak is how the YAML decoder separates the reasons in one error message.
const decoderLineBreak = "\n  "

// decoderReasonSeparator replaces decoderLineBreak, so the reason stays on one printed line.
const decoderReasonSeparator = "; "

// controlCharacterReplacement stands in for every control character of a decoder reason.
// The same value is used by specControlCharacterReplacement in internal/mappers/designmappers/spec_mapper.go.
const controlCharacterReplacement = "?"

// ErrSpecNotFound means there is no workflow spec file at the location.
type ErrSpecNotFound struct {
	Location string
}

// NewErrSpecNotFound creates an ErrSpecNotFound.
func NewErrSpecNotFound(location string) error {
	return &ErrSpecNotFound{Location: location}
}

func (e *ErrSpecNotFound) Error() string {
	return fmt.Sprintf("no workflow spec at %s yet; run the design first (run_design)", e.Location)
}

func (e *ErrSpecNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrSpecNotFound) ErrorCode() string { return "spec_not_found" }

// ErrLoadingSpec wraps a lower-level failure while checking for or reading the spec file.
type ErrLoadingSpec struct {
	Err error
}

// NewErrLoadingSpec creates an ErrLoadingSpec.
func NewErrLoadingSpec(err error) error {
	return &ErrLoadingSpec{Err: err}
}

func (e *ErrLoadingSpec) Error() string {
	return fmt.Sprintf("could not load the workflow spec: %v", e.Err)
}

func (e *ErrLoadingSpec) Unwrap() error     { return e.Err }
func (e *ErrLoadingSpec) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingSpec) ErrorCode() string { return "spec_load_failed" }

// ErrSavingSpec wraps a lower-level failure while writing the spec file.
type ErrSavingSpec struct {
	Err error
}

// NewErrSavingSpec creates an ErrSavingSpec.
func NewErrSavingSpec(err error) error {
	return &ErrSavingSpec{Err: err}
}

func (e *ErrSavingSpec) Error() string {
	return fmt.Sprintf("could not save the workflow spec: %v", e.Err)
}

func (e *ErrSavingSpec) Unwrap() error     { return e.Err }
func (e *ErrSavingSpec) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingSpec) ErrorCode() string { return "spec_save_failed" }

// ErrSpecMalformed means the spec file is not a YAML document this Forge can read.
type ErrSpecMalformed struct {
	Location string
	Err      error
}

// NewErrSpecMalformed creates an ErrSpecMalformed.
func NewErrSpecMalformed(location string, err error) error {
	return &ErrSpecMalformed{Location: location, Err: err}
}

func (e *ErrSpecMalformed) Error() string {
	return fmt.Sprintf("the workflow spec at %s is not valid YAML for this Forge: %s", e.Location, printableDecoderReason(e.Err))
}

func (e *ErrSpecMalformed) Unwrap() error     { return e.Err }
func (e *ErrSpecMalformed) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrSpecMalformed) ErrorCode() string { return "spec_malformed" }

// printableDecoderReason returns the decoder's message on one line with every control character
// (Unicode category Cc) replaced by "?". The decoder quotes text from the spec file, so without
// this a spec could send terminal escape codes to stderr. The "line N" part is kept.
// The control-character loop is the same as specPrintableText in internal/mappers/designmappers/spec_mapper.go
// (mappers may not import apperrors); change both together.
func printableDecoderReason(err error) string {
	if err == nil {
		return ""
	}
	reason := strings.ReplaceAll(err.Error(), decoderReasonListStart, decoderReasonListStartReplacement)
	reason = strings.ReplaceAll(reason, decoderLineBreak, decoderReasonSeparator)
	var builder strings.Builder
	for _, character := range reason {
		if unicode.IsControl(character) {
			builder.WriteString(controlCharacterReplacement)
			continue
		}
		builder.WriteRune(character)
	}
	return builder.String()
}

// ErrSpecInvalid means the spec file was read but breaks one or more validation rules.
type ErrSpecInvalid struct {
	Path         string
	ProblemCount int
}

// NewErrSpecInvalid creates an ErrSpecInvalid.
func NewErrSpecInvalid(path string, problemCount int) error {
	return &ErrSpecInvalid{Path: path, ProblemCount: problemCount}
}

func (e *ErrSpecInvalid) Error() string {
	return fmt.Sprintf("%s has %d problem(s); fix them and run \"forge spec validate\" again", e.Path, e.ProblemCount)
}

func (e *ErrSpecInvalid) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrSpecInvalid) ErrorCode() string { return "spec_invalid" }

// ErrSpecUnhashable means the spec could not be turned into canonical JSON (for example a NaN threshold).
type ErrSpecUnhashable struct {
	Err error
}

// NewErrSpecUnhashable creates an ErrSpecUnhashable.
func NewErrSpecUnhashable(err error) error {
	return &ErrSpecUnhashable{Err: err}
}

func (e *ErrSpecUnhashable) Error() string {
	return fmt.Sprintf("could not compute the spec content hash: %v", e.Err)
}

func (e *ErrSpecUnhashable) Unwrap() error     { return e.Err }
func (e *ErrSpecUnhashable) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrSpecUnhashable) ErrorCode() string { return "spec_unhashable" }
