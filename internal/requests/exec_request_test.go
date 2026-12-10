package requests

import (
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors"
)

// execRequestGoal is a valid goal used by every exec request case.
const execRequestGoal = "Post a weekly summary of my blog to X"

// execRequestValid returns a request that passes every rule; each case breaks one thing.
func execRequestValid() ExecRequest {
	return ExecRequest{Goal: execRequestGoal, JSON: true}
}

// T01 (R01, §4.2 rules 1-6, E01-E04; finder E-01, E-02, E-06, E-09): Validate returns ErrInvalidInput (exit 2)
// for the first broken rule in table order, and nil when every rule holds.
func TestExecRequestValidateRejectsEachBrokenRule(t *testing.T) {
	longPath := strings.Repeat("a", 4097)
	longestPath := strings.Repeat("a", 4096)
	testCases := []struct {
		name           string
		change         func(request *ExecRequest)
		expectedField  string // "" means the request is valid
		expectedReason string
	}{
		{name: "minimal request", change: func(request *ExecRequest) {}},
		{name: "answers, schema and stop after", change: func(request *ExecRequest) {
			request.AnswersPath = "my answers.json"
			request.OutputSchemaPath = "result-schema.json"
			request.StopAfter = "research"
		}},
		{name: "persona", change: func(request *ExecRequest) { request.PersonaPath = "personas/p.yaml" }},
		{name: "empty answers with persona counts as not given", change: func(request *ExecRequest) {
			request.AnswersPath = ""
			request.PersonaPath = "p.yaml"
		}},
		{name: "goal of 500 runes", change: func(request *ExecRequest) { request.Goal = strings.Repeat("g", 500) }},
		{name: "goal of 500 emoji runes", change: func(request *ExecRequest) { request.Goal = strings.Repeat("🚀", 500) }},
		{name: "path of 4096 bytes", change: func(request *ExecRequest) { request.OutputSchemaPath = longestPath }},
		{name: "json missing", change: func(request *ExecRequest) { request.JSON = false },
			expectedField: "json", expectedReason: "forge exec needs --json (it is the only output mode)"},
		{name: "json missing comes before a blank goal", change: func(request *ExecRequest) {
			request.JSON = false
			request.Goal = ""
		}, expectedField: "json", expectedReason: "forge exec needs --json (it is the only output mode)"},
		{name: "empty goal", change: func(request *ExecRequest) { request.Goal = "" },
			expectedField: "goal", expectedReason: "is required"},
		{name: "whitespace goal", change: func(request *ExecRequest) { request.Goal = "   \t\n" },
			expectedField: "goal", expectedReason: "is required"},
		{name: "goal of 501 runes", change: func(request *ExecRequest) { request.Goal = strings.Repeat("g", 501) },
			expectedField: "goal", expectedReason: "must be at most 500 characters"},
		{name: "goal of 501 emoji runes", change: func(request *ExecRequest) { request.Goal = strings.Repeat("🚀", 501) },
			expectedField: "goal", expectedReason: "must be at most 500 characters"},
		{name: "goal of 501 CJK runes", change: func(request *ExecRequest) { request.Goal = strings.Repeat("目", 501) },
			expectedField: "goal", expectedReason: "must be at most 500 characters"},
		{name: "answers and persona", change: func(request *ExecRequest) {
			request.AnswersPath = "a.json"
			request.PersonaPath = "p.yaml"
		}, expectedField: "answers", expectedReason: "use --answers or --persona, not both"},
		{name: "answers and persona comes before a bad stop after", change: func(request *ExecRequest) {
			request.AnswersPath = "a.json"
			request.PersonaPath = "p.yaml"
			request.StopAfter = "deploy"
		}, expectedField: "answers", expectedReason: "use --answers or --persona, not both"},
		{name: "answers path too long", change: func(request *ExecRequest) { request.AnswersPath = longPath },
			expectedField: "answers", expectedReason: "must be at most 4096 bytes"},
		{name: "answers path with NUL", change: func(request *ExecRequest) { request.AnswersPath = "a\x00.json" },
			expectedField: "answers", expectedReason: "must not contain a NUL byte"},
		{name: "persona path too long", change: func(request *ExecRequest) { request.PersonaPath = longPath },
			expectedField: "persona", expectedReason: "must be at most 4096 bytes"},
		{name: "persona path with NUL", change: func(request *ExecRequest) { request.PersonaPath = "p\x00.yaml" },
			expectedField: "persona", expectedReason: "must not contain a NUL byte"},
		{name: "output schema path too long", change: func(request *ExecRequest) { request.OutputSchemaPath = longPath },
			expectedField: "output-schema", expectedReason: "must be at most 4096 bytes"},
		{name: "output schema path with NUL", change: func(request *ExecRequest) { request.OutputSchemaPath = "s\x00.json" },
			expectedField: "output-schema", expectedReason: "must not contain a NUL byte"},
		{name: "stop after deploy", change: func(request *ExecRequest) { request.StopAfter = "deploy" },
			expectedField: "stop-after", expectedReason: "must be one of intake, research, design, build, verify, simulate"},
		{name: "stop after monitor", change: func(request *ExecRequest) { request.StopAfter = "monitor" },
			expectedField: "stop-after", expectedReason: "must be one of intake, research, design, build, verify, simulate"},
		{name: "stop after in the wrong case", change: func(request *ExecRequest) { request.StopAfter = "Research" },
			expectedField: "stop-after", expectedReason: "must be one of intake, research, design, build, verify, simulate"},
		{name: "stop after with a space", change: func(request *ExecRequest) { request.StopAfter = " research" },
			expectedField: "stop-after", expectedReason: "must be one of intake, research, design, build, verify, simulate"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			request := execRequestValid()
			testCase.change(&request)

			err := request.Validate()

			if testCase.expectedField == "" {
				if err != nil {
					t.Errorf("expected a valid request, got %v", err)
				}
				return
			}
			var invalidInputError *apperrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) {
				t.Fatalf("expected ErrInvalidInput for %q, got %v", testCase.expectedField, err)
			}
			if invalidInputError.Field != testCase.expectedField {
				t.Errorf("expected field %q, got %q", testCase.expectedField, invalidInputError.Field)
			}
			if invalidInputError.Reason != testCase.expectedReason {
				t.Errorf("expected reason %q, got %q", testCase.expectedReason, invalidInputError.Reason)
			}
			if apperrors.ExitCodeFor(err) != apperrors.ExitCodeInvalidInput {
				t.Errorf("expected exit code 2, got %d", apperrors.ExitCodeFor(err))
			}
		})
	}
}

// T01 (R01, §4.2 rule 6): every phase in ExecStopAfterPhases is accepted, and the list is the six S69 phases in order.
func TestExecRequestValidateAcceptsEveryStopAfterPhase(t *testing.T) {
	expectedPhases := []string{"intake", "research", "design", "build", "verify", "simulate"}

	if strings.Join(ExecStopAfterPhases, ",") != strings.Join(expectedPhases, ",") {
		t.Fatalf("expected stop-after phases %v, got %v", expectedPhases, ExecStopAfterPhases)
	}
	for _, phase := range ExecStopAfterPhases {
		request := execRequestValid()
		request.StopAfter = phase

		if err := request.Validate(); err != nil {
			t.Errorf("expected --stop-after %s to be valid, got %v", phase, err)
		}
	}
}
