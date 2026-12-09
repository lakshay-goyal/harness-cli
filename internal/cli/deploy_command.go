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

// deployFlagErrorField is the field named when a deploy, runs, logs or approval flag cannot be parsed.
const deployFlagErrorField = "flags"

// newDeployCommand builds `forge deploy [--target local-cron] [--json]`.
func newDeployCommand(deployService services.DeployService) *cobra.Command {
	var target string
	var printAsJSON bool

	deployCommand := &cobra.Command{
		Use:   "deploy",
		Short: "Install the verified workflow in the local scheduler (crontab or launchd) as a canary",
		Args:  requireNoDeployArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service once; it checks the target and every gate.
			deployment, err := deployService.Deploy(command.Context(), target)
			if err != nil {
				return err
			}

			// 2. Map to a DTO and print it as JSON or as text.
			deploymentDTO := mappers.ToDeploymentDTO(deployment)
			if printAsJSON {
				return printDeployJSON(command.OutOrStdout(), deploymentDTO)
			}
			printDeploymentText(command.OutOrStdout(), deploymentDTO)
			return nil
		},
	}

	deployCommand.Flags().StringVar(&target, "target", models.DeployTargetLocalCron, "where to deploy; only local-cron in v1")
	deployCommand.Flags().BoolVar(&printAsJSON, "json", false, "print the deployment as JSON")
	deployCommand.SetFlagErrorFunc(deployFlagError)
	return deployCommand
}

// newUndeployCommand builds `forge undeploy`.
func newUndeployCommand(deployService services.DeployService) *cobra.Command {
	undeployCommand := &cobra.Command{
		Use:   "undeploy",
		Short: "Remove the workflow from the local scheduler",
		Args:  requireNoDeployArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service once.
			deployment, err := deployService.Undeploy(command.Context())
			if err != nil {
				return err
			}

			// 2. Map to a DTO and print one line.
			deploymentDTO := mappers.ToDeploymentDTO(deployment)
			fmt.Fprintf(command.OutOrStdout(), "Undeployed %s (%s)\n", statusPrintableText(deploymentDTO.EntryID), statusPrintableText(deploymentDTO.Scheduler))
			return nil
		},
	}
	undeployCommand.SetFlagErrorFunc(deployFlagError)
	return undeployCommand
}

// printDeploymentText prints the §4.8 deploy summary; the secrets line only when names are needed.
func printDeploymentText(output io.Writer, deploymentDTO dtos.DeploymentDTO) {
	fmt.Fprintf(output, "Deployed %s with %s (canary: %d of %d good runs)\n",
		statusPrintableText(deploymentDTO.EntryID), statusPrintableText(deploymentDTO.Scheduler),
		deploymentDTO.GoodCanaryRuns, deploymentDTO.CanaryRunsRequired)
	fmt.Fprintf(output, "Schedule: %s (%s, %s)\n",
		statusPrintableText(deploymentDTO.Schedule), statusPrintableText(deploymentDTO.TimeZone), statusPrintableText(deploymentDTO.ScheduleMode))
	if len(deploymentDTO.RequiredSecrets) > 0 {
		fmt.Fprintf(output, "Needs in the scheduler environment: %s\n", statusPrintableText(strings.Join(deploymentDTO.RequiredSecrets, ", ")))
	}
}

// printDeployJSON prints only the DTO as JSON indented by two spaces. The runs, logs and approvals commands use it too.
func printDeployJSON(output io.Writer, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(output, "%s\n", data)
	return err
}

// requireNoDeployArguments refuses positional arguments with exit 2.
func requireNoDeployArguments(command *cobra.Command, arguments []string) error {
	if len(arguments) == 0 {
		return nil
	}
	return apperrors.NewErrInvalidInput("arguments", "forge "+command.Name()+" takes no arguments")
}

// requireOneDeployRunID needs exactly one run id, with exit 2 otherwise.
func requireOneDeployRunID(command *cobra.Command, arguments []string) error {
	if len(arguments) == 1 {
		return nil
	}
	return apperrors.NewErrInvalidInput("run_id", "forge "+command.Name()+" takes exactly one run id")
}

// deployFlagError turns a flag Cobra cannot parse (an unknown flag, --limit abc) into ErrInvalidInput (exit 2).
func deployFlagError(command *cobra.Command, err error) error {
	return apperrors.NewErrInvalidInput(deployFlagErrorField, err.Error())
}
