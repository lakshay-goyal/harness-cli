package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/agentmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Limits of the end-of-session reflection.
const (
	// MaxReflectionOperations is how many memory changes one reflection may make.
	MaxReflectionOperations = 8
	// reflectionTranscriptPercent is how much of the context window the conversation sent to the reflection may fill.
	reflectionTranscriptPercent = 50
	// ReflectionTranscriptCutNotice starts a transcript whose oldest part was left out.
	ReflectionTranscriptCutNotice = "(the oldest part of the conversation was left out)\n\n"
	// reflectionTask and reflectionRequest are what the task card of a reflection call says.
	reflectionTask    = "form: reflect on the session and propose only memory changes"
	reflectionRequest = "Review the memory and the conversation below this card."
	// reflectionActionRemember and reflectionActionForget are the actions of a memory operation.
	reflectionActionRemember = "remember"
	reflectionActionForget   = "forget"
	// The question ids and answers of the approval step.
	ReflectionApprovalQuestionID = "reflection_changes"
	reflectionChangeQuestionID   = "reflection_change"
	ApproveAllChanges            = "all"
	ApproveSomeChanges           = "choose"
	ApproveNoChanges             = "none"
	// maxLabelPartLength is how long each word of a refusal line may be.
	maxLabelPartLength = 20
)

// errNoJSONObject is the reason the reflection's answer cannot be read when it holds no JSON object.
var errNoJSONObject = errors.New("the answer holds no JSON object")

// reflectionAnswer is the JSON the reflection prompt asks for. Each operation is read on its own, so one badly
// shaped operation is refused alone instead of losing every other one.
type reflectionAnswer struct {
	SessionSummary   string            `json:"session_summary"`
	MemoryOperations []json.RawMessage `json:"memory_operations"`
}

// reflectionOperation is one memory change the reflection asks for.
type reflectionOperation struct {
	Action      string `json:"action"`
	Scope       string `json:"scope"`
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ReflectOnSession reads the session and the current memory in one model call, without tools, and proposes memory
// changes. Each change is checked first, so the person is only asked about changes memory would accept; then the
// person approves them through the prompter (unless SaveReflectionWithoutAsking), and only approved changes are
// saved. The session summary is saved as an episode.
func (service *AgentServiceImpl) ReflectOnSession(ctx context.Context, session *types.Session, prompter types.Prompter) (types.ReflectionOutcome, error) {
	// 1. Only reflect when the person said something since the last reflection.
	if session.TurnCount <= session.ReflectedTurnCount {
		return types.ReflectionOutcome{Skipped: true}, nil
	}
	prompter = service.configuredPrompter(prompter)
	service.reportIdleTime()
	defer service.startIdleTime()
	defer service.saveChat(session) // the reflection changes the usage, and a chat that goes on must not reflect twice
	// 2. Ask the model what to remember and forget.
	answer, err := service.requestReflection(ctx, session)
	if err != nil {
		return types.ReflectionOutcome{}, err
	}
	// 3. Read at most maxReflectionOperations changes, and set aside the ones memory would refuse.
	outcome := types.ReflectionOutcome{Summary: strings.TrimSpace(answer.SessionSummary)}
	operations := readReflectionOperations(answer.MemoryOperations, &outcome)
	proposed := service.checkReflectionOperations(operations, &outcome)
	// 4. Ask the person which changes to save.
	approved, err := service.approveReflectionOperations(ctx, proposed, prompter)
	if err != nil {
		return types.ReflectionOutcome{}, err
	}
	outcome.Declined = len(proposed) - len(approved)
	// 5. Save the approved changes.
	for _, operation := range approved {
		service.applyReflectionOperation(session, operation, &outcome)
	}
	// 6. Save the summary as an episode and remember that this session was reflected on.
	if outcome.Summary != "" {
		service.dependencies.Memory.RecordEpisode(agentmodels.Episode{SessionID: session.ID, Kind: agentmodels.EpisodeKindSessionEnd, Outcome: outcome.Summary})
	}
	session.ReflectedTurnCount = session.TurnCount
	service.dependencies.Logger.Info("reflected on the session", "saved", outcome.Saved, "updated", outcome.Updated,
		"forgotten", outcome.Forgotten, "declined", outcome.Declined, "refused", len(outcome.Refused))
	return outcome, nil
}

// requestReflection sends the memory and the conversation to the model and reads its JSON answer.
func (service *AgentServiceImpl) requestReflection(ctx context.Context, session *types.Session) (reflectionAnswer, error) {
	reflectionInput := service.ReflectionInput(session)
	if card := service.taskCardFor(reflectionTask, reflectionRequest); card != "" {
		reflectionInput = shared.PrependTaskCard(card, reflectionInput)
	}
	request := types.ChatRequest{
		Model: session.Model,
		Messages: []types.ChatMessage{
			{Role: openrouteradapters.ChatRoleSystem, Content: assets.AgentReflectionPrompt},
			{Role: openrouteradapters.ChatRoleUser, Content: reflectionInput},
		},
	}
	response, err := service.callHelperModel(ctx, session, request, types.ModelRoleChatReflection)
	if err != nil {
		if ctx.Err() != nil {
			return reflectionAnswer{}, agenterrors.NewErrAgentTurnCancelled()
		}
		service.dependencies.Logger.Error("the reflection call failed", "model", session.Model, "error", err)
		return reflectionAnswer{}, agenterrors.NewErrReflectionFailed(err)
	}
	answer, err := decodeReflectionAnswer(response.Message.Content)
	if err != nil {
		service.dependencies.Logger.Error("the reflection answer could not be read", "error", err)
		return reflectionAnswer{}, agenterrors.NewErrReflectionUnreadable(err)
	}
	return answer, nil
}

// ReflectionInput is the user message of the reflection: the memory as it is now, then the conversation, whose
// oldest part is left out when it is longer than reflectionTranscriptPercent of the context window.
func (service *AgentServiceImpl) ReflectionInput(session *types.Session) string {
	memoryNow := RenderMemoryNotes(service.dependencies.Memory.MemoryOverview())
	conversation := session.Messages
	if len(conversation) > 0 && conversation[0].Role == openrouteradapters.ChatRoleSystem {
		conversation = conversation[1:]
	}
	transcript := renderTranscript(conversation)
	maxTranscriptLength := service.contextWindowFor(session.Model) * charactersPerToken * reflectionTranscriptPercent / 100
	if len(transcript) > maxTranscriptLength {
		// The cut can fall inside a line of a file, so the first line is indented again: it is never the person's.
		keptPart := strings.ToValidUTF8(transcript[len(transcript)-maxTranscriptLength:], "")
		transcript = ReflectionTranscriptCutNotice + transcriptIndent + "…" + keptPart
	}
	return "# Memory now\n" + memoryNow + "\n# The conversation\n\n" + transcript
}

// decodeReflectionAnswer reads the first JSON object in the answer, also when the model wrapped it in a code fence
// or wrote text before or after it.
func decodeReflectionAnswer(content string) (reflectionAnswer, error) {
	start := strings.Index(content, "{")
	if start < 0 {
		return reflectionAnswer{}, errNoJSONObject
	}
	var answer reflectionAnswer
	if err := json.NewDecoder(strings.NewReader(content[start:])).Decode(&answer); err != nil {
		return reflectionAnswer{}, err
	}
	return answer, nil
}

// readReflectionOperations reads each proposed change, at most maxReflectionOperations. A change that cannot be
// read, and every change over the limit, is listed in the outcome as refused.
func readReflectionOperations(rawOperations []json.RawMessage, outcome *types.ReflectionOutcome) []reflectionOperation {
	if len(rawOperations) > MaxReflectionOperations {
		outcome.Refused = append(outcome.Refused, fmt.Sprintf("%d more changes were left out: at most %d are proposed at once",
			len(rawOperations)-MaxReflectionOperations, MaxReflectionOperations))
		rawOperations = rawOperations[:MaxReflectionOperations]
	}
	operations := []reflectionOperation{}
	for index, rawOperation := range rawOperations {
		var operation reflectionOperation
		if err := json.Unmarshal(rawOperation, &operation); err != nil {
			outcome.Refused = append(outcome.Refused, fmt.Sprintf("change %d: it is not a readable memory change", index+1))
			continue
		}
		operations = append(operations, operation)
	}
	return operations
}

// checkReflectionOperations returns the changes memory would accept. A change it would refuse is listed in the
// outcome with its reason, and is never shown to the person, so a proposed secret never reaches the screen.
func (service *AgentServiceImpl) checkReflectionOperations(operations []reflectionOperation, outcome *types.ReflectionOutcome) []reflectionOperation {
	accepted := []reflectionOperation{}
	for _, operation := range operations {
		var err error
		switch operation.Action {
		case reflectionActionRemember:
			err = service.dependencies.Memory.CheckRemember(rememberRequestOf(operation))
		case reflectionActionForget:
			err = forgetRequestOf(operation).Validate()
		default:
			outcome.Refused = append(outcome.Refused, reflectionOperationLabel(operation)+": the action must be remember or forget")
			continue
		}
		if err != nil {
			outcome.Refused = append(outcome.Refused, reflectionOperationLabel(operation)+": "+err.Error())
			continue
		}
		accepted = append(accepted, operation)
	}
	return accepted
}

// approveReflectionOperations asks the person which proposed changes to save: one yes/no question for a single
// change; for several, "all", "none", or one yes/no question per change. Esc while a question is open cancels the
// whole reflection.
func (service *AgentServiceImpl) approveReflectionOperations(ctx context.Context, proposed []reflectionOperation, prompter types.Prompter) ([]reflectionOperation, error) {
	if len(proposed) == 0 || service.dependencies.SaveReflectionWithoutAsking {
		return proposed, nil
	}
	if len(proposed) == 1 {
		return service.approveEachOperation(ctx, proposed, prompter)
	}
	answer, err := prompter.Ask(reflectionApprovalQuestion(proposed))
	if err != nil {
		return nil, service.reflectionQuestionError(ctx, err)
	}
	switch firstAnswerValue(answer) {
	case ApproveAllChanges:
		return proposed, nil
	case ApproveSomeChanges:
		return service.approveEachOperation(ctx, proposed, prompter)
	default:
		return []reflectionOperation{}, nil
	}
}

// approveEachOperation asks one yes/no question per change and returns the changes the person said yes to.
func (service *AgentServiceImpl) approveEachOperation(ctx context.Context, proposed []reflectionOperation, prompter types.Prompter) ([]reflectionOperation, error) {
	approved := []reflectionOperation{}
	for _, operation := range proposed {
		question := sharedmodels.Question{
			ID:          reflectionChangeQuestionID,
			Text:        "Save this to memory? " + reflectionChangeText(operation),
			Kind:        sharedmodels.QuestionKindConfirm,
			Recommended: sharedmodels.ConfirmAnswerYes,
			Why:         "Forge reviewed this conversation and proposes this memory change. Later sessions start with what memory holds.",
		}
		answer, err := prompter.Ask(question)
		if err != nil {
			return nil, service.reflectionQuestionError(ctx, err)
		}
		if firstAnswerValue(answer) == sharedmodels.ConfirmAnswerYes {
			approved = append(approved, operation)
		}
	}
	return approved, nil
}

// reflectionApprovalQuestion lists every proposed change and asks whether to save all, some or none of them.
func reflectionApprovalQuestion(proposed []reflectionOperation) sharedmodels.Question {
	changes := []string{}
	for _, operation := range proposed {
		changes = append(changes, "• "+reflectionChangeText(operation))
	}
	return sharedmodels.Question{
		ID:   ReflectionApprovalQuestionID,
		Text: "Forge proposes these memory changes. Save them?",
		Kind: sharedmodels.QuestionKindSingleChoice,
		Options: []sharedmodels.QuestionOption{
			{Value: ApproveAllChanges, Label: "Save all of them"},
			{Value: ApproveSomeChanges, Label: "Choose one by one"},
			{Value: ApproveNoChanges, Label: "Save none"},
		},
		Recommended: ApproveAllChanges,
		Why:         strings.Join(changes, "\n"),
	}
}

// reflectionQuestionError turns a failed approval question into the error the reflection returns: a cancelled
// reflection when the person pressed Esc, else the prompter's own typed error.
func (service *AgentServiceImpl) reflectionQuestionError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return agenterrors.NewErrAgentTurnCancelled()
	}
	service.dependencies.Logger.Warn("the reflection could not ask for approval", "error", err)
	return err
}

// applyReflectionOperation saves one approved change, tells the running conversation about it (after /memory reflect
// it goes on) and counts it in the outcome; a change that still fails (the file is full, the entry is gone) is listed
// with its reason and never stops the others.
func (service *AgentServiceImpl) applyReflectionOperation(session *types.Session, operation reflectionOperation, outcome *types.ReflectionOutcome) {
	if operation.Action == reflectionActionForget {
		if err := service.dependencies.Memory.Forget(forgetRequestOf(operation)); err != nil {
			outcome.Refused = append(outcome.Refused, reflectionOperationLabel(operation)+": "+err.Error())
			return
		}
		AddMemoryChangeNote(session, fmt.Sprintf("The memory review deleted the %s %s %q. Do not follow it any more.",
			operation.Scope, operation.Kind, operation.Name))
		outcome.Forgotten++
		return
	}
	replaced, err := service.dependencies.Memory.Remember(rememberRequestOf(operation))
	if err != nil {
		outcome.Refused = append(outcome.Refused, reflectionOperationLabel(operation)+": "+err.Error())
		return
	}
	AddMemoryChangeNote(session, fmt.Sprintf("The memory review saved the %s %s %q: %s.",
		operation.Scope, operation.Kind, operation.Name, operation.Description))
	if replaced {
		outcome.Updated++
		return
	}
	outcome.Saved++
}

// rememberRequestOf and forgetRequestOf turn a proposed change into the request MemoryService takes.
func rememberRequestOf(operation reflectionOperation) requests.RememberMemoryRequest {
	return requests.RememberMemoryRequest{Scope: operation.Scope, Kind: operation.Kind, Name: operation.Name, Description: operation.Description}
}

func forgetRequestOf(operation reflectionOperation) requests.ForgetMemoryRequest {
	return requests.ForgetMemoryRequest{Scope: operation.Scope, Kind: operation.Kind, Name: operation.Name}
}

// reflectionOperationLabel names a refused change by its action, scope and kind, each cut short. It never holds the
// proposed name or description: a refused change may be refused because it holds a secret.
func reflectionOperationLabel(operation reflectionOperation) string {
	return cutText(operation.Action, maxLabelPartLength, "…") + " " + cutText(operation.Scope, maxLabelPartLength, "…") + " " +
		cutText(operation.Kind, maxLabelPartLength, "…")
}

// reflectionChangeText describes a change for the approval question, for example
// "save global fact prefers-typescript: wants every workflow in TypeScript".
func reflectionChangeText(operation reflectionOperation) string {
	if operation.Action == reflectionActionForget {
		return "forget " + operation.Scope + " " + operation.Kind + " " + operation.Name
	}
	return "save " + operation.Scope + " " + operation.Kind + " " + operation.Name + ": " + operation.Description
}

// firstAnswerValue is the answer's first value, or "" when it has none.
func firstAnswerValue(answer sharedmodels.Answer) string {
	if len(answer.Values) == 0 {
		return ""
	}
	return answer.Values[0]
}
