package pipelinecommands

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/models/pipelinemodels"
	"harness_cli/internal/types"
)

// The flags of `forge new`; `forge resume` and `forge research` share pipelineAnswersFlag.
const (
	pipelineAnswersFlag     = "answers"
	pipelineUseDefaultsFlag = "use-defaults"
)

// NewNewCommand builds `forge new "<goal>" [--answers <file>] [--use-defaults]`. The wiring spec registers it.
func NewNewCommand(pipelineService types.PipelineService) *cobra.Command {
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
			_, err = pipelineService.RunPipeline(command.Context(), request, prompter, NewPipelineProgressPrinter(command.OutOrStdout()))
			return err
		},
	}

	newCommand.Flags().StringVar(&answersPath, pipelineAnswersFlag, "", "answer every question from a JSON or YAML answer file instead of the terminal")
	newCommand.Flags().BoolVar(&useDefaults, pipelineUseDefaultsFlag, false, "take the recommended answer for every interview question")
	return newCommand
}

// choosePipelinePrompter returns the answer-file prompter for --answers (its errors unchanged, also for a blank
// path), else the terminal prompter.
func choosePipelinePrompter(command *cobra.Command, answersPath string) (types.Prompter, error) {
	if !command.Flags().Changed(pipelineAnswersFlag) {
		return sharedcommands.NewTerminalPrompterWithContext(command.Context(), command.InOrStdin(), command.OutOrStdout()), nil
	}
	answerFilePrompter, err := prompteradapters.NewAnswerFilePrompter(answersPath)
	if err != nil {
		return nil, err
	}
	return answerFilePrompter, nil
}

// PipelineProgressPrinter prints each pipeline_step and pipeline_finished event as one line (spec S69 §4.7).
// It implements adapters.EventSink and ignores every other event type.
type PipelineProgressPrinter struct {
	output io.Writer
}

// NewPipelineProgressPrinter builds a printer that writes to output.
func NewPipelineProgressPrinter(output io.Writer) *PipelineProgressPrinter {
	return &PipelineProgressPrinter{output: output}
}

// Emit prints one progress line. Events of other types and data it cannot read print nothing.
func (printer *PipelineProgressPrinter) Emit(event types.Event) error {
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
	totalText := "total " + pipelineTotalCostText(data)
	costs := "phase " + pipelinePhaseCostText(data) + " · " + totalText
	switch pipelinemodels.PipelineStepStatus(data.Status) {
	case pipelinemodels.PipelineStepStatusStarted:
		return stepPrefix + " · " + totalText
	case pipelinemodels.PipelineStepStatusPassed:
		return stepPrefix + " · " + costs
	case pipelinemodels.PipelineStepStatusPaused:
		return stepPrefix + " · " + costs + " · " + data.Hint
	case pipelinemodels.PipelineStepStatusStopped:
		return stepPrefix + " · " + costs + " · " + data.ErrorCode
	}
	return ""
}

// pipelineTotalCostText writes the project's cost so far.
func pipelineTotalCostText(data pipelinemodels.PipelineStepData) string {
	return sharedmappers.CostWithCodexText(sharedmappers.CostParts{KnownUSD: data.TotalCostUSD, UnknownTokens: data.TotalUnknownCostTokens,
		HasUnknown: data.HasUnknownCost, IsEstimate: data.CostIsEstimate}, data.TotalCodexCalls, data.TotalCodexTokens)
}

// pipelinePhaseCostText writes the cost of one phase. It is an estimate whenever the total is one.
func pipelinePhaseCostText(data pipelinemodels.PipelineStepData) string {
	return sharedmappers.CostWithCodexText(sharedmappers.CostParts{KnownUSD: data.PhaseCostUSD, UnknownTokens: data.PhaseUnknownCostTokens,
		HasUnknown: data.PhaseHasUnknownCost, IsEstimate: data.CostIsEstimate && data.PhaseCostUSD > 0}, data.PhaseCodexCalls, data.PhaseCodexTokens)
}

// formatPipelineFinishedLine builds the last line of a run: done with the next command, or stopped after a phase.
func formatPipelineFinishedLine(data pipelinemodels.PipelineStepData) string {
	totalText := "total " + pipelineTotalCostText(data)
	switch pipelinemodels.PipelineStatus(data.Status) {
	case pipelinemodels.PipelineStatusFinished:
		return fmt.Sprintf("Done: workflow verified and simulated · %s · next: %s", totalText, data.Hint)
	case pipelinemodels.PipelineStatusStoppedAfter:
		return fmt.Sprintf("Stopped after %s · %s", data.Phase, totalText)
	case pipelinemodels.PipelineStatusPaused, pipelinemodels.PipelineStatusStopped:
		return ""
	}
	return ""
}
