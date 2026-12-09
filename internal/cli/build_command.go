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
	"harness_cli/internal/services"
)

// Text layout of `forge build` (S46 §4.6).
const (
	buildSpecHashTextLength = 12 // the text shows the first 12 hex characters of the spec hash
	buildKindColumnWidth    = 9  // "transform"
	buildActionColumnWidth  = 9  // "templated"
	buildL1ColumnWidth      = 7  // "L1 pass"
	buildNoL1Text           = "no L1"
)

// newBuildCommand builds `forge build [--json]`.
func newBuildCommand(buildService services.BuildService) *cobra.Command {
	var printAsJSON bool

	buildCommand := &cobra.Command{
		Use:   "build",
		Short: "Build the workflow node by node: the builder writes bodies and prompts, L1 tests check each node",
		Args:  requireNoBuildArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Run the build once. A build that stopped comes back together with its error.
			result, err := buildService.Build(command.Context())
			if result.Status == "" {
				return err
			}

			// 2. Map to a DTO and print it first, then return the error so its line comes last.
			if printError := printBuildResult(command.OutOrStdout(), mappers.ToBuildDTO(result), printAsJSON); printError != nil {
				return printError
			}
			return err
		},
	}

	buildCommand.Flags().BoolVar(&printAsJSON, "json", false, "print the build result as JSON")
	return buildCommand
}

// requireNoBuildArguments refuses positional arguments: `forge build` always builds the whole spec.
func requireNoBuildArguments(command *cobra.Command, arguments []string) error {
	if len(arguments) == 0 {
		return nil
	}
	return apperrors.NewErrInvalidInput("arguments", "forge build takes no arguments")
}

// printBuildResult prints the DTO as JSON or as the §4.6 table.
func printBuildResult(output io.Writer, buildDTO dtos.BuildDTO, printAsJSON bool) error {
	if printAsJSON {
		return printBuildJSON(output, buildDTO)
	}
	printBuildText(output, buildDTO)
	return nil
}

// printBuildJSON prints only the DTO as indented JSON.
func printBuildJSON(output io.Writer, buildDTO dtos.BuildDTO) error {
	encoded, err := json.MarshalIndent(buildDTO, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(output, "%s\n", encoded)
	return err
}

// printBuildText prints the header, one row per node (failures indented below), the totals and, after a passing
// build, the next step. The mapper already cleaned every text.
func printBuildText(output io.Writer, buildDTO dtos.BuildDTO) {
	fmt.Fprintf(output, "Build of %s (spec %s)\n", buildDTO.Workflow, shortBuildSpecHash(buildDTO.SpecHash))
	nodeIDWidth := 0
	for _, nodeDTO := range buildDTO.Nodes {
		nodeIDWidth = max(nodeIDWidth, len(nodeDTO.NodeID))
	}
	for _, nodeDTO := range buildDTO.Nodes {
		row := fmt.Sprintf("  %-*s  %-*s  %-*s  %-*s  %s", nodeIDWidth, nodeDTO.NodeID, buildKindColumnWidth, nodeDTO.Kind,
			buildActionColumnWidth, buildActionText(nodeDTO.Action), buildL1ColumnWidth, buildL1Text(nodeDTO), buildRunsText(nodeDTO))
		fmt.Fprintln(output, strings.TrimRight(row, " "))
		for _, failure := range nodeDTO.Failures {
			fmt.Fprintf(output, "    %s  %s\n", nodeDTO.L1Status, failure)
		}
	}
	fmt.Fprintf(output, "Files: %d templated, %d written by the builder · %d test files\n", buildDTO.TemplatedFiles, buildDTO.LLMFiles, buildDTO.TestFiles)
	fmt.Fprintf(output, "Builder cost this run: $%s · gate %s %s\n", buildDTO.CostUSD, models.GateBuildCompiled, buildGateText(buildDTO.GateApproved))
	if buildDTO.GateApproved {
		fmt.Fprintln(output, "Next: forge verify")
	}
}

// shortBuildSpecHash is the first 12 characters of the spec hash, or the whole hash when it is shorter.
func shortBuildSpecHash(specHash string) string {
	if len(specHash) <= buildSpecHashTextLength {
		return specHash
	}
	return specHash[:buildSpecHashTextLength]
}

// buildActionText is the action with spaces: "not_started" → "not started".
func buildActionText(action string) string {
	return strings.ReplaceAll(action, "_", " ")
}

// buildL1Text is "L1 <status>", "no L1" for a node that has no L1 tests, or "" for a node not started.
func buildL1Text(nodeDTO dtos.BuildNodeDTO) string {
	if nodeDTO.L1Status != "" {
		return "L1 " + nodeDTO.L1Status
	}
	if nodeDTO.Action == models.NodeBuildNotStarted {
		return ""
	}
	return buildNoL1Text
}

// buildRunsText is "1 run  $0.42" for a node the builder ran on, or "" when it did not run.
func buildRunsText(nodeDTO dtos.BuildNodeDTO) string {
	if nodeDTO.BuilderRuns == 0 {
		return ""
	}
	runWord := "runs"
	if nodeDTO.BuilderRuns == 1 {
		runWord = "run"
	}
	return fmt.Sprintf("%d %s  $%s", nodeDTO.BuilderRuns, runWord, nodeDTO.CostUSD)
}

// buildGateText is "approved" or "not approved".
func buildGateText(gateApproved bool) string {
	if gateApproved {
		return "approved"
	}
	return "not approved"
}
