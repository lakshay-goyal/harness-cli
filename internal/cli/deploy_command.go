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

// newDeployCommand keeps S51's signature; --probe on it fails with ErrLiveProbeUnavailable (S77 R27).
func newDeployCommand(deployService services.DeployService) *cobra.Command {
	return buildDeployCommand(deployService, nil)
}

// newDeployCommandWithProbe is what S85 registers; --probe calls DeployWithProbe, otherwise Deploy (S77 R26).
func newDeployCommandWithProbe(probeDeployService services.ProbeDeployService) *cobra.Command {
	return buildDeployCommand(probeDeployService, probeDeployService)
}

// buildDeployCommand builds `forge deploy [--target local-cron] [--json] [--probe]`. probeDeployService is nil when
// this forge was built without the live read probe.
func buildDeployCommand(deployService services.DeployService, probeDeployService services.ProbeDeployService) *cobra.Command {
	var target string
	var printAsJSON bool
	var probeFirst bool

	deployCommand := &cobra.Command{
		Use:   "deploy",
		Short: "Install the verified workflow in the local scheduler (crontab or launchd) as a canary",
		Args:  requireNoDeployArguments,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. With --probe, run the live read probe first (S77); without a probe service that fails closed.
			if probeFirst && probeDeployService == nil {
				return apperrors.NewErrLiveProbeUnavailable()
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
	deployCommand.Flags().BoolVar(&probeFirst, "probe", false, "run the live read probe first and deploy only when it passes")
	deployCommand.SetFlagErrorFunc(deployFlagError)
	return deployCommand
}

// runDeployWithProbe calls DeployWithProbe once and prints the probe block (when a record came back), then S51's
// lines when it deployed; with --json it prints one ProbedDeploymentDTO. The service's error is returned after printing.
func runDeployWithProbe(command *cobra.Command, probeDeployService services.ProbeDeployService, target string, printAsJSON bool) error {
	probed, err := probeDeployService.DeployWithProbe(command.Context(), target)
	if probed == nil || probed.Probe == nil {
		return err
	}
	probedDTO := mappers.ToProbedDeploymentDTO(probed, probeRecordPath(probed.Probe.RunID))
	if printAsJSON {
		if printError := printDeployJSON(command.OutOrStdout(), probedDTO); printError != nil {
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
