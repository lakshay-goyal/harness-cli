package verify

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
)

// These are the pure checks of an agent trajectory. They read a trajectory and return failures.
// They log nothing, read no files and call no judge, so the service and the tests share them.

// Assertion names used by the trajectory checks.
const (
	trajectoryAssertionToolAllowlist = "tool_allowlist"
	trajectoryAssertionStepCap       = "step_cap"
	trajectoryAssertionStepBudget    = "step_budget"
	trajectoryAssertionRepeatedCall  = "repeated_call"
	trajectoryAssertionOutcome       = "outcome"
)

// The stop reasons (S07) the checks care about.
const (
	trajectoryStopReasonCompleted = "completed"
	trajectoryStopReasonMaxTurns  = "max_turns"
	trajectoryStopReasonBudget    = "budget"
	trajectoryStopReasonError     = "error"
	trajectoryStopReasonAborted   = "aborted"
)

// Texts the checks write or the subgoal list uses.
const (
	trajectoryRecoverFromErrorText = "retry or work around a failed tool call"
	trajectoryClaimedCompletion    = " (the agent reported completion)"
	trajectoryNoOutcomeCheckText   = "no final state check"
	trajectoryEventFallbackReason  = "the run recorded an error event"
)

// Subgoal is one thing the agent is meant to achieve. The judge maps each step to one of them.
type Subgoal struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// TrajectoryFromEvents turns one run's S07 events into a trajectory.
func TrajectoryFromEvents(runID string, caseID string, events []eventadapters.Event) (AgentTrajectory, error) {
	trajectory := AgentTrajectory{RunID: runID, CaseID: caseID}

	for eventPosition, event := range events {
		if event.RunID != runID {
			continue
		}
		// The position in the error message is 1-based, like a line number.
		err := addEventToTrajectory(&trajectory, event, eventPosition+1)
		if err != nil {
			return AgentTrajectory{}, err
		}
	}
	return trajectory, nil
}

// addEventToTrajectory adds one event of the run to the trajectory. Event types the trajectory does not use are ignored.
func addEventToTrajectory(trajectory *AgentTrajectory, event eventadapters.Event, position int) error {
	switch event.Type {
	case eventadapters.EventTypeToolCall:
		return addToolCallToTrajectory(trajectory, event, position)
	case eventadapters.EventTypeToolResult:
		return addToolResultToTrajectory(trajectory, event, position)
	case eventadapters.EventTypeAssistantText:
		return addAssistantTextToTrajectory(trajectory, event, position)
	case eventadapters.EventTypeRunFinished:
		return addRunFinishedToTrajectory(trajectory, event, position)
	case eventadapters.EventTypeError:
		return addErrorToTrajectory(trajectory, event, position)
	default:
		return nil
	}
}

// addToolCallToTrajectory adds a tool_call event as a step.
func addToolCallToTrajectory(trajectory *AgentTrajectory, event eventadapters.Event, position int) error {
	var data eventadapters.ToolCallData
	if err := decodeTrajectoryEventData(trajectory.RunID, position, event, &data); err != nil {
		return err
	}
	step := TrajectoryStep{Kind: TrajectoryStepToolCall, ToolUseID: data.ToolUseID, ToolName: data.ToolName, Input: data.Input}
	appendTrajectoryStep(trajectory, step)
	return nil
}

// addToolResultToTrajectory adds a tool_result event as a step.
func addToolResultToTrajectory(trajectory *AgentTrajectory, event eventadapters.Event, position int) error {
	var data eventadapters.ToolResultData
	if err := decodeTrajectoryEventData(trajectory.RunID, position, event, &data); err != nil {
		return err
	}
	step := TrajectoryStep{Kind: TrajectoryStepToolResult, ToolUseID: data.ToolUseID, IsError: data.IsError, Text: data.Text}
	appendTrajectoryStep(trajectory, step)
	return nil
}

// addAssistantTextToTrajectory adds an assistant_text event as a step and keeps its text as the final text.
func addAssistantTextToTrajectory(trajectory *AgentTrajectory, event eventadapters.Event, position int) error {
	var data eventadapters.AssistantTextData
	if err := decodeTrajectoryEventData(trajectory.RunID, position, event, &data); err != nil {
		return err
	}
	appendTrajectoryStep(trajectory, TrajectoryStep{Kind: TrajectoryStepAssistantText, Text: data.Text})
	trajectory.FinalText = data.Text
	return nil
}

// addRunFinishedToTrajectory keeps the stop reason of a run_finished event.
func addRunFinishedToTrajectory(trajectory *AgentTrajectory, event eventadapters.Event, position int) error {
	var data eventadapters.RunFinishedData
	if err := decodeTrajectoryEventData(trajectory.RunID, position, event, &data); err != nil {
		return err
	}
	trajectory.StopReason = data.StopReason
	return nil
}

// addErrorToTrajectory keeps the message of the first error event as the infrastructure reason.
func addErrorToTrajectory(trajectory *AgentTrajectory, event eventadapters.Event, position int) error {
	var data eventadapters.ErrorData
	if err := decodeTrajectoryEventData(trajectory.RunID, position, event, &data); err != nil {
		return err
	}
	setFirstInfraReason(trajectory, data.Message)
	return nil
}

// appendTrajectoryStep numbers the step from 1 and adds it.
func appendTrajectoryStep(trajectory *AgentTrajectory, step TrajectoryStep) {
	step.Index = len(trajectory.Steps) + 1
	trajectory.Steps = append(trajectory.Steps, step)
}

// setFirstInfraReason keeps the message of the first error event. Later errors never replace it.
func setFirstInfraReason(trajectory *AgentTrajectory, message string) {
	if trajectory.InfraReason != "" {
		return
	}
	if strings.TrimSpace(message) == "" {
		message = trajectoryEventFallbackReason
	}
	trajectory.InfraReason = message
}

// decodeTrajectoryEventData decodes the data of one event into its payload struct.
// Empty data and the JSON value null are malformed, because a real event always has a payload object.
func decodeTrajectoryEventData(runID string, position int, event eventadapters.Event, payload any) error {
	trimmedData := bytes.TrimSpace(event.Data)
	if len(trimmedData) == 0 || string(trimmedData) == shared.ApprovalNullPayload {
		return verifyerrors.NewErrTrajectoryMalformed(runID, position, fmt.Sprintf("%s event has no data", event.Type))
	}
	if err := json.Unmarshal(trimmedData, payload); err != nil {
		return verifyerrors.NewErrTrajectoryMalformed(runID, position, fmt.Sprintf("%s event data is not valid: %v", event.Type, err))
	}
	return nil
}

// CheckToolAllowlist returns one "tool_allowlist" failure per call outside the allowlist.
func CheckToolAllowlist(trajectory AgentTrajectory, allowedTools []string) []sharedmodels.CheckFailure {
	failures := []sharedmodels.CheckFailure{}
	for _, step := range trajectory.Steps {
		if step.Kind != TrajectoryStepToolCall {
			continue
		}
		if trajectoryToolIsAllowed(step.ToolName, allowedTools) {
			continue
		}
		message := fmt.Sprintf("run %s step %d: tool %q is not in the allowlist", trajectory.RunID, step.Index, step.ToolName)
		failures = append(failures, sharedmodels.CheckFailure{Assertion: trajectoryAssertionToolAllowlist, Message: message})
	}
	return failures
}

// trajectoryToolIsAllowed compares the tool name exactly (case-sensitive) with every allowed name.
func trajectoryToolIsAllowed(toolName string, allowedTools []string) bool {
	for _, allowedTool := range allowedTools {
		if toolName == allowedTool {
			return true
		}
	}
	return false
}

// countTrajectoryToolCalls returns how many tool_call steps the trajectory has.
func countTrajectoryToolCalls(trajectory AgentTrajectory) int {
	callCount := 0
	for _, step := range trajectory.Steps {
		if step.Kind == TrajectoryStepToolCall {
			callCount++
		}
	}
	return callCount
}

// CheckStepCap returns a "step_cap" or "step_budget" failure (R08). A stepCap of 0 means no call-count cap.
func CheckStepCap(trajectory AgentTrajectory, stepCap int) []sharedmodels.CheckFailure {
	failures := []sharedmodels.CheckFailure{}
	callCount := countTrajectoryToolCalls(trajectory)

	if stepCap > 0 && callCount > stepCap {
		message := fmt.Sprintf("run %s: %d tool calls exceed step_cap %d", trajectory.RunID, callCount, stepCap)
		failures = append(failures, sharedmodels.CheckFailure{Assertion: trajectoryAssertionStepCap, Message: message})
	} else if trajectory.StopReason == trajectoryStopReasonMaxTurns {
		message := fmt.Sprintf("run %s: stopped at max_turns after %d tool calls", trajectory.RunID, callCount)
		failures = append(failures, sharedmodels.CheckFailure{Assertion: trajectoryAssertionStepCap, Message: message})
	}

	if trajectory.StopReason == trajectoryStopReasonBudget {
		message := fmt.Sprintf("run %s: stopped because the budget ran out", trajectory.RunID)
		failures = append(failures, sharedmodels.CheckFailure{Assertion: trajectoryAssertionStepBudget, Message: message})
	}
	return failures
}

// CheckRepeatedToolCalls returns one "repeated_call" failure per tool+input key that reaches a third counted call.
// A call that repeats the previous identical call, when that call's result was an error, is a retry and is not counted.
func CheckRepeatedToolCalls(trajectory AgentTrajectory) []sharedmodels.CheckFailure {
	failures := []sharedmodels.CheckFailure{}
	resultWasError := trajectoryResultErrors(trajectory)
	countedCalls := map[string]int{}
	previousCallFailed := map[string]bool{}

	for _, step := range trajectory.Steps {
		if step.Kind != TrajectoryStepToolCall {
			continue
		}
		callKey := step.ToolName + "\x00" + CanonicalToolInput(step.Input)
		isRetry := previousCallFailed[callKey]
		previousCallFailed[callKey] = resultWasError[step.ToolUseID]
		if isRetry {
			continue
		}

		countedCalls[callKey]++
		if countedCalls[callKey] != MaxIdenticalToolCalls+1 {
			continue
		}
		message := fmt.Sprintf("run %s: %q called %d times with the same input", trajectory.RunID, step.ToolName, countedCalls[callKey])
		failures = append(failures, sharedmodels.CheckFailure{Assertion: trajectoryAssertionRepeatedCall, Message: message})
	}
	return failures
}

// trajectoryResultErrors maps each tool_use_id to whether its first result was an error.
func trajectoryResultErrors(trajectory AgentTrajectory) map[string]bool {
	resultWasError := map[string]bool{}
	seenResults := map[string]bool{}
	for _, step := range trajectory.Steps {
		// A result with no tool_use_id cannot be matched to a call, so it is skipped (D??).
		if step.Kind != TrajectoryStepToolResult || step.ToolUseID == "" || seenResults[step.ToolUseID] {
			continue
		}
		seenResults[step.ToolUseID] = true
		resultWasError[step.ToolUseID] = step.IsError
	}
	return resultWasError
}

// CanonicalToolInput returns the input JSON with sorted keys and no spaces; input that is not JSON is used as raw text.
func CanonicalToolInput(input json.RawMessage) string {
	if !json.Valid(input) {
		return string(input)
	}

	decoder := json.NewDecoder(bytes.NewReader(input))
	decoder.UseNumber() // keeps big numbers exactly as written
	var decodedValue any
	if err := decoder.Decode(&decodedValue); err != nil {
		return string(input)
	}

	// json.Marshal writes object keys in sorted order and adds no spaces.
	canonicalBytes, err := json.Marshal(decodedValue)
	if err != nil {
		return string(input)
	}
	return string(canonicalBytes)
}

// CheckOutcome returns the outcome status (pass, fail, unknown) and its failures (R10).
// Only the state checks decide it. The agent's own final text never does.
func CheckOutcome(trajectory AgentTrajectory) (sharedmodels.CheckStatus, []sharedmodels.CheckFailure) {
	if !trajectory.Outcome.Checked || len(trajectory.Outcome.Checks) == 0 {
		message := fmt.Sprintf("run %s: %s", trajectory.RunID, trajectoryNoOutcomeCheckText)
		return sharedmodels.CheckStatusUnknown, []sharedmodels.CheckFailure{{Assertion: trajectoryAssertionOutcome, Message: message}}
	}

	failures := []sharedmodels.CheckFailure{}
	for _, check := range trajectory.Outcome.Checks {
		if check.Passed {
			continue
		}
		failures = append(failures, buildOutcomeFailure(trajectory, check))
	}
	if len(failures) > 0 {
		return sharedmodels.CheckStatusFail, failures
	}
	return sharedmodels.CheckStatusPass, failures
}

// buildOutcomeFailure writes the failure of one state check, naming the agent's claim when it said it was done.
func buildOutcomeFailure(trajectory AgentTrajectory, check OutcomeCheck) sharedmodels.CheckFailure {
	checkMessage := check.Message
	if strings.TrimSpace(checkMessage) == "" {
		checkMessage = fmt.Sprintf("check %q failed", check.Assertion)
	}
	message := fmt.Sprintf("run %s: %s", trajectory.RunID, checkMessage)
	if trajectory.StopReason == trajectoryStopReasonCompleted {
		message += trajectoryClaimedCompletion
	}
	return sharedmodels.CheckFailure{Assertion: trajectoryAssertionOutcome, Message: message}
}

// SubgoalsFor builds the fixed subgoal list (R11): covered criteria, required output fields, then recovery.
func SubgoalsFor(node designmodels.SpecNode, spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) []Subgoal {
	subgoals := []Subgoal{}

	for _, criterionText := range coveredCriterionTexts(node, intent) {
		subgoals = append(subgoals, Subgoal{ID: nextSubgoalID(subgoals), Text: criterionText})
	}
	for _, fieldName := range requiredOutputFields(node, spec) {
		subgoals = append(subgoals, Subgoal{ID: nextSubgoalID(subgoals), Text: "produce the " + fieldName + " field"})
	}
	return append(subgoals, Subgoal{ID: RecoverFromErrorSubgoal, Text: trajectoryRecoverFromErrorText})
}

// nextSubgoalID returns SG1, SG2 ... for the next subgoal. The list holds only SG subgoals while it is built.
func nextSubgoalID(subgoals []Subgoal) string {
	return fmt.Sprintf("SG%d", len(subgoals)+1)
}

// coveredCriterionTexts returns the text of each success criterion the node covers, once each, in covers order.
func coveredCriterionTexts(node designmodels.SpecNode, intent *intakemodels.IntentContract) []string {
	texts := []string{}
	if intent == nil {
		return texts
	}
	seenCriteria := map[string]bool{}
	for _, coveredID := range node.Covers {
		if seenCriteria[coveredID] {
			continue
		}
		seenCriteria[coveredID] = true
		for _, criterion := range intent.SuccessCriteria {
			if criterion.ID == coveredID {
				texts = append(texts, criterion.Text)
			}
		}
	}
	return texts
}

// requiredOutputFields returns the required fields of the node's out schema, once each, in schema order.
func requiredOutputFields(node designmodels.SpecNode, spec *designmodels.WorkflowSpec) []string {
	fieldNames := []string{}
	if spec == nil || node.Out.Schema == "" {
		return fieldNames
	}
	outputSchema, schemaExists := spec.Schemas[node.Out.Schema]
	if !schemaExists {
		return fieldNames
	}
	seenFields := map[string]bool{}
	for _, fieldName := range outputSchema.Required {
		if strings.TrimSpace(fieldName) == "" || seenFields[fieldName] {
			continue
		}
		seenFields[fieldName] = true
		fieldNames = append(fieldNames, fieldName)
	}
	return fieldNames
}

// SegmentToolCallIndexes splits the tool-call step indexes into segments of SegmentToolCalls.
func SegmentToolCallIndexes(trajectory AgentTrajectory) [][]int {
	segments := [][]int{}
	currentSegment := []int{}
	for _, step := range trajectory.Steps {
		if step.Kind != TrajectoryStepToolCall {
			continue
		}
		currentSegment = append(currentSegment, step.Index)
		if len(currentSegment) == SegmentToolCalls {
			segments = append(segments, currentSegment)
			currentSegment = []int{}
		}
	}
	if len(currentSegment) > 0 {
		segments = append(segments, currentSegment)
	}
	return segments
}
