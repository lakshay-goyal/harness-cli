package verify_test

import (
	"context"
	"slices"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/verify"
	"harness_cli/internal/types"
)

// recordingPhaseRuns writes down when the loop keeps verify open and when it lets it end.
type recordingPhaseRuns struct {
	types.PhaseRunReporter
	calls []string
}

func (phaseRuns *recordingPhaseRuns) KeepPhaseOpen(phase sharedmodels.ProjectPhase) {
	phaseRuns.calls = append(phaseRuns.calls, "keep "+string(phase)+" open")
}

func (phaseRuns *recordingPhaseRuns) EndKeptPhase(context.Context) {
	phaseRuns.calls = append(phaseRuns.calls, "end")
}

// D102 point 3: the loop keeps verify open from before the first try until after the last one, however it ends.
func TestRunFixLoopKeepsVerifyOpenUntilItEnds(t *testing.T) {
	testCases := []struct {
		name     string
		answers  []fixLoopVerifyAnswer
		maxTries int
	}{
		{"the first run passes", []fixLoopVerifyAnswer{fixLoopPassAnswer(fixLoopFirstReportPath, true)}, verify.UseConfiguredFixTries},
		{"no tries are allowed", []fixLoopVerifyAnswer{fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage)}, 0},
		{"a repair passes", []fixLoopVerifyAnswer{
			fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
			fixLoopPassAnswer("reports/verify-2026-11-28T09-00-2.json", false),
			fixLoopPassAnswer("reports/verify-2026-11-28T09-00-3.json", true),
		}, verify.UseConfiguredFixTries},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newFixLoopFixture(t)
			fixture.queueVerify(testCase.answers...)
			fixture.queueBuilder(fixLoopDraftAnswer(t, "1"))
			phaseRuns := &recordingPhaseRuns{}
			dependencies := fixture.dependencies()
			dependencies.PhaseRuns = phaseRuns
			service, err := verify.NewFixLoopService(dependencies, fixture.settings)
			if err != nil {
				t.Fatal(err)
			}

			_, _ = service.RunFixLoop(context.Background(), types.FixLoopRequest{Verify: requests.VerifyRequest{}, MaxTries: testCase.maxTries})

			if !slices.Equal(phaseRuns.calls, []string{"keep verify open", "end"}) {
				t.Errorf("expected verify to be kept open once and then to end, got %v", phaseRuns.calls)
			}
		})
	}
}
