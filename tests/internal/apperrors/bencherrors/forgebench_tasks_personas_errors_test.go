package bencherrors_test

import (
	"errors"
	"testing"

	bencherrors "harness_cli/internal/apperrors/bencherrors"

	"harness_cli/internal/apperrors/sharederrors"
)

// errForgebenchErrorsTestCause is the wrapped cause of the bench task file error tests.
var errForgebenchErrorsTestCause = errors.New("yaml: line 3: field hidden not found in type models.BenchTask")

// T29 (S59 §4.7, §5 row 2): every ForgeBench task and persona error has its documented code, exit code and message.
func TestForgebenchTaskAndPersonaErrorsHaveTheDocumentedCodesAndMessages(t *testing.T) {
	testCases := []struct {
		name             string
		err              error
		expectedCode     string
		expectedExitCode int
		expectedMessage  string
	}{
		{"persona invalid", bencherrors.NewErrPersonaInvalid("career-switcher", "name is blank"), "persona_invalid", sharederrors.ExitCodeInvalidInput, `persona "career-switcher" is not valid: name is blank`},
		{"bench task file invalid", bencherrors.NewErrBenchTaskFileInvalid("tasks/a-task/task.yaml", "schema_version is 2, expected 1", nil), "bench_task_file_invalid", sharederrors.ExitCodeInvalidInput, "tasks/a-task/task.yaml: schema_version is 2, expected 1"},
		{"persona gate override", bencherrors.NewErrPersonaGateOverride("career-switcher", "G1_override"), "persona_gate_override", sharederrors.ExitCodeInvalidInput, `persona "career-switcher" lists override gate "G1_override"; a persona never approves an override`},
		{"persona gate unanswered", bencherrors.NewErrPersonaGateUnanswered("career-switcher", "design_pick", "not listed in gates"), "persona_gate_unanswered", sharederrors.ExitCodeGateNotPassed, `persona "career-switcher" cannot answer gate "design_pick": not listed in gates`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			codedError, isCoded := testCase.err.(interface{ ErrorCode() string })
			if !isCoded || codedError.ErrorCode() != testCase.expectedCode {
				t.Errorf("expected error code %q, got %v", testCase.expectedCode, testCase.err)
			}
			if sharederrors.ExitCodeFor(testCase.err) != testCase.expectedExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.expectedExitCode, sharederrors.ExitCodeFor(testCase.err))
			}
			if testCase.err.Error() != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, testCase.err.Error())
			}
		})
	}
}

// T29 (S59 §4.7): the bench task file error keeps its path, reason and cause, and unwraps to the cause.
func TestForgebenchTaskFileErrorKeepsItsFieldsAndUnwrapsTheCause(t *testing.T) {
	err := bencherrors.NewErrBenchTaskFileInvalid("tasks/a-task/task.yaml", "is not valid YAML: cause", errForgebenchErrorsTestCause)

	var fileError *bencherrors.ErrBenchTaskFileInvalid
	isFileError := errors.As(err, &fileError)

	if !isFileError {
		t.Fatalf("expected *ErrBenchTaskFileInvalid, got %T", err)
	}
	if fileError.Path != "tasks/a-task/task.yaml" || fileError.Reason != "is not valid YAML: cause" {
		t.Errorf("expected the path and reason to be kept, got %+v", fileError)
	}
	if !errors.Is(err, errForgebenchErrorsTestCause) {
		t.Errorf("expected the error to unwrap to its cause")
	}
	if errors.Unwrap(bencherrors.NewErrBenchTaskFileInvalid("p", "r", nil)) != nil {
		t.Errorf("expected a nil cause to unwrap to nil")
	}
}

// T29 (S59 §4.7): the persona errors keep the fields later specs read (S67, S72).
func TestForgebenchPersonaErrorsKeepTheirFields(t *testing.T) {
	var personaInvalid *bencherrors.ErrPersonaInvalid
	var gateOverride *bencherrors.ErrPersonaGateOverride
	var gateUnanswered *bencherrors.ErrPersonaGateUnanswered

	isPersonaInvalid := errors.As(bencherrors.NewErrPersonaInvalid("career-switcher", "name is blank"), &personaInvalid)
	isGateOverride := errors.As(bencherrors.NewErrPersonaGateOverride("career-switcher", "G1_override"), &gateOverride)
	isGateUnanswered := errors.As(bencherrors.NewErrPersonaGateUnanswered("career-switcher", "design_pick", "not listed in gates"), &gateUnanswered)

	if !isPersonaInvalid || personaInvalid.PersonaID != "career-switcher" || personaInvalid.Reason != "name is blank" {
		t.Errorf("ErrPersonaInvalid fields not kept: %+v", personaInvalid)
	}
	if !isGateOverride || gateOverride.PersonaID != "career-switcher" || gateOverride.Gate != "G1_override" {
		t.Errorf("ErrPersonaGateOverride fields not kept: %+v", gateOverride)
	}
	if !isGateUnanswered || gateUnanswered.PersonaID != "career-switcher" || gateUnanswered.Gate != "design_pick" || gateUnanswered.Reason != "not listed in gates" {
		t.Errorf("ErrPersonaGateUnanswered fields not kept: %+v", gateUnanswered)
	}
}
