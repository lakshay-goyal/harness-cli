package coreadapters

import (
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// Identifier rules. A run id stays at most 100 characters, so "sidecar-failed-<run id>" stays a valid session id.
const (
	runIdentifierPattern     = "^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$"
	sessionIdentifierPattern = "^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"
)

// The compiled identifier rules. They are never changed after the program starts.
var (
	runIdentifierExpression     = regexp.MustCompile(runIdentifierPattern)
	sessionIdentifierExpression = regexp.MustCompile(sessionIdentifierPattern)
)

// Field names and reasons used in the ErrInvalidInput errors of this file.
const (
	runIDField               = "run_id"
	profileNameField         = "profile_name"
	promptField              = "prompt"
	modelField               = "model"
	workingDirectoryField    = "working_directory"
	sinkField                = "sink"
	sessionIDField           = "session_id"
	isRequiredReason         = "is required"
	runIdentifierReason      = "must start with a letter or digit and use only letters, digits, '.', '_' or '-' (at most 100 characters)"
	sessionIdentifierReason  = "must start with a letter or digit and use only letters, digits, '.', '_' or '-' (at most 128 characters)"
	knownProfilesReason      = "must be one of architect, builder, interviewer, judge, researcher, spec_reviewer, verifier"
	absolutePathReason       = "must be an absolute path"
	forgeOnlyEventReason     = "only Forge sends this type"
	unknownEventTypeReason   = "the sidecar may send only assistant_text, tool_call, tool_result and error events"
	eventDataNotObjectReason = "data must be a JSON object"
	eventRunIDMismatchReason = "event run_id does not match"
)

// hostEventTypes are the only event types Forge forwards from a host (R10).
var hostEventTypes = []string{eventadapters.EventTypeAssistantText, eventadapters.EventTypeToolCall, eventadapters.EventTypeToolResult, eventadapters.EventTypeError}

// forgeOnlyEventTypes are the framing events only Forge itself emits (D05).
var forgeOnlyEventTypes = []string{eventadapters.EventTypeRunStarted, eventadapters.EventTypeUsage, eventadapters.EventTypeRunFinished}

// requiredCapabilities are the methods a host must offer, in the order they are checked (R03, D16).
var requiredCapabilities = []string{methodAgentRun, methodAgentAbort}

// guardRunRequest checks every field of a run request, in order, and names the first bad one (R04).
func guardRunRequest(request types.AgentRunRequest, sink types.EventSink) error {
	if !runIdentifierExpression.MatchString(request.RunID) {
		return sharederrors.NewErrInvalidInput(runIDField, runIdentifierReason)
	}
	if phaseForProfile(request.ProfileName) == "" {
		return sharederrors.NewErrInvalidInput(profileNameField, knownProfilesReason)
	}
	if strings.TrimSpace(request.Prompt) == "" {
		return sharederrors.NewErrInvalidInput(promptField, isRequiredReason)
	}
	if strings.TrimSpace(request.Model) == "" {
		return sharederrors.NewErrInvalidInput(modelField, isRequiredReason)
	}
	if !filepath.IsAbs(request.WorkingDirectory) {
		return sharederrors.NewErrInvalidInput(workingDirectoryField, absolutePathReason)
	}
	if sink == nil {
		return sharederrors.NewErrInvalidInput(sinkField, isRequiredReason)
	}
	return nil
}

// phaseForProfile returns the phase an agent of this profile runs in, or "" for an unknown profile (§4.4).
// No profile maps to deploy, so an agent run can never get a live external write (D03).
func phaseForProfile(profileName string) string {
	switch profileName {
	case sharedmodels.ProfileInterviewer:
		return string(sharedmodels.PhaseIntake)
	case sharedmodels.ProfileResearcher:
		return string(sharedmodels.PhaseResearch)
	case sharedmodels.ProfileArchitect, sharedmodels.ProfileSpecReviewer:
		return string(sharedmodels.PhaseDesign)
	case sharedmodels.ProfileBuilder:
		return string(sharedmodels.PhaseBuild)
	case sharedmodels.ProfileVerifier, sharedmodels.ProfileJudge:
		return string(sharedmodels.PhaseVerify)
	}
	return ""
}

// guardRunIsNotActive refuses a run id that is already running on this adapter (R06). The caller holds stateMutex.
func guardRunIsNotActive(activeRuns map[string]*activeRun, runID string) error {
	if _, found := activeRuns[runID]; found {
		return sharederrors.NewErrInvalidInput(runIDField, fmt.Sprintf("run %q is already running", runID))
	}
	return nil
}

// guardRequiredCapabilities names the first required method the host did not announce (R03).
func guardRequiredCapabilities(language string, capabilities []string) error {
	for _, requiredCapability := range requiredCapabilities {
		if !slices.Contains(capabilities, requiredCapability) {
			return sharederrors.NewErrCapabilityNotSupported(language, requiredCapability)
		}
	}
	return nil
}

// guardSessionIdentifier checks the session id given to Fork (R21).
func guardSessionIdentifier(sessionID string) error {
	if !sessionIdentifierExpression.MatchString(sessionID) {
		return sharederrors.NewErrInvalidInput(sessionIDField, sessionIdentifierReason)
	}
	return nil
}

// guardForkedSessionIdentifier checks the id agent.fork returned: valid, and not the id it was given (R21, D14).
func guardForkedSessionIdentifier(language string, sourceSessionID string, forkedSessionID string) error {
	if !sessionIdentifierExpression.MatchString(forkedSessionID) {
		return sharederrors.NewErrSidecarProtocolViolation(language, fmt.Sprintf("agent.fork returned session_id %q, which is not a valid session id", forkedSessionID))
	}
	if forkedSessionID == sourceSessionID {
		return sharederrors.NewErrSidecarProtocolViolation(language, fmt.Sprintf("agent.fork returned the same session_id %q it was given", forkedSessionID))
	}
	return nil
}

// agentRunResultProblem says what is wrong with an agent.run result, or "" when it is valid (R09).
// Every problem names the field, because it ends up in an ErrSidecarProtocolViolation.
func agentRunResultProblem(wireResult agentRunWireResult, request types.AgentRunRequest) string {
	if problem := partialResultProblem(wireResult); problem != "" {
		return problem
	}
	if !slices.Contains(StopReasons, wireResult.StopReason) {
		return fmt.Sprintf("agent.run returned stop_reason %q", wireResult.StopReason)
	}
	needsStructuredOutput := wireResult.StopReason == StopReasonCompleted && len(request.OutputSchemaJSON) > 0
	if needsStructuredOutput && isMissingJSON(wireResult.StructuredOutputJSON) {
		return "agent.run returned stop_reason \"completed\" without the structured_output_json the request asked for"
	}
	return ""
}

// partialResultProblem checks the session id and usage of a result or of a partial result in error.data (R09, R18).
func partialResultProblem(wireResult agentRunWireResult) string {
	if !sessionIdentifierExpression.MatchString(wireResult.SessionID) {
		return fmt.Sprintf("agent.run returned session_id %q, which is not a valid session id", wireResult.SessionID)
	}
	if !isValidUsage(wireResult.Usage) {
		return "agent.run returned usage with a negative or non-finite value"
	}
	return ""
}

// isValidUsage reports whether every token count is zero or more, every session model has a name, and every cost is a
// finite number, zero or more.
func isValidUsage(usage types.Usage) bool {
	if usage.InputTokens < 0 || usage.OutputTokens < 0 || usage.CacheReadTokens < 0 || usage.CacheWriteTokens < 0 || usage.OverBudgetTokens < 0 {
		return false
	}
	for _, sessionModel := range usage.SessionModels {
		if !isValidSessionModel(sessionModel) {
			return false
		}
	}
	return isValidCost(usage.CostUSD) && isValidReportedCost(usage.ReportedCost)
}

// isValidCost reports whether the cost is a finite number, zero or more.
func isValidCost(costUSD float64) bool {
	return costUSD >= 0 && !math.IsInf(costUSD, 0) && !math.IsNaN(costUSD)
}

// isValidReportedCost reports whether there is no reported cost, or one that names its model and has no negative or
// non-finite number.
func isValidReportedCost(reportedCost *types.ReportedCost) bool {
	if reportedCost == nil {
		return true
	}
	return strings.TrimSpace(reportedCost.Model) != "" && isValidCost(reportedCost.CostUSD) &&
		reportedCost.InputTokens >= 0 && reportedCost.OutputTokens >= 0 &&
		reportedCost.CacheReadTokens >= 0 && reportedCost.CacheWriteTokens >= 0
}

// isValidSessionModel reports whether the entry names its model and has no negative token count.
func isValidSessionModel(sessionModel types.SessionModelUsage) bool {
	return strings.TrimSpace(sessionModel.Model) != "" &&
		sessionModel.InputTokens >= 0 && sessionModel.OutputTokens >= 0 && sessionModel.ThinkingTokens >= 0 &&
		sessionModel.CacheReadTokens >= 0 && sessionModel.CacheWriteTokens >= 0
}

// hostEventProblem says why a host event for this run must not be forwarded, or "" when it may be (R12).
// Missing or null data is fine: it is forwarded as {}.
func hostEventProblem(runID string, wireEvent agentWireEvent) string {
	if slices.Contains(forgeOnlyEventTypes, wireEvent.Type) {
		return forgeOnlyEventReason
	}
	if !slices.Contains(hostEventTypes, wireEvent.Type) {
		return unknownEventTypeReason
	}
	if !isMissingJSON(wireEvent.Data) && !eventadapters.IsJSONObject(wireEvent.Data) {
		return eventDataNotObjectReason
	}
	if wireEvent.RunID != runID {
		return eventRunIDMismatchReason
	}
	return ""
}

// gateRequestProblem says why a gate request does not fit its run, or "" when it does (R14, D04).
// The host is untrusted: Forge's own phase and profile for the run must match what the host claims.
func gateRequestProblem(run *activeRun, gateParams gateRequestParams) string {
	if strings.TrimSpace(gateParams.ToolName) == "" {
		return "the gate request has no tool_name"
	}
	if isMissingJSON(gateParams.InputJSON) {
		return "the gate request has no input_json"
	}
	if gateParams.Phase != run.phase {
		return fmt.Sprintf("the gate request claims phase %q but the run is in phase %q", gateParams.Phase, run.phase)
	}
	if gateParams.ProfileName != run.profileName {
		return fmt.Sprintf("the gate request claims profile %q but the run uses profile %q", gateParams.ProfileName, run.profileName)
	}
	return ""
}
