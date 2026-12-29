package agentcommands

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/agent"
	"harness_cli/internal/types"
)

// printTurnResult is what one `forge -p` turn did, for its exit code and for --json. Only the goroutine of the turn
// changes it.
type printTurnResult struct {
	answer           strings.Builder // the agent's text after its last tool call
	usage            types.SessionUsage
	reportPath       string
	openQuestions    []openQuestion // the questions that got no answer, in the order they were asked
	unfinishedStages []unfinishedStage
}

// openQuestion is a question that needs a person: nobody answered it.
type openQuestion struct {
	id      string
	text    string
	reason  error
	isOffer bool // Forge can go on without an answer
}

// unfinishedStage is a stage whose last tool call in this turn failed or ended blocked.
type unfinishedStage struct {
	name     string
	toolName string
	reason   string
	exitCode int
}

// noteToolResult remembers a failed stage until a later call of the same stage works, and the newest saved report.
func (result *printTurnResult) noteToolResult(call types.ToolCall, toolResult types.ToolResult) {
	if reportPath := agent.ReportPathOf(call, toolResult); reportPath != "" {
		result.reportPath = reportPath
	}
	stageName := agent.StageOfTool(call.Name)
	if stageName == "" {
		return
	}
	if !toolResult.IsError && toolResult.ExitCode == sharederrors.ExitCodeSuccess {
		result.noteStageWorked(stageName)
		return
	}
	stage := unfinishedStage{name: stageName, toolName: call.Name, reason: reasonOfUnfinishedStage(toolResult), exitCode: toolResult.ExitCode}
	position := result.positionOfStage(stageName)
	if position < 0 {
		result.unfinishedStages = append(result.unfinishedStages, stage)
		return
	}
	// An error without an exit code is a call Forge did not run, for example the third one with the same failure. The
	// failure before it says more.
	if toolResult.ExitCode != sharederrors.ExitCodeSuccess {
		result.unfinishedStages[position] = stage
	}
}

// noteStageWorked forgets an earlier failure of the stage. It also forgets the offers nobody answered, because the work
// did not need them. While another stage is unfinished they stay: that stage can have failed for want of the answer.
func (result *printTurnResult) noteStageWorked(stageName string) {
	result.unfinishedStages = slices.DeleteFunc(result.unfinishedStages, func(stage unfinishedStage) bool { return stage.name == stageName })
	if len(result.unfinishedStages) == 0 {
		result.openQuestions = slices.DeleteFunc(result.openQuestions, func(open openQuestion) bool { return open.isOffer })
	}
}

// positionOfStage finds the stage in the list of unfinished stages, or returns -1.
func (result *printTurnResult) positionOfStage(stageName string) int {
	for position, stage := range result.unfinishedStages {
		if stage.name == stageName {
			return position
		}
	}
	return -1
}

// noteOpenQuestion remembers a question that got no answer, once.
func (result *printTurnResult) noteOpenQuestion(question sharedmodels.Question, reason error) {
	for _, open := range result.openQuestions {
		if open.id == question.ID && open.text == question.Text {
			return
		}
	}
	result.openQuestions = append(result.openQuestions, openQuestion{
		id: question.ID, text: question.Text, reason: reason, isOffer: agent.IsOffer(question),
	})
}

// noteAnswer forgets that the same question was open before.
func (result *printTurnResult) noteAnswer(question sharedmodels.Question) {
	result.openQuestions = slices.DeleteFunc(result.openQuestions, func(open openQuestion) bool {
		return open.id == question.ID && open.text == question.Text
	})
}

// firstOpenQuestion returns the text of the first question that got no answer, or "".
func (result *printTurnResult) firstOpenQuestion() string {
	if len(result.openQuestions) == 0 {
		return ""
	}
	return result.openQuestions[0].text
}

// reasonOfUnfinishedStage is the error of a failed tool. A stage that ended blocked is a normal result for the model,
// so only its code can be named here.
func reasonOfUnfinishedStage(toolResult types.ToolResult) string {
	if toolResult.IsError {
		return agent.ToolFailureText(toolResult)
	}
	return "it ended blocked and needs a person (" + toolResult.ErrorCode + ")"
}

// problem returns why a turn that ended without an error is still not a success, or nil. A missing answer comes first,
// because it is usually the cause of the rest; then the stage that failed first.
func (result *printTurnResult) problem() error {
	if len(result.openQuestions) > 0 {
		return agenterrors.NewErrQuestionNotAnswered(result.openQuestions[0].text, result.openQuestions[0].reason)
	}
	if len(result.unfinishedStages) == 0 {
		return nil
	}
	stage := result.unfinishedStages[0]
	return agenterrors.NewErrStageNotFinished(stage.name, stage.toolName, stage.reason, stage.exitCode)
}

// printPrompter passes the questions on and remembers those that got no answer, because the stages and the agent turn
// that into text for the model.
type printPrompter struct {
	inner  types.Prompter
	result *printTurnResult
}

// AsksPerson says what the inner prompter says.
func (prompter printPrompter) AsksPerson() bool { return prompteradapters.AsksPerson(prompter.inner) }

// AnswerFilePath says what the inner prompter says.
func (prompter printPrompter) AnswerFilePath() string {
	return prompteradapters.AnswerFilePath(prompter.inner)
}

// AnswerForSlot says what the inner prompter says.
func (prompter printPrompter) AnswerForSlot(slotID string) ([]string, bool) {
	return prompteradapters.AnswerForSlot(prompter.inner, slotID)
}

// Ask passes the question on.
func (prompter printPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	answer, err := prompter.inner.Ask(question)
	isDefaultWithoutPerson := err == nil && answer.UsedDefault && !prompter.AsksPerson()
	switch {
	case leavesQuestionOpen(err):
		prompter.result.noteOpenQuestion(question, err)
	case isDefaultWithoutPerson && agent.NeedsYesOfPerson(question):
		prompter.result.noteOpenQuestion(question, agenterrors.NewErrYesMissing(question.ID, prompter.AnswerFilePath()))
	case err == nil:
		prompter.result.noteAnswer(question)
	}
	return answer, err
}

// printUnusedAnswers names the entries of the answer file that had no effect, so an answer never gets lost in silence.
func printUnusedAnswers(errorOutput io.Writer, prompter types.Prompter) {
	answerFile, isAnswerFile := prompter.(*prompteradapters.AnswerFilePrompter)
	if !isAnswerFile {
		return
	}
	unusedKeys := answerFile.UnusedAnswerKeys()
	if len(unusedKeys) == 0 {
		return
	}
	writeText(errorOutput, fmt.Sprintf("Warning: these entries of the answer file %q had no effect, because Forge did not ask for them: %s\n",
		answerFile.AnswerFilePath(), strings.Join(unusedKeys, ", ")))
}

// leavesQuestionOpen reports whether the error means that nobody gave a usable answer. A cancelled run and a broken
// question of the model are no missing answer.
func leavesQuestionOpen(err error) bool {
	var inputClosedError *sharederrors.ErrPromptInputClosed
	var answerMissingError *sharederrors.ErrAnswerMissing
	var invalidAnswerError *sharederrors.ErrInvalidAnswer
	var tooManyInvalidError *sharederrors.ErrTooManyInvalidAnswers
	return errors.As(err, &inputClosedError) || errors.As(err, &answerMissingError) ||
		errors.As(err, &invalidAnswerError) || errors.As(err, &tooManyInvalidError)
}

// printSessionJSON prints the one JSON object of `forge -p --json`. turnError is the error the process ends with.
func printSessionJSON(command *cobra.Command, phaseService types.PhaseService, result *printTurnResult, turnError error) error {
	state, err := stateForJSON(phaseService)
	if err != nil {
		fmt.Fprintf(command.ErrOrStderr(), "The phases of the project could not be read: %v\n", err)
	}
	return sharedcommands.PrintIndentedJSON(command.OutOrStdout(), sharedmappers.ToPrintSessionDTO(sharedmappers.PrintSessionParts{
		ExitCode:   sharederrors.ExitCodeFor(turnError),
		Answer:     strings.TrimSpace(result.answer.String()),
		Question:   result.firstOpenQuestion(),
		ReportPath: result.reportPath,
		Usage:      result.usage,
		State:      state,
	}))
}

// stateForJSON returns the saved state of the project, or nil when the folder has no project.
func stateForJSON(phaseService types.PhaseService) (*sharedmodels.ProjectState, error) {
	if phaseService == nil {
		return nil, nil
	}
	state, err := phaseService.CurrentState()
	var notFoundError *sharederrors.ErrProjectNotFound
	if errors.As(err, &notFoundError) {
		return nil, nil
	}
	return state, err
}
