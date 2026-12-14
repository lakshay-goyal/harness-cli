package agentcommands_test

import (
	"errors"
	"strings"
	"testing"

	agentcommands "harness_cli/internal/cli/agentcommands"

	tea "github.com/charmbracelet/bubbletea"

	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/services/agent"
)

// runCompaction runs the compaction command (the first command of the batch; the second is the spinner).
func runCompaction(t *testing.T, command tea.Cmd) agentcommands.CompactionFinishedMessage {
	t.Helper()
	if command == nil {
		t.Fatal("no compaction command was returned")
	}
	batch, isBatch := command().(tea.BatchMsg)
	if !isBatch {
		t.Fatal("the compaction command is not a batch")
	}
	message, isCompaction := batch[0]().(agentcommands.CompactionFinishedMessage)
	if !isCompaction {
		t.Fatal("the first command of the batch is not the compaction")
	}
	return message
}

func TestCompactCommandPassesTheFocusOrLosslessOnly(t *testing.T) {
	testCases := []struct {
		line             string
		wantLosslessOnly bool
		wantFocus        string
	}{
		{line: "/compact", wantLosslessOnly: false, wantFocus: ""},
		{line: "/compact keep the deploy details", wantLosslessOnly: false, wantFocus: "keep the deploy details"},
		{line: "/compact lossless", wantLosslessOnly: true, wantFocus: ""},
		{line: "/compact LOSSLESS", wantLosslessOnly: true, wantFocus: ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.line, func(t *testing.T) {
			agentService := &fakeAgentService{}
			model, _ := newTestScreen(agentService, &fakeLoginService{savedKey: "k"})

			command := typeText(model, testCase.line)
			busy := model.Busy
			runCompaction(t, command)

			request := agentService.compactRequests[0]
			if !busy || request.LosslessOnly != testCase.wantLosslessOnly || request.Focus != testCase.wantFocus {
				t.Fatalf("busy = %v, request = %+v", busy, request)
			}
		})
	}
}

func TestCompactWithoutLoginRefusesTheSummaryButAllowsLossless(t *testing.T) {
	agentService := &fakeAgentService{}
	model, _ := newTestScreen(agentService, &fakeLoginService{})

	fullCommand := typeText(model, "/compact")
	losslessCommand := typeText(model, "/compact lossless")

	if fullCommand != nil || !strings.Contains(printed(model), "Not logged in") || losslessCommand == nil {
		t.Fatalf("full command = %v, lossless command = %v, output = %q", fullCommand != nil, losslessCommand != nil, printed(model))
	}
}

func TestCompactionFinishedReportsLosslessAndLossySteps(t *testing.T) {
	testCases := []struct {
		name  string
		err   error
		want  []string
		outOf agent.CompactionOutcome
	}{
		{name: "done", outOf: agent.CompactionOutcome{TokensBefore: 45000, TokensAfter: 3000, CharactersTidied: 1200, Deduplicated: 2, Offloaded: 5, Cleared: 1, SummarizedMessages: 30},
			want: []string{"~45.0k → ~3.0k tokens", "lossless: 1.2k characters tidied · 2 duplicate results kept once · 5 results moved", "lossy:    1 results cleared · 30 older messages summarized"}},
		{name: "nothing to compact", outOf: agent.CompactionOutcome{Skipped: true}, want: []string{"Nothing to compact yet."}},
		{name: "summary failed", err: agenterrors.NewErrCompactionFailed(errors.New("provider down")), outOf: agent.CompactionOutcome{Offloaded: 3},
			want: []string{"provider down", "3 results moved"}},
		{name: "stopped", err: agenterrors.NewErrAgentTurnCancelled(), outOf: agent.CompactionOutcome{Deduplicated: 1}, want: []string{"Stopped before the summary", "1 duplicate results"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
			typeText(model, "/compact")

			model.Route(agentcommands.CompactionFinishedMessage{Outcome: testCase.outOf, Err: testCase.err})

			output := printed(model)
			for _, want := range testCase.want {
				if !strings.Contains(output, want) {
					t.Fatalf("output = %q, want %q in it", output, want)
				}
			}
			if model.Busy || model.CancelTurn != nil {
				t.Fatal("the screen is still busy after the compaction finished")
			}
		})
	}
}

func TestEscDuringCompactionCancelsIt(t *testing.T) {
	model, cancelled := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	typeText(model, "/compact")

	model.Route(tea.KeyMsg{Type: tea.KeyEsc})

	if *cancelled != 1 {
		t.Fatalf("cancelled = %d, want the compaction cancelled", *cancelled)
	}
}

func TestCompactCommandRefusesABadFocus(t *testing.T) {
	agentService := &fakeAgentService{}
	model, _ := newTestScreen(agentService, &fakeLoginService{savedKey: "k"})

	command := typeText(model, "/compact "+strings.Repeat("x", 600))

	if command != nil || len(agentService.compactRequests) != 0 || !strings.Contains(printed(model), "focus") {
		t.Fatalf("output = %q; want the focus refused without compacting", printed(model))
	}
}
