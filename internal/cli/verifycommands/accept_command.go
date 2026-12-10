package verifycommands

import (
	"errors"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/services/verify"
)

// acceptAnswersFlag is the flag of `forge accept` that names a headless answer file.
const acceptAnswersFlag = "answers"

// acceptRunFlag is the flag of `forge accept` that names the simulation run.
const acceptRunFlag = "run"

// NewAcceptCommand builds `forge accept [--answers <file>] [--run <run-id>]`. The wiring spec registers it.
func NewAcceptCommand(acceptanceService verify.AcceptanceService) *cobra.Command {
	var answersPath string
	var simulationRunID string

	acceptCommand := &cobra.Command{
		Use:   "accept",
		Short: "Rate a sample of the simulation's outputs and accept or reject the simulation",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Ask from the answer file when one is given, else in the terminal.
			prompter, err := chooseAcceptPrompter(command, answersPath)
			if err != nil {
				return err
			}

			// 2. Call the service: it asks every question, saves the labels and records the gate.
			result, err := acceptanceService.CollectAcceptance(command.Context(), simulationRunID, prompter)

			// 3. Print the result lines when there is a decision, also for a rejection.
			var rejectedError *verifyerrors.ErrSimulationRejected
			if err == nil || errors.As(err, &rejectedError) {
				printAcceptanceResult(command.OutOrStdout(), result)
			}
			return err
		},
	}

	acceptCommand.Flags().StringVar(&answersPath, acceptAnswersFlag, "", "answer the acceptance questions from a JSON or YAML answer file instead of the terminal")
	acceptCommand.Flags().StringVar(&simulationRunID, acceptRunFlag, "", "simulation run id to accept (default: the L3 run of the latest verify report)")
	return acceptCommand
}

// chooseAcceptPrompter returns the answer-file prompter for --answers (its errors unchanged, also for a blank
// path), else the terminal prompter.
func chooseAcceptPrompter(command *cobra.Command, answersPath string) (shared.Prompter, error) {
	if !command.Flags().Changed(acceptAnswersFlag) {
		return sharedcommands.NewTerminalPrompter(command.InOrStdin(), command.OutOrStdout()), nil
	}
	answerFilePrompter, err := prompteradapters.NewAnswerFilePrompter(answersPath)
	if err != nil {
		return nil, err
	}
	return answerFilePrompter, nil
}

// printAcceptanceResult prints the two result lines.
func printAcceptanceResult(output io.Writer, result verifymodels.AcceptanceResult) {
	fmt.Fprint(output, formatAcceptanceResult(result))
}

// formatAcceptanceResult builds the two result lines of `forge accept`.
func formatAcceptanceResult(result verifymodels.AcceptanceResult) string {
	decisionWord := "accepted"
	if result.Decision == verifymodels.AcceptanceDecisionRejected {
		decisionWord = "rejected"
	}
	totalCount := result.PassedCount + result.FailedCount
	return fmt.Sprintf("Simulation %s %s: %d of %d samples thumbs up (%d representative, %d edge).\n"+
		"Labels saved to .forge/%s (session %d).\n",
		result.SimulationRunID, decisionWord, result.PassedCount, totalCount,
		result.RepresentativeCount, result.EdgeCount, result.LabelsPath, result.Session)
}
