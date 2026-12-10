package pipelinecommands

import (
	"github.com/spf13/cobra"

	"harness_cli/internal/services/pipeline"
)

// NewResumeCommand builds `forge resume [--answers <file>]`. The wiring spec registers it.
func NewResumeCommand(pipelineService pipeline.PipelineService) *cobra.Command {
	var answersPath string

	resumeCommand := &cobra.Command{
		Use:   "resume",
		Short: "Continue the pipeline from the first phase that has not passed",
		Args:  cobra.NoArgs,
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Ask from the answer file when one is given, else in the terminal.
			prompter, err := choosePipelinePrompter(command, answersPath)
			if err != nil {
				return err
			}

			// 2. Continue the pipeline, printing one line per step.
			return pipelineService.Resume(command.Context(), prompter, newPipelineProgressPrinter(command.OutOrStdout()))
		},
	}

	resumeCommand.Flags().StringVar(&answersPath, pipelineAnswersFlag, "", "answer every question from a JSON or YAML answer file instead of the terminal")
	return resumeCommand
}
