package verifycommands

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/verify"
)

// evalLabelsArgumentsField is the field an invalid-input error of `forge eval labels` names.
const evalLabelsArgumentsField = "arguments"

// NewEvalCommand groups eval sub-commands; it adds "labels".
func NewEvalCommand(labelEvalCaseService verify.LabelEvalCaseService) *cobra.Command {
	evalCommand := &cobra.Command{
		Use:   "eval",
		Short: "Work with the eval sets of llm nodes",
	}
	evalCommand.AddCommand(newEvalLabelsCommand(labelEvalCaseService))
	return evalCommand
}

// newEvalLabelsCommand turns acceptance labels into eval cases.
func newEvalLabelsCommand(labelEvalCaseService verify.LabelEvalCaseService) *cobra.Command {
	labelsCommand := &cobra.Command{
		Use:   "labels",
		Short: "Turn your acceptance labels into eval cases of the llm node behind each output",
		Args:  requireNoEvalLabelsArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Ask the service to add the labelled cases to the eval sets.
			result, err := labelEvalCaseService.ExtendEvalSets(command.Context())

			// 2. Errors are printed once by cli.Execute; nothing goes to stdout.
			if err != nil {
				return err
			}

			// 3. Print the counts, the changed nodes and the skipped labels.
			printEvalLabelsResult(command.OutOrStdout(), result)
			return nil
		},
	}
	labelsCommand.SetFlagErrorFunc(evalLabelsFlagError)
	return labelsCommand
}

// requireNoEvalLabelsArguments turns a positional argument into an invalid-input error (exit 2).
func requireNoEvalLabelsArguments(command *cobra.Command, arguments []string) error {
	if len(arguments) > 0 {
		return sharederrors.NewErrInvalidInput(evalLabelsArgumentsField, "eval labels takes no arguments")
	}
	return nil
}

// evalLabelsFlagError turns an unknown or bad flag into an invalid-input error (exit 2).
func evalLabelsFlagError(command *cobra.Command, err error) error {
	return sharederrors.NewErrInvalidInput(evalLabelsArgumentsField, err.Error())
}

// printEvalLabelsResult prints the spec S79 §4.7 lines: counts, node ids, paths, run ids, sample ids and skip
// reasons only, never a case's input, expectation or id.
func printEvalLabelsResult(output io.Writer, result verifymodels.LabelEvalCaseResult) {
	if result.LabelsRead == 0 {
		fmt.Fprintln(output, "eval labels: no acceptance labels; nothing to add")
		return
	}
	fmt.Fprintf(output, "eval labels: %d labels read, %d used · %d added (%d held out) · %d updated · %d unchanged · %d skipped\n",
		result.LabelsRead, result.LabelsUsed, result.Added, result.AddedHeldOut, result.Updated, result.Unchanged, len(result.Skipped))
	for _, nodeChange := range result.Nodes {
		fmt.Fprintf(output, "  %s: %s +%d visible, %d visible updated, +%d held out, %d held out updated\n",
			nodeChange.NodeID, nodeChange.VisiblePath, nodeChange.VisibleAdded, nodeChange.VisibleUpdated, nodeChange.HeldOutAdded, nodeChange.HeldOutUpdated)
	}
	for _, skip := range result.Skipped {
		fmt.Fprintf(output, "  skipped %s %s: %s\n", skip.SimulationRunID, skip.SampleID, skip.Reason)
	}
}
