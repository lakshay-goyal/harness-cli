package pipelinecommands

import (
	"github.com/spf13/cobra"

	"harness_cli/internal/services/pipeline"
)

// NewResearchCommand builds `forge research [--answers <file>]`. The wiring spec registers it.
func NewResearchCommand(pipelineService pipeline.PipelineService) *cobra.Command {
	var answersPath string

	researchCommand := &cobra.Command{
		Use:   "research",
		Short: "Run the research phase again from scratch; later phases become stale",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Ask from the answer file when one is given, else in the terminal.
			prompter, err := choosePipelinePrompter(command, answersPath)
			if err != nil {
				return err
			}

			// 2. Re-run research, printing one line per step.
			return pipelineService.RunResearch(command.Context(), prompter, newPipelineProgressPrinter(command.OutOrStdout()))
		},
	}

	researchCommand.Flags().StringVar(&answersPath, pipelineAnswersFlag, "", "answer every question from a JSON or YAML answer file instead of the terminal")
	return researchCommand
}
