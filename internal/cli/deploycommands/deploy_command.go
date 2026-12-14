package deploycommands

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/dtos/deploydtos"
	"harness_cli/internal/mappers/deploymappers"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/services/deploy"
)

// NewDeployCommand keeps S51's signature; --probe on it fails with ErrLiveProbeUnavailable (S77 R27).
func NewDeployCommand(deployService deploy.DeployService) *cobra.Command {
	return buildDeployCommand(deployService, nil)
}

// NewDeployCommandWithProbe is what S85 registers; --probe calls DeployWithProbe, otherwise Deploy (S77 R26).
func NewDeployCommandWithProbe(probeDeployService deploy.ProbeDeployService) *cobra.Command {
	return buildDeployCommand(probeDeployService, probeDeployService)
}

// buildDeployCommand builds `forge deploy [--target local-cron] [--json] [--probe]`. probeDeployService is nil when
// this forge was built without the live read probe.
func buildDeployCommand(deployService deploy.DeployService, probeDeployService deploy.ProbeDeployService) *cobra.Command {
	var target string
	var printAsJSON bool
	var probeFirst bool

	deployCommand := &cobra.Command{
		Use:   "deploy",
		Short: "Install the verified workflow in the local scheduler (crontab or launchd) as a canary",
		Args:  sharedcommands.RequireNoCommandArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. With --probe, run the live read probe first (S77); without a probe service that fails closed.
			if probeFirst && probeDeployService == nil {
				return deployerrors.NewErrLiveProbeUnavailable()
			}
			if probeFirst {
				return runDeployWithProbe(command, probeDeployService, target, printAsJSON)
			}

			// 2. Call the service once; it checks the target and every gate.
			deployment, err := deployService.Deploy(command.Context(), target)
			if err != nil {
				return err
			}

			// 3. Map to a DTO and print it as JSON or as text.
			deploymentDTO := deploymappers.ToDeploymentDTO(deployment)
			if printAsJSON {
				return sharedcommands.PrintIndentedJSON(command.OutOrStdout(), deploymentDTO)
			}
			printDeploymentText(command.OutOrStdout(), deploymentDTO)
			return nil
		},
	}

	deployCommand.Flags().StringVar(&target, "target", deploymodels.DeployTargetLocalCron, "where to deploy; only local-cron in v1")
	deployCommand.Flags().BoolVar(&printAsJSON, "json", false, "print the deployment as JSON")
	deployCommand.Flags().BoolVar(&probeFirst, "probe", false, "run the live read probe first and deploy only when it passes")
	deployCommand.SetFlagErrorFunc(sharedcommands.CommandFlagError)
	return deployCommand
}

// runDeployWithProbe calls DeployWithProbe once and prints the probe block (when a record came back), then S51's
// lines when it deployed; with --json it prints one ProbedDeploymentDTO. The service's error is returned after printing.
func runDeployWithProbe(command *cobra.Command, probeDeployService deploy.ProbeDeployService, target string, printAsJSON bool) error {
	probed, err := probeDeployService.DeployWithProbe(command.Context(), target)
	if probed == nil || probed.Probe == nil {
		return err
	}
	probedDTO := deploymappers.ToProbedDeploymentDTO(probed, ProbeRecordPath(probed.Probe.RunID))
	if printAsJSON {
		if printError := sharedcommands.PrintIndentedJSON(command.OutOrStdout(), probedDTO); printError != nil {
			return printError
		}
		return err
	}
	printLiveProbeText(command.OutOrStdout(), probedDTO.Probe)
	if probedDTO.Deployment != nil {
		printDeploymentText(command.OutOrStdout(), *probedDTO.Deployment)
	}
	return err
}

// NewUndeployCommand builds `forge undeploy`.
func NewUndeployCommand(deployService deploy.DeployService) *cobra.Command {
	undeployCommand := &cobra.Command{
		Use:   "undeploy",
		Short: "Remove the workflow from the local scheduler",
		Args:  sharedcommands.RequireNoCommandArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Call the service once.
			deployment, err := deployService.Undeploy(command.Context())
			if err != nil {
				return err
			}

			// 2. Map to a DTO and print one line.
			deploymentDTO := deploymappers.ToDeploymentDTO(deployment)
			fmt.Fprintf(command.OutOrStdout(), "Undeployed %s (%s)\n", sharedcommands.StatusPrintableText(deploymentDTO.EntryID), sharedcommands.StatusPrintableText(deploymentDTO.Scheduler))
			return nil
		},
	}
	undeployCommand.SetFlagErrorFunc(sharedcommands.CommandFlagError)
	return undeployCommand
}

// printDeploymentText prints the §4.8 deploy summary; the secrets line only when names are needed.
func printDeploymentText(output io.Writer, deploymentDTO deploydtos.DeploymentDTO) {
	fmt.Fprintf(output, "Deployed %s with %s (canary: %d of %d good runs)\n",
		sharedcommands.StatusPrintableText(deploymentDTO.EntryID), sharedcommands.StatusPrintableText(deploymentDTO.Scheduler),
		deploymentDTO.GoodCanaryRuns, deploymentDTO.CanaryRunsRequired)
	fmt.Fprintf(output, "Schedule: %s (%s, %s)\n",
		sharedcommands.StatusPrintableText(deploymentDTO.Schedule), sharedcommands.StatusPrintableText(deploymentDTO.TimeZone), sharedcommands.StatusPrintableText(deploymentDTO.ScheduleMode))
	if len(deploymentDTO.RequiredSecrets) > 0 {
		fmt.Fprintf(output, "Needs in the scheduler environment: %s\n", sharedcommands.StatusPrintableText(strings.Join(deploymentDTO.RequiredSecrets, ", ")))
	}
}
