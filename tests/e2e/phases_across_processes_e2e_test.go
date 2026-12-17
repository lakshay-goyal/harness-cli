//go:build e2e

package e2e

import (
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/types"
)

// phaseOrderOf lists the phase events of the log in order, each as "research started" or "research passed".
func phaseOrderOf(t *testing.T, events []types.Event) []string {
	t.Helper()

	lines := []string{}
	for _, event := range events {
		switch event.Type {
		case eventadapters.EventTypePhaseStarted:
			lines = append(lines, event.Phase+" started")
		case eventadapters.EventTypePhaseFinished:
			var finished types.PhaseFinishedData
			liveEventsDecode(t, event, &finished)
			lines = append(lines, finished.Phase+" "+finished.Result)
		}
	}
	return lines
}

// checkEventsInsidePhases checks that every event between the start and the end of a phase carries that phase, and that
// the saved time of the phase is the time between the two.
func checkEventsInsidePhases(t *testing.T, events []types.Event) {
	t.Helper()

	openPhase, startedAt := "", time.Time{}
	for _, event := range events {
		if event.Type == eventadapters.EventTypePhaseStarted {
			openPhase, startedAt = event.Phase, event.At
		}
		if event.Phase != openPhase {
			t.Errorf("event %d %s: expected the phase %q, got %q", event.Seq, event.Type, openPhase, event.Phase)
		}
		if event.Type != eventadapters.EventTypePhaseFinished {
			continue
		}
		var finished types.PhaseFinishedData
		liveEventsDecode(t, event, &finished)
		if difference := event.At.Sub(startedAt) - time.Duration(finished.DurationMS)*time.Millisecond; difference.Abs() > 50*time.Millisecond {
			t.Errorf("%s: expected the time since its start %s, got %d ms", openPhase, event.At.Sub(startedAt), finished.DurationMS)
		}
		openPhase = ""
	}
}

// killForgeWhileItAsks starts one command that asks the user something, waits until the question is on the screen and
// kills the process, like a closed terminal window.
func killForgeWhileItAsks(t *testing.T, workingDirectory string, environment []string, questionText string, arguments ...string) {
	t.Helper()

	screen, err := os.Create(filepath.Join(t.TempDir(), "screen.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = screen.Close() }()
	keyboard, openKeyboard, err := os.Pipe() // nobody ever types
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = keyboard.Close(), openKeyboard.Close() }()
	command := exec.CommandContext(t.Context(), forgeBinaryPath, arguments...)
	command.Dir, command.Env = workingDirectory, withInternalCommands(environment)
	command.Stdin, command.Stdout, command.Stderr = keyboard, screen, screen
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	screenText := ""
	for deadline := time.Now().Add(time.Minute); !strings.Contains(screenText, questionText) && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
		content, err := os.ReadFile(screen.Name())
		if err != nil {
			t.Fatal(err)
		}
		screenText = string(content)
	}
	if err := command.Process.Kill(); err != nil {
		t.Fatalf("expected forge %v to wait for an answer, got %v:\n%s", arguments, err, screenText)
	}
	_ = command.Wait()
	if !strings.Contains(screenText, questionText) {
		t.Fatalf("expected the question %q, got:\n%s", questionText, screenText)
	}
}

// D102 point 2: every step of the pipeline runs in its own Forge process. Signing happens in another process than the
// interview, research and design are killed while they wait for an answer and end later, and the simulation runs twice. Each phase still has one start and one end, with the time since its first start.
func TestPhasesThatGoOnInLaterProcessesHaveOneStartAndOneEnd(t *testing.T) {
	waveSixRequireNode(t)
	workingDirectory := t.TempDir()
	waveEightSeedClaimPage(t, workingDirectory, waveNinePageText)
	evalFixtureSetting := waveNineWriteBuildFixtures(t, workingDirectory)
	environment := waveNineEnvironment(t, workingDirectory, waveNineMergedScript(t), evalFixtureSetting)
	answersPath := writeAllGatesApprovedAnswers(t, workingDirectory)

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "init", "demo", "--goal", waveNineGoal)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "intake", waveNineGoal, "--answers", answersPath)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "intent", "sign")
	killForgeWhileItAsks(t, workingDirectory, environment, "G1", "research")
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "gaps", "decide", "--answers", answersPath)
	killForgeWhileItAsks(t, workingDirectory, environment, "Choose 1-3", "design")
	for _, arguments := range [][]string{
		{"design", "pick", "a"}, {"build"}, {"verify"},
		{"simulate", "--window", "7d"}, {"simulate", "--window", "7d"}, {"accept", "--answers", answersPath},
	} {
		waveFiveRunExpecting(t, workingDirectory, environment, 0, arguments...)
	}

	events := liveEventsOfPipeline(t, workingDirectory)
	expected := []string{}
	for _, phase := range []string{"intake", "research", "design", "build", "verify", "simulate"} {
		expected = append(expected, phase+" started", phase+" passed")
	}
	if order := phaseOrderOf(t, events); !slices.Equal(order, expected) {
		t.Errorf("expected %v, got %v", expected, order)
	}
	checkEventsInsidePhases(t, events)
}

// D102 point 2: forge new pauses while design waits for its variant, and forge resume in a later process goes on.
func TestResumeGoesOnWithTheOpenPhase(t *testing.T) {
	workingDirectory := t.TempDir()
	environment, _ := waveNinePauseAtDesign(t, workingDirectory)

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "resume", "--answers", writeAllGatesApprovedAnswers(t, workingDirectory))

	liveEventsCheckPhases(t, liveEventsOfPipeline(t, workingDirectory))
}

// D102 point 3: the repairs of a failed verify belong to verify. The phase ends once, after the last try, with the
// result of the whole loop; state.json says the same as before.
func TestVerifyEndsOnceAfterItsRepairs(t *testing.T) {
	testCases := []struct {
		name           string
		repairBodies   []string
		expectedExit   int
		expectedResult string
		savedStatus    string
	}{
		{"the repair works", []string{waveSixGuardBodyTS}, 0, eventadapters.PhaseResultPassed, "passed"},
		{"every repair fails", []string{waveEightGuardPassesEverythingTS("attempt one"), waveEightGuardPassesEverythingTS("attempt two")},
			7, eventadapters.PhaseResultFailed, "blocked"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			workingDirectory := t.TempDir()
			environment := waveSevenFullLadderEnvironment(t, workingDirectory)
			waveEightBreakGuardBody(t, workingDirectory, waveEightGuardPassesEverythingTS("broken guard"))
			for index, body := range testCase.repairBodies {
				waveEightAppendCoreEntries(t, workingDirectory, waveEightBuilderEntry("guard", "check", body, fmt.Sprintf("sess-fix-%d", index), 1))
			}
			eventCountBefore := len(liveEventsOfPipeline(t, workingDirectory))

			waveFiveRunExpecting(t, workingDirectory, environment, testCase.expectedExit, "verify", "--fix-budget", fmt.Sprint(len(testCase.repairBodies)))

			events := liveEventsOfPipeline(t, workingDirectory)[eventCountBefore:]
			if order := phaseOrderOf(t, events); !slices.Equal(order, []string{"verify started", "verify " + testCase.expectedResult}) {
				t.Errorf("expected one start and one end with %s, got %v", testCase.expectedResult, order)
			}
			checkEventsInsidePhases(t, events)
			repairs := 0
			for _, event := range events {
				if event.Type == eventadapters.EventTypeRepair {
					repairs++
				}
			}
			if repairs != len(testCase.repairBodies) {
				t.Errorf("expected %d repairs inside verify, got %d", len(testCase.repairBodies), repairs)
			}
			statusOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "status")
			if line := waveNineStatusLine(statusOutput, "verify"); !strings.Contains(line, testCase.savedStatus) {
				t.Errorf("expected verify %s in the saved state, got %q", testCase.savedStatus, line)
			}
		})
	}
}

// D102 point 1: forge -p asks the person about a changed framework and signs again after a yes. The waiting time and
// the new signing are in the log.
func TestForgePrintModeSignsForAnotherFrameworkAfterAYesWithTheRealBinary(t *testing.T) {
	workingDirectory, environment := frameworkSignedProject(t)
	frameworkWriteConfig(t, workingDirectory, "crewai")
	saveE2EOpenRouterKey(t, workingDirectory)
	chatServer := httptest.NewServer(&scriptedOpenRouterChat{answers: []scriptedChatAnswer{{toolName: "run_research", arguments: `{}`}, {text: "done"}}})
	defer chatServer.Close()
	environment = append(environment, "FORGE_AGENT_API_BASE_URL="+chatServer.URL+"/api")
	eventCountBefore := len(liveEventsOfPipeline(t, workingDirectory))

	standardOutput, errorOutput, _ := runForgeWithInputAndEnvironment(t, workingDirectory, "yes\n", environment, "-p", "research it")

	if !strings.Contains(standardOutput+errorOutput, "You changed the framework from") {
		t.Errorf("expected the question on the screen\nstdout: %s\nstderr: %s", standardOutput, errorOutput)
	}
	if intentText := string(readForgeFile(t, workingDirectory, "intent.yaml")); !strings.Contains(intentText, "framework: crewai") {
		t.Errorf("expected the contract to be signed for crewai, got\n%s", intentText)
	}
	events := liveEventsOfPipeline(t, workingDirectory)[eventCountBefore:]
	if order := phaseOrderOf(t, events); len(order) < 3 || !slices.Equal(order[:3], []string{"intake started", "intake passed", "research started"}) {
		t.Errorf("expected intake again and then research, got %v", order)
	}
	waitingStates := []string{}
	for _, event := range events {
		if event.Type == eventadapters.EventTypeWaitingForUser {
			var waiting types.WaitingForUserData
			liveEventsDecode(t, event, &waiting)
			waitingStates = append(waitingStates, waiting.State)
		}
	}
	if !slices.Equal(waitingStates, []string{eventadapters.WaitingStateStarted, eventadapters.WaitingStateEnded}) {
		t.Errorf("expected one waiting time, got %v", waitingStates)
	}
}
