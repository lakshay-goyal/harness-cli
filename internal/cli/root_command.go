package cli

import (
	"github.com/spf13/cobra"

	"harness_cli/internal/app"
	"harness_cli/internal/cli/adoptcommands"
	"harness_cli/internal/cli/agentcommands"
	"harness_cli/internal/cli/benchcommands"
	"harness_cli/internal/cli/buildcommands"
	"harness_cli/internal/cli/deploycommands"
	"harness_cli/internal/cli/designcommands"
	"harness_cli/internal/cli/executioncommands"
	"harness_cli/internal/cli/intakecommands"
	"harness_cli/internal/cli/monitorcommands"
	"harness_cli/internal/cli/pipelinecommands"
	"harness_cli/internal/cli/researchcommands"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/cli/simulatecommands"
	"harness_cli/internal/cli/verifycommands"
	"harness_cli/internal/config"
	"harness_cli/internal/types"
)

// NewRootCommand builds the `forge` command. A user gets the agent session (`forge`, `forge -p`) and `forge login`.
// The phase and scripting commands are registered only when the harness itself starts the binary with the internal
// command switch (the scheduler and bench children), so a user cannot run intake, research, design, build, verify,
// new, exec or any other phase command by hand. The agent reaches the same services through its tools instead.
func NewRootCommand(application *app.App) *cobra.Command {
	rootCommand := &cobra.Command{
		Use:   "forge",
		Short: "Forge turns an automation idea into a researched, verified workflow",
		Long: "Forge is an agent that turns an automation idea into a researched, built and verified workflow.\n\n" +
			"Run `forge` in a project folder and describe the automation you want. The agent picks the pipeline's\n" +
			"tools itself (intake, research, design, lint, build, verify, simulate, acceptance, report), shows its\n" +
			"reasoning and every tool call, and stops when it needs you (a question, or credentials in .env).\n\n" +
			"Run `forge login` once per project to save your OpenRouter API key.",
		// We print errors ourselves in Execute, so Cobra should stay quiet.
		SilenceErrors: true,
		SilenceUsage:  true,
	}

	rootCommand.AddCommand(sharedcommands.NewLoginCommand(application.LoginService, application.SetupCheckService)) // ADR 0008
	if config.InternalCommandsEnabled() {
		registerInternalCommands(rootCommand, application)
	}

	// Usage mistakes exit 2 for every command (branch review B17).
	sharedcommands.ReportUsageErrorsAsInvalidInput(rootCommand)

	// ADR 0009: `forge` itself is the agent. Even on an internal run, help shows only `forge` and `forge login`.
	hideEveryCommandExcept(rootCommand, "login")
	rootCommand.CompletionOptions.DisableDefaultCmd = true
	agentcommands.AttachSession(rootCommand, types.SessionServices{
		AgentService: application.AgentService, LoginService: application.LoginService,
		SetupCheckService: application.SetupCheckService,
		EventObserver:     application.EventObserver, Model: application.AgentModel,
		ProjectDirectory: application.AbsoluteProjectDirectory, PhaseService: application.PhaseService,
		MemoryService: application.AgentMemoryService, ReflectOnExit: application.AgentReflectOnExit,
		CurrentTime: application.CurrentTime, ConfigService: application.ConfigService,
		ProcessRunner: application.ProcessRunner, ChatService: application.AgentChatService,
	})
	return rootCommand
}

// registerInternalCommands adds the phase, pipeline and scripting commands for harness-started processes only.
// The agent does not use these Cobra commands: its toolbox calls the same services directly.
func registerInternalCommands(rootCommand *cobra.Command, application *app.App) {
	// A long install says what it does on stderr, so stdout keeps only the result.
	rootCommand.PersistentPreRun = func(command *cobra.Command, arguments []string) {
		application.EventObserver.AddListener(agentcommands.NewNoticePrinter(command.ErrOrStderr()))
	}

	intentCommand := intakecommands.NewIntentCommand(application.IntentService)
	intentCommand.AddCommand(intakecommands.NewIntentSignCommand(application.IntakeService))

	recipesCommand := intakecommands.NewRecipesCommand(application.RecipeService)
	recipesCommand.AddCommand(benchcommands.NewRecipesPromoteCommand(application.RecipePromotionService))

	benchCommand := benchcommands.NewBenchCommand(application.BenchRunnerService)                          // S67: has "run"
	benchCommand.AddCommand(benchcommands.NewBenchScoreCommand(application.BenchScorecardService))         // S66
	benchCommand.AddCommand(benchcommands.NewBenchABCommand(application.BenchABService))                   // S70
	benchCommand.AddCommand(benchcommands.NewBenchContributeCommand(application.BenchContributionService)) // S76

	rootCommand.AddCommand(
		sharedcommands.NewVersionCommand(),
		sharedcommands.NewInitCommand(application.ProjectService),
		sharedcommands.NewStatusCommandWithFramework(application.ProjectService, application.RunQueryService, application.FrameworkChangeService),
		intentCommand,
		designcommands.NewSpecCommand(application.SpecService),
		designcommands.NewLintCommand(application.SpecLintService),
		recipesCommand,
		intakecommands.NewIntakeCommand(application.IntakeService),
		buildcommands.NewCompileCommand(application.CompileService),
		researchcommands.NewGapsCommand(application.GapService),
		designcommands.NewDiffCommand(application.DesignService),
		simulatecommands.NewSimulateCommand(application.SimulationService),
		buildcommands.NewBuildCommand(application.BuildService),
		verifycommands.NewAcceptCommand(application.AcceptanceService),
		monitorcommands.NewReportCommand(application.ReportCommandRenderService),
		deploycommands.NewUndeployCommand(application.DeployService),
		monitorcommands.NewLogsCommand(application.RunQueryService),
		deploycommands.NewApprovalsCommand(application.ApprovalService),
		deploycommands.NewApproveCommand(application.DeployService),
		deploycommands.NewRejectCommand(application.DeployService),
		verifycommands.NewVerifyCommandWithFixLoop(application.VerifyService, application.FixLoopService), // S62
		deploycommands.NewHistoryCommand(application.VersionService),
		deploycommands.NewRollbackCommand(application.VersionService),
		monitorcommands.NewUpdateCommand(application.UpdateService),       // S63
		adoptcommands.NewAdoptCommand(application.AdoptService),           // S64
		monitorcommands.NewClaimsCommand(application.ClaimRecheckService), // S65: adds "recheck"
		benchCommand,
		pipelinecommands.NewNewCommand(application.PipelineService),      // S69
		pipelinecommands.NewResumeCommand(application.PipelineService),   // S69
		pipelinecommands.NewResearchCommand(application.PipelineService), // S69
		executioncommands.NewExecCommand(application.ExecService),        // S72
		// Wave 12 (S85): these four replace the older commands of the same name.
		deploycommands.NewDeployCommandWithProbe(application.ProbeDeployService), // S77, replaces newDeployCommand
		monitorcommands.NewRunsCommandWithNotifications(application.RunQueryService, application.DeployService,
			application.FailureNotificationQueryService), // S81, replaces newRunsCommand; adds "start"
		monitorcommands.NewMonitorCommandWithNotifications(application.MonitorService,
			application.FailureNotificationQueryService), // S81, replaces newMonitorCommand
		designcommands.NewDisclosedDesignCommand(application.DisclosingDesignService),                         // S80, replaces newDesignCommand
		deploycommands.NewProbeCommand(application.LiveProbeService),                                          // S77
		designcommands.NewDiagramCommand(application.SpecDiagramService),                                      // S78
		monitorcommands.NewMetricsCommand(application.NorthStarService, application.AbsoluteProjectDirectory), // S74
		verifycommands.NewEvalCommand(application.LabelEvalCaseService),                                       // S79
	)
}

// hideEveryCommandExcept hides every sub-command of the root except the named ones.
func hideEveryCommandExcept(rootCommand *cobra.Command, visibleNames ...string) {
	for _, command := range rootCommand.Commands() {
		command.Hidden = true
		for _, visibleName := range visibleNames {
			if command.Name() == visibleName {
				command.Hidden = false
			}
		}
	}
}
