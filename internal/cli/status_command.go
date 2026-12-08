package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"harness_cli/internal/mappers"
	"harness_cli/internal/services"
)

// newStatusCommand builds `forge status`.
func newStatusCommand(projectService services.ProjectService) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show the forge project in the current folder",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			state, err := projectService.GetProjectStatus()
			if err != nil {
				return err
			}

			statusDTO := mappers.ToProjectStatusDTO(state)
			output := command.OutOrStdout()
			fmt.Fprintf(output, "Project: %s\n", statusDTO.Name)
			fmt.Fprintf(output, "Goal:    %s\n", statusDTO.Goal)
			fmt.Fprintf(output, "Phase:   %s\n", statusDTO.Phase)
			fmt.Fprintf(output, "Created: %s\n", statusDTO.CreatedAt)
			return nil
		},
	}
}
