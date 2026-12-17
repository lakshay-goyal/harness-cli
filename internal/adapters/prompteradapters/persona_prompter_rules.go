package prompteradapters

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/models/sharedmodels"
)

// personaOverrideSuffix ends the id or slot of a question that asks to override a rejected gap (S37 R19).
const personaOverrideSuffix = "_override"

// The reasons CheckPersona gives (S59 §4.5). Placeholders are filled with fmt.Sprintf.
const (
	personaReasonMissing            = "persona is missing"
	personaReasonBadID              = "id must match [a-z0-9][a-z0-9-]*"
	personaReasonBlankField         = "%s is blank"
	personaReasonNoRequirements     = "a persona needs at least one hidden requirement"
	personaReasonBadRequirementID   = "hidden requirement %d id %q must be H1, H2 …"
	personaReasonRequirementTwice   = "hidden requirement id %q appears twice"
	personaReasonAnswerTooLong      = "%s.answer is longer than 65536 bytes"
	personaReasonNoSlotOrKeyword    = "%s needs a slot or a keyword"
	personaReasonBlankSlot          = "%s has a blank slot"
	personaReasonBlankKeyword       = "%s has a blank keyword"
	personaReasonBadConfirm         = "%s.confirm must be yes, no or blank"
	personaReasonUnknownRecallField = "%s.recall.fields has unknown field %q"
	personaReasonRecallIncomplete   = "%s.recall needs fields and contains_any"
	personaReasonUnknownGate        = "gates has unknown gate %q"
	personaReasonApproveOrReject    = "gates.%s must be approve or reject"
	personaReasonBadDesignPick      = "gates.design_pick must be a variant letter or recommended"
)

// The reasons a gate question cannot be answered (ErrPersonaGateUnanswered).
const (
	personaGateReasonNotListed   = "not listed in gates"
	personaGateReasonNotAnOption = "variant %q is not an option"
)

// personaIDPattern is the shape of a persona id.
var personaIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// hiddenRequirementIDPattern is the shape of a hidden requirement id: H1, H2 …
var hiddenRequirementIDPattern = regexp.MustCompile(`^H[1-9][0-9]*$`)

// personaDesignPickLetterPattern is one lower-case variant letter.
var personaDesignPickLetterPattern = regexp.MustCompile(`^[a-z]$`)

// CheckPersona returns ErrPersonaInvalid on the first broken §4.5 rule, or ErrPersonaGateOverride when the
// gates block lists an _override gate. A nil error means the persona can be used.
func CheckPersona(persona *sharedmodels.Persona) error {
	if persona == nil {
		return bencherrors.NewErrPersonaInvalid("", personaReasonMissing)
	}
	if reason := firstBrokenPersonaRule(persona); reason != "" {
		return bencherrors.NewErrPersonaInvalid(persona.ID, reason)
	}
	return checkPersonaGates(persona)
}

// NormalizePersonaText lower-cases the text, turns every rune that is not a letter or digit into a space,
// collapses runs of spaces into one and trims the ends.
func NormalizePersonaText(text string) string {
	var builder strings.Builder
	for _, character := range strings.ToLower(text) {
		if unicode.IsLetter(character) || unicode.IsDigit(character) {
			builder.WriteRune(character)
			continue
		}
		builder.WriteRune(' ')
	}
	return strings.Join(strings.Fields(builder.String()), " ")
}

// TouchedRequirements returns, in persona order, the hidden requirements the question touches: a slot equal to the
// question's slot (any letter case), or a keyword found as whole words in the question text and options.
func TouchedRequirements(persona *sharedmodels.Persona, question sharedmodels.Question) []sharedmodels.HiddenRequirement {
	paddedQuestionText := " " + personaNormalizedQuestionText(question) + " "
	touched := []sharedmodels.HiddenRequirement{}
	for _, requirement := range persona.HiddenRequirements {
		if personaRequirementHasSlot(requirement, question.Slot) || personaRequirementHasKeyword(requirement, paddedQuestionText) {
			touched = append(touched, requirement)
		}
	}
	return touched
}

// GateForQuestion returns the gate id whose question id is question.ID, and true; or "" and false.
func GateForQuestion(question sharedmodels.Question) (string, bool) {
	for gateID, gateQuestionID := range sharedmodels.PersonaGateQuestionIDs {
		if gateQuestionID == question.ID {
			return gateID, true
		}
	}
	if gateID, isAlias := sharedmodels.PersonaGateQuestionAliases[question.ID]; isAlias {
		return gateID, true
	}
	return "", false
}

// AnswerGate answers a gate question only from the persona's gates block. It returns the answer values and
// whether the persona approved. A confirm gate that is not listed is "no" (fail closed); a design pick that is
// not listed, or whose chosen variant is not an option, is ErrPersonaGateUnanswered.
func AnswerGate(persona *sharedmodels.Persona, gateID string, question sharedmodels.Question) ([]string, bool, error) {
	gateValue, isListed := persona.Gates[gateID]
	if gateID == sharedmodels.PersonaGateDesignPick {
		return answerPersonaDesignPickGate(persona, gateValue, isListed, question)
	}
	if isListed && gateValue == sharedmodels.PersonaGateApprove {
		return []string{sharedmodels.ConfirmAnswerYes}, true, nil
	}
	return []string{sharedmodels.ConfirmAnswerNo}, false, nil
}

// IsOverrideQuestion says whether the question is a confirm whose ID or Slot ends in _override (S37 R19).
func IsOverrideQuestion(question sharedmodels.Question) bool {
	if question.Kind != sharedmodels.QuestionKindConfirm {
		return false
	}
	return strings.HasSuffix(question.ID, personaOverrideSuffix) || strings.HasSuffix(question.Slot, personaOverrideSuffix)
}

// firstBrokenPersonaRule checks rules 2 to 9 and returns the reason of the first broken one, or "".
func firstBrokenPersonaRule(persona *sharedmodels.Persona) string {
	if !personaIDPattern.MatchString(persona.ID) {
		return personaReasonBadID
	}
	if strings.TrimSpace(persona.Name) == "" {
		return fmt.Sprintf(personaReasonBlankField, "name")
	}
	if strings.TrimSpace(persona.DefaultFreeTextAnswer) == "" {
		return fmt.Sprintf(personaReasonBlankField, "default_free_text_answer")
	}
	if len(persona.HiddenRequirements) == 0 {
		return personaReasonNoRequirements
	}
	seenIDs := map[string]bool{}
	for index, requirement := range persona.HiddenRequirements {
		if reason := brokenHiddenRequirementIDRule(index, requirement.ID, seenIDs); reason != "" {
			return reason
		}
		seenIDs[requirement.ID] = true
		if reason := brokenHiddenRequirementRule(requirement); reason != "" {
			return reason
		}
	}
	return ""
}

// brokenHiddenRequirementIDRule checks rule 5: the id is H1, H2 … and has not been seen before.
func brokenHiddenRequirementIDRule(index int, requirementID string, seenIDs map[string]bool) string {
	if !hiddenRequirementIDPattern.MatchString(requirementID) {
		return fmt.Sprintf(personaReasonBadRequirementID, index+1, requirementID)
	}
	if seenIDs[requirementID] {
		return fmt.Sprintf(personaReasonRequirementTwice, requirementID)
	}
	return ""
}

// brokenHiddenRequirementRule checks rules 6 to 9 for one hidden requirement.
func brokenHiddenRequirementRule(requirement sharedmodels.HiddenRequirement) string {
	if strings.TrimSpace(requirement.Text) == "" {
		return fmt.Sprintf(personaReasonBlankField, requirement.ID+".text")
	}
	if strings.TrimSpace(requirement.Answer) == "" {
		return fmt.Sprintf(personaReasonBlankField, requirement.ID+".answer")
	}
	if len(requirement.Answer) > MaxAnswerTextBytes {
		return fmt.Sprintf(personaReasonAnswerTooLong, requirement.ID)
	}
	if reason := brokenHiddenRequirementMatchRule(requirement); reason != "" {
		return reason
	}
	confirm := requirement.Confirm
	if confirm != "" && confirm != sharedmodels.ConfirmAnswerYes && confirm != sharedmodels.ConfirmAnswerNo {
		return fmt.Sprintf(personaReasonBadConfirm, requirement.ID)
	}
	return brokenPersonaRecallRule(requirement)
}

// brokenHiddenRequirementMatchRule checks rule 7: at least one slot or keyword, and none of them blank.
func brokenHiddenRequirementMatchRule(requirement sharedmodels.HiddenRequirement) string {
	if len(requirement.Slots) == 0 && len(requirement.Keywords) == 0 {
		return fmt.Sprintf(personaReasonNoSlotOrKeyword, requirement.ID)
	}
	for _, slot := range requirement.Slots {
		if strings.TrimSpace(slot) == "" {
			return fmt.Sprintf(personaReasonBlankSlot, requirement.ID)
		}
	}
	for _, keyword := range requirement.Keywords {
		if NormalizePersonaText(keyword) == "" {
			return fmt.Sprintf(personaReasonBlankKeyword, requirement.ID)
		}
	}
	return ""
}

// brokenPersonaRecallRule checks rule 9: recall lists known intent fields and non-blank phrases.
func brokenPersonaRecallRule(requirement sharedmodels.HiddenRequirement) string {
	recall := requirement.Recall
	if len(recall.Fields) == 0 || len(recall.ContainsAny) == 0 {
		return fmt.Sprintf(personaReasonRecallIncomplete, requirement.ID)
	}
	for _, phrase := range recall.ContainsAny {
		if strings.TrimSpace(phrase) == "" {
			return fmt.Sprintf(personaReasonRecallIncomplete, requirement.ID)
		}
	}
	for _, field := range recall.Fields {
		if !isPersonaRecallField(field) {
			return fmt.Sprintf(personaReasonUnknownRecallField, requirement.ID, field)
		}
	}
	return ""
}

// isPersonaRecallField says whether the field is one of models.PersonaRecallFields.
func isPersonaRecallField(field string) bool {
	for _, knownField := range sharedmodels.PersonaRecallFields {
		if field == knownField {
			return true
		}
	}
	return false
}

// checkPersonaGates checks rule 10. Any _override key is refused first, before every other gates rule;
// then the keys are checked in byte order.
func checkPersonaGates(persona *sharedmodels.Persona) error {
	gateIDs := []string{}
	for gateID := range persona.Gates {
		gateIDs = append(gateIDs, gateID)
	}
	sort.Strings(gateIDs)
	for _, gateID := range gateIDs {
		if strings.HasSuffix(gateID, personaOverrideSuffix) {
			return bencherrors.NewErrPersonaGateOverride(persona.ID, gateID)
		}
	}
	for _, gateID := range gateIDs {
		if reason := brokenPersonaGateRule(gateID, persona.Gates[gateID]); reason != "" {
			return bencherrors.NewErrPersonaInvalid(persona.ID, reason)
		}
	}
	return nil
}

// brokenPersonaGateRule checks that one gate is known and that its value fits the gate.
func brokenPersonaGateRule(gateID string, gateValue string) string {
	if _, isKnown := sharedmodels.PersonaGateQuestionIDs[gateID]; !isKnown {
		return fmt.Sprintf(personaReasonUnknownGate, gateID)
	}
	if gateID == sharedmodels.PersonaGateDesignPick {
		if gateValue == sharedmodels.PersonaGatePickRecommended || personaDesignPickLetterPattern.MatchString(gateValue) {
			return ""
		}
		return personaReasonBadDesignPick
	}
	if gateValue != sharedmodels.PersonaGateApprove && gateValue != sharedmodels.PersonaGateReject {
		return fmt.Sprintf(personaReasonApproveOrReject, gateID)
	}
	return ""
}

// personaNormalizedQuestionText is the question text and every option value and label, normalised. Why is not read.
func personaNormalizedQuestionText(question sharedmodels.Question) string {
	parts := []string{question.Text}
	for _, option := range question.Options {
		parts = append(parts, option.Value, option.Label)
	}
	return NormalizePersonaText(strings.Join(parts, " "))
}

// personaRequirementHasSlot says whether one of the requirement's slots equals the question slot in any letter case.
func personaRequirementHasSlot(requirement sharedmodels.HiddenRequirement, questionSlot string) bool {
	trimmedSlot := strings.TrimSpace(questionSlot)
	if trimmedSlot == "" {
		return false
	}
	for _, slot := range requirement.Slots {
		if strings.EqualFold(strings.TrimSpace(slot), trimmedSlot) {
			return true
		}
	}
	return false
}

// personaRequirementHasKeyword says whether one of the requirement's keywords appears as whole words in the padded text.
func personaRequirementHasKeyword(requirement sharedmodels.HiddenRequirement, paddedQuestionText string) bool {
	for _, keyword := range requirement.Keywords {
		normalizedKeyword := NormalizePersonaText(keyword)
		if normalizedKeyword != "" && strings.Contains(paddedQuestionText, " "+normalizedKeyword+" ") {
			return true
		}
	}
	return false
}

// answerPersonaDesignPickGate picks the listed variant letter, or the question's recommendation, when it is an option.
func answerPersonaDesignPickGate(persona *sharedmodels.Persona, gateValue string, isListed bool, question sharedmodels.Question) ([]string, bool, error) {
	if !isListed {
		return nil, false, bencherrors.NewErrPersonaGateUnanswered(persona.ID, sharedmodels.PersonaGateDesignPick, personaGateReasonNotListed)
	}
	if question.ID == sharedmodels.PersonaGateDesignSingleQuestionID {
		return answerPersonaSingleDesignGate(persona, gateValue, question)
	}
	chosenVariant := gateValue
	if gateValue == sharedmodels.PersonaGatePickRecommended {
		chosenVariant = question.Recommended
	}
	for _, option := range question.Options {
		if option.Value == chosenVariant {
			return []string{option.Value}, true, nil
		}
	}
	reason := fmt.Sprintf(personaGateReasonNotAnOption, chosenVariant)
	return nil, false, bencherrors.NewErrPersonaGateUnanswered(persona.ID, sharedmodels.PersonaGateDesignPick, reason)
}

// answerPersonaSingleDesignGate answers the one-variant question: recommended or letter a means accept;
// any other letter is not an option.
func answerPersonaSingleDesignGate(persona *sharedmodels.Persona, gateValue string, question sharedmodels.Question) ([]string, bool, error) {
	chosenAction := gateValue
	if gateValue == sharedmodels.PersonaGatePickRecommended {
		chosenAction = question.Recommended
	}
	if chosenAction == "a" {
		chosenAction = "accept"
	}
	for _, option := range question.Options {
		if option.Value == chosenAction {
			return []string{option.Value}, true, nil
		}
	}
	reason := fmt.Sprintf(personaGateReasonNotAnOption, chosenAction)
	return nil, false, bencherrors.NewErrPersonaGateUnanswered(persona.ID, sharedmodels.PersonaGateDesignPick, reason)
}
