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

	rootCommand.AddCommand(
		newVersionCommand(),
		newInitCommand(application.ProjectService),
		newStatusCommand(application.ProjectService),
		intentCommand,
		newSpecCommand(application.SpecService),
		newLintCommand(application.SpecLintService),
		newRecipesCommand(application.RecipeService),
		newIntakeCommand(application.IntakeService),
		newCompileCommand(application.CompileService),
		newGapsCommand(application.GapService),
		newDesignCommand(application.DesignService),
		newDiffCommand(application.DesignService),
		newSimulateCommand(application.SimulationService),
	)

	return rootCommand
}
