package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"harness_cli/internal/app"
	"harness_cli/internal/mappers"
	"harness_cli/internal/requests"
)

// newInitCommand builds `forge init <name> [--goal "..."]`.
//
// This is the REFERENCE EXAMPLE for every new command: copy its shape.
func newInitCommand(application *app.App) *cobra.Command {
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

			// 3. Call the service.
			state, err := application.ProjectService.InitProject(request)
			if err != nil {
				return err
			}

			// 4. Map to a DTO and print.
			statusDTO := mappers.ToProjectStatusDTO(state)
			fmt.Fprintf(command.OutOrStdout(), "Created forge project %q (phase: %s)\n", statusDTO.Name, statusDTO.Phase)
			return nil
		},
	}

	initCommand.Flags().StringVar(&goal, "goal", "", "what this automation should achieve")
	return initCommand
}
