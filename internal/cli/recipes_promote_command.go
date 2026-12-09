package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/adapters"
	"harness_cli/internal/apperrors"
	"harness_cli/internal/dtos"
	"harness_cli/internal/mappers"
	"harness_cli/internal/models"
	"harness_cli/internal/services"
)

// recipesPromoteAnswersFlag is the flag that names a headless answer file.
const recipesPromoteAnswersFlag = "answers"

// newRecipesPromoteCommand builds `forge recipes promote [--from dir]... [--min-runs n] [--answers file] [--json]`.
func newRecipesPromoteCommand(recipePromotionService services.RecipePromotionService) *cobra.Command {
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
			request := services.PromoteRecipesRequest{ExtraProjectDirectories: absoluteDirectories, MinimumRuns: minimumRuns}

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
			promotionDTO := mappers.ToRecipePromotionDTO(result)
			if printAsJSON {
				return printPromotionJSON(command.OutOrStdout(), promotionDTO)
			}
			printPromotionText(command.OutOrStdout(), promotionDTO)
			return nil
		},
	}

	promoteCommand.Flags().StringArrayVar(&fromDirectories, "from", nil, "another Forge project folder to read claims from (repeatable)")
	promoteCommand.Flags().IntVar(&minimumRuns, "min-runs", services.DefaultMinimumRuns, "how many projects must verify a claim before it is proposed")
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
			return nil, apperrors.NewErrInvalidInput("from", err.Error())
		}
		absoluteDirectories = append(absoluteDirectories, absoluteDirectory)
	}
	return absoluteDirectories, nil
}

// choosePromotionPrompter returns the answer-file prompter for --answers, else the terminal prompter.
// With --json the terminal prompter writes to stderr, so stdout holds only the JSON.
func choosePromotionPrompter(command *cobra.Command, answersPath string, printAsJSON bool) (services.Prompter, error) {
	if command.Flags().Changed(recipesPromoteAnswersFlag) {
		answerFilePrompter, err := adapters.NewAnswerFilePrompter(answersPath)
		if err != nil {
			return nil, err
		}
		return answerFilePrompter, nil
	}
	questionOutput := command.OutOrStdout()
	if printAsJSON {
		questionOutput = command.ErrOrStderr()
	}
	return NewTerminalPrompter(command.InOrStdin(), questionOutput), nil
}

// printPromotionJSON prints only the DTO as indented JSON.
func printPromotionJSON(output io.Writer, promotionDTO dtos.RecipePromotionDTO) error {
	data, err := json.MarshalIndent(promotionDTO, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(output, "%s\n", data)
	return err
}

// printPromotionText prints one line per item. The last line always prints.
func printPromotionText(output io.Writer, promotionDTO dtos.RecipePromotionDTO) {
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
func printPromotionDecisions(output io.Writer, decisions []dtos.ProposalDecisionDTO) []string {
	pendingIDs := []string{}
	for _, decision := range decisions {
		switch decision.Status {
		case models.ProposalStatusApproved:
			fmt.Fprintf(output, "Approved %s: wrote %s\n", decision.ProposalID, decision.RecipeLocation)
		case models.ProposalStatusRejected:
			fmt.Fprintf(output, "Rejected %s\n", decision.ProposalID)
		case models.ProposalStatusStale:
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
