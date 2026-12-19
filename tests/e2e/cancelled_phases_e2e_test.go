//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/app"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli"
	"harness_cli/internal/config"
	"harness_cli/internal/types"
)

// cancelledPhasesRun runs one command inside the test process and cancels it, like Ctrl-C does, as soon as the phase
// started. It returns the exit code and what was printed as an error.
func cancelledPhasesRun(t *testing.T, phase string, arguments ...string) (int, string) {
	t.Helper()

	appConfig, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	application, err := app.NewApp(appConfig)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	application.EventObserver.SetListener(func(event types.Event) {
		if event.Type != eventadapters.EventTypePhaseStarted {
			return
		}
		var started types.PhaseStartedData
		liveEventsDecode(t, event, &started)
		if started.Phase == phase {
			cancel()
		}
	})
	var standardOutput, errorOutput bytes.Buffer
	exitCode := cli.RunAndClose(ctx, application, arguments, &standardOutput, &errorOutput)
	return exitCode, errorOutput.String()
}

// cancelledPhasesUseEnvironment gives the test process the environment that a started forge binary would get.
func cancelledPhasesUseEnvironment(t *testing.T, environment []string) {
	t.Helper()

	for _, entry := range withInternalCommands(environment) {
		name, value, _ := strings.Cut(entry, "=")
		t.Setenv(name, value)
	}
}

// D97: Ctrl-C in any phase of the pipeline leaves one phase_finished with the result cancelled for its phase_started.
// The saved phase is the same as before feature 012, so forge resume goes on and the pipeline still reaches its end.
func TestEveryCancelledPhaseGetsItsFinishedEvent(t *testing.T) {
	waveSixRequireNode(t)
	workingDirectory := t.TempDir()
	waveEightSeedClaimPage(t, workingDirectory, waveNinePageText)
	evalFixtureSetting := waveNineWriteBuildFixtures(t, workingDirectory)
	environment := waveNineEnvironment(t, workingDirectory, waveNineMergedScript(t), evalFixtureSetting)
	answersPath := writeAllGatesApprovedAnswers(t, workingDirectory)
	cancelledPhasesUseEnvironment(t, environment)

	savedStatusAfterCancel := map[string]string{"intake": "running", "research": "running", "design": "blocked",
		"build": "running", "verify": "running", "simulate": "running"}
	phases := []string{"intake", "research", "design", "build", "verify", "simulate"}
	for _, phase := range phases {
		arguments := []string{"resume", "--answers", answersPath}
		if phase == "intake" {
			arguments = []string{"new", waveNineGoal, "--answers", answersPath}
		}
		exitCode, errorOutput := cancelledPhasesRun(t, phase, arguments...)
		if exitCode == sharederrors.ExitCodeSuccess {
			t.Fatalf("%s: expected an error exit after the cancel: %s", phase, errorOutput)
		}
		statusOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "status")
		if line := waveNineStatusLine(statusOutput, phase); !strings.Contains(line, savedStatusAfterCancel[phase]) {
			t.Errorf("%s: expected the saved phase %s, got %q", phase, savedStatusAfterCancel[phase], line)
		}
		cancelledPhasesCheckLastEnd(t, workingDirectory, phase)
	}
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "resume", "--answers", answersPath)

	cancelledPhasesCheckPairs(t, liveEventsOfPipeline(t, workingDirectory), phases)
}

// cancelledPhasesCheckLastEnd checks that the last phase_finished of the log is the cancelled one of the phase.
func cancelledPhasesCheckLastEnd(t *testing.T, workingDirectory string, phase string) {
	t.Helper()

	var last types.PhaseFinishedData
	for _, event := range liveEventsOfPipeline(t, workingDirectory) {
		if event.Type == eventadapters.EventTypePhaseFinished {
			liveEventsDecode(t, event, &last)
		}
	}
	if last.Phase != phase || last.Result != eventadapters.PhaseResultCancelled || last.Reason == "" {
		t.Errorf("%s: expected a cancelled phase_finished with a reason, got %+v", phase, last)
	}
}

// cancelledPhasesCheckPairs checks that every phase started twice and ended twice: first cancelled, then passed.
func cancelledPhasesCheckPairs(t *testing.T, events []types.Event, phases []string) {
	t.Helper()

	order := map[string][]string{}
	for _, event := range events {
		switch event.Type {
		case eventadapters.EventTypePhaseStarted:
			order[event.Phase] = append(order[event.Phase], "started")
		case eventadapters.EventTypePhaseFinished:
			var finished types.PhaseFinishedData
			liveEventsDecode(t, event, &finished)
			order[event.Phase] = append(order[event.Phase], finished.Result)
		}
	}
	for _, phase := range phases {
		if got := strings.Join(order[phase], ","); got != "started,cancelled,started,passed" {
			t.Errorf("%s: expected started,cancelled,started,passed, got %s", phase, got)
		}
	}
}
