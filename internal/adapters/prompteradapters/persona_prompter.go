package prompteradapters

import (
	"encoding/json"
	"sort"
	"strings"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// PersonaProfileName is the profile name on the prompter's events.
const PersonaProfileName = "persona"

// personaAnswerTextSeparator joins the answer values in the text of an answer event.
const personaAnswerTextSeparator = ", "

// personaTypedSlotNeutralAnswer gives the neutral answer of an intake slot whose free text intake checks for a
// type: prose would be rejected there, so the persona gives a small valid value instead. The bool is false for
// every other slot. Keep this list in step with checkSlotValue in services/intake/intake_service_guards.go.
func personaTypedSlotNeutralAnswer(slot string) (string, bool) {
	switch slot {
	case "budget":
		return "$20 per month", true
	case "owner_timezone":
		return "UTC", true
	case "canary_runs":
		return "1", true
	}
	return "", false
}

// PersonaPrompter answers typed questions as a simulated user (satisfies services.Prompter).
// What it reveals follows fixed rules, so the same persona and questions always give the same answers.
type PersonaPrompter struct {
	persona    *sharedmodels.Persona
	eventSink  types.EventSink // nil = no events
	runID      string
	clock      func() time.Time
	transcript []types.PersonaExchange
}

// personaQuestionEventData is the data of the question event the persona prompter emits.
type personaQuestionEventData struct {
	QuestionID string `json:"question_id"`
	Text       string `json:"text"`
	Slot       string `json:"slot"`
	Kind       string `json:"kind"`
}

// personaAnswerEventData is the data of the answer event. Gate fields are only set for a gate question,
// so PersonaApproved is a pointer: absent for other questions, false or true for a gate.
type personaAnswerEventData struct {
	QuestionID             string   `json:"question_id"`
	Text                   string   `json:"text"`
	UsedDefault            bool     `json:"used_default"`
	RevealedRequirementIDs []string `json:"revealed_requirement_ids"`
	Gate                   string   `json:"gate,omitempty"`
	PersonaApproved        *bool    `json:"persona_approved,omitempty"`
}

// NewPersonaPrompter checks the persona and builds a prompter. eventSink may be nil; a nil clock means time.Now.
func NewPersonaPrompter(persona *sharedmodels.Persona, eventSink types.EventSink, runID string, clock func() time.Time) (*PersonaPrompter, error) {
	if err := CheckPersona(persona); err != nil {
		return nil, err
	}
	if clock == nil {
		clock = time.Now
	}
	return &PersonaPrompter{persona: persona, eventSink: eventSink, runID: runID, clock: clock, transcript: []types.PersonaExchange{}}, nil
}

// Ask answers one question as the persona and records the exchange.
func (prompter *PersonaPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	// 1. Check the question itself; its error comes back unchanged.
	if err := CheckQuestion(question); err != nil {
		return sharedmodels.Answer{}, err
	}
	// 2. Tell the event sink a question was asked.
	if err := prompter.emitQuestionEvent(question); err != nil {
		return sharedmodels.Answer{}, err
	}
	// 3. Decide the answer: an override is always no, a gate comes from the gates block,
	//    anything else from the hidden requirements the question touches.
	exchange, err := prompter.decideExchange(question)
	if err != nil {
		return sharedmodels.Answer{}, err
	}
	// 4. Tell the event sink the answer.
	if err := prompter.emitAnswerEvent(exchange); err != nil {
		return sharedmodels.Answer{}, err
	}
	// 5. Record the exchange only once everything worked.
	prompter.transcript = append(prompter.transcript, exchange)
	return sharedmodels.Answer{QuestionID: question.ID, Values: personaCopyStrings(exchange.Values), UsedDefault: exchange.UsedDefault}, nil
}

// Transcript returns a copy of every exchange so far, in the order asked.
func (prompter *PersonaPrompter) Transcript() []types.PersonaExchange {
	transcriptCopy := []types.PersonaExchange{}
	for _, exchange := range prompter.transcript {
		exchange.Values = personaCopyStrings(exchange.Values)
		exchange.RevealedRequirementIDs = personaCopyStrings(exchange.RevealedRequirementIDs)
		transcriptCopy = append(transcriptCopy, exchange)
	}
	return transcriptCopy
}

// RevealedRequirementIDs returns the unique hidden requirement ids revealed so far, in byte order, never nil.
func (prompter *PersonaPrompter) RevealedRequirementIDs() []string {
	revealedIDs := []string{}
	for _, exchange := range prompter.transcript {
		revealedIDs = append(revealedIDs, exchange.RevealedRequirementIDs...)
	}
	return personaUniqueSortedStrings(revealedIDs)
}

// ApprovedGates returns the unique gate ids the persona approved so far, in byte order, never nil.
func (prompter *PersonaPrompter) ApprovedGates() []string {
	approvedGates := []string{}
	for _, exchange := range prompter.transcript {
		if exchange.PersonaApproved {
			approvedGates = append(approvedGates, exchange.Gate)
		}
	}
	return personaUniqueSortedStrings(approvedGates)
}

// decideExchange picks the answer for an already-checked question and says what it revealed or approved.
func (prompter *PersonaPrompter) decideExchange(question sharedmodels.Question) (types.PersonaExchange, error) {
	exchange := types.PersonaExchange{QuestionID: question.ID, Slot: question.Slot, Kind: question.Kind, RevealedRequirementIDs: []string{}}
	if IsOverrideQuestion(question) {
		exchange.Values = []string{sharedmodels.ConfirmAnswerNo}
		return exchange, nil
	}
	if gateID, isGate := GateForQuestion(question); isGate {
		return prompter.decideGateExchange(exchange, gateID, question)
	}
	touched := personaRequirementsThatMayAnswer(question, TouchedRequirements(prompter.persona, question))
	values, revealedIDs, err := personaAnswerFromTouchedRequirements(question, touched)
	if err != nil {
		return exchange, err
	}
	if len(values) > 0 {
		exchange.Values = values
		exchange.RevealedRequirementIDs = revealedIDs
		return exchange, nil
	}
	exchange.Values, exchange.UsedDefault = prompter.answerWithoutRevealing(question)
	return exchange, nil
}

// decideGateExchange answers a gate question from the gates block only. An unlisted confirm gate is a default "no".
func (prompter *PersonaPrompter) decideGateExchange(exchange types.PersonaExchange, gateID string, question sharedmodels.Question) (types.PersonaExchange, error) {
	values, approved, err := AnswerGate(prompter.persona, gateID, question)
	if err != nil {
		return exchange, err
	}
	_, isListed := prompter.persona.Gates[gateID]
	exchange.Values = values
	exchange.UsedDefault = !isListed
	exchange.Gate = gateID
	exchange.PersonaApproved = approved
	return exchange, nil
}

// personaRequirementsThatMayAnswer keeps every touched requirement, except for a typed slot: there only a requirement
// that names the slot may answer, because a keyword hit would put prose where intake checks for a typed value.
func personaRequirementsThatMayAnswer(question sharedmodels.Question, touched []sharedmodels.HiddenRequirement) []sharedmodels.HiddenRequirement {
	if _, isTypedSlot := personaTypedSlotNeutralAnswer(question.Slot); !isTypedSlot {
		return touched
	}
	namingRequirements := []sharedmodels.HiddenRequirement{}
	for _, requirement := range touched {
		if personaRequirementHasSlot(requirement, question.Slot) {
			namingRequirements = append(namingRequirements, requirement)
		}
	}
	return namingRequirements
}

// personaAnswerFromTouchedRequirements answers by question kind from the touched requirements (S59 §4.6) and returns
// the ids that gave the answer. No values means no touched requirement can answer this question.
func personaAnswerFromTouchedRequirements(question sharedmodels.Question, touched []sharedmodels.HiddenRequirement) ([]string, []string, error) {
	texts, revealedIDs := []string{}, []string{}
	for _, requirement := range touched {
		requirementTexts := personaAnswerTextsOfRequirement(question, requirement)
		if len(requirementTexts) == 0 {
			continue
		}
		texts = append(texts, requirementTexts...)
		revealedIDs = append(revealedIDs, requirement.ID)
		if question.Kind == sharedmodels.QuestionKindSingleChoice || question.Kind == sharedmodels.QuestionKindConfirm {
			break // these kinds take their answer from the first requirement that has one
		}
	}
	if len(texts) == 0 && personaTypesFreeTextAnswer(question) {
		return personaTypedAnswerFromAllRequirements(question, touched)
	}
	if len(texts) == 0 {
		return nil, nil, nil
	}
	if question.Kind == sharedmodels.QuestionKindFreeText {
		texts = []string{strings.Join(texts, " ")}
	}
	values, err := ResolveAnswerTexts(question, texts)
	if err != nil {
		return nil, nil, err
	}
	return values, revealedIDs, nil
}

// personaTypesFreeTextAnswer says whether a question that no choice matched is answered like a free-text question:
// a single choice that takes a typed answer (AllowOther).
func personaTypesFreeTextAnswer(question sharedmodels.Question) bool {
	return question.Kind == sharedmodels.QuestionKindSingleChoice && question.AllowOther
}

// personaTypedAnswerFromAllRequirements types the persona's own words: every touched requirement's non-blank
// Answer joined with a space, revealing all of those requirements.
func personaTypedAnswerFromAllRequirements(question sharedmodels.Question, touched []sharedmodels.HiddenRequirement) ([]string, []string, error) {
	answers, revealedIDs := []string{}, []string{}
	for _, requirement := range touched {
		if strings.TrimSpace(requirement.Answer) == "" {
			continue
		}
		answers = append(answers, requirement.Answer)
		revealedIDs = append(revealedIDs, requirement.ID)
	}
	if len(answers) == 0 {
		return nil, nil, nil
	}
	values, err := ResolveAnswerTexts(question, []string{strings.Join(answers, " ")})
	if err != nil {
		return nil, nil, err
	}
	return values, revealedIDs, nil
}

// personaAnswerTextsOfRequirement returns what one touched requirement says to this kind of question, or nothing.
func personaAnswerTextsOfRequirement(question sharedmodels.Question, requirement sharedmodels.HiddenRequirement) []string {
	switch question.Kind {
	case sharedmodels.QuestionKindFreeText:
		return []string{requirement.Answer}
	case sharedmodels.QuestionKindConfirm:
		if requirement.Confirm == "" {
			return nil
		}
		return []string{requirement.Confirm}
	case sharedmodels.QuestionKindSingleChoice:
		return personaSingleChoiceTexts(question, requirement)
	case sharedmodels.QuestionKindMultiChoice:
		return personaFirstAcceptedChoices(question, requirement.Choices, len(requirement.Choices))
	}
	return nil
}

// personaSingleChoiceTexts returns the requirement's first choice that matches an option, or nothing. The typed
// answer of an AllowOther question with no matching choice is built in personaAnswerFromTouchedRequirements.
func personaSingleChoiceTexts(question sharedmodels.Question, requirement sharedmodels.HiddenRequirement) []string {
	return personaFirstAcceptedChoices(question, requirement.Choices, 1)
}

// personaFirstAcceptedChoices returns up to limit option values, in the requirement's choice order, that match an option.
func personaFirstAcceptedChoices(question sharedmodels.Question, choices []string, limit int) []string {
	acceptedValues := []string{}
	for _, choice := range choices {
		if len(acceptedValues) == limit {
			break
		}
		if optionValue, matches := MatchQuestionOption(question, choice); matches {
			acceptedValues = append(acceptedValues, optionValue)
		}
	}
	return acceptedValues
}

// answerWithoutRevealing is the R11 answer: the question's default, else its recommendation, else a neutral answer.
// The neutral answer of a typed slot is a valid value of that type (personaTypedSlotNeutralAnswer).
// The bool is true only when the question's own default was used.
func (prompter *PersonaPrompter) answerWithoutRevealing(question sharedmodels.Question) ([]string, bool) {
	if defaultAnswer, hasDefault := DefaultAnswer(question); hasDefault {
		return defaultAnswer.Values, true
	}
	if recommendedValues := RecommendedValues(question); len(recommendedValues) > 0 {
		return recommendedValues, false
	}
	if typedAnswer, isTypedSlot := personaTypedSlotNeutralAnswer(question.Slot); isTypedSlot && question.Kind == sharedmodels.QuestionKindFreeText {
		return []string{typedAnswer}, false
	}
	switch question.Kind {
	case sharedmodels.QuestionKindFreeText:
		return []string{strings.TrimSpace(prompter.persona.DefaultFreeTextAnswer)}, false
	case sharedmodels.QuestionKindSingleChoice, sharedmodels.QuestionKindMultiChoice:
		return []string{question.Options[0].Value}, false
	}
	return []string{sharedmodels.ConfirmAnswerNo}, false
}

// emitQuestionEvent sends the question event, when there is a sink.
func (prompter *PersonaPrompter) emitQuestionEvent(question sharedmodels.Question) error {
	data := personaQuestionEventData{QuestionID: question.ID, Text: question.Text, Slot: question.Slot, Kind: question.Kind}
	return prompter.emitEvent(eventadapters.EventTypeQuestion, data)
}

// emitAnswerEvent sends the answer event, when there is a sink. A gate answer adds gate and persona_approved.
func (prompter *PersonaPrompter) emitAnswerEvent(exchange types.PersonaExchange) error {
	data := personaAnswerEventData{
		QuestionID:             exchange.QuestionID,
		Text:                   strings.Join(exchange.Values, personaAnswerTextSeparator),
		UsedDefault:            exchange.UsedDefault,
		RevealedRequirementIDs: exchange.RevealedRequirementIDs,
	}
	if exchange.Gate != "" {
		personaApproved := exchange.PersonaApproved
		data.Gate = exchange.Gate
		data.PersonaApproved = &personaApproved
	}
	return prompter.emitEvent(eventadapters.EventTypeAnswer, data)
}

// emitEvent encodes the data and sends one event stamped with the clock and the run id. No sink, no event.
func (prompter *PersonaPrompter) emitEvent(eventType string, data any) error {
	if prompter.eventSink == nil {
		return nil
	}
	encodedData, err := json.Marshal(data)
	if err != nil {
		return err
	}
	event := types.Event{At: prompter.clock(), RunID: prompter.runID, Type: eventType, Data: encodedData, SchemaVersion: eventadapters.CurrentEventSchemaVersion}
	return prompter.eventSink.Emit(event)
}

// personaCopyStrings returns a new slice with the same values, never nil.
func personaCopyStrings(values []string) []string {
	copied := make([]string, len(values))
	copy(copied, values)
	return copied
}

// personaUniqueSortedStrings returns the values without repeats, in byte order, never nil.
func personaUniqueSortedStrings(values []string) []string {
	seen := map[string]bool{}
	unique := []string{}
	for _, value := range values {
		if !seen[value] {
			seen[value] = true
			unique = append(unique, value)
		}
	}
	sort.Strings(unique)
	return unique
}
