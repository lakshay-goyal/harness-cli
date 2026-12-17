package benchcommands

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/dtos/benchdtos"
	"harness_cli/internal/mappers/benchmappers"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/services/bench"
	"harness_cli/internal/types"
)

// recipesPromoteAnswersFlag is the flag that names a headless answer file.
const recipesPromoteAnswersFlag = "answers"

// NewRecipesPromoteCommand builds `forge recipes promote [--from dir]... [--min-runs n] [--answers file] [--json]`.
func NewRecipesPromoteCommand(recipePromotionService types.RecipePromotionService) *cobra.Command {
	var fromDirectories []string
	var minimumRuns int
	var answersPath string
	var printAsJSON bool

	promoteCommand := &cobra.Command{
		Use:   "promote",
		Short: "Propose recipe updates from claims that recur across projects, and review them",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Read the input into a request; --from folders become absolute.
			absoluteDirectories, err := makePromotionDirectoriesAbsolute(fromDirectories)
			if err != nil {
				return err
			}
			request := types.PromoteRecipesRequest{ExtraProjectDirectories: absoluteDirectories, MinimumRuns: minimumRuns}

			// 2. Choose who answers the questions: an answer file or the terminal.
			prompter, err := choosePromotionPrompter(command, answersPath, printAsJSON)
			if err != nil {
				return err
			}

			// 3. Call the service.
			result, err := recipePromotionService.PromoteRecipes(command.Context(), request, prompter)
			if err != nil {
				return err
			}

			// 4. Map to a DTO and print it as JSON or as text.
			promotionDTO := benchmappers.ToRecipePromotionDTO(result)
			if printAsJSON {
				return sharedcommands.PrintIndentedJSON(command.OutOrStdout(), promotionDTO)
			}
			printPromotionText(command.OutOrStdout(), promotionDTO)
			return nil
		},
	}

	promoteCommand.Flags().StringArrayVar(&fromDirectories, "from", nil, "another Forge project folder to read claims from (repeatable)")
	promoteCommand.Flags().IntVar(&minimumRuns, "min-runs", bench.DefaultMinimumRuns, "how many projects must verify a claim before it is proposed")
	promoteCommand.Flags().StringVar(&answersPath, recipesPromoteAnswersFlag, "", "answer the review questions from a JSON or YAML answer file instead of the terminal")
	promoteCommand.Flags().BoolVar(&printAsJSON, "json", false, "print the result as JSON")
	return promoteCommand
}

// makePromotionDirectoriesAbsolute turns each --from value into an absolute path. A blank value is left for the service to refuse.
func makePromotionDirectoriesAbsolute(directories []string) ([]string, error) {
	absoluteDirectories := []string{}
	for _, directory := range directories {
		if strings.TrimSpace(directory) == "" {
			absoluteDirectories = append(absoluteDirectories, directory)
			continue
		}
		absoluteDirectory, err := filepath.Abs(directory)
		if err != nil {
			return nil, sharederrors.NewErrInvalidInput("from", err.Error())
		}
		absoluteDirectories = append(absoluteDirectories, absoluteDirectory)
	}
	return absoluteDirectories, nil
}

// choosePromotionPrompter returns the answer-file prompter for --answers, else the terminal prompter.
// With --json the terminal prompter writes to stderr, so stdout holds only the JSON.
func choosePromotionPrompter(command *cobra.Command, answersPath string, printAsJSON bool) (types.Prompter, error) {
	if command.Flags().Changed(recipesPromoteAnswersFlag) {
		answerFilePrompter, err := prompteradapters.NewAnswerFilePrompter(answersPath)
		if err != nil {
			return nil, err
		}
		return answerFilePrompter, nil
	}
	questionOutput := command.OutOrStdout()
	if printAsJSON {
		questionOutput = command.ErrOrStderr()
	}
	return sharedcommands.NewTerminalPrompterWithContext(command.Context(), command.InOrStdin(), questionOutput), nil
}

// printPromotionText prints one line per item. The last line always prints.
func printPromotionText(output io.Writer, promotionDTO benchdtos.RecipePromotionDTO) {
	fmt.Fprintf(output, "Scanned %d %s.\n", promotionDTO.ProjectsScanned, promotionPluralWord(promotionDTO.ProjectsScanned, "project", "projects"))
	for _, skipped := range promotionDTO.SkippedProjects {
		fmt.Fprintf(output, "Skipped %s: %s\n", skipped.Directory, skipped.Reason)
	}
	for _, staleID := range promotionDTO.StaleProposals {
		fmt.Fprintf(output, "Marked stale: %s\n", staleID)
	}
	for _, heldBack := range promotionDTO.HeldBackRecipes {
		fmt.Fprintf(output, "Held back %s: %s\n", heldBack.RecipeID, heldBack.Reason)
	}
	for _, created := range promotionDTO.CreatedProposals {
		fmt.Fprintf(output, "Created proposal %s with %d %s (%d deferred): %s\n",
			created.ProposalID, created.AdditionCount, promotionPluralWord(created.AdditionCount, "addition", "additions"), created.DeferredCount, created.Location)
	}
	pendingIDs := printPromotionDecisions(output, promotionDTO.Decisions)
	fmt.Fprintf(output, "Left pending: %s\n", promotionJoinOrNone(pendingIDs))
}

// printPromotionDecisions prints the approved, rejected and stale lines and returns the ids still pending.
func printPromotionDecisions(output io.Writer, decisions []benchdtos.ProposalDecisionDTO) []string {
	pendingIDs := []string{}
	for _, decision := range decisions {
		switch decision.Status {
		case benchmodels.ProposalStatusApproved:
			fmt.Fprintf(output, "Approved %s: wrote %s\n", decision.ProposalID, decision.RecipeLocation)
		case benchmodels.ProposalStatusRejected:
			fmt.Fprintf(output, "Rejected %s\n", decision.ProposalID)
		case benchmodels.ProposalStatusStale:
			fmt.Fprintf(output, "Marked stale: %s\n", decision.ProposalID)
		default:
			pendingIDs = append(pendingIDs, decision.ProposalID)
		}
	}
	return pendingIDs
}

// promotionPluralWord returns the singular word for 1 and the plural word otherwise.
func promotionPluralWord(count int, singular string, plural string) string {
	if count == 1 {
		return singular
	}
	return plural
}

// promotionJoinOrNone joins the texts with ", ", or returns "none" for an empty list.
func promotionJoinOrNone(texts []string) string {
	if len(texts) == 0 {
		return "none"
	}
	return strings.Join(texts, ", ")
}
