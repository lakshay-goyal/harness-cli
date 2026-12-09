package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/dtos"
	"harness_cli/internal/mappers"
	"harness_cli/internal/models"
	"harness_cli/internal/requests"
	"harness_cli/internal/services"
)

// maxTimelineLinesInText is how many "it would …" lines text mode prints; --json has all of them.
const maxTimelineLinesInText = 50

// defaultSimulationSeedFlag is the --seed value when the flag is not given (R10).
const defaultSimulationSeedFlag int64 = 1

// newSimulateCommand builds `forge simulate [--window W] [--faults] [--seed N] [--json]`.
func newSimulateCommand(simulationService services.SimulationService) *cobra.Command {
	var window string
	var faults bool
	var seed int64
	var printAsJSON bool

	simulateCommand := &cobra.Command{
		Use:   "simulate",
		Short: "Run the built workflow on a virtual clock and check its ledger",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Read the flags into a request and check its shape.
			request := requests.SimulateRequest{Window: window, Faults: faults, Seed: seed}
			if err := request.Validate(); err != nil {
				return err
			}

			// 2. Call the service once. A failed or inconclusive run comes back together with its error.
			run, err := simulationService.SimulatePhase(command.Context(), request)
			if run == nil {
				return err
			}

			// 3. Map to a DTO and print it first, then return the error so its line comes last.
			if printError := printSimulationRun(command.OutOrStdout(), mappers.ToSimulationDTO(run), printAsJSON); printError != nil {
				return printError
			}
			return err
		},
	}

	simulateCommand.Flags().StringVar(&window, "window", requests.DefaultSimulationWindow, "how long to simulate: <n>h or <n>d, 1h to 90d")
	simulateCommand.Flags().BoolVar(&faults, "faults", false, "inject the seeded fault plan (429s, timeouts, one kill)")
	simulateCommand.Flags().Int64Var(&seed, "seed", defaultSimulationSeedFlag, "the seed of the fault plan, 0 to 4294967295")
	simulateCommand.Flags().BoolVar(&printAsJSON, "json", false, "print the simulation as JSON")
	simulateCommand.SetFlagErrorFunc(simulateFlagError)
	return simulateCommand
}

// simulateFlagError turns a flag that cannot be parsed (for example --seed=abc) into ErrInvalidInput (exit 2),
// as R02 asks, instead of Cobra's plain error (exit 1). Cobra's message names the flag.
func simulateFlagError(command *cobra.Command, err error) error {
	return apperrors.NewErrInvalidInput(simulateFlagErrorField(err.Error()), err.Error())
}

// simulateFlagErrorField is the request field a flag error is about (`seed` or `window`, R02), else "flags"
// (for example an unknown flag).
func simulateFlagErrorField(flagErrorText string) string {
	for _, fieldName := range []string{"seed", "window"} {
		if strings.Contains(flagErrorText, "--"+fieldName) {
			return fieldName
		}
	}
	return "flags"
}

// printSimulationRun prints the DTO as JSON or as the §4.8 text.
func printSimulationRun(output io.Writer, simulationDTO dtos.SimulationDTO, printAsJSON bool) error {
	if printAsJSON {
		return printSimulationJSON(output, simulationDTO)
	}
	printSimulationText(output, simulationDTO)
	return nil
}

// printSimulationJSON prints only the DTO as indented JSON, with every timeline line.
func printSimulationJSON(output io.Writer, simulationDTO dtos.SimulationDTO) error {
	data, err := json.MarshalIndent(simulationDTO, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(output, "%s\n", data)
	return err
}

// printSimulationText prints the §4.8 forecast: header, counts, at most 50 timeline lines, the assertions,
// the extra notes, the L3 line and, for a passing run, the next step. The mapper already cleaned every text.
func printSimulationText(output io.Writer, simulationDTO dtos.SimulationDTO) {
	fmt.Fprintf(output, "Simulation %s · window %s · zone %s · seed %d · faults %s\n",
		simulationDTO.RunID, simulationDTO.Window, simulationDTO.TimeZone, simulationDTO.Seed, simulationFaultsText(simulationDTO.Faults))
	printSimulationCounts(output, simulationDTO.Metrics)
	printSimulationTimeline(output, simulationDTO)
	printSimulationAssertions(output, simulationDTO.Assertions)
	for _, note := range simulationNotesAfterSettings(simulationDTO.Notes) {
		fmt.Fprintf(output, "Note: %s\n", note)
	}
	fmt.Fprintf(output, "L3 simulation: %s · files in %s\n", simulationDTO.Status, simulationDTO.Directory)
	if simulationDTO.Status == string(models.CheckStatusPass) || simulationDTO.Status == string(models.CheckStatusWarn) {
		fmt.Fprintln(output, `Next: review the outputs, then run "forge accept"`)
	}
}

// simulationFaultsText is "on" or "off".
func simulationFaultsText(faults bool) string {
	if faults {
		return "on"
	}
	return "off"
}

// printSimulationCounts prints "15 fires: 15 succeeded, 0 failed · 15 ledger entries · 0 duplicates · 0 on weekends".
// A run whose harness failed has no metrics, so the line is left out.
func printSimulationCounts(output io.Writer, metrics map[string]string) {
	if len(metrics) == 0 {
		return
	}
	fmt.Fprintf(output, "%s fires: %s succeeded, %s failed · %s ledger entries · %s duplicates · %s on weekends\n",
		metrics["fires_planned"], metrics["fires_succeeded"], metrics["fires_failed"],
		metrics["entries"], metrics["duplicate_keys"], metrics["weekend_entries"])
}

// printSimulationTimeline prints at most 50 timeline lines, then where the rest can be read.
func printSimulationTimeline(output io.Writer, simulationDTO dtos.SimulationDTO) {
	for index, line := range simulationDTO.Timeline {
		if index == maxTimelineLinesInText {
			hiddenCount := len(simulationDTO.Timeline) - maxTimelineLinesInText
			fmt.Fprintf(output, "… and %d more in %s%s\n", hiddenCount, simulationDTO.Directory, models.SimulationLedgerFileName)
			return
		}
		fmt.Fprintln(output, line)
	}
}

// printSimulationAssertions prints one row per assertion; a failed or unknown one adds its message below,
// indented four spaces.
func printSimulationAssertions(output io.Writer, assertions []dtos.SimulationAssertionDTO) {
	if len(assertions) == 0 {
		return
	}
	idWidth := 0
	for _, assertion := range assertions {
		idWidth = max(idWidth, len(assertion.ID))
	}
	fmt.Fprintln(output, "Ledger assertions:")
	for _, assertion := range assertions {
		row := fmt.Sprintf("  %-5s %-*s  %s", assertion.Status, idWidth, assertion.ID, assertion.Observed)
		fmt.Fprintln(output, strings.TrimRight(row, " "))
		if assertion.Status != string(models.CheckStatusPass) && assertion.Message != "" {
			fmt.Fprintf(output, "    %s\n", assertion.Message)
		}
	}
}

// simulationNotesAfterSettings returns the notes after the first one, which only repeats zone, seed and faults.
func simulationNotesAfterSettings(notes []string) []string {
	if len(notes) < 2 {
		return []string{}
	}
	return notes[1:]
}
