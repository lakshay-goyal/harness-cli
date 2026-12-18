package design

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"strings"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Fixed ids and texts of the safe chat repair and the hand-edit question.
const (
	repairSpecQuestionID        = "design.repair_spec"
	repairSpecQuestionSlot      = "confirm"
	repairSpecQuestionText      = "Save this design change?"
	repairSpecSuggestionStart   = "The build needs one small change in the design:"
	repairSpecSuggestionEnd     = "All checks pass with this change. Your rules stay the same. Save it?"
	handEditQuestionID          = "design.spec_edited"
	handEditQuestionText        = "spec.yaml was changed by hand. Use this edited design?"
	handEditConfirmationPrefix  = "design/edited/"
	previousDesignFolderPrefix  = "design/previous/"
	previousDesignFolder        = "design/previous"
	gateNoteReasonPrefix        = "reason: "
	gateNoteOldHashLabel        = "old: "
	gateNoteNewHashLabel        = "new: "
	repairSpecDiffNoChangeLine  = "  - no visible change"
	repairSpecDiffMinusPrefix   = "  - "
	repairSpecDiffPlusPrefix    = "  + "
	repairSpecDiffValueNone     = "(none)"
	repairSpecGateNoteSeparator = "; "
)

// RepairSpec is the chat repair_spec feature: it changes only the saved design, after checks and the user's yes.
func (service *DesignServiceImpl) RepairSpec(ctx context.Context, request types.SpecRepairRequest, prompter types.Prompter) (designmodels.SpecRepairOutcome, error) {
	// 1. Check the reason and the patch shape, and refuse while a live deployment uses the design.
	patch, err := service.parseRepairRequest(request)
	if err != nil {
		return designmodels.SpecRepairOutcome{}, err
	}
	// 2. Load the signed intent, the current spec and the claims checks read.
	prepared, err := service.prepareRepairCandidate(patch)
	if err != nil {
		return designmodels.SpecRepairOutcome{}, err
	}
	if len(prepared.problems) > 0 {
		return designmodels.SpecRepairOutcome{Problems: prepared.problems, OldHash: prepared.oldHash}, designerrors.NewErrSpecRepairInvalid(prepared.problems)
	}
	// 4. Framework, recipient, schedule, approval and spending limit need a new signature.
	if err := service.guardRepairKeepsSignedPromises(prepared.oldSpec, prepared.candidate, prepared.intent); err != nil {
		return designmodels.SpecRepairOutcome{}, err
	}
	// 5. Run every spec and lint check on the copy, including L0-17.
	problems, checkErr := service.checkRepairedSpec(prepared.candidate, prepared.intent)
	if checkErr != nil {
		return designmodels.SpecRepairOutcome{}, checkErr
	}
	if len(problems) > 0 {
		service.logger.Warn("spec repair failed checks", "letter", "chat", "problems", len(problems))
		return designmodels.SpecRepairOutcome{Problems: problems, OldHash: prepared.oldHash}, designerrors.NewErrSpecRepairInvalid(problems)
	}
	// 6. Show the difference and ask for a yes. Without a person, stop and print the suggestion.
	suggestion := service.formatSpecChange(prepared.oldSpec, prepared.candidate)
	confirmed, err := askRepairConfirmation(prompter, suggestion)
	if err != nil {
		return designmodels.SpecRepairOutcome{}, err
	}
	if !confirmed {
		return designmodels.SpecRepairOutcome{NeedsConfirmation: !prompteradapters.AsksPerson(prompter), Suggestion: suggestion, OldHash: prepared.oldHash}, nil
	}
	return service.completeRepairAfterYes(ctx, request, prepared.oldHash, prepared.oldSpec, prepared.candidate, suggestion)
}

// parseRepairRequest validates the request, checks no deployment uses the design and parses the patch.
func (service *DesignServiceImpl) parseRepairRequest(request types.SpecRepairRequest) (designmodels.SpecPatch, error) {
	if err := service.guardRepairSpecRequest(request); err != nil {
		return designmodels.SpecPatch{}, err
	}
	if err := service.guardRepairSpecNotDeployed(); err != nil {
		return designmodels.SpecPatch{}, err
	}
	return ParseSpecPatch(request.PatchJSON)
}

// repairCandidate is the loaded repair state after applying the patch to a copy.
type repairCandidate struct {
	intent    *intakemodels.IntentContract
	oldSpec   *designmodels.WorkflowSpec
	oldHash   string
	candidate *designmodels.WorkflowSpec
	problems  []string
}

// prepareRepairCandidate loads the repair inputs and applies the patch to a copy.
func (service *DesignServiceImpl) prepareRepairCandidate(patch designmodels.SpecPatch) (repairCandidate, error) {
	intent, oldSpec, oldHash, err := service.loadRepairInputs()
	if err != nil {
		return repairCandidate{}, err
	}
	if err := guardPatchDoesNotTouchSignedFields(patch); err != nil {
		return repairCandidate{}, err
	}
	candidate, problems := service.applyRepairCandidate(oldSpec, patch)
	return repairCandidate{intent: intent, oldSpec: oldSpec, oldHash: oldHash, candidate: candidate, problems: problems}, nil
}

// loadRepairInputs loads the signed intent, current spec and its hash for a repair.
func (service *DesignServiceImpl) loadRepairInputs() (*intakemodels.IntentContract, *designmodels.WorkflowSpec, string, error) {
	intent, err := service.intentService.GetIntent()
	if err != nil {
		return nil, nil, "", err
	}
	oldSpec, err := service.specService.GetSpec(designmodels.DefaultSpecPath)
	if err != nil {
		return nil, nil, "", err
	}
	oldHash, err := service.specService.SpecHash(oldSpec)
	if err != nil {
		return nil, nil, "", err
	}
	return intent, oldSpec, oldHash, nil
}

// completeRepairAfterYes keeps the old design, saves the repaired one and completes the design phase.
func (service *DesignServiceImpl) completeRepairAfterYes(ctx context.Context, request types.SpecRepairRequest, oldHash string, oldSpec *designmodels.WorkflowSpec, candidate *designmodels.WorkflowSpec, suggestion string) (designmodels.SpecRepairOutcome, error) {
	newHash, err := service.specService.SpecHash(candidate)
	if err != nil {
		return designmodels.SpecRepairOutcome{}, err
	}
	if err := service.keepPreviousDesign(oldHash, oldSpec); err != nil {
		return designmodels.SpecRepairOutcome{}, err
	}
	if err := service.completeRepairedDesign(ctx, request.Reason, oldHash, newHash, candidate); err != nil {
		return designmodels.SpecRepairOutcome{}, err
	}
	service.logger.Info("spec repaired", "reason", strings.TrimSpace(request.Reason), "old_hash", oldHash, "new_hash", newHash)
	return designmodels.SpecRepairOutcome{Applied: true, Suggestion: suggestion, OldHash: oldHash, NewHash: newHash}, nil
}

// guardRepairSpecRequest checks the reason is not blank and the patch JSON is present.
func (service *DesignServiceImpl) guardRepairSpecRequest(request types.SpecRepairRequest) error {
	if strings.TrimSpace(request.Reason) == "" {
		return sharederrors.NewErrInvalidInput("reason", "must not be blank")
	}
	if len(request.PatchJSON) == 0 {
		return designerrors.NewErrSpecPatchInvalid("changes must have at least one operation")
	}
	return nil
}

// guardRepairSpecNotDeployed refuses while a canary or live deployment uses the design.
func (service *DesignServiceImpl) guardRepairSpecNotDeployed() error {
	if service.deploymentRepository == nil {
		return nil
	}
	return shared.GuardNoActiveDeployment(service.deploymentRepository, service.logger, "repair_spec")
}

// guardPatchDoesNotTouchSignedFields refuses patch fields that would change a signed promise directly.
func guardPatchDoesNotTouchSignedFields(patch designmodels.SpecPatch) error {
	for _, change := range patch.Changes {
		field := strings.ToLower(strings.TrimSpace(change.Field))
		if err := signedFieldChangeError(field); err != nil {
			return err
		}
	}
	return nil
}

// signedFieldChangeError returns the new-signature error for a signed field, or nil.
func signedFieldChangeError(field string) error {
	switch {
	case isFieldOrChild(field, "target") || field == "framework":
		return designerrors.NewErrSpecRepairNeedsNewSignature("framework", "change framework in .forge/config.json, the manual way of S01")
	case isFieldOrChild(field, "trigger"):
		return designerrors.NewErrSpecRepairNeedsNewSignature("schedule", "a schedule change needs a new signed intent")
	case isFieldOrChild(field, "budget") || field == "spending_limit" || field == "spending.limit":
		return designerrors.NewErrSpecRepairNeedsNewSignature("spending limit", "a spending limit change needs a new signed intent")
	}
	return nil
}

// isFieldOrChild reports whether field is name or one of its dotted children.
func isFieldOrChild(field string, name string) bool {
	return field == name || strings.HasPrefix(field, name+".")
}

// applyRepairCandidate applies the patch to a copy and normalizes schema names. It keeps the approval fields exactly
// as patched, without filling defaults, so the signed-promise guard compares the raw change.
func (service *DesignServiceImpl) applyRepairCandidate(oldSpec *designmodels.WorkflowSpec, patch designmodels.SpecPatch) (*designmodels.WorkflowSpec, []string) {
	patched, err := ApplySpecPatch(oldSpec, patch)
	if err != nil {
		return nil, []string{err.Error()}
	}
	normalized, _, nameProblems := NormalizeSchemaNames(patched)
	if len(nameProblems) > 0 {
		return nil, proposalSpecProblemTexts(nameProblems)
	}
	return normalized, nil
}

// checkRepairedSpec runs every spec and lint check on the repaired copy, including L0-17.
func (service *DesignServiceImpl) checkRepairedSpec(candidate *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) ([]string, error) {
	problems := proposalSpecProblemTexts(service.specService.CheckSpec(candidate))
	claims, claimsError := service.researchRepository.FindClaims()
	if claimsError != nil {
		return nil, claimsError
	}
	run := designRun{inputs: types.DesignInputs{Intent: intent, Claims: claims}}
	problems = append(problems, service.patchLintProblems(run, candidate)...)
	return problems, nil
}

// guardRepairKeepsSignedPromises compares the repaired spec with the old one and the signed intent.
func (service *DesignServiceImpl) guardRepairKeepsSignedPromises(oldSpec *designmodels.WorkflowSpec, newSpec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) error {
	if err := guardRepairKeepsFramework(oldSpec, newSpec, intent); err != nil {
		return err
	}
	if !sameRecipients(oldSpec, newSpec) {
		return designerrors.NewErrSpecRepairNeedsNewSignature("recipient", "the recipient is fixed by the signed intent")
	}
	if !sameSchedule(oldSpec, newSpec) {
		return designerrors.NewErrSpecRepairNeedsNewSignature("schedule", "the schedule is fixed by the signed intent")
	}
	if !sameApprovals(oldSpec, newSpec) {
		return designerrors.NewErrSpecRepairNeedsNewSignature("approval", "the approval rule is fixed by the signed intent")
	}
	return service.guardRepairSpendingLimit(oldSpec, newSpec, intent)
}

// guardRepairKeepsFramework refuses a repair that changes the framework fixed by the signed intent.
func guardRepairKeepsFramework(oldSpec *designmodels.WorkflowSpec, newSpec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) error {
	if (oldSpec.Target != nil || newSpec.Target != nil) && oldTargetFramework(oldSpec) != oldTargetFramework(newSpec) {
		return designerrors.NewErrSpecRepairNeedsNewSignature("framework", "the framework is fixed by the signed intent")
	}
	if oldTargetFramework(newSpec) != "" && intent.Target != nil && oldTargetFramework(newSpec) != strings.TrimSpace(intent.Target.Framework) {
		return designerrors.NewErrSpecRepairNeedsNewSignature("framework", "the framework is fixed by the signed intent")
	}
	return nil
}

// oldTargetFramework returns the framework named on a spec, or "".
func oldTargetFramework(spec *designmodels.WorkflowSpec) string {
	if spec == nil || spec.Target == nil {
		return ""
	}
	return strings.TrimSpace(spec.Target.Framework)
}

// sameRecipients reports whether every node's recipient-like settings are unchanged.
func sameRecipients(oldSpec *designmodels.WorkflowSpec, newSpec *designmodels.WorkflowSpec) bool {
	return jsonTextOfValue(recipientsOfSpec(oldSpec)) == jsonTextOfValue(recipientsOfSpec(newSpec))
}

// recipientsOfSpec maps each node id to its recipient values.
func recipientsOfSpec(spec *designmodels.WorkflowSpec) map[string]any {
	recipients := map[string]any{}
	if spec == nil {
		return recipients
	}
	for _, node := range spec.Nodes {
		for _, key := range []string{"to", "recipient", "recipients", "cc", "bcc"} {
			if value, found := node.Settings[key]; found {
				recipients[node.ID+"."+key] = value
			}
		}
	}
	return recipients
}

// jsonTextOfValue returns deterministic JSON text for a value, used only to compare two maps.
func jsonTextOfValue(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Sprint(value)
	}
	return string(encoded)
}

// sameSchedule reports whether the trigger and any trigger block settings are unchanged.
func sameSchedule(oldSpec *designmodels.WorkflowSpec, newSpec *designmodels.WorkflowSpec) bool {
	if jsonTextOfValue(oldSpec.Trigger) != jsonTextOfValue(newSpec.Trigger) {
		return false
	}
	return jsonTextOfValue(triggerSettingsOf(oldSpec)) == jsonTextOfValue(triggerSettingsOf(newSpec))
}

// triggerSettingsOf maps trigger block node ids to their settings.
func triggerSettingsOf(spec *designmodels.WorkflowSpec) map[string]any {
	settings := map[string]any{}
	if spec == nil {
		return settings
	}
	for _, node := range spec.Nodes {
		if node.Block == "trigger.schedule" || node.Block == "trigger.webhook" {
			settings[node.ID] = node.Settings
		}
	}
	return settings
}

// sameApprovals reports whether every human gate and approval node is unchanged.
func sameApprovals(oldSpec *designmodels.WorkflowSpec, newSpec *designmodels.WorkflowSpec) bool {
	return jsonTextOfValue(approvalsOf(oldSpec)) == jsonTextOfValue(approvalsOf(newSpec))
}

// approvalsOf maps each approval node id to its gate fields and settings.
func approvalsOf(spec *designmodels.WorkflowSpec) map[string]any {
	approvals := map[string]any{}
	if spec == nil {
		return approvals
	}
	for _, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindHuman || node.Human != nil || node.Block == "approval.ask" {
			approvals[node.ID] = map[string]any{"kind": node.Kind, "human": node.Human, "settings": node.Settings}
		}
	}
	return approvals
}

// guardRepairSpendingLimit refuses a repair whose projected cost would pass the signed monthly budget.
func (service *DesignServiceImpl) guardRepairSpendingLimit(oldSpec *designmodels.WorkflowSpec, newSpec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) error {
	if service.costService == nil || intent == nil || intent.Budget.LLMUSDPerMonth <= 0 {
		return nil
	}
	newProjection, newErr := service.costService.ProjectMonthlyCost(newSpec, intent)
	if newErr != nil {
		return nil //nolint:nilerr // a cost that cannot be projected cannot be shown to pass the signed budget
	}
	if newProjection.TotalUSDPerMonth <= intent.Budget.LLMUSDPerMonth {
		return nil
	}
	oldProjection, oldErr := service.costService.ProjectMonthlyCost(oldSpec, intent)
	if oldErr == nil && oldProjection.TotalUSDPerMonth > intent.Budget.LLMUSDPerMonth && oldProjection.TotalUSDPerMonth >= newProjection.TotalUSDPerMonth {
		return nil
	}
	return designerrors.NewErrSpecRepairNeedsNewSignature("spending limit", "the projected cost is over the signed budget")
}

// formatSpecChange shows the difference between two specs with minus and plus lines and the yes question.
func (service *DesignServiceImpl) formatSpecChange(oldSpec *designmodels.WorkflowSpec, newSpec *designmodels.WorkflowSpec) string {
	diffService := service.specDiffService
	if diffService == nil {
		diffService = NewSpecDiffService()
	}
	diff := diffService.Diff(oldSpec, newSpec)
	lines := []string{repairSpecSuggestionStart}
	for _, removedNode := range diff.RemovedNodes {
		lines = append(lines, repairSpecDiffMinusPrefix+"node "+removedNode.ID+" ("+removedNode.Kind+")")
	}
	for _, addedNode := range diff.AddedNodes {
		lines = append(lines, repairSpecDiffPlusPrefix+"node "+addedNode.ID+" ("+addedNode.Kind+")")
	}
	for _, nodeChange := range diff.ChangedNodes {
		for _, field := range nodeChange.Fields {
			lines = append(lines,
				repairSpecDiffMinusPrefix+nodeChange.NodeID+"."+field.Path+": "+readableRepairValue(field.Old),
				repairSpecDiffPlusPrefix+nodeChange.NodeID+"."+field.Path+": "+readableRepairValue(field.New))
		}
	}
	for _, change := range diff.SpecChanges {
		lines = append(lines,
			repairSpecDiffMinusPrefix+change.Path+": "+readableRepairValue(change.Old),
			repairSpecDiffPlusPrefix+change.Path+": "+readableRepairValue(change.New))
	}
	lines = append(lines, blockAndSettingsDiffLines(oldSpec, newSpec)...)
	for _, edge := range diff.RemovedEdges {
		lines = append(lines, repairSpecDiffMinusPrefix+"edge "+edge[0]+" -> "+edge[1])
	}
	for _, edge := range diff.AddedEdges {
		lines = append(lines, repairSpecDiffPlusPrefix+"edge "+edge[0]+" -> "+edge[1])
	}
	if len(lines) == 1 {
		lines = append(lines, repairSpecDiffNoChangeLine)
	}
	lines = append(lines, repairSpecSuggestionEnd)
	return strings.Join(lines, "\n")
}

// blockAndSettingsDiffLines shows block and settings changes, which the older field list of the diff does not cover.
func blockAndSettingsDiffLines(oldSpec *designmodels.WorkflowSpec, newSpec *designmodels.WorkflowSpec) []string {
	lines := []string{}
	newNodes := nodesByIdentifier(newSpec)
	for _, oldNode := range oldSpec.Nodes {
		newNode, found := newNodes[oldNode.ID]
		if !found {
			continue
		}
		if oldNode.Block != newNode.Block {
			lines = append(lines,
				repairSpecDiffMinusPrefix+oldNode.ID+".block: "+readableRepairValue(oldNode.Block),
				repairSpecDiffPlusPrefix+oldNode.ID+".block: "+readableRepairValue(newNode.Block))
		}
		if jsonTextOfValue(oldNode.Settings) != jsonTextOfValue(newNode.Settings) {
			lines = append(lines,
				repairSpecDiffMinusPrefix+oldNode.ID+".settings: "+readableRepairValue(jsonTextOfValue(oldNode.Settings)),
				repairSpecDiffPlusPrefix+oldNode.ID+".settings: "+readableRepairValue(jsonTextOfValue(newNode.Settings)))
		}
	}
	return lines
}

// readableRepairValue turns a field's JSON text into a short value shown next to minus or plus.
func readableRepairValue(text string) string {
	if text == "" {
		return repairSpecDiffValueNone
	}
	var plain string
	if err := json.Unmarshal([]byte(text), &plain); err == nil {
		return plain
	}
	return text
}

// askRepairConfirmation asks a person to confirm the shown change. Without a person it never asks and returns false.
func askRepairConfirmation(prompter types.Prompter, suggestion string) (bool, error) {
	if !prompteradapters.AsksPerson(prompter) {
		return false, nil
	}
	question := sharedmodels.Question{
		ID: repairSpecQuestionID, Slot: repairSpecQuestionSlot, Kind: sharedmodels.QuestionKindConfirm,
		Text: suggestion, Why: repairSpecQuestionText,
		Default: sharedmodels.ConfirmAnswerNo, Recommended: sharedmodels.ConfirmAnswerYes,
	}
	answer, err := prompter.Ask(question)
	if err != nil {
		return false, err
	}
	return len(answer.Values) > 0 && answer.Values[0] == sharedmodels.ConfirmAnswerYes, nil
}

// keepPreviousDesign writes the old design under .forge/design/previous/<hash>.yaml.
func (service *DesignServiceImpl) keepPreviousDesign(hash string, spec *designmodels.WorkflowSpec) error {
	path := previousDesignFolderPrefix + hash + ".yaml"
	if err := service.specRepository.SaveSpec(path, spec); err != nil {
		service.logger.Error("keeping the previous design failed", "spec_hash", hash)
		return designerrors.NewErrSavingSpec(err)
	}
	return nil
}

// completeRepairedDesign reruns the design phase without a model: StartPhase, save, gate spec_repaired, CompletePhase.
func (service *DesignServiceImpl) completeRepairedDesign(ctx context.Context, reason string, oldHash string, newHash string, spec *designmodels.WorkflowSpec) error {
	if service.frameworkChangeService != nil {
		if err := service.guardDesignFramework(ctx, intake.FrameworkCheckStart); err != nil {
			return err
		}
	}
	if err := service.phaseService.StartPhase(sharedmodels.PhaseDesign); err != nil {
		return err
	}
	if err := service.specRepository.SaveSpec(designmodels.DefaultSpecPath, spec); err != nil {
		service.logger.Error("saving the repaired spec failed", "old_hash", oldHash, "new_hash", newHash)
		return designerrors.NewErrSavingSpec(err)
	}
	if err := service.keepPreviousDesign(newHash, spec); err != nil {
		service.logger.Warn("could not keep the repaired design snapshot", "new_hash", newHash)
	}
	gate := sharedmodels.GateRecord{
		Gate: sharedmodels.GateSpecRepaired, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser,
		Note: gateNoteReasonPrefix + strings.TrimSpace(reason) + repairSpecGateNoteSeparator + gateNoteOldHashLabel + oldHash +
			repairSpecGateNoteSeparator + gateNoteNewHashLabel + newHash,
	}
	if err := service.phaseService.RecordGate(gate); err != nil {
		return err
	}
	if service.frameworkChangeService != nil {
		if err := service.guardDesignFramework(ctx, intake.FrameworkCheckEnd); err != nil {
			return err
		}
	}
	return service.phaseService.CompletePhase(sharedmodels.PhaseDesign)
}

// ConfirmHandEditedSpec checks a hand-edited spec.yaml against the last gate, shows the difference, runs checks and asks once.
func (service *DesignServiceImpl) ConfirmHandEditedSpec(ctx context.Context, prompter types.Prompter) (designmodels.SpecEditOutcome, error) {
	// 1. Compare the saved spec hash with the last gate hash.
	state, err := service.phaseService.CurrentState()
	if err != nil {
		return designmodels.SpecEditOutcome{}, err
	}
	gatedHash := lastGatedSpecHash(state)
	currentSpec, currentHash, skip, err := service.handEditedSpecSnapshot(gatedHash)
	if err != nil {
		return designmodels.SpecEditOutcome{}, err
	}
	if skip {
		return designmodels.SpecEditOutcome{Changed: false}, nil
	}
	// 2. Load the old design for the difference and run the same checks as a repair.
	oldSpec, oldHash, err := service.previousSpecForHash(gatedHash)
	if err != nil {
		return designmodels.SpecEditOutcome{}, err
	}
	diffText := service.handEditDiffText(oldSpec, gatedHash, currentHash, currentSpec)
	problems, err := service.checkHandEditedSpec(currentSpec)
	if err != nil {
		return designmodels.SpecEditOutcome{}, err
	}
	if len(problems) > 0 {
		service.logger.Warn("hand-edited spec failed checks", "problems", len(problems))
		return designmodels.SpecEditOutcome{Changed: true, Diff: diffText, Problems: problems, OldHash: oldHash, CurrentHash: currentHash}, designerrors.NewErrSpecEditedInvalid(problems)
	}
	// 3. Ask once; a person's yes records the edited spec as accepted for later stages. Without a person, stop.
	outcome := designmodels.SpecEditOutcome{Changed: true, Diff: diffText, OldHash: oldHash, CurrentHash: currentHash}
	return service.confirmHandEditedOutcome(currentSpec, currentHash, outcome, prompter)
}

// handEditedSpecSnapshot loads the current spec and hash, reporting skip when there is no unseen edit.
func (service *DesignServiceImpl) handEditedSpecSnapshot(gatedHash string) (*designmodels.WorkflowSpec, string, bool, error) {
	currentSpec, err := service.specService.GetSpec(designmodels.DefaultSpecPath)
	if err != nil {
		return nil, "", false, err
	}
	currentHash, err := service.specService.SpecHash(currentSpec)
	if err != nil {
		return nil, "", false, err
	}
	if gatedHash == "" || hashesMatch(currentHash, gatedHash) {
		return nil, "", true, nil
	}
	alreadyConfirmed, err := service.specEditAlreadyConfirmed(currentHash)
	if err != nil {
		return nil, "", false, err
	}
	if alreadyConfirmed {
		return nil, "", true, nil
	}
	return currentSpec, currentHash, false, nil
}

// handEditDiffText shows the diff against the previous design, or a short hash notice when it is gone.
func (service *DesignServiceImpl) handEditDiffText(oldSpec *designmodels.WorkflowSpec, gatedHash string, currentHash string, currentSpec *designmodels.WorkflowSpec) string {
	if oldSpec != nil {
		return service.formatSpecChange(oldSpec, currentSpec)
	}
	return repairSpecSuggestionStart + "\n" + repairSpecDiffMinusPrefix + "spec changed since the last gate (" + shortHash(gatedHash) + " -> " + shortHash(currentHash) + ")\n" + repairSpecSuggestionEnd
}

// checkHandEditedSpec runs the spec and lint checks on a hand-edited spec.
func (service *DesignServiceImpl) checkHandEditedSpec(currentSpec *designmodels.WorkflowSpec) ([]string, error) {
	intent, err := service.intentService.GetIntent()
	if err != nil {
		return nil, err
	}
	claims, err := service.researchRepository.FindClaims()
	if err != nil {
		return nil, err
	}
	run := designRun{inputs: types.DesignInputs{Intent: intent, Claims: claims}}
	problems := proposalSpecProblemTexts(service.specService.CheckSpec(currentSpec))
	problems = append(problems, service.patchLintProblems(run, currentSpec)...)
	return problems, nil
}

// confirmHandEditedOutcome asks the person and records the accepted hand edit.
func (service *DesignServiceImpl) confirmHandEditedOutcome(currentSpec *designmodels.WorkflowSpec, currentHash string, outcome designmodels.SpecEditOutcome, prompter types.Prompter) (designmodels.SpecEditOutcome, error) {
	if !prompteradapters.AsksPerson(prompter) {
		outcome.NeedsConfirmation = true
		return outcome, nil
	}
	question := sharedmodels.Question{
		ID: handEditQuestionID, Slot: repairSpecQuestionSlot, Kind: sharedmodels.QuestionKindConfirm,
		Text: handEditQuestionText, Why: outcome.Diff, Default: sharedmodels.ConfirmAnswerNo, Recommended: sharedmodels.ConfirmAnswerYes,
	}
	answer, err := prompter.Ask(question)
	if err != nil {
		return outcome, err
	}
	if len(answer.Values) == 0 || answer.Values[0] != sharedmodels.ConfirmAnswerYes {
		return outcome, nil
	}
	if err := service.specRepository.SaveSpec(handEditConfirmationPrefix+currentHash+".yaml", currentSpec); err != nil {
		service.logger.Error("recording the hand-edited spec failed", "error", err)
		return outcome, designerrors.NewErrSavingSpec(err)
	}
	outcome.Confirmed = true
	return outcome, nil
}

// specEditAlreadyConfirmed says whether this exact hand-edited hash was accepted earlier.
func (service *DesignServiceImpl) specEditAlreadyConfirmed(hash string) (bool, error) {
	exists, err := service.specRepository.SpecExists(handEditConfirmationPrefix + hash + ".yaml")
	if err != nil {
		return false, designerrors.NewErrLoadingSpec(err)
	}
	return exists, nil
}

// lastGatedSpecHash returns the newest spec hash recorded on a design gate, or "".
func lastGatedSpecHash(state *sharedmodels.ProjectState) string {
	if state == nil {
		return ""
	}
	for index := len(state.Gates) - 1; index >= 0; index-- {
		gate := state.Gates[index]
		switch gate.Gate {
		case sharedmodels.GateVariantPicked:
			if position := strings.LastIndex(gate.Note, " spec "); position >= 0 {
				return strings.TrimSpace(gate.Note[position+len(" spec "):])
			}
		case sharedmodels.GateSpecRepaired:
			label := repairSpecGateNoteSeparator + gateNoteNewHashLabel
			if position := strings.LastIndex(gate.Note, label); position >= 0 {
				return strings.TrimSpace(gate.Note[position+len(label):])
			}
		case sharedmodels.GateIntentSigned, sharedmodels.GateGapsAcknowledged, sharedmodels.GateBuildCompiled,
			sharedmodels.GateVerifyThresholds, sharedmodels.GateSimulationAccepted, sharedmodels.GateCanarySLO,
			sharedmodels.GateReviewBlockOverride:
			// other gates carry no spec hash
		}
	}
	return ""
}

// hashesMatch compares two hashes allowing the shorter 12-hex gate note form.
func hashesMatch(current string, gated string) bool {
	if current == gated {
		return true
	}
	if len(gated) < len(current) && strings.HasPrefix(current, gated) {
		return true
	}
	return len(current) < len(gated) && strings.HasPrefix(gated, current)
}

// previousSpecForHash finds a saved earlier spec whose file name or hash matches.
func (service *DesignServiceImpl) previousSpecForHash(gatedHash string) (*designmodels.WorkflowSpec, string, error) {
	if gatedHash == "" {
		return nil, "", nil
	}
	spec, hash, found, err := service.directPreviousSpec(gatedHash)
	if err != nil || found {
		return spec, hash, err
	}
	spec, hash, found, err = service.previousSpecFromFolder(gatedHash)
	if err != nil || found {
		return spec, hash, err
	}
	return service.previousSpecFromVariants(gatedHash)
}

// directPreviousSpec reads the previous design saved under the exact gated hash.
func (service *DesignServiceImpl) directPreviousSpec(gatedHash string) (*designmodels.WorkflowSpec, string, bool, error) {
	if len(gatedHash) < 64 {
		return nil, "", false, nil
	}
	directPath := previousDesignFolderPrefix + gatedHash + ".yaml"
	spec, err := service.specRepository.FindSpec(directPath)
	if err == nil {
		return spec, gatedHash, true, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, "", false, designerrors.NewErrLoadingSpec(err)
	}
	return nil, "", false, nil
}

// previousSpecFromFolder scans saved previous designs for a matching file name prefix.
func (service *DesignServiceImpl) previousSpecFromFolder(gatedHash string) (*designmodels.WorkflowSpec, string, bool, error) {
	files, err := service.specRepository.ListSpecFiles(previousDesignFolder)
	if err != nil {
		return nil, "", false, designerrors.NewErrLoadingSpec(err)
	}
	for _, file := range files {
		base := strings.TrimSuffix(lastPathPart(file), ".yaml")
		if !strings.HasPrefix(base, gatedHash) && !strings.HasPrefix(gatedHash, base) {
			continue
		}
		spec, findErr := service.specRepository.FindSpec(file)
		if findErr == nil {
			return spec, base, true, nil
		}
		if !errors.Is(findErr, fs.ErrNotExist) {
			return nil, "", false, designerrors.NewErrLoadingSpec(findErr)
		}
	}
	return nil, "", false, nil
}

// previousSpecFromVariants scans variant specs for a matching hash.
func (service *DesignServiceImpl) previousSpecFromVariants(gatedHash string) (*designmodels.WorkflowSpec, string, error) {
	for _, letter := range allVariantLetters() {
		specPath := service.variantRepository.VariantSpecPath(letter)
		spec, findErr := service.specRepository.FindSpec(specPath)
		if findErr != nil {
			if errors.Is(findErr, fs.ErrNotExist) {
				continue
			}
			return nil, "", designerrors.NewErrLoadingSpec(findErr)
		}
		hash, hashErr := service.specService.SpecHash(spec)
		if hashErr == nil && (hashesMatch(hash, gatedHash) || strings.HasPrefix(hash, gatedHash)) {
			return spec, hash, nil
		}
	}
	return nil, "", nil
}

// lastPathPart returns the text after the last "/".
func lastPathPart(path string) string {
	if index := strings.LastIndex(path, "/"); index >= 0 {
		return path[index+1:]
	}
	return path
}

// shortHash cuts a hash to the 12 hex prefix shown to people.
func shortHash(hash string) string {
	if len(hash) > gateNoteHashLength {
		return hash[:gateNoteHashLength]
	}
	return hash
}
