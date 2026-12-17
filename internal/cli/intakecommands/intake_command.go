package intakecommands

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/dtos/intakedtos"
	"harness_cli/internal/mappers/intakemappers"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/types"
)

// intakeAnswersFlag is the flag that names a headless answer file.
const intakeAnswersFlag = "answers"

// intakeEmptyListText is printed for a list with no items.
const intakeEmptyListText = "-"

// NewIntakeCommand builds `forge intake "<goal>" [--answers <file>] [--use-defaults]`.
func NewIntakeCommand(intakeService types.IntakeService) *cobra.Command {
	var answersPath string
	var useDefaults bool

	intakeCommand := &cobra.Command{
		Use:   "intake <goal>",
		Short: "Interview you about a goal and save .forge/intent.yaml as a draft",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Read input into a request.
			request := buildIntakeRequest(command, arguments[0], answersPath, useDefaults)

			// 2. Check the shape of the input.
			if err := request.Validate(); err != nil {
				return err
			}

			// 3. Ask from the answer file when one is given, else in the terminal.
			prompter, err := chooseIntakePrompter(command, request)
			if err != nil {
				return err
			}

			// 4. Call the service.
			intent, err := intakeService.RunIntake(command.Context(), request, prompter)
			if err != nil {
				return err
			}

			// 5. Map to a DTO and print, then the difficulty number with its reasons before signing.
			printIntakeResult(command.OutOrStdout(), intakemappers.ToIntakeResultDTO(intent))
			summary, err := intakeService.DifficultySummary()
			if err != nil {
				return err
			}
			if summaryDTO := intakemappers.ToDifficultySummaryDTO(summary); summaryDTO.Summary != "" {
				fmt.Fprintln(command.OutOrStdout(), summaryDTO.Summary)
			}
			return nil
		},
	}

	intakeCommand.Flags().StringVar(&answersPath, intakeAnswersFlag, "", "answer the questions from a JSON or YAML answer file instead of the terminal")
	intakeCommand.Flags().BoolVar(&useDefaults, "use-defaults", false, "take every default and ask only the required questions that have none")
	return intakeCommand
}

// buildIntakeRequest reads the goal and the flags into a request; AnswersFlagGiven tells a blank
// --answers "" apart from no --answers at all.
func buildIntakeRequest(command *cobra.Command, goal string, answersPath string, useDefaults bool) requests.IntakeRequest {
	return requests.IntakeRequest{
		Goal:             goal,
		AnswersPath:      answersPath,
		AnswersFlagGiven: command.Flags().Changed(intakeAnswersFlag),
		UseDefaults:      useDefaults,
	}
}

// chooseIntakePrompter returns the answer-file prompter for --answers (its errors unchanged), else the terminal prompter.
func chooseIntakePrompter(command *cobra.Command, request requests.IntakeRequest) (types.Prompter, error) {
	if !request.AnswersFlagGiven {
		return sharedcommands.NewTerminalPrompter(command.Context(), command.InOrStdin(), command.OutOrStdout()), nil
	}
	answerFilePrompter, err := prompteradapters.NewAnswerFilePrompter(request.AnswersPath)
	if err != nil {
		return nil, err
	}
	return answerFilePrompter, nil
}

// printIntakeResult prints the draft summary (spec S29 §4.8).
func printIntakeResult(output io.Writer, resultDTO intakedtos.IntakeResultDTO) {
	recipeID := resultDTO.RecipeID
	if recipeID == "" {
		recipeID = "none"
	}
	fmt.Fprintf(output, "intent draft saved to %s\n", resultDTO.IntentPath)
	fmt.Fprintf(output, "goal: %s\n", resultDTO.Goal)
	fmt.Fprintf(output, "recipe: %s\n", recipeID)
	fmt.Fprintf(output, "autonomy: %s\n", resultDTO.Autonomy)
	if resultDTO.RegulatedDomain != "" {
		fmt.Fprintf(output, "regulated domain: %s (autonomy is limited to L1)\n", resultDTO.RegulatedDomain)
	}
	fmt.Fprintf(output, "answered: %s\n", joinIntakeList(resultDTO.AnsweredSlots))
	fmt.Fprintf(output, "assumed (defaults): %s\n", joinIntakeList(resultDTO.AssumedSlots))
	if len(resultDTO.Assumptions) > 0 {
		fmt.Fprintf(output, "assumptions: %s\n", joinIntakeAssumptions(resultDTO.Assumptions))
	}
	fmt.Fprintln(output, "success criteria:")
	if len(resultDTO.Criteria) == 0 {
		fmt.Fprintf(output, "  %s\n", intakeEmptyListText)
	}
	for _, criterion := range resultDTO.Criteria {
		checkText := criterion.Check
		if criterion.Rubric != "" {
			checkText += " " + criterion.Rubric
		}
		originText := ""
		if criterion.Origin == intakemodels.CriterionOriginForge {
			originText = " (Forge suggests)"
		} else if criterion.Origin == intakemodels.CriterionOriginUser {
			originText = " (you said)"
		}
		fmt.Fprintf(output, "  %s [%s] %s%s\n", criterion.ID, checkText, criterion.Text, originText)
	}
	fmt.Fprintf(output, "next: review %s, then run \"forge intent sign\"\n", resultDTO.IntentPath)
}

// joinIntakeAssumptions repeats each assumption with its value for the final report.
func joinIntakeAssumptions(assumptions []intakedtos.IntakeAssumptionDTO) string {
	parts := []string{}
	for _, assumption := range assumptions {
		text := assumption.Slot + " = " + assumption.Value
		if assumption.Unresolved {
			text += " (unresolved)"
		} else if assumption.Assumed {
			text += " (assumed)"
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, "; ")
}

// joinIntakeList joins the items with ", ", or returns "-" for an empty list.
func joinIntakeList(items []string) string {
	if len(items) == 0 {
		return intakeEmptyListText
	}
	return strings.Join(items, ", ")
}
