package executioncommands_test

import (
	"context"
	"io"
	"strings"
	"testing"

	executioncommands "harness_cli/internal/cli/executioncommands"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/pipelineerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/requests"
)

// execCommandResultLine is what the fake service writes on stdout, like one real result line.
const execCommandResultLine = `{"schema_version":1,"kind":"result","seq":1,"result":{"status":"finished"}}` + "\n"

// execCommandFakeService records each request, writes one line to the given stdout and returns the scripted error.
type execCommandFakeService struct {
	requests []requests.ExecRequest
	err      error
}

// Exec records the request, writes the scripted line and returns the scripted error.
func (service *execCommandFakeService) Exec(ctx context.Context, request requests.ExecRequest, standardOutput io.Writer) (eventadapters.ExecResult, error) {
	service.requests = append(service.requests, request)
	if _, err := io.WriteString(standardOutput, execCommandResultLine); err != nil {
		return eventadapters.ExecResult{}, err
	}
	return eventadapters.ExecResult{Status: "finished"}, service.err
}

// T22 (R17, E05; finder E-05, E-09): the goal is the one positional argument, also after "--" when it starts with
// "-"; every flag fills the request; the service writes to the command's stdout and nothing else is printed.
func TestExecCommandPassesGoalAfterDoubleDashAndFlags(t *testing.T) {
	testCases := []struct {
		name            string
		arguments       []string
		expectedRequest requests.ExecRequest
	}{
		{
			name:      "answers, schema and stop after with a dashed goal",
			arguments: []string{"--json", "--answers", "my answers.json", "--output-schema", "result-schema.json", "--stop-after", "research", "--", "--weird goal"},
			expectedRequest: requests.ExecRequest{Goal: "--weird goal", JSON: true, AnswersPath: "my answers.json",
				OutputSchemaPath: "result-schema.json", StopAfter: "research"},
		},
		{
			name:            "persona as S67 starts it",
			arguments:       []string{"--json", "--persona", "/tmp/task/persona.yaml", "--stop-after", "simulate", "--", "Track job applications"},
			expectedRequest: requests.ExecRequest{Goal: "Track job applications", JSON: true, PersonaPath: "/tmp/task/persona.yaml", StopAfter: "simulate"},
		},
		{
			name:            "empty answers value with a persona",
			arguments:       []string{"--json", "--answers", "", "--persona", "p.yaml", "Track job applications"},
			expectedRequest: requests.ExecRequest{Goal: "Track job applications", JSON: true, PersonaPath: "p.yaml"},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			execService := &execCommandFakeService{}

			result := clitest.RunCommand(t, executioncommands.NewExecCommand(execService), "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
				t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
			}
			if len(execService.requests) != 1 || execService.requests[0] != testCase.expectedRequest {
				t.Fatalf("expected request %#v, got %#v", testCase.expectedRequest, execService.requests)
			}
			if result.Stdout != execCommandResultLine {
				t.Errorf("expected only the service's line on stdout, got %q", result.Stdout)
			}
		})
	}
}

// T22 (R17, R06): the service's error is returned unchanged, so the command exits with its code after the
// result line, and the error goes to stderr only.
func TestExecCommandReturnsTheServiceErrorUnchanged(t *testing.T) {
	execService := &execCommandFakeService{err: pipelineerrors.NewErrPipelinePhaseBlocked("research", "blocked", "must gap G3 rejected")}

	result := clitest.RunCommand(t, executioncommands.NewExecCommand(execService), "", "--json", "--", "Track job applications")

	if result.ExitCode != sharederrors.ExitCodeBlocked {
		t.Errorf("expected exit 7, got %d", result.ExitCode)
	}
	if result.Stdout != execCommandResultLine {
		t.Errorf("expected only the result line on stdout, got %q", result.Stdout)
	}
	if !strings.HasPrefix(result.Stderr, "Error: ") || strings.Count(result.Stderr, "\n") != 1 {
		t.Errorf("expected one Error: line on stderr, got %q", result.Stderr)
	}
}

// T23 (R17, R01, E01-E03, D11; finder E-07, E-08; review F06): without --json (or with --json=false), with a flag
// Cobra cannot parse, and for any other broken request rule the command exits 2, prints nothing on stdout and
// never calls the service.
func TestExecCommandWithoutJSONFlagReturnsInvalidInput(t *testing.T) {
	testCases := []struct {
		name       string
		arguments  []string
		stderrPart string
	}{
		{name: "no --json", arguments: []string{"Track job applications"}, stderrPart: "forge exec needs --json"},
		{name: "--json=false", arguments: []string{"--json=false", "Track job applications"}, stderrPart: "forge exec needs --json"},
		{name: "answers and persona", arguments: []string{"--json", "--answers", "a.json", "--persona", "p.yaml", "Track job applications"},
			stderrPart: "use --answers or --persona, not both"},
		{name: "stop after deploy", arguments: []string{"--json", "--stop-after", "deploy", "Track job applications"},
			stderrPart: "stop-after"},
		{name: "blank goal", arguments: []string{"--json", "--", "   "}, stderrPart: "goal"},
		{name: "unknown flag", arguments: []string{"--json", "--unknown-flag", "--", "Track job applications"}, stderrPart: "unknown-flag"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			execService := &execCommandFakeService{}

			result := clitest.RunCommand(t, executioncommands.NewExecCommand(execService), "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d (stderr %q)", result.ExitCode, result.Stderr)
			}
			if result.Stdout != "" {
				t.Errorf("expected nothing on stdout, got %q", result.Stdout)
			}
			if len(execService.requests) != 0 {
				t.Errorf("expected the service never called, got %#v", execService.requests)
			}
			if !strings.HasPrefix(result.Stderr, "Error: ") || !strings.Contains(result.Stderr, testCase.stderrPart) {
				t.Errorf("expected an Error: line naming %q, got %q", testCase.stderrPart, result.Stderr)
			}
		})
	}
}

// T30 (R17, §4.7 "exactly one"; finder E-04): no goal or two goals is invalid input (exit 2) with stdout empty,
// and the service is never called.
func TestExecCommandRequiresExactlyOneGoal(t *testing.T) {
	testCases := []struct {
		name      string
		arguments []string
	}{
		{name: "no goal", arguments: []string{"--json"}},
		{name: "no goal after double dash", arguments: []string{"--json", "--"}},
		{name: "two goals", arguments: []string{"--json", "Track job applications", "and more"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			execService := &execCommandFakeService{}

			result := clitest.RunCommand(t, executioncommands.NewExecCommand(execService), "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d (stderr %q)", result.ExitCode, result.Stderr)
			}
			if result.Stdout != "" || len(execService.requests) != 0 {
				t.Errorf("expected no stdout and no service call, got %q and %#v", result.Stdout, execService.requests)
			}
		})
	}
}

// T38 (S75 R32, E01, D14; finder E04, E05): --ablation fills ExecRequest.Ablation (default ""), also next to the
// other flags; "--ablation" typed after "--" is goal text; an unknown or capitalised value is exit 2 with no service
// call; a missing value is a flag error (exit 2); given twice, the last value is the one that is checked.
func TestExecCommandPassesTheAblationFlag(t *testing.T) {
	passingCases := []struct {
		name            string
		arguments       []string
		expectedRequest requests.ExecRequest
	}{
		{
			name:            "l1-only as the bench runner starts it",
			arguments:       []string{"--ablation", "l1-only", "--json", "--persona", "/tmp/task/persona.yaml", "--stop-after", "simulate", "--", "Track job applications"},
			expectedRequest: requests.ExecRequest{Goal: "Track job applications", JSON: true, PersonaPath: "/tmp/task/persona.yaml", StopAfter: "simulate", Ablation: "l1-only"},
		},
		{
			name:            "no flag means no ablation",
			arguments:       []string{"--json", "Track job applications"},
			expectedRequest: requests.ExecRequest{Goal: "Track job applications", JSON: true},
		},
		{
			name:            "an empty value means no ablation (E03)",
			arguments:       []string{"--json", "--ablation", "", "Track job applications"},
			expectedRequest: requests.ExecRequest{Goal: "Track job applications", JSON: true},
		},
		{
			name:            "--ablation after -- is goal text (finder E05)",
			arguments:       []string{"--json", "--", "--ablation no-research"},
			expectedRequest: requests.ExecRequest{Goal: "--ablation no-research", JSON: true},
		},
		{
			name:            "given twice, the last value counts (finder E04)",
			arguments:       []string{"--json", "--ablation", "bogus", "--ablation", "no-research", "Track job applications"},
			expectedRequest: requests.ExecRequest{Goal: "Track job applications", JSON: true, Ablation: "no-research"},
		},
	}
	for _, testCase := range passingCases {
		t.Run(testCase.name, func(t *testing.T) {
			execService := &execCommandFakeService{}

			result := clitest.RunCommand(t, executioncommands.NewExecCommand(execService), "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
				t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
			}
			if len(execService.requests) != 1 || execService.requests[0] != testCase.expectedRequest {
				t.Fatalf("expected request %#v, got %#v", testCase.expectedRequest, execService.requests)
			}
		})
	}

	refusedCases := []struct {
		name          string
		arguments     []string
		expectedError string // "" = only the exit code and the single Error: line are checked
	}{
		{name: "unknown name", arguments: []string{"--json", "--ablation", "bogus", "goal"}, expectedError: "ablation: must be one of no-research, l1-only"},
		{name: "capitalised name (E01)", arguments: []string{"--json", "--ablation", "No-Research", "goal"}, expectedError: "ablation: must be one of no-research, l1-only"},
		{name: "padded name (E01)", arguments: []string{"--json", "--ablation", " no-research", "goal"}, expectedError: "ablation: must be one of no-research, l1-only"},
		{name: "last value unknown (finder E04)", arguments: []string{"--json", "--ablation", "l1-only", "--ablation", "bogus", "goal"}, expectedError: "ablation: must be one of no-research, l1-only"},
		{name: "missing value (finder E04)", arguments: []string{"--json", "goal", "--ablation"}},
	}
	for _, testCase := range refusedCases {
		t.Run(testCase.name, func(t *testing.T) {
			execService := &execCommandFakeService{}

			result := clitest.RunCommand(t, executioncommands.NewExecCommand(execService), "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d (%s)", result.ExitCode, result.Stderr)
			}
			if strings.Count(result.Stderr, "Error:") != 1 || !strings.Contains(result.Stderr, testCase.expectedError) {
				t.Errorf("expected one Error: line with %q, got %q", testCase.expectedError, result.Stderr)
			}
			if len(execService.requests) != 0 || result.Stdout != "" {
				t.Errorf("expected no service call and empty stdout, got %d calls and %q", len(execService.requests), result.Stdout)
			}
		})
	}
	t.Run("help names the closed list", func(t *testing.T) {
		command := executioncommands.NewExecCommand(&execCommandFakeService{})

		flag := command.Flags().Lookup("ablation")

		if flag == nil || flag.DefValue != "" || flag.Usage != "switch off one part of Forge for this run: no-research, l1-only" {
			t.Errorf("expected the --ablation flag with an empty default and the §4.9 help, got %+v", flag)
		}
	})
}
