package benchcommands

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/dtos/benchdtos"
	"harness_cli/internal/mappers/benchmappers"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/bench"
)

// NewBenchContributeCommand builds `forge bench contribute <run-id> --consent --category <c> --difficulty <d>
// [--feasibility <f>] [--redact <term>]…` (child of S67's `bench`, added by the wiring spec).
func NewBenchContributeCommand(benchContributionService bench.BenchContributionService) *cobra.Command {
	request := requests.BenchContributeRequest{}

	contributeCommand := &cobra.Command{
		Use:   "contribute <run-id>",
		Short: "Turn a failed production run into a local, anonymized ForgeBench draft task (needs --consent)",
		// The argument count is checked by Validate, so a wrong count exits 2 like every other bad input.
		Args: cobra.ArbitraryArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Read the run id into the request and check the shape of the input.
			request.ArgumentCount = len(arguments)
			if len(arguments) > 0 {
				request.RunID = arguments[0]
			}
			if err := request.Validate(); err != nil {
				return err
			}

			// 2. Call the service; it refuses without consent before reading anything.
			result, err := benchContributionService.ContributeProductionFailure(request)
			if err != nil {
				return err
			}

			// 3. Map to a DTO and print where the draft is and what the user must review.
			printBenchContribution(command.OutOrStdout(), benchmappers.ToBenchContributionDTO(result))
			return nil
		},
	}
	contributeCommand.SetFlagErrorFunc(benchContributeFlagError)
	addBenchContributeFlags(contributeCommand, &request)
	return contributeCommand
}

// addBenchContributeFlags registers the flags of `forge bench contribute`; they fill the request.
func addBenchContributeFlags(contributeCommand *cobra.Command, request *requests.BenchContributeRequest) {
	flags := contributeCommand.Flags()
	flags.BoolVar(&request.Consent, "consent", false, "you agree to build a local, anonymized draft from this run (required every time)")
	flags.StringVar(&request.Category, "category", "", "the ForgeBench category of the task (required)")
	flags.StringVar(&request.Difficulty, "difficulty", "", "easy, medium or hard (required)")
	flags.StringVar(&request.Feasibility, "feasibility", benchmodels.BenchFeasibilityFeasible, "feasible, underspecified or partly_infeasible")
	flags.StringArrayVar(&request.RedactTerms, "redact", nil, "a word or name to replace with [PERSONAL]; repeat for more")
}

// benchContributeFlagError turns a flag Cobra cannot parse (for example --consent=maybe) into bad input (exit 2).
func benchContributeFlagError(command *cobra.Command, err error) error {
	return sharederrors.NewErrInvalidInput("flags", err.Error())
}

// printBenchContribution prints the draft folder, its files, the anonymizer counts and the review notes.
func printBenchContribution(output io.Writer, contributionDTO benchdtos.BenchContributionDTO) {
	fmt.Fprintf(output, "Draft ForgeBench task %s written for your review (nothing was sent anywhere):\n", contributionDTO.TaskID)
	fmt.Fprintf(output, "  %s/\n", strings.TrimSuffix(contributionDTO.Folder, "/"))
	fmt.Fprintf(output, "  files: %s\n", strings.Join(contributionDTO.Files, ", "))

	countTexts := []string{}
	for _, count := range contributionDTO.Anonymization {
		countTexts = append(countTexts, fmt.Sprintf("%s %d", count.Rule, count.Count))
	}
	fmt.Fprintf(output, "Anonymized: %s\n", strings.Join(countTexts, ", "))

	fmt.Fprintln(output, "Before you use or share it:")
	for _, reviewNote := range contributionDTO.ReviewNotes {
		fmt.Fprintf(output, "  - %s\n", reviewNote)
	}
}
