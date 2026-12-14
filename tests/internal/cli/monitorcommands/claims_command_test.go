package monitorcommands_test

import (
	"context"
	"strings"
	"testing"

	monitorcommands "harness_cli/internal/cli/monitorcommands"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/services/monitor"
)

// claimsCommandExpectedText is the §4.7 example output, byte for byte.
const claimsCommandExpectedText = `Re-checked 3 of 9 research claims.
C7  changed  bound to: publish
  was: X API Basic tier allows 100 posts per 24 hours per user
  now: X API Basic tier allows 50 posts per 24 hours per user
C12  confirmed
C9  unconfirmed  not_verified:single_source
Nodes to re-verify: publish (version bump: minor, re-accept: if_limit_tightened)
Next: forge update --trigger research_expiry --claims C7 "research claims C7 changed"
`

// claimsCommandFakeService is a ClaimRecheckService that returns a fixed result and error and records its calls.
type claimsCommandFakeService struct {
	result       types.ClaimRecheckResult
	err          error
	requests     []types.ClaimRecheckRequest
	contexts     []context.Context
	deployChecks int
}

// RecheckClaims records the request and returns the fixed answer.
func (service *claimsCommandFakeService) RecheckClaims(ctx context.Context, request types.ClaimRecheckRequest) (types.ClaimRecheckResult, error) {
	service.requests = append(service.requests, request)
	service.contexts = append(service.contexts, ctx)
	return service.result, service.err
}

// RecheckBeforeDeploy counts the call; the claims command never uses it.
func (service *claimsCommandFakeService) RecheckBeforeDeploy(ctx context.Context) (types.ClaimRecheckResult, error) {
	service.deployChecks++
	return types.ClaimRecheckResult{}, nil
}

// claimsCommandResult is the §4.7 example result: one changed, one confirmed and one unconfirmed claim of nine.
func claimsCommandResult() types.ClaimRecheckResult {
	return types.ClaimRecheckResult{
		TotalClaims: 9,
		Items: []types.ClaimRecheckItem{
			{ClaimID: "C7", Facet: researchmodels.ClaimFacetPlatform, Outcome: monitor.ClaimRecheckOutcomeChanged, OldText: "X API Basic tier allows 100 posts per 24 hours per user", NewText: "X API Basic tier allows 50 posts per 24 hours per user", BoundNodes: []string{"publish"}},
			{ClaimID: "C12", Facet: researchmodels.ClaimFacetPlatform, Outcome: monitor.ClaimRecheckOutcomeConfirmed},
			{ClaimID: "C9", Facet: researchmodels.ClaimFacetPlatform, Outcome: monitor.ClaimRecheckOutcomeUnconfirmed, Reason: "not_verified:single_source"},
		},
		ChangedClaims:     []string{"C7"},
		UnconfirmedClaims: []string{"C9"},
		SpecFound:         true,
		Impact:            &designmodels.ImpactAnalysis{ImpactedNodes: []string{"publish"}},
		Plan:              &designmodels.ReverifyPlan{Bump: designmodels.VersionBumpMinor, Reaccept: designmodels.ReacceptIfLimitTightened, ClaimsToRecheck: []string{"C7"}},
	}
}

// T20 (R24, §4.7; E01, E02, E36, E37): the exact output, --all, the empty cases and output before the exit-7 error.
func TestClaimsRecheckCommandPrintsOutcomesAndNextStep(t *testing.T) {
	t.Run("§4.7 output, then the exit 7 error", func(t *testing.T) {
		claimsService := &claimsCommandFakeService{result: claimsCommandResult(), err: monitorerrors.NewErrClaimsUnconfirmed([]string{"C9"})}

		result := clitest.RunCommand(t, monitorcommands.NewClaimsCommand(claimsService), "", "recheck")

		if result.Stdout != claimsCommandExpectedText {
			t.Errorf("expected:\n%s\ngot:\n%s", claimsCommandExpectedText, result.Stdout)
		}
		if result.ExitCode != sharederrors.ExitCodeBlocked || strings.Count(result.Stderr, "Error: ") != 1 || !strings.Contains(result.Stderr, "research claims C9 could not be confirmed") {
			t.Errorf("expected exit 7 and the error printed once, got %d and %q", result.ExitCode, result.Stderr)
		}
		if len(claimsService.requests) != 1 || claimsService.requests[0].All || claimsService.contexts[0] == nil {
			t.Errorf("expected one call with All false and the command context, got %+v", claimsService.requests)
		}
	})
	t.Run("--all reaches the request", func(t *testing.T) {
		claimsService := &claimsCommandFakeService{result: types.ClaimRecheckResult{TotalClaims: 2}}

		result := clitest.RunCommand(t, monitorcommands.NewClaimsCommand(claimsService), "", "recheck", "--all")

		if result.ExitCode != sharederrors.ExitCodeSuccess || len(claimsService.requests) != 1 || !claimsService.requests[0].All {
			t.Errorf("expected All true, got %+v and exit %d", claimsService.requests, result.ExitCode)
		}
	})
	t.Run("--all=false keeps All false", func(t *testing.T) {
		claimsService := &claimsCommandFakeService{result: types.ClaimRecheckResult{TotalClaims: 2}}

		clitest.RunCommand(t, monitorcommands.NewClaimsCommand(claimsService), "", "recheck", "--all=false")

		if len(claimsService.requests) != 1 || claimsService.requests[0].All {
			t.Errorf("expected All false, got %+v", claimsService.requests)
		}
	})
	t.Run("no claims yet", func(t *testing.T) {
		claimsService := &claimsCommandFakeService{}

		result := clitest.RunCommand(t, monitorcommands.NewClaimsCommand(claimsService), "", "recheck")

		if result.Stdout != "No research claims yet. Run \"forge research\" first.\n" || result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Errorf("unexpected output %q (exit %d)", result.Stdout, result.ExitCode)
		}
	})
	t.Run("nothing due", func(t *testing.T) {
		claimsService := &claimsCommandFakeService{result: types.ClaimRecheckResult{TotalClaims: 9}}

		result := clitest.RunCommand(t, monitorcommands.NewClaimsCommand(claimsService), "", "recheck")

		if result.Stdout != "All 9 research claims are current. Nothing to re-check.\n" || result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Errorf("unexpected output %q (exit %d)", result.Stdout, result.ExitCode)
		}
	})
	t.Run("a plan with no impacted nodes prints no Nodes or Next line", func(t *testing.T) {
		resultData := claimsCommandResult()
		resultData.Impact = &designmodels.ImpactAnalysis{ImpactedNodes: []string{}}

		result := clitest.RunCommand(t, monitorcommands.NewClaimsCommand(&claimsCommandFakeService{result: resultData}), "", "recheck")

		if strings.Contains(result.Stdout, "Nodes to re-verify:") || strings.Contains(result.Stdout, "Next:") {
			t.Errorf("expected no Nodes or Next line, got:\n%s", result.Stdout)
		}
	})
	t.Run("no plan prints no Nodes or Next line", func(t *testing.T) {
		resultData := claimsCommandResult()
		resultData.Impact = nil
		resultData.Plan = nil

		result := clitest.RunCommand(t, monitorcommands.NewClaimsCommand(&claimsCommandFakeService{result: resultData}), "", "recheck")

		if strings.Contains(result.Stdout, "Nodes to re-verify:") || strings.Contains(result.Stdout, "Next:") {
			t.Errorf("expected no Nodes or Next line, got:\n%s", result.Stdout)
		}
	})
}

// T21 (R24; E03, E33, E34, E35, E36): arguments and unknown flags never reach the service; service errors pass through.
func TestClaimsRecheckCommandRejectsArgsAndPassesErrors(t *testing.T) {
	t.Run("E03 a positional argument is exit 2", func(t *testing.T) {
		claimsService := &claimsCommandFakeService{}

		result := clitest.RunCommand(t, monitorcommands.NewClaimsCommand(claimsService), "", "recheck", "extra")

		if result.ExitCode != sharederrors.ExitCodeInvalidInput || result.Stderr != "Error: invalid arguments: claims recheck takes no arguments\n" || len(claimsService.requests) != 0 {
			t.Errorf("expected exit 2 with the arguments message and no call, got %d %q", result.ExitCode, result.Stderr)
		}
	})
	t.Run("E34 an empty-string argument is still an argument", func(t *testing.T) {
		claimsService := &claimsCommandFakeService{}

		result := clitest.RunCommand(t, monitorcommands.NewClaimsCommand(claimsService), "", "recheck", "")

		if result.ExitCode != sharederrors.ExitCodeInvalidInput || len(claimsService.requests) != 0 {
			t.Errorf("expected exit 2 and no call, got %d", result.ExitCode)
		}
	})
	t.Run("E33 an unknown flag fails without a call", func(t *testing.T) {
		claimsService := &claimsCommandFakeService{}

		result := clitest.RunCommand(t, monitorcommands.NewClaimsCommand(claimsService), "", "recheck", "--al")

		if result.ExitCode == sharederrors.ExitCodeSuccess || !strings.HasPrefix(result.Stderr, "Error: ") || len(claimsService.requests) != 0 {
			t.Errorf("expected a failure with no call, got %d %q", result.ExitCode, result.Stderr)
		}
	})
	t.Run("E36 a service error with an empty result prints no table", func(t *testing.T) {
		claimsService := &claimsCommandFakeService{err: sharederrors.NewErrCoreUpstream("overloaded")}

		result := clitest.RunCommand(t, monitorcommands.NewClaimsCommand(claimsService), "", "recheck")

		if result.ExitCode != sharederrors.ExitCodeDependencyUnavailable || result.Stdout != "" || strings.Count(result.Stderr, "Error: ") != 1 {
			t.Errorf("expected exit 9, no stdout and one error line, got %d %q %q", result.ExitCode, result.Stdout, result.Stderr)
		}
	})
	t.Run("no project is exit 3", func(t *testing.T) {
		claimsService := &claimsCommandFakeService{err: sharederrors.NewErrProjectNotFound("/x")}

		result := clitest.RunCommand(t, monitorcommands.NewClaimsCommand(claimsService), "", "recheck")

		if result.ExitCode != sharederrors.ExitCodeNotFound || result.Stdout != "" {
			t.Errorf("expected exit 3 and no stdout, got %d %q", result.ExitCode, result.Stdout)
		}
	})
	t.Run("E35 forge claims alone prints help that lists recheck", func(t *testing.T) {
		claimsService := &claimsCommandFakeService{}

		result := clitest.RunCommand(t, monitorcommands.NewClaimsCommand(claimsService), "")

		if result.ExitCode != sharederrors.ExitCodeSuccess || !strings.Contains(result.Stdout, "recheck") || len(claimsService.requests) != 0 {
			t.Errorf("expected help with recheck and exit 0, got %d %q", result.ExitCode, result.Stdout)
		}
	})
}
