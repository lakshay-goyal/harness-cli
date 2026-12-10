package pipelinecommands

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/models/pipelinemodels"
	"harness_cli/internal/services/pipeline"
	"harness_cli/internal/services/shared"
)

// The flags of `forge new`; `forge resume` and `forge research` share pipelineAnswersFlag.
const (
	pipelineAnswersFlag     = "answers"
	pipelineUseDefaultsFlag = "use-defaults"
)

// NewNewCommand builds `forge new "<goal>" [--answers <file>] [--use-defaults]`. The wiring spec registers it.
func NewNewCommand(pipelineService pipeline.PipelineService) *cobra.Command {
	var answersPath string
	var useDefaults bool

	newCommand := &cobra.Command{
		Use:   `new "<goal>"`,
		Short: "Run the whole pipeline for a goal, from intake to simulation, pausing at each gate",
		Args:  cobra.ExactArgs(1),
		RunE: func(command *cobra.Command, arguments []string) error {
			// 1. Ask from the answer file when one is given, else in the terminal.
			prompter, err := choosePipelinePrompter(command, answersPath)
			if err != nil {
				return err
			}

			// 2. Run every phase from intake. RunPipeline (not RunNew) carries the answer file and --use-defaults
			// to the interview; only the error matters here, the progress lines are printed as the run goes.
			request := pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeNew, Goal: arguments[0], AnswersPath: answersPath, UseDefaults: useDefaults}
			_, err = pipelineService.RunPipeline(command.Context(), request, prompter, newPipelineProgressPrinter(command.OutOrStdout()))
			return err
		},
	}

	newCommand.Flags().StringVar(&answersPath, pipelineAnswersFlag, "", "answer every question from a JSON or YAML answer file instead of the terminal")
	newCommand.Flags().BoolVar(&useDefaults, pipelineUseDefaultsFlag, false, "take the recommended answer for every interview question")
	return newCommand
}

// choosePipelinePrompter returns the answer-file prompter for --answers (its errors unchanged, also for a blank
// path), else the terminal prompter.
func choosePipelinePrompter(command *cobra.Command, answersPath string) (shared.Prompter, error) {
	if !command.Flags().Changed(pipelineAnswersFlag) {
		return sharedcommands.NewTerminalPrompter(command.InOrStdin(), command.OutOrStdout()), nil
	}
	answerFilePrompter, err := prompteradapters.NewAnswerFilePrompter(answersPath)
	if err != nil {
		return nil, err
	}
	return answerFilePrompter, nil
}

// pipelineProgressPrinter prints each pipeline_step and pipeline_finished event as one line (spec S69 §4.7).
// It implements adapters.EventSink and ignores every other event type.
type pipelineProgressPrinter struct {
	output io.Writer
}

// newPipelineProgressPrinter builds a printer that writes to output.
func newPipelineProgressPrinter(output io.Writer) *pipelineProgressPrinter {
	return &pipelineProgressPrinter{output: output}
}

// Emit prints one progress line. Events of other types and data it cannot read print nothing.
func (printer *pipelineProgressPrinter) Emit(event eventadapters.Event) error {
	if event.Type != pipelinemodels.PipelineEventTypeStep && event.Type != pipelinemodels.PipelineEventTypeFinished {
		return nil
	}
	var data pipelinemodels.PipelineStepData
	if err := json.Unmarshal(event.Data, &data); err != nil {
		return nil //nolint:nilerr // data the printer cannot read prints nothing: progress lines are best-effort
	}
	line := formatPipelineProgressLine(event.Type, data)
	if line == "" {
		return nil
	}
	_, err := fmt.Fprintln(printer.output, sharedcommands.StatusPrintableText(line))
	return err
}

// formatPipelineProgressLine builds the line of one event, or "" for a status it does not know.
func formatPipelineProgressLine(eventType string, data pipelinemodels.PipelineStepData) string {
	if eventType == pipelinemodels.PipelineEventTypeFinished {
		return formatPipelineFinishedLine(data)
	}
	stepPrefix := fmt.Sprintf("[%d/%d] %s %s", data.Step, data.StepCount, data.Phase, data.Status)
	costs := fmt.Sprintf("phase $%.2f · total $%.2f", data.PhaseCostUSD, data.TotalCostUSD)
	switch pipelinemodels.PipelineStepStatus(data.Status) {
	case pipelinemodels.PipelineStepStatusStarted:
		return fmt.Sprintf("%s · total $%.2f", stepPrefix, data.TotalCostUSD)
	case pipelinemodels.PipelineStepStatusPassed:
		return stepPrefix + " · " + costs
	case pipelinemodels.PipelineStepStatusPaused:
		return stepPrefix + " · " + costs + " · " + data.Hint
	case pipelinemodels.PipelineStepStatusStopped:
		return stepPrefix + " · " + costs + " · " + data.ErrorCode
	}
	return ""
}

// formatPipelineFinishedLine builds the last line of a run: done with the next command, or stopped after a phase.
func formatPipelineFinishedLine(data pipelinemodels.PipelineStepData) string {
	switch pipelinemodels.PipelineStatus(data.Status) {
	case pipelinemodels.PipelineStatusFinished:
		return fmt.Sprintf("Done: workflow verified and simulated · total $%.2f · next: %s", data.TotalCostUSD, data.Hint)
	case pipelinemodels.PipelineStatusStoppedAfter:
		return fmt.Sprintf("Stopped after %s · total $%.2f", data.Phase, data.TotalCostUSD)
	case pipelinemodels.PipelineStatusPaused, pipelinemodels.PipelineStatusStopped:
		return ""
	}
	return ""
}
