package designcommands

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/dtos/designdtos"
	"harness_cli/internal/mappers/designmappers"
	"harness_cli/internal/services/design"
)

// Layout of the forge diff text (spec S38 §4.9).
const (
	diffRowFormat     = "%-18s %-24s %s\n"
	diffEmptyListText = "(none)"
	diffMissingText   = "-"
)

// NewDiffCommand builds `forge diff <a> <b> [--json]`: two saved design variants side by side.
func NewDiffCommand(designService design.DesignService) *cobra.Command {
	var printJSON bool

	diffCommand := &cobra.Command{
		Use:   "diff <a> <b>",
		Short: "Compare two saved design variants",
		Args:  requireTwoVariantLetters,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service: it checks both letters and loads both variants.
			diff, err := designService.DiffVariants(arguments[0], arguments[1])
			if err != nil {
				return err
			}

			// 2. Map to a DTO and print it as JSON or as text.
			diffDTO := designmappers.ToVariantDiffDTO(diff)
			if printJSON {
				return sharedcommands.PrintIndentedJSON(command.OutOrStdout(), diffDTO)
			}
			printDiffText(command.OutOrStdout(), diffDTO)
			return nil
		},
	}

	diffCommand.Flags().BoolVar(&printJSON, "json", false, "print the comparison as JSON")
	return diffCommand
}

// requireTwoVariantLetters accepts exactly two arguments, the letters to compare.
func requireTwoVariantLetters(command *cobra.Command, arguments []string) error {
	if len(arguments) == 2 {
		return nil
	}
	return sharederrors.NewErrInvalidInput("variants", "forge diff takes exactly two letters, for example forge diff a b")
}

// printDiffText prints the side-by-side table, then the node and edge differences.
func printDiffText(output io.Writer, diffDTO designdtos.VariantDiffDTO) {
	left := diffDTO.Left
	right := diffDTO.Right
	fmt.Fprintf(output, "diff %s %s\n", left.Letter, right.Letter)
	fmt.Fprintf(output, diffRowFormat, "", left.Letter+" "+left.Style, right.Letter+" "+right.Style)
	fmt.Fprintf(output, diffRowFormat, "score", fmt.Sprintf("%.2f", left.Score), fmt.Sprintf("%.2f", right.Score))
	for _, criterion := range diffDTO.Criteria {
		fmt.Fprintf(output, diffRowFormat, criterion.Criterion,
			formatDiffCriterionScore(criterion.LeftScore, criterion.Weight), formatDiffCriterionScore(criterion.RightScore, criterion.Weight))
	}
	fmt.Fprintf(output, diffRowFormat, "cost", left.CostText, right.CostText)
	fmt.Fprintf(output, diffRowFormat, "approvals", left.ApprovalsText, right.ApprovalsText)
	fmt.Fprintf(output, diffRowFormat, "lint", left.LintText, right.LintText)
	fmt.Fprintf(output, diffRowFormat, "review", left.ReviewText, right.ReviewText)
	fmt.Fprintf(output, diffRowFormat, "nodes", fmt.Sprintf("%d", left.NodeCount), fmt.Sprintf("%d", right.NodeCount))
	fmt.Fprintf(output, "only in %s: %s\n", left.Letter, joinDiffList(diffDTO.NodesOnlyInLeft))
	fmt.Fprintf(output, "only in %s: %s\n", right.Letter, joinDiffList(diffDTO.NodesOnlyInRight))
	fmt.Fprintf(output, "changed: %s\n", formatChangedNodes(diffDTO.ChangedNodes))
	fmt.Fprintf(output, "edges only in %s: %s\n", left.Letter, joinDiffList(diffDTO.EdgesOnlyInLeft))
	fmt.Fprintf(output, "edges only in %s: %s\n", right.Letter, joinDiffList(diffDTO.EdgesOnlyInRight))
}

// formatDiffCriterionScore is "0.33 ×30%", or "-" when the variant has no score for the criterion.
func formatDiffCriterionScore(score *float64, weight int) string {
	if score == nil {
		return diffMissingText
	}
	return fmt.Sprintf("%.2f ×%d%%", *score, weight)
}

// formatChangedNodes is "send (effects, human), draft (prompt)", or "(none)".
func formatChangedNodes(changes []designdtos.NodeFieldChangeDTO) string {
	changeTexts := []string{}
	for _, change := range changes {
		changeTexts = append(changeTexts, change.NodeID+" ("+strings.Join(change.Fields, ", ")+")")
	}
	return joinDiffList(changeTexts)
}

// joinDiffList joins the items with ", ", or returns "(none)" for an empty list.
func joinDiffList(items []string) string {
	if len(items) == 0 {
		return diffEmptyListText
	}
	return strings.Join(items, ", ")
}
