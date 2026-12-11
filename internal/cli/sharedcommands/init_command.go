package sharedcommands

import (
	"fmt"

	"github.com/spf13/cobra"

	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
)

// NewInitCommand builds `forge init <name> [--goal "..."]`.
//
// This is the REFERENCE EXAMPLE for every new command: copy its shape.
// A command takes only the service it calls, so a test can build it without the whole App.
func NewInitCommand(projectService shared.ProjectService) *cobra.Command {
	var goal string

	initCommand := &cobra.Command{
		Use:   "init <name>",
		Short: "Create a new forge project in the current folder",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Read input into a request.
			request := requests.InitProjectRequest{Name: arguments[0], Goal: goal}

			// 2. Check the shape of the input.
			if err := request.Validate(); err != nil {
				return err
			}

			// 3. Call the service. Ctrl-C ends the command's context, and the service stops on it.
			outcome, err := projectService.InitProject(command.Context(), request)
			if err != nil {
				return err
			}

			// 4. Map to a DTO and print three lines: the project, git and FORGE.md.
			initDTO := sharedmappers.ToProjectInitDTO(outcome)
			fmt.Fprintf(command.OutOrStdout(), "Created forge project %q (phase: %s)\n", initDTO.Name, initDTO.Phase)
			fmt.Fprintln(command.OutOrStdout(), initDTO.GitLine)
			fmt.Fprintln(command.OutOrStdout(), initDTO.ForgeIndexLine)
			return nil
		},
	}

	initCommand.Flags().StringVar(&goal, "goal", "", "what this automation should achieve")
	return initCommand
}
