package simulate_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"harness_cli/internal/mappers/simulatemappers"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
)

// S01-009: until slices 17 to 22 a simulation runs the TypeScript project, also for the five export frameworks. The
// result the user reads says "converted, not tested" for them. The first note is the settings line, which the command
// does not print again, so this text must come after it.
func TestASimulationSaysConvertedNotTestedForEveryExportFramework(t *testing.T) {
	for _, framework := range intakemodels.FrameworkOptions() {
		t.Run(framework, func(t *testing.T) {
			fixture := newSimulationServiceFixture(t)
			fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: framework, Hosting: sharedmodels.HostingThisComputer}

			_, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

			if err != nil {
				t.Fatalf("expected a simulation, got %v", err)
			}
			notes := simulatemappers.ToSimulationDTO(fixture.savedRun(t, runID)).Notes
			want := framework + ": converted, not tested"
			if framework == intakemodels.FrameworkTypeScript {
				if strings.Contains(strings.Join(notes, "\n"), "converted, not tested") {
					t.Errorf("notes = %q; typescript is tested", notes)
				}
				return
			}
			if len(notes) == 0 || !slices.Contains(notes[1:], want) {
				t.Errorf("notes = %q, want %q after the settings note", notes, want)
			}
		})
	}
}
