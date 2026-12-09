package services

import (
	"fmt"
	"strings"
	"unicode"

	"harness_cli/internal/models"
)

// FindUntestableCriteria lists each success criterion that cannot be tested yet, in intent order.
func (engine *slotEngine) FindUntestableCriteria(intent *models.IntentContract) []models.UntestableCriterion {
	found := []models.UntestableCriterion{}
	if intent == nil {
		return found
	}
	for index, criterion := range intent.SuccessCriteria {
		problem, isUntestable := engine.checkCriterion(criterion)
		if !isUntestable {
			continue
		}
		problem.ID = criterion.ID
		if isBlank(criterion.ID) {
			problem.ID = fmt.Sprintf("success_criteria[%d]", index)
		}
		found = append(found, problem)
	}
	return found
}

// UntestableCriteria returns the ids of the criteria FindUntestableCriteria reports.
func (engine *slotEngine) UntestableCriteria(intent *models.IntentContract) []string {
	ids := []string{}
	for _, problem := range engine.FindUntestableCriteria(intent) {
		ids = append(ids, problem.ID)
	}
	return ids
}

// checkCriterion applies the first rule the criterion breaks. The id is filled in by the caller.
func (engine *slotEngine) checkCriterion(criterion models.SuccessCriterion) (models.UntestableCriterion, bool) {
	if isBlank(criterion.Text) {
		return untestableBecause(models.UntestableCodeEmptyText, "", "has no text"), true
	}
	if isBlank(criterion.Check) {
		return untestableBecause(models.UntestableCodeMissingCheck, "", "has no check; use deterministic, judge or simulated-clock"), true
	}
	if !isKnownCriterionCheck(criterion.Check) {
		reason := fmt.Sprintf("check %q is not one of deterministic, judge, simulated-clock", criterion.Check)
		return untestableBecause(models.UntestableCodeUnknownCheck, "", reason), true
	}
	if criterion.Check == models.CriterionCheckJudge {
		if isBlank(criterion.Rubric) {
			return untestableBecause(models.UntestableCodeJudgeWithoutRubric, "", "uses a judge but names no rubric"), true
		}
		return models.UntestableCriterion{}, false
	}
	term, foundTerm := engine.findVagueTerm(criterion.Text)
	if !foundTerm {
		return models.UntestableCriterion{}, false
	}
	reason := fmt.Sprintf("uses the vague term %q; give a measurable threshold or check it with a judge rubric", term)
	return untestableBecause(models.UntestableCodeVagueTerm, term, reason), true
}

// untestableBecause builds one finding (without the criterion id).
func untestableBecause(code string, term string, reason string) models.UntestableCriterion {
	return models.UntestableCriterion{Code: code, Term: term, Reason: reason}
}

// isKnownCriterionCheck says whether the check is one Forge knows.
func isKnownCriterionCheck(check string) bool {
	known := []string{models.CriterionCheckDeterministic, models.CriterionCheckJudge, models.CriterionCheckSimulatedClock}
	return isOneOf(check, known)
}

// findVagueTerm returns the first catalog term whose words appear next to each other in the text.
func (engine *slotEngine) findVagueTerm(text string) (string, bool) {
	textWords := splitCriterionWords(text)
	for _, termWords := range engine.vagueTerms {
		if containsWordRun(textWords, termWords) {
			return strings.Join(termWords, " "), true
		}
	}
	return "", false
}

// splitCriterionWords lowercases the text and splits it into runs of letters and digits.
func splitCriterionWords(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), isNotLetterOrDigit)
}

// isNotLetterOrDigit is true for every character that is not a letter or digit.
func isNotLetterOrDigit(character rune) bool {
	return !unicode.IsLetter(character) && !unicode.IsDigit(character)
}
