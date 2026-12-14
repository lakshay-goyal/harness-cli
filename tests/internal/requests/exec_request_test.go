package requests_test

import (
	"errors"
	"strings"
	"testing"

	requests "harness_cli/internal/requests"

	"harness_cli/internal/apperrors/sharederrors"
)

// execRequestGoal is a valid goal used by every exec request case.
const execRequestGoal = "Post a weekly summary of my blog to X"

// execRequestValid returns a request that passes every rule; each case breaks one thing.
func execRequestValid() requests.ExecRequest {
	return requests.ExecRequest{Goal: execRequestGoal, JSON: true}
}

// T01 (R01, §4.2 rules 1-6, E01-E04; finder E-01, E-02, E-06, E-09): Validate returns ErrInvalidInput (exit 2)
// for the first broken rule in table order, and nil when every rule holds.
func TestExecRequestValidateRejectsEachBrokenRule(t *testing.T) {
	longPath := strings.Repeat("a", 4097)
	longestPath := strings.Repeat("a", 4096)
	testCases := []struct {
		name           string
		change         func(request *requests.ExecRequest)
		expectedField  string // "" means the request is valid
		expectedReason string
	}{
		{name: "minimal request", change: func(request *requests.ExecRequest) {}},
		{name: "answers, schema and stop after", change: func(request *requests.ExecRequest) {
			request.AnswersPath = "my answers.json"
			request.OutputSchemaPath = "result-schema.json"
			request.StopAfter = "research"
		}},
		{name: "persona", change: func(request *requests.ExecRequest) { request.PersonaPath = "personas/p.yaml" }},
		{name: "empty answers with persona counts as not given", change: func(request *requests.ExecRequest) {
			request.AnswersPath = ""
			request.PersonaPath = "p.yaml"
		}},
		{name: "goal of 500 runes", change: func(request *requests.ExecRequest) { request.Goal = strings.Repeat("g", 500) }},
		{name: "goal of 500 emoji runes", change: func(request *requests.ExecRequest) { request.Goal = strings.Repeat("🚀", 500) }},
		{name: "path of 4096 bytes", change: func(request *requests.ExecRequest) { request.OutputSchemaPath = longestPath }},
		{name: "json missing", change: func(request *requests.ExecRequest) { request.JSON = false },
			expectedField: "json", expectedReason: "forge exec needs --json (it is the only output mode)"},
		{name: "json missing comes before a blank goal", change: func(request *requests.ExecRequest) {
			request.JSON = false
			request.Goal = ""
		}, expectedField: "json", expectedReason: "forge exec needs --json (it is the only output mode)"},
		{name: "empty goal", change: func(request *requests.ExecRequest) { request.Goal = "" },
			expectedField: "goal", expectedReason: "is required"},
		{name: "whitespace goal", change: func(request *requests.ExecRequest) { request.Goal = "   \t\n" },
			expectedField: "goal", expectedReason: "is required"},
		{name: "goal of 501 runes", change: func(request *requests.ExecRequest) { request.Goal = strings.Repeat("g", 501) },
			expectedField: "goal", expectedReason: "must be at most 500 characters"},
		{name: "goal of 501 emoji runes", change: func(request *requests.ExecRequest) { request.Goal = strings.Repeat("🚀", 501) },
			expectedField: "goal", expectedReason: "must be at most 500 characters"},
		{name: "goal of 501 CJK runes", change: func(request *requests.ExecRequest) { request.Goal = strings.Repeat("目", 501) },
			expectedField: "goal", expectedReason: "must be at most 500 characters"},
		{name: "answers and persona", change: func(request *requests.ExecRequest) {
			request.AnswersPath = "a.json"
			request.PersonaPath = "p.yaml"
		}, expectedField: "answers", expectedReason: "use --answers or --persona, not both"},
		{name: "answers and persona comes before a bad stop after", change: func(request *requests.ExecRequest) {
			request.AnswersPath = "a.json"
			request.PersonaPath = "p.yaml"
			request.StopAfter = "deploy"
		}, expectedField: "answers", expectedReason: "use --answers or --persona, not both"},
		{name: "answers path too long", change: func(request *requests.ExecRequest) { request.AnswersPath = longPath },
			expectedField: "answers", expectedReason: "must be at most 4096 bytes"},
		{name: "answers path with NUL", change: func(request *requests.ExecRequest) { request.AnswersPath = "a\x00.json" },
			expectedField: "answers", expectedReason: "must not contain a NUL byte"},
		{name: "persona path too long", change: func(request *requests.ExecRequest) { request.PersonaPath = longPath },
			expectedField: "persona", expectedReason: "must be at most 4096 bytes"},
		{name: "persona path with NUL", change: func(request *requests.ExecRequest) { request.PersonaPath = "p\x00.yaml" },
			expectedField: "persona", expectedReason: "must not contain a NUL byte"},
		{name: "output schema path too long", change: func(request *requests.ExecRequest) { request.OutputSchemaPath = longPath },
			expectedField: "output-schema", expectedReason: "must be at most 4096 bytes"},
		{name: "output schema path with NUL", change: func(request *requests.ExecRequest) { request.OutputSchemaPath = "s\x00.json" },
			expectedField: "output-schema", expectedReason: "must not contain a NUL byte"},
		{name: "stop after deploy", change: func(request *requests.ExecRequest) { request.StopAfter = "deploy" },
			expectedField: "stop-after", expectedReason: "must be one of intake, research, design, build, verify, simulate"},
		{name: "stop after monitor", change: func(request *requests.ExecRequest) { request.StopAfter = "monitor" },
			expectedField: "stop-after", expectedReason: "must be one of intake, research, design, build, verify, simulate"},
		{name: "stop after in the wrong case", change: func(request *requests.ExecRequest) { request.StopAfter = "Research" },
			expectedField: "stop-after", expectedReason: "must be one of intake, research, design, build, verify, simulate"},
		{name: "stop after with a space", change: func(request *requests.ExecRequest) { request.StopAfter = " research" },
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
			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) {
				t.Fatalf("expected ErrInvalidInput for %q, got %v", testCase.expectedField, err)
			}
			if invalidInputError.Field != testCase.expectedField {
				t.Errorf("expected field %q, got %q", testCase.expectedField, invalidInputError.Field)
			}
			if invalidInputError.Reason != testCase.expectedReason {
				t.Errorf("expected reason %q, got %q", testCase.expectedReason, invalidInputError.Reason)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit code 2, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}
}

// T01 (R01, §4.2 rule 6): every phase in ExecStopAfterPhases is accepted, and the list is the six S69 phases in order.
func TestExecRequestValidateAcceptsEveryStopAfterPhase(t *testing.T) {
	expectedPhases := []string{"intake", "research", "design", "build", "verify", "simulate"}

	if strings.Join(requests.ExecStopAfterPhases, ",") != strings.Join(expectedPhases, ",") {
		t.Fatalf("expected stop-after phases %v, got %v", expectedPhases, requests.ExecStopAfterPhases)
	}
	for _, phase := range requests.ExecStopAfterPhases {
		request := execRequestValid()
		request.StopAfter = phase

		if err := request.Validate(); err != nil {
			t.Errorf("expected --stop-after %s to be valid, got %v", phase, err)
		}
	}
}

// ablationRequestTestReason is the reason both request files give for an unknown ablation (S75 R02).
const ablationRequestTestReason = "must be one of no-research, l1-only"

// ablationRequestTestBadNames are ablation values that must be refused: exact match only, no trim, no case folding,
// no Unicode look-alike (S75 R02, E01, E02; finder E01, E02).
var ablationRequestTestBadNames = []struct {
	name  string
	value string
}{
	{name: "capitalised (E01)", value: "No-Research"},
	{name: "leading space (E01)", value: " no-research"},
	{name: "trailing space", value: "l1-only "},
	{name: "non-ASCII hyphen look-alike (E01)", value: "no‑research"},
	{name: "trailing newline", value: "no-research\n"},
	{name: "tab inside", value: "l1-\tonly"},
	{name: "whitespace only is not blank (finder E02)", value: "   "},
	{name: "unknown name", value: "no-tests"},
	{name: "very long value (finder E02)", value: strings.Repeat("no-research", 500)},
}

// T03 (S75 R02, E01; finder E01, E02): ExecRequest accepts a blank or exactly known ablation and refuses anything
// else with ErrInvalidInput field "ablation" (exit 2), as the last rule (rule 7, after the stop-after rule).
func TestExecRequestValidateRejectsUnknownAblationLast(t *testing.T) {
	for _, knownName := range []string{"", "no-research", "l1-only"} {
		t.Run("accepts ablation ["+knownName+"]", func(t *testing.T) {
			request := execRequestValid()
			request.Ablation = knownName

			err := request.Validate()

			if err != nil {
				t.Errorf("expected ablation %q to pass, got %v", knownName, err)
			}
		})
	}
	for _, badName := range ablationRequestTestBadNames {
		t.Run(badName.name, func(t *testing.T) {
			request := execRequestValid()
			request.Ablation = badName.value

			err := request.Validate()

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
			if invalidInputError.Field != "ablation" || invalidInputError.Reason != ablationRequestTestReason {
				t.Errorf("expected ablation: %s, got %s: %s", ablationRequestTestReason, invalidInputError.Field, invalidInputError.Reason)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit code 2, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}
	t.Run("the stop-after rule comes before the ablation rule", func(t *testing.T) {
		request := execRequestValid()
		request.StopAfter = "deploy"
		request.Ablation = "bogus"

		err := request.Validate()

		var invalidInputError *sharederrors.ErrInvalidInput
		if !errors.As(err, &invalidInputError) || invalidInputError.Field != "stop-after" {
			t.Errorf("expected the stop-after error first, got %v", err)
		}
	})
	t.Run("the json rule comes before the ablation rule", func(t *testing.T) {
		request := execRequestValid()
		request.JSON = false
		request.Ablation = "bogus"

		err := request.Validate()

		var invalidInputError *sharederrors.ErrInvalidInput
		if !errors.As(err, &invalidInputError) || invalidInputError.Field != "json" {
			t.Errorf("expected the json error first, got %v", err)
		}
	})
}
