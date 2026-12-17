package intake

import (
	"strings"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// answersFileFrameworkNotUsed follows the framework line of an --answers file run.
const answersFileFrameworkNotUsed = ". A framework in the answers file is not used."

// applyConfigAnswers fills every open intake slot whose answer is already in .forge/config.json. It runs before
// saved answers and before any question, so the framework chosen at login and any other saved configuration are
// never asked again. A slot the user forgot or changed is skipped. An --answers file run takes only the framework
// from the config: the file decides everything else.
func (service *intakeService) applyConfigAnswers(intent *intakemodels.IntentContract, recipe *intakemodels.Recipe, request requests.IntakeRequest, progress *intakeProgress) error {
	if service.dependencies.Config == nil {
		return nil
	}
	if request.AnswersFlagGiven {
		return service.applyConfigFramework(intent, progress)
	}
	for pass := 0; pass <= len(KnownFrameworks())+maxIntakeQuestions; pass++ {
		appliedCount, err := service.applyConfigAnswersOnce(intent, recipe, progress)
		if err != nil {
			return err
		}
		if appliedCount == 0 {
			return nil
		}
	}
	return nil
}

// applyConfigFramework fills the framework slot of an --answers file run with the saved framework, and says so: a
// framework in the file is not used. With no saved framework the file's answer is the first choice.
func (service *intakeService) applyConfigFramework(intent *intakemodels.IntentContract, progress *intakeProgress) error {
	finding, err := service.findFramework()
	if err != nil || finding.Framework == "" {
		return err
	}
	upsertAssumption(intent, intakemodels.FrameworkSlot, finding.Framework, false)
	notice := shared.FrameworkLoginLine(finding.Framework) + answersFileFrameworkNotUsed
	service.logger.Warn(notice)
	return service.emitIntakeEvent(eventadapters.EventTypeAssistantText, types.AssistantTextData{Text: notice, Notice: true}, progress)
}

// applyConfigAnswersOnce writes every config answer that fits a slot still open, and returns how many it wrote.
func (service *intakeService) applyConfigAnswersOnce(intent *intakemodels.IntentContract, recipe *intakemodels.Recipe, progress *intakeProgress) (int, error) {
	openSlots := openSlotsByID(service.dependencies.SlotEngine.OpenSlots(intent, service.interviewRecipe(recipe, intent)))
	appliedCount := 0
	for slotID, slot := range openSlots {
		if progress.plainSlots[slotID] {
			continue
		}
		configAnswer, found, err := service.findConfigAnswer(slotID)
		if err != nil {
			return appliedCount, err
		}
		if !found || len(configAnswer.Values) == 0 {
			continue
		}
		values, ok := normalizeConfigSlotValues(slot, configAnswer.Values)
		if !ok {
			continue
		}
		replayQuestion := sharedmodels.Question{ID: slot.ID, Slot: slot.ID, Default: slot.Default}
		answer := sharedmodels.Answer{QuestionID: slot.ID, Values: values}
		if rejection := service.acceptAnswer(intent, slot, replayQuestion, answer); rejection != "" {
			service.logger.Info("a config answer no longer fits its slot; asking again", "slot", slot.ID)
			continue
		}
		if configAnswer.Assumed {
			upsertAssumption(intent, slot.ID, strings.Join(values, slotAnswerSeparator), true)
		}
		appliedCount++
	}
	return appliedCount, nil
}

// findFramework asks the finder for the framework: config.json, the signed contract, an old copy (D75).
func (service *intakeService) findFramework() (types.FrameworkFinding, error) {
	return NewFrameworkFinder(service.dependencies.Config, service.dependencies.IntentService, nil).FindFramework()
}

// findConfigAnswer finds the saved answer of one slot. The framework comes from the finder, but never from an old
// copy: an interview asks the person instead of signing a forgotten copy silently (an answers file run does use it).
func (service *intakeService) findConfigAnswer(slotID string) (sharedmodels.ConfigAnswer, bool, error) {
	if slotID != intakemodels.FrameworkSlot {
		return service.dependencies.Config.FindAnswerForSlot(slotID)
	}
	finding, err := service.findFramework()
	if err != nil || finding.Framework == "" || finding.Source == types.FrameworkSourceOldCopy {
		return sharedmodels.ConfigAnswer{}, false, err
	}
	return sharedmodels.ConfigAnswer{Slot: slotID, Values: []string{finding.Framework}}, true, nil
}

// normalizeConfigSlotValues matches option values without care for letter case, so a hand-edited "Python" fits
// the "python" option. A value that is not an option is refused, so that slot is asked again.
func normalizeConfigSlotValues(slot intakemodels.RecipeSlot, values []string) ([]string, bool) {
	normalized := []string{}
	for _, value := range values {
		trimmed := strings.TrimSpace(value)
		if trimmed == "" {
			continue
		}
		if len(slot.Options) == 0 {
			normalized = append(normalized, trimmed)
			continue
		}
		matchedOption := ""
		for _, option := range slot.Options {
			if strings.EqualFold(option, trimmed) {
				matchedOption = option
				break
			}
		}
		if matchedOption == "" {
			return nil, false
		}
		normalized = append(normalized, matchedOption)
	}
	if len(normalized) == 0 {
		return nil, false
	}
	return normalized, true
}
