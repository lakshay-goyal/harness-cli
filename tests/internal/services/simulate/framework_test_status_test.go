package simulate_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/mappers/simulatemappers"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// S01-009: until slices 19 to 22 a simulation runs the TypeScript project for the export frameworks it does not
// build directly. TypeScript and Python are tested from slice 17, CrewAI from slice 20, LangGraph from slice 21;
// n8n and Agent SDK still say "converted, not tested". The first note is the settings line, which the command does
// not print again, so this text must come after it.
func TestASimulationSaysConvertedNotTestedForEveryExportFramework(t *testing.T) {
	for _, framework := range intakemodels.FrameworkOptions() {
		t.Run(framework, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: framework, Hosting: sharedmodels.HostingThisComputer}
			if framework == intakemodels.FrameworkPython || framework == intakemodels.FrameworkCrewAI || framework == intakemodels.FrameworkLangGraph {
				path := "exports/" + framework + "/main.py"
				if err := fixture.projectStore.WriteFile(path, []byte("# main\n")); err != nil {
					t.Fatalf("could not write %s: %v", path, err)
				}
			}
			if framework == intakemodels.FrameworkN8n {
				if err := fixture.projectStore.WriteFile("exports/n8n/workflow.json", []byte("{\"nodes\":[],\"connections\":{}}\n")); err != nil {
					t.Fatalf("could not write exports/n8n/workflow.json: %v", err)
				}
			}

			_, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

			if err != nil {
				t.Fatalf("expected a simulation, got %v", err)
			}
			notes := simulatemappers.ToSimulationDTO(fixture.savedRun(t, runID)).Notes
			want := framework + ": converted, not tested"
			if framework == intakemodels.FrameworkTypeScript || framework == intakemodels.FrameworkPython ||
				framework == intakemodels.FrameworkN8n || framework == intakemodels.FrameworkCrewAI ||
				framework == intakemodels.FrameworkLangGraph {
				if strings.Contains(strings.Join(notes, "\n"), "converted, not tested") {
					t.Errorf("notes = %q; %s is tested", notes, framework)
				}
				return
			}
			if len(notes) == 0 || !slices.Contains(notes[1:], want) {
				t.Errorf("notes = %q, want %q after the settings note", notes, want)
			}
		})
	}
}

// S01-138: a failed simulation checks the framework at its end before it blocks the phase.
func TestAFailedSimulationChecksTheFrameworkAtItsEndBeforeBlocking(t *testing.T) {
	t.Run("end check saved", func(t *testing.T) {
		fixture := newSimulationServiceFixture(t)
		simulationLoseFireSeven(fixture)
		changeService := &testutil.FakeFrameworkChangeService{}
		fixture.frameworkChangeService = changeService

		_, _ = fixture.build().SimulatePhase(context.Background(), simulationDefaultRequest())

		if !slices.Contains(changeService.GuardCalls, "simulate end") {
			t.Errorf("guard calls = %v, want a simulate end check", changeService.GuardCalls)
		}
	})
	t.Run("end mismatch blocks nothing", func(t *testing.T) {
		fixture := newSimulationServiceFixture(t)
		simulationLoseFireSeven(fixture)
		mismatch := sharederrors.NewErrFrameworkMismatch("typescript", "crewai")
		fixture.frameworkChangeService = &testutil.FakeFrameworkChangeService{
			GuardErrors: map[string]error{"simulate end": mismatch},
		}

		_, err := fixture.build().SimulatePhase(context.Background(), simulationDefaultRequest())

		if !errors.Is(err, mismatch) || len(fixture.phaseService.blockedPhases) != 0 {
			t.Errorf("err = %v, blocked = %v; want the mismatch and no block", err, fixture.phaseService.blockedPhases)
		}
	})
}
