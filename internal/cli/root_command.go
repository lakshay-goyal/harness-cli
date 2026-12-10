package cli

import (
	"github.com/spf13/cobra"

	"harness_cli/internal/app"
)

// NewRootCommand builds the `forge` command and registers every sub-command.
// To add a command: create <name>_command.go and add it to the list below.
func NewRootCommand(application *app.App) *cobra.Command {
	rootCommand := &cobra.Command{
		Use:   "forge",
		Short: "Forge turns an automation idea into a researched, verified workflow",
		// We print errors ourselves in Execute, so Cobra should stay quiet.
		SilenceErrors: true,
		SilenceUsage:  true,
	}

	intentCommand := newIntentCommand(application.IntentService)
	intentCommand.AddCommand(newIntentSignCommand(application.IntakeService))

	recipesCommand := newRecipesCommand(application.RecipeService)
	recipesCommand.AddCommand(newRecipesPromoteCommand(application.RecipePromotionService))

	benchCommand := newBenchCommand(application.BenchRunnerService)                          // S67: has "run"
	benchCommand.AddCommand(newBenchScoreCommand(application.BenchScorecardService))         // S66
	benchCommand.AddCommand(newBenchABCommand(application.BenchABService))                   // S70
	benchCommand.AddCommand(newBenchContributeCommand(application.BenchContributionService)) // S76

	rootCommand.AddCommand(
		newVersionCommand(),
		newInitCommand(application.ProjectService),
		newStatusCommand(application.ProjectService),
		intentCommand,
		newSpecCommand(application.SpecService),
		newLintCommand(application.SpecLintService),
		recipesCommand,
		newIntakeCommand(application.IntakeService),
		newCompileCommand(application.CompileService),
		newGapsCommand(application.GapService),
		newDiffCommand(application.DesignService),
		newSimulateCommand(application.SimulationService),
		newBuildCommand(application.BuildService),
		newAcceptCommand(application.AcceptanceService),
		newReportCommand(application.ReportRenderService),
		newUndeployCommand(application.DeployService),
		newLogsCommand(application.RunQueryService),
		newApprovalsCommand(application.ApprovalService),
		newApproveCommand(application.DeployService),
		newRejectCommand(application.DeployService),
		newVerifyCommandWithFixLoop(application.VerifyService, application.FixLoopService), // S62
		newHistoryCommand(application.VersionService),
		newRollbackCommand(application.VersionService),
		newUpdateCommand(application.UpdateService),       // S63
		newAdoptCommand(application.AdoptService),         // S64
		newClaimsCommand(application.ClaimRecheckService), // S65: adds "recheck"
		benchCommand,
		newNewCommand(application.PipelineService),      // S69
		newResumeCommand(application.PipelineService),   // S69
		newResearchCommand(application.PipelineService), // S69
		newExecCommand(application.ExecService),         // S72
		// Wave 12 (S85): these four replace the older commands of the same name.
		newDeployCommandWithProbe(application.ProbeDeployService), // S77, replaces newDeployCommand
		newRunsCommandWithNotifications(application.RunQueryService, application.DeployService,
			application.FailureNotificationQueryService), // S81, replaces newRunsCommand; adds "start"
		newMonitorCommandWithNotifications(application.MonitorService,
			application.FailureNotificationQueryService), // S81, replaces newMonitorCommand
		newDisclosedDesignCommand(application.DisclosingDesignService),                        // S80, replaces newDesignCommand
		newProbeCommand(application.LiveProbeService),                                         // S77
		newDiagramCommand(application.SpecDiagramService),                                     // S78
		newMetricsCommand(application.NorthStarService, application.AbsoluteProjectDirectory), // S74
		newEvalCommand(application.LabelEvalCaseService),                                      // S79
	)

	// Usage mistakes exit 2 for every command (branch review B17).
	reportUsageErrorsAsInvalidInput(rootCommand)
	return rootCommand
}
