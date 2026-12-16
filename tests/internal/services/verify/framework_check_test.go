package verify_test

import (
	"errors"
	"testing"

	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/testutil"
)

// mismatchedFrameworkChecks are the two ways the framework check can stop a step.
func mismatchedFrameworkChecks() map[string]*testutil.FakeFrameworkChangeService {
	return map[string]*testutil.FakeFrameworkChangeService{
		"config.json": {CheckError: sharederrors.NewErrFrameworkMismatch("n8n", "crewai")},
		"spec.yaml":   {SpecError: sharederrors.NewErrSpecTargetMismatch(nil, &sharedmodels.ProductTarget{Framework: "n8n"})},
	}
}

// requireMismatchWithoutPerson fails unless err is a framework mismatch with exit 6 and nobody was asked.
func requireMismatchWithoutPerson(t *testing.T, err error, changeService *testutil.FakeFrameworkChangeService) {
	t.Helper()
	var codedError types.ErrorCoder
	if !errors.As(err, &codedError) || codedError.ErrorCode() != "framework_mismatch" {
		t.Fatalf("err = %v, want framework_mismatch", err)
	}
	if len(changeService.Prompters) != 1 || changeService.Prompters[0] != nil {
		t.Errorf("checked with %v, want once without a person", changeService.Prompters)
	}
}

// A partial verify (--node, --layer, or scoped below L4) starts no phase, so it calls the check itself: no layer runs
// and no report is saved.
func TestAPartialVerifyStopsWhenTheFrameworkDoesNotMatch(t *testing.T) {
	partialRequests := map[string]requests.VerifyRequest{"--node": {NodeID: "fetch"}, "--layer": {TopLayer: "L1"}}
	for requestName, request := range partialRequests {
		for checkName, changeService := range mismatchedFrameworkChecks() {
			t.Run(requestName+" "+checkName, func(t *testing.T) {
				fixture := newVerifyLadderServiceFixture(t)
				fixture.frameworkChangeService = changeService

				outcome, err := fixture.run(t, request)

				requireMismatchWithoutPerson(t, err, changeService)
				if outcome.Report != nil || len(fixture.log.entries) != 0 {
					t.Errorf("report = %v, calls = %v; want neither", outcome.Report, fixture.log.entries)
				}
			})
		}
	}
}

// A full verify is checked when its phase starts, so it does not check twice.
func TestAFullVerifyLeavesTheCheckToThePhaseStart(t *testing.T) {
	fixture := newVerifyLadderServiceFixture(t)
	changeService := &testutil.FakeFrameworkChangeService{}
	fixture.frameworkChangeService = changeService

	if _, err := fixture.run(t, requests.VerifyRequest{}); err != nil || len(changeService.Prompters) != 0 {
		t.Errorf("err = %v after %d checks, want a pass and no second check", err, len(changeService.Prompters))
	}
}

// An acceptance that goes on in a running simulate phase starts no phase either: it stops before anything is asked or saved.
func TestAResumedAcceptanceStopsWhenTheFrameworkDoesNotMatch(t *testing.T) {
	for checkName, changeService := range mismatchedFrameworkChecks() {
		t.Run(checkName, func(t *testing.T) {
			setup := newAcceptanceSetup(t)
			setup.phase.simulateStatus = sharedmodels.PhaseStatusRunning
			setup.frameworkChangeService = changeService
			setup.rebuildService()

			_, err := setup.collect("")

			requireMismatchWithoutPerson(t, err, changeService)
			if len(setup.prompter.questions) != 0 || len(setup.savedLabels(t)) != 0 {
				t.Errorf("asked %d questions and saved %d labels, want none", len(setup.prompter.questions), len(setup.savedLabels(t)))
			}
		})
	}
}
