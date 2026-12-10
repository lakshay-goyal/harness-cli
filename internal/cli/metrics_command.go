package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/dtos"
	"harness_cli/internal/mappers"
	"harness_cli/internal/models"
	"harness_cli/internal/requests"
	"harness_cli/internal/services"
)

// metricsNorthStarTitle is the first line of the text report.
const metricsNorthStarTitle = "North star: verified-and-kept rate (kept after %d days) · measured %s\n"

// newMetricsCommand builds `forge metrics`, the parent of the metric commands.
func newMetricsCommand(northStarService services.NorthStarService, defaultProjectDirectory string) *cobra.Command {
	metricsCommand := &cobra.Command{
		Use:   "metrics",
		Short: "Measure how well Forge workflows do",
	}
	metricsCommand.AddCommand(newNorthStarCommand(northStarService, defaultProjectDirectory))
	return metricsCommand
}

// newNorthStarCommand builds `forge metrics north-star [<project-dir>…] [--json]`.
func newNorthStarCommand(northStarService services.NorthStarService, defaultProjectDirectory string) *cobra.Command {
	var printAsJSON bool

	northStarCommand := &cobra.Command{
		Use:   "north-star [project-dir...]",
		Short: "Show the verified-and-kept rate of one or more project folders",
		Args:  cobra.ArbitraryArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Build the request: the given folders, or the default folder when none is given.
			request := requests.NorthStarRequest{ProjectDirectories: arguments, JSON: printAsJSON}
			if len(arguments) == 0 {
				request.ProjectDirectories = []string{defaultProjectDirectory}
			}

			// 2. Check the shape of the request.
			if err := request.Validate(); err != nil {
				return err
			}

			// 3. Call the service.
			result, err := northStarService.MeasureNorthStar(request)
			if err != nil {
				return err
			}

			// 4. Map to a DTO and print it as JSON or as text.
			northStarDTO := mappers.ToNorthStarDTO(result)
			if printAsJSON {
				return printNorthStarJSON(command.OutOrStdout(), northStarDTO)
			}
			return printNorthStarText(command.OutOrStdout(), northStarDTO)
		},
	}

	northStarCommand.Flags().BoolVar(&printAsJSON, "json", false, "print the measurement as JSON")
	return northStarCommand
}

// printNorthStarJSON prints only the DTO as indented JSON.
func printNorthStarJSON(output io.Writer, northStarDTO dtos.NorthStarDTO) error {
	data, err := json.MarshalIndent(northStarDTO, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(output, "%s\n", data)
	return err
}

// printNorthStarText prints the header, the rate, the counts and one block per workflow.
// The text is built in memory first, so a failed write (a closed pipe) is returned once.
func printNorthStarText(output io.Writer, northStarDTO dtos.NorthStarDTO) error {
	var text strings.Builder
	fmt.Fprintf(&text, metricsNorthStarTitle, northStarDTO.KeepDays, northStarDTO.MeasuredAt)
	fmt.Fprintf(&text, "Rate: %s\n", northStarDTO.RateText)
	fmt.Fprintf(&text, "Generated %d · eligible %d · kept %d · too young %d · not deployed %d\n",
		northStarDTO.Generated, northStarDTO.Eligible, northStarDTO.Kept, northStarDTO.TooYoung, northStarDTO.NotDeployed)
	fmt.Fprintln(&text)
	for _, workflow := range northStarDTO.Workflows {
		printNorthStarWorkflow(&text, workflow)
	}
	_, err := fmt.Fprint(output, text.String())
	return err
}

// printNorthStarWorkflow prints one workflow: its status line, then its details.
func printNorthStarWorkflow(output io.Writer, workflow dtos.NorthStarWorkflowDTO) {
	name := statusPrintableText(workflow.Name)
	directory := statusPrintableText(workflow.Directory)
	switch workflow.Status {
	case models.NorthStarStatusTooYoung:
		fmt.Fprintf(output, "%s (%s): too young, eligible from %s\n", name, directory, workflow.EligibleAt)
	case models.NorthStarStatusNotDeployed:
		fmt.Fprintf(output, "%s (%s): not deployed (%s)\n", name, directory, statusPrintableText(firstReasonOrEmpty(workflow.Reasons)))
	case models.NorthStarStatusKept:
		fmt.Fprintf(output, "%s (%s): kept\n", name, directory)
		printNorthStarDeployedLine(output, workflow)
	default:
		fmt.Fprintf(output, "%s (%s): not kept\n", name, directory)
		printNorthStarDeployedLine(output, workflow)
		for _, reason := range workflow.Reasons {
			fmt.Fprintf(output, "  - %s\n", statusPrintableText(reason))
		}
	}
}

// printNorthStarDeployedLine prints "deployed <time>, <n> days ago" when the workflow has a deployment time.
func printNorthStarDeployedLine(output io.Writer, workflow dtos.NorthStarWorkflowDTO) {
	if workflow.DeployedAt == "" {
		return
	}
	fmt.Fprintf(output, "  deployed %s, %d days ago\n", workflow.DeployedAt, workflow.AgeDays)
}

// firstReasonOrEmpty returns the first reason, or "" when there is none.
func firstReasonOrEmpty(reasons []string) string {
	if len(reasons) == 0 {
		return ""
	}
	return reasons[0]
}
