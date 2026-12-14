package verifycommands_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	verifycommands "harness_cli/internal/cli/verifycommands"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/dtos/verifydtos"
	"harness_cli/internal/mappers/verifymappers"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/verify"
)

// verifyFixCommandBlockedPath is the blocked report path of the command fixtures.
const verifyFixCommandBlockedPath = "reports/blocked-2026-11-28T09-00.json"

// verifyFixCommandFakeFixLoopService returns a fixed fix loop outcome and error and remembers every request.
type verifyFixCommandFakeFixLoopService struct {
	outcome          types.FixLoopOutcome
	err              error
	receivedRequests []types.FixLoopRequest
	receivedMarks    []any
	untilGreenCalls  int
}

// VerifyUntilGreen is not used by the command.
func (service *verifyFixCommandFakeFixLoopService) VerifyUntilGreen(ctx context.Context, request requests.VerifyRequest) (*verifymodels.VerifyReport, *verifymodels.BlockedReport, error) {
	service.untilGreenCalls++
	return service.outcome.Verify.Report, service.outcome.Blocked, service.err
}

// RunFixLoop remembers the request and the context mark and returns the fixed answer.
func (service *verifyFixCommandFakeFixLoopService) RunFixLoop(ctx context.Context, request types.FixLoopRequest) (types.FixLoopOutcome, error) {
	service.receivedRequests = append(service.receivedRequests, request)
	var mark any
	if ctx != nil {
		mark = ctx.Value(verifyCommandContextKey{})
	}
	service.receivedMarks = append(service.receivedMarks, mark)
	return service.outcome, service.err
}

// verifyFixCommandRepairedOutcome is a passing last run after the given tries, out of 3 tries and 200000 tokens.
func verifyFixCommandRepairedOutcome(triesUsed int, tokensUsed int) types.FixLoopOutcome {
	return types.FixLoopOutcome{
		Verify:      verifyCommandOutcome(true),
		TriesUsed:   triesUsed,
		MaxTries:    3,
		TokensUsed:  tokensUsed,
		TokenBudget: 200000,
	}
}

// verifyFixCommandBlockedOutcome is a failing last run with a saved blocked report and its ErrFixBudgetExhausted.
func verifyFixCommandBlockedOutcome(stopReason string, triesUsed int, tokensUsed int) (types.FixLoopOutcome, error) {
	verifyOutcome := verifyCommandOutcome(false)
	verifyOutcome.Report.Verdict = verifymodels.VerdictFail
	blockedReport := &verifymodels.BlockedReport{
		SchemaVersion: verifymodels.CurrentBlockedReportSchemaVersion, Workflow: "x-scheduled-posts", StopReason: stopReason,
		NodeID: "draft", Layer: verifymodels.LayerL1, Assertion: "out.text.length <= 280", TriesUsed: triesUsed, MaxTries: 3,
		TokensUsed: tokensUsed, TokenBudget: 200000, LastVerifyReportPath: verifyOutcome.ReportPath,
	}
	outcome := types.FixLoopOutcome{
		Verify: verifyOutcome, Blocked: blockedReport, BlockedReportPath: verifyFixCommandBlockedPath,
		TriesUsed: triesUsed, MaxTries: 3, TokensUsed: tokensUsed, TokenBudget: 200000,
	}
	err := verifyerrors.NewErrFixBudgetExhausted(verifyFixCommandBlockedPath, stopReason, "draft", verifymodels.LayerL1, "out.text.length <= 280", triesUsed)
	return outcome, err
}

// verifyFixCommandS54Text is what S54's command prints for the outcome: the expected start of every text output.
func verifyFixCommandS54Text(t *testing.T, verifyOutcome types.VerifyOutcome, arguments ...string) string {
	t.Helper()
	verifyService := &verifyCommandFakeService{outcome: verifyOutcome}
	return clitest.RunCommand(t, verifycommands.NewVerifyCommand(verifyService), "", arguments...).Stdout
}

// verifyFixCommandExecute runs a fresh command and returns its stdout and the raw error, so a test can read the
// typed error's field.
func verifyFixCommandExecute(t *testing.T, verifyService types.VerifyService, fixLoopService types.FixLoopService, arguments ...string) (string, error) {
	t.Helper()
	command := verifycommands.NewVerifyCommandWithFixLoop(verifyService, fixLoopService)
	var standardOutput, errorOutput bytes.Buffer
	command.SetArgs(arguments)
	command.SetOut(&standardOutput)
	command.SetErr(&errorOutput)
	command.SilenceErrors = true
	command.SilenceUsage = true
	err := command.Execute()
	return standardOutput.String(), err
}

// verifyFixCommandExpectFixBudgetError fails the test unless err is ErrInvalidInput for the fix-budget field.
func verifyFixCommandExpectFixBudgetError(t *testing.T, err error, expectedReason string) {
	t.Helper()
	var invalidInput *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInput) || invalidInput.Field != "fix-budget" {
		t.Fatalf("expected ErrInvalidInput for fix-budget, got %v", err)
	}
	if expectedReason != "" && invalidInput.Reason != expectedReason {
		t.Errorf("expected reason %q, got %q", expectedReason, invalidInput.Reason)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit 2, got %d", sharederrors.ExitCodeFor(err))
	}
}

// T30 (R25, R26): --fix-budget becomes MaxTries, an unset flag is UseConfiguredFixTries, S54's flags pass through,
// and the text is S54's report followed by the fix line when at least one try ran.
func TestVerifyCommandWithFixBudgetPrintsTheFixLine(t *testing.T) {
	t.Run("requests", func(t *testing.T) {
		flagCases := []struct {
			name            string
			arguments       []string
			expectedRequest types.FixLoopRequest
		}{
			{name: "flag not set", arguments: []string{}, expectedRequest: types.FixLoopRequest{MaxTries: verify.UseConfiguredFixTries}},
			{name: "fix budget 2", arguments: []string{"--fix-budget", "2"}, expectedRequest: types.FixLoopRequest{MaxTries: 2}},
			{
				name:            "with S54 flags",
				arguments:       []string{"--layer", "L3", "--k", "5", "--full", "--fix-budget", "4"},
				expectedRequest: types.FixLoopRequest{Verify: requests.VerifyRequest{TopLayer: "L3", K: 5, Full: true}, MaxTries: 4},
			},
		}
		for _, flagCase := range flagCases {
			t.Run(flagCase.name, func(t *testing.T) {
				verifyService := &verifyCommandFakeService{outcome: verifyCommandOutcome(true)}
				fixLoopService := &verifyFixCommandFakeFixLoopService{outcome: verifyFixCommandRepairedOutcome(0, 0)}

				result := clitest.RunCommand(t, verifycommands.NewVerifyCommandWithFixLoop(verifyService, fixLoopService), "", flagCase.arguments...)

				if result.ExitCode != sharederrors.ExitCodeSuccess {
					t.Fatalf("expected success, got exit %d and %q", result.ExitCode, result.Stderr)
				}
				if !reflect.DeepEqual(fixLoopService.receivedRequests, []types.FixLoopRequest{flagCase.expectedRequest}) {
					t.Errorf("expected one request %+v, got %+v", flagCase.expectedRequest, fixLoopService.receivedRequests)
				}
				if len(verifyService.receivedRequests) != 0 || fixLoopService.untilGreenCalls != 0 {
					t.Errorf("expected only RunFixLoop, got %d RunVerification and %d VerifyUntilGreen calls", len(verifyService.receivedRequests), fixLoopService.untilGreenCalls)
				}
			})
		}
	})

	t.Run("context", func(t *testing.T) {
		fixLoopService := &verifyFixCommandFakeFixLoopService{outcome: verifyFixCommandRepairedOutcome(0, 0)}
		command := verifycommands.NewVerifyCommandWithFixLoop(&verifyCommandFakeService{}, fixLoopService)
		command.SetContext(context.WithValue(context.Background(), verifyCommandContextKey{}, "from the test"))

		clitest.RunCommand(t, command, "")

		if len(fixLoopService.receivedMarks) != 1 || fixLoopService.receivedMarks[0] != "from the test" {
			t.Errorf("expected the command context passed to the fix loop, got %v", fixLoopService.receivedMarks)
		}
	})

	t.Run("fix line after a repair", func(t *testing.T) {
		outcome := verifyFixCommandRepairedOutcome(1, 5321)
		fixLoopService := &verifyFixCommandFakeFixLoopService{outcome: outcome}

		result := clitest.RunCommand(t, verifycommands.NewVerifyCommandWithFixLoop(&verifyCommandFakeService{}, fixLoopService), "", "--fix-budget", "2")

		expectedStdout := verifyFixCommandS54Text(t, outcome.Verify) + "fix loop: 1 of 3 tries used, 5321 of 200000 tokens\n"
		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != expectedStdout {
			t.Errorf("expected exit 0 and\n%s\ngot exit %d and\n%s", expectedStdout, result.ExitCode, result.Stdout)
		}
	})

	t.Run("no fix line without a try", func(t *testing.T) {
		outcome := verifyFixCommandRepairedOutcome(0, 0)
		fixLoopService := &verifyFixCommandFakeFixLoopService{outcome: outcome}

		result := clitest.RunCommand(t, verifycommands.NewVerifyCommandWithFixLoop(&verifyCommandFakeService{}, fixLoopService), "")

		if result.Stdout != verifyFixCommandS54Text(t, outcome.Verify) || strings.Contains(result.Stdout, "fix loop:") {
			t.Errorf("expected S54's text only, got\n%s", result.Stdout)
		}
	})
}

// T31 (R25; spec E04): a --fix-budget outside 0…10 is exit 2 for field fix-budget, before the fix loop is called.
func TestVerifyCommandRejectsAnOutOfRangeFixBudget(t *testing.T) {
	for _, badValue := range []string{"11", "-1", "-2", "100"} {
		t.Run(badValue, func(t *testing.T) {
			fixLoopService := &verifyFixCommandFakeFixLoopService{outcome: verifyFixCommandRepairedOutcome(0, 0)}

			result := clitest.RunCommand(t, verifycommands.NewVerifyCommandWithFixLoop(&verifyCommandFakeService{}, fixLoopService), "", "--fix-budget", badValue)
			stdout, err := verifyFixCommandExecute(t, &verifyCommandFakeService{}, fixLoopService, "--fix-budget", badValue)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d", result.ExitCode)
			}
			if result.Stderr != "Error: invalid fix-budget: must be between 0 and 10\n" {
				t.Errorf("expected the range message once, got %q", result.Stderr)
			}
			verifyFixCommandExpectFixBudgetError(t, err, "must be between 0 and 10")
			if result.Stdout != "" || stdout != "" || len(fixLoopService.receivedRequests) != 0 {
				t.Errorf("expected nothing printed and no fix loop call, got %q and %+v", result.Stdout, fixLoopService.receivedRequests)
			}
		})
	}
}

// T37 (R25; edge cases E01, E02): a --fix-budget that is blank, not a number or a decimal is ErrInvalidInput for
// field fix-budget (exit 2, never Cobra's own error), and the edges 0 and 10 are accepted.
func TestVerifyCommandReadsFixBudgetAsAWholeNumberInRange(t *testing.T) {
	for _, badValue := range []string{"abc", "1.5", ""} {
		t.Run("bad "+badValue, func(t *testing.T) {
			fixLoopService := &verifyFixCommandFakeFixLoopService{outcome: verifyFixCommandRepairedOutcome(0, 0)}

			stdout, err := verifyFixCommandExecute(t, &verifyCommandFakeService{}, fixLoopService, "--fix-budget", badValue)

			verifyFixCommandExpectFixBudgetError(t, err, "")
			if stdout != "" || len(fixLoopService.receivedRequests) != 0 {
				t.Errorf("expected nothing printed and no fix loop call, got %q and %+v", stdout, fixLoopService.receivedRequests)
			}
		})
	}

	for _, edgeCase := range []struct {
		value            string
		expectedMaxTries int
	}{{value: "0", expectedMaxTries: 0}, {value: "10", expectedMaxTries: 10}} {
		t.Run("edge "+edgeCase.value, func(t *testing.T) {
			fixLoopService := &verifyFixCommandFakeFixLoopService{outcome: verifyFixCommandRepairedOutcome(0, 0)}

			_, err := verifyFixCommandExecute(t, &verifyCommandFakeService{}, fixLoopService, "--fix-budget", edgeCase.value)

			if err != nil {
				t.Fatalf("expected %s accepted, got %v", edgeCase.value, err)
			}
			expected := []types.FixLoopRequest{{MaxTries: edgeCase.expectedMaxTries}}
			if !reflect.DeepEqual(fixLoopService.receivedRequests, expected) {
				t.Errorf("expected %+v, got %+v", expected, fixLoopService.receivedRequests)
			}
		})
	}
}

// T32 (R19, R26): a blocked loop prints S54's report, the fix line, then the blocked report path, and exits 7 with the
// message printed once; a not_fixable block with 0 tries prints the path without a fix line; an error before any
// report prints only the error.
func TestVerifyCommandPrintsTheBlockedReportPathAndExitsSeven(t *testing.T) {
	t.Run("tries exhausted", func(t *testing.T) {
		outcome, loopError := verifyFixCommandBlockedOutcome(verifymodels.BlockedStopTriesExhausted, 3, 16540)
		fixLoopService := &verifyFixCommandFakeFixLoopService{outcome: outcome, err: loopError}

		result := clitest.RunCommand(t, verifycommands.NewVerifyCommandWithFixLoop(&verifyCommandFakeService{}, fixLoopService), "")

		if result.ExitCode != sharederrors.ExitCodeBlocked {
			t.Fatalf("expected exit 7, got %d and %q", result.ExitCode, result.Stderr)
		}
		expectedStdout := verifyFixCommandS54Text(t, outcome.Verify) +
			"fix loop: 3 of 3 tries used, 16540 of 200000 tokens\n" +
			"blocked report: " + verifyFixCommandBlockedPath + "\n"
		if result.Stdout != expectedStdout {
			t.Errorf("expected\n%s\ngot\n%s", expectedStdout, result.Stdout)
		}
		if result.Stderr != "Error: "+loopError.Error()+"\n" || strings.Count(result.Stderr, "verification is blocked") != 1 {
			t.Errorf("expected the error printed once, got %q", result.Stderr)
		}
	})

	t.Run("not fixable without a try", func(t *testing.T) {
		outcome, loopError := verifyFixCommandBlockedOutcome(verifymodels.BlockedStopNotFixable, 0, 0)
		fixLoopService := &verifyFixCommandFakeFixLoopService{outcome: outcome, err: loopError}

		result := clitest.RunCommand(t, verifycommands.NewVerifyCommandWithFixLoop(&verifyCommandFakeService{}, fixLoopService), "")

		expectedStdout := verifyFixCommandS54Text(t, outcome.Verify) + "blocked report: " + verifyFixCommandBlockedPath + "\n"
		if result.ExitCode != sharederrors.ExitCodeBlocked || result.Stdout != expectedStdout {
			t.Errorf("expected exit 7 and\n%s\ngot exit %d and\n%s", expectedStdout, result.ExitCode, result.Stdout)
		}
	})

	t.Run("error before any report", func(t *testing.T) {
		loopError := verifyerrors.NewErrVerifyInputMissing("intent.yaml")
		fixLoopService := &verifyFixCommandFakeFixLoopService{err: loopError}

		result := clitest.RunCommand(t, verifycommands.NewVerifyCommandWithFixLoop(&verifyCommandFakeService{}, fixLoopService), "")

		if result.Stdout != "" {
			t.Errorf("expected nothing on stdout, got %q", result.Stdout)
		}
		if result.ExitCode != sharederrors.ExitCodeFor(loopError) || result.Stderr != "Error: "+loopError.Error()+"\n" {
			t.Errorf("expected only the error, got exit %d and %q", result.ExitCode, result.Stderr)
		}
	})
}

// T33 (R27; spec E27): S54's constructor keeps S54's behaviour, accepts --fix-budget 0, and refuses a --fix-budget
// above 0 with exit 2 before verify runs.
func TestVerifyCommandWithoutFixLoopKeepsS54BehaviourAndRejectsFixBudget(t *testing.T) {
	t.Run("no flag", func(t *testing.T) {
		verifyService := &verifyCommandFakeService{outcome: verifyCommandOutcome(true)}

		result := clitest.RunCommand(t, verifycommands.NewVerifyCommand(verifyService), "", "--layer", "L1")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got exit %d and %q", result.ExitCode, result.Stderr)
		}
		if !reflect.DeepEqual(verifyService.receivedRequests, []requests.VerifyRequest{{TopLayer: "L1"}}) {
			t.Errorf("expected S54's request, got %+v", verifyService.receivedRequests)
		}
		if strings.Contains(result.Stdout, "fix loop:") || strings.Contains(result.Stdout, "blocked report:") {
			t.Errorf("expected no fix lines, got\n%s", result.Stdout)
		}
	})

	t.Run("fix budget 0", func(t *testing.T) {
		verifyService := &verifyCommandFakeService{outcome: verifyCommandOutcome(true)}

		result := clitest.RunCommand(t, verifycommands.NewVerifyCommand(verifyService), "", "--fix-budget", "0")

		if result.ExitCode != sharederrors.ExitCodeSuccess || len(verifyService.receivedRequests) != 1 {
			t.Errorf("expected --fix-budget 0 to run plain verify, got exit %d (%q) and %d calls", result.ExitCode, result.Stderr, len(verifyService.receivedRequests))
		}
	})

	t.Run("fix budget 2", func(t *testing.T) {
		verifyService := &verifyCommandFakeService{outcome: verifyCommandOutcome(true)}

		result := clitest.RunCommand(t, verifycommands.NewVerifyCommand(verifyService), "", "--fix-budget", "2")
		_, err := verifyFixCommandExecute(t, verifyService, nil, "--fix-budget", "2")

		if result.ExitCode != sharederrors.ExitCodeInvalidInput {
			t.Errorf("expected exit 2, got %d", result.ExitCode)
		}
		if result.Stderr != "Error: invalid fix-budget: the fix loop is not available in this build\n" {
			t.Errorf("unexpected error line %q", result.Stderr)
		}
		verifyFixCommandExpectFixBudgetError(t, err, "the fix loop is not available in this build")
		if result.Stdout != "" || len(verifyService.receivedRequests) != 0 {
			t.Errorf("expected nothing printed and no verify call, got %q and %+v", result.Stdout, verifyService.receivedRequests)
		}
	})
}

// T34 (R26; spec E28): with --json, stdout is S54's JSON for the last run only, with no fix or blocked lines, even
// when the loop is blocked.
func TestVerifyCommandWithFixLoopPrintsOnlyJSONOnStdout(t *testing.T) {
	repairedOutcome := verifyFixCommandRepairedOutcome(1, 5321)
	blockedOutcome, blockedError := verifyFixCommandBlockedOutcome(verifymodels.BlockedStopTriesExhausted, 3, 16540)
	testCases := []struct {
		name             string
		outcome          types.FixLoopOutcome
		err              error
		expectedExitCode int
	}{
		{name: "repaired", outcome: repairedOutcome, expectedExitCode: sharederrors.ExitCodeSuccess},
		{name: "blocked", outcome: blockedOutcome, err: blockedError, expectedExitCode: sharederrors.ExitCodeBlocked},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixLoopService := &verifyFixCommandFakeFixLoopService{outcome: testCase.outcome, err: testCase.err}

			result := clitest.RunCommand(t, verifycommands.NewVerifyCommandWithFixLoop(&verifyCommandFakeService{}, fixLoopService), "", "--json", "--fix-budget", "3")

			if result.ExitCode != testCase.expectedExitCode {
				t.Fatalf("expected exit %d, got %d and %q", testCase.expectedExitCode, result.ExitCode, result.Stderr)
			}
			var printed verifydtos.VerifyReportDTO
			if err := json.Unmarshal([]byte(result.Stdout), &printed); err != nil {
				t.Fatalf("expected stdout to be one JSON document, got %v:\n%s", err, result.Stdout)
			}
			verifyOutcome := testCase.outcome.Verify
			expected := verifymappers.ToVerifyReportDTO(verifyOutcome.Report, verifyOutcome.ReportPath, verifyOutcome.HTMLReportPath, verifyOutcome.GateRecorded)
			if !reflect.DeepEqual(printed, expected) {
				t.Errorf("expected %+v, got %+v", expected, printed)
			}
			if strings.Contains(result.Stdout, "fix loop:") || strings.Contains(result.Stdout, "blocked report:") {
				t.Errorf("expected no fix lines on stdout, got\n%s", result.Stdout)
			}
		})
	}
}
