package intake

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// FrameworkChangeQuestionID is the question a manual change of the framework in config.json leads to.
const FrameworkChangeQuestionID = "framework_change"

// The question's text and explanation, the notice for a framework that is saved again, and the notice for a contract
// from before the target existed.
const (
	frameworkChangeQuestionFormat = "You changed the framework from %[1]s to %[2]s. The contract and the design are for %[1]s. Sign again for %[2]s?"
	frameworkChangeQuestionWhy    = "With yes, research, design and build start again for the new framework and the old product folder is kept. With no, nothing changes and Forge stops."
	frameworkWrittenBackFormat    = "The signed contract is for %s. No framework was saved in .forge/config.json, so Forge saved it there again."
	oldContractNoticeFormat       = "This contract was made before the framework was saved in the contract; it counts as %s."
)

// frameworkChangeService compares the framework in config.json with the signed contract.
type frameworkChangeService struct {
	intake *intakeService // saves and signs the contract the same way the intake does
	logger *slog.Logger
}

// NewFrameworkChangeService builds the service. It uses the intake's phase, intent, config and event dependencies.
func NewFrameworkChangeService(dependencies types.IntakeDependencies, logger *slog.Logger, currentTime func() time.Time) types.FrameworkChangeService {
	return &frameworkChangeService{
		intake: &intakeService{dependencies: dependencies, logger: logger, currentTime: currentTime},
		logger: logger,
	}
}

// CheckFrameworkBeforeStage stops a stage when the user edited the framework in config.json after signing. It asks a
// person first and signs again on yes; without a person, or on no, nothing is changed.
func (service *frameworkChangeService) CheckFrameworkBeforeStage(ctx context.Context, prompter types.Prompter) error {
	// 1. Load the signed contract. Without one there is nothing to compare: the stage itself says what is missing.
	intent, err := service.findSignedIntent()
	if err != nil || intent == nil {
		return err
	}
	// 2. Read both frameworks; an unknown name in either place stops here and nothing is asked.
	signedFramework, configFramework, err := service.loadBothFrameworks(intent)
	if err != nil {
		return err
	}
	// 3. A contract that was edited after signing is refused, also when both names agree: the names may be the edit.
	if err := service.guardSignatureStillMatches(intent); err != nil {
		return err
	}
	// 4. Nothing saved in config.json: go on with the signed framework and save it there again. The same name: go on.
	if configFramework == "" {
		return service.writeFrameworkBackToConfig(signedFramework)
	}
	if configFramework == signedFramework {
		return nil
	}
	// 5. Ask the person. No person and a no both change nothing.
	approved, err := askToSignForFramework(ctx, prompter, signedFramework, configFramework)
	if err != nil {
		return err
	}
	if !approved {
		service.logger.Warn("the framework in config.json is not the signed one", "signed", signedFramework, "config", configFramework)
		return sharederrors.NewErrFrameworkMismatch(signedFramework, configFramework)
	}
	// 6. Write the new target and sign again; every later phase becomes stale.
	return service.signForFramework(ctx, intent, configFramework)
}

// CheckFramework runs the framework check for a step outside the stage starts. A nil service means no check; a nil
// prompter means nobody can be asked.
func CheckFramework(ctx context.Context, changeService types.FrameworkChangeService, prompter types.Prompter) error {
	if changeService == nil {
		return nil
	}
	return changeService.CheckFrameworkBeforeStage(ctx, prompter)
}

// CheckFrameworkBeforeRun stops a run of the deployed workflow when config.json, the signed contract and the deployment
// record do not name one framework. An edit of another field of the contract never stops a live workflow (D43).
func (service *frameworkChangeService) CheckFrameworkBeforeRun(deployedFramework string) error {
	// 1. Load the signed contract. Without one there is nothing to compare: the run itself says what is missing.
	intent, err := service.findSignedIntent()
	if err != nil || intent == nil {
		return err
	}
	// 2. A target deleted from the contract hides which framework was signed.
	if err := service.guardTargetWasNotDeleted(intent); err != nil {
		return err
	}
	// 3. Compare the three frameworks; an unknown name stops here too.
	signedFramework, configFramework, err := service.loadBothFrameworks(intent)
	if err != nil {
		return err
	}
	if configFramework != "" && configFramework != signedFramework {
		return sharederrors.NewErrFrameworkMismatch(signedFramework, configFramework)
	}
	if deployedFramework == "" {
		deployedFramework = intakemodels.FrameworkTypeScript
	}
	if deployedFramework != signedFramework {
		return sharederrors.NewErrDeployedFrameworkMismatch(deployedFramework, signedFramework)
	}
	// 4. Nothing saved in config.json: go on with the signed framework and save it there again.
	if configFramework == "" {
		return service.writeFrameworkBackToConfig(signedFramework)
	}
	return nil
}

// guardTargetWasNotDeleted refuses a contract that was edited after signing and names no target, when the deployed spec
// still names one. A project from before the target existed has none in its spec either; its edits are other fields.
func (service *frameworkChangeService) guardTargetWasNotDeleted(intent *intakemodels.IntentContract) error {
	if intent.Target != nil || service.intake.dependencies.SpecRepository == nil {
		return nil
	}
	stillMatches, err := service.signatureStillMatches(intent)
	if err != nil || stillMatches {
		return err
	}
	spec, err := service.intake.dependencies.SpecRepository.FindSpec(designmodels.DefaultSpecPath)
	if err != nil || spec.Target == nil {
		return nil //nolint:nilerr // the run itself reports a missing or broken spec
	}
	return sharederrors.NewErrSignedTargetMissing(spec.Target.Framework)
}

// CheckFrameworkAndSpec runs the full check for a step that works from the spec but starts no phase. Nobody is asked. A
// nil service means no check.
func CheckFrameworkAndSpec(ctx context.Context, changeService types.FrameworkChangeService) error {
	if changeService == nil {
		return nil
	}
	if err := changeService.CheckFrameworkBeforeStage(ctx, nil); err != nil {
		return err
	}
	return changeService.CheckSpecTarget()
}

// CheckSpecTarget refuses a spec.yaml whose target is not the signed one. Design copies the signed target into the spec,
// so a difference is a hand edit, or a spec from before the contract was signed again.
func (service *frameworkChangeService) CheckSpecTarget() error {
	if service.intake.dependencies.SpecRepository == nil {
		return nil
	}
	intent, err := service.findSignedIntent()
	if err != nil || intent == nil {
		return err
	}
	spec, err := service.intake.dependencies.SpecRepository.FindSpec(designmodels.DefaultSpecPath)
	if err != nil {
		return nil //nolint:nilerr // a missing or broken spec is reported by the stage that needs it
	}
	if isSameTarget(spec.Target, intent.Target) {
		return nil
	}
	return sharederrors.NewErrSpecTargetMismatch(spec.Target, intent.Target)
}

// isSameTarget reports whether both targets are the same, or both are missing (a project from before the target existed).
func isSameTarget(first *sharedmodels.ProductTarget, second *sharedmodels.ProductTarget) bool {
	if first == nil || second == nil {
		return first == nil && second == nil
	}
	return *first == *second
}

// FrameworkToSign returns the framework that signing this contract fixes, so the sign question can show it. Signing a
// contract that is signed already and was not edited changes nothing, so that is the signed framework.
func (service *frameworkChangeService) FrameworkToSign(intent *intakemodels.IntentContract) (string, error) {
	isSignedAlready, err := service.signatureStillMatches(intent)
	if err != nil {
		return "", err
	}
	if isSignedAlready {
		return FrameworkOf(intent)
	}
	framework, _, err := service.intake.frameworkToSign(intent)
	return framework, err
}

// AnnounceFramework tells the user which framework the stage that just started works for. A failed event is only
// logged: the stage goes on.
func (service *frameworkChangeService) AnnounceFramework() {
	intent, err := service.findSignedIntent()
	if err != nil || intent == nil {
		return
	}
	framework, err := FrameworkOf(intent)
	if err != nil {
		return
	}
	line := shared.FrameworkLoginLine(framework)
	if intent.Target == nil {
		line = fmt.Sprintf(oldContractNoticeFormat, framework)
	}
	if err := service.emitLine(line); err != nil {
		service.logger.Warn("could not send the framework line", "error", err)
	}
}

// findSignedIntent loads the contract, or returns nil when there is none yet or it is not signed.
func (service *frameworkChangeService) findSignedIntent() (*intakemodels.IntentContract, error) {
	intent, err := service.intake.dependencies.IntentService.GetIntent()
	var notFoundError *intakeerrors.ErrIntentNotFound
	if errors.As(err, &notFoundError) {
		return nil, nil
	}
	if err != nil || intent.Signature == nil {
		return nil, err
	}
	return intent, nil
}

// loadBothFrameworks returns the framework of the contract and the one in config.json ("" when none is saved).
func (service *frameworkChangeService) loadBothFrameworks(intent *intakemodels.IntentContract) (string, string, error) {
	config, err := service.intake.dependencies.Config.LoadConfig()
	if err != nil {
		return "", "", err
	}
	configFramework := strings.TrimSpace(config.Framework)
	if configFramework != "" {
		configFramework, err = knownFramework(configFramework)
	}
	if err != nil {
		return "", "", err
	}
	signedFramework, err := FrameworkOf(intent)
	return signedFramework, configFramework, err
}

// guardSignatureStillMatches refuses a contract whose content changed after it was signed.
func (service *frameworkChangeService) guardSignatureStillMatches(intent *intakemodels.IntentContract) error {
	stillMatches, err := service.signatureStillMatches(intent)
	if err != nil || stillMatches {
		return err
	}
	_, err = service.intake.dependencies.IntentService.ValidateIntent()
	return err
}

// signatureStillMatches reports whether the contract is signed and its content is still what was signed. A contract
// from before the target existed has the same hash as on the day it was signed.
func (service *frameworkChangeService) signatureStillMatches(intent *intakemodels.IntentContract) (bool, error) {
	if intent.Signature == nil {
		return false, nil
	}
	contentHash, err := service.intake.dependencies.IntentService.IntentHash(intentWithoutSignature(intent))
	return err == nil && contentHash == intent.Signature.ContentHash, err
}

// writeFrameworkBackToConfig saves the signed framework as the fixed one and says so. The next check of the same
// stage finds it saved, so the user reads the line once.
func (service *frameworkChangeService) writeFrameworkBackToConfig(signedFramework string) error {
	preferences := map[string]string{intakemodels.FrameworkSlot: signedFramework}
	if err := service.intake.dependencies.Config.SetPreferences(preferences); err != nil {
		return err
	}
	service.logger.Warn("config.json had no framework; the signed one was saved again", "framework", signedFramework)
	if err := service.emitLine(fmt.Sprintf(frameworkWrittenBackFormat, signedFramework)); err != nil {
		service.logger.Warn("could not send the framework line", "error", err)
	}
	return nil
}

// askToSignForFramework asks the one question. Only a person can agree to sign again: without one (no prompter, an
// answers file, an input that is closed) the answer is no. A turn the person interrupts keeps its own error.
func askToSignForFramework(ctx context.Context, prompter types.Prompter, signedFramework string, configFramework string) (bool, error) {
	if !asksPerson(prompter) {
		return false, nil
	}
	answer, err := prompter.Ask(sharedmodels.Question{
		ID:      FrameworkChangeQuestionID,
		Kind:    sharedmodels.QuestionKindConfirm,
		Text:    fmt.Sprintf(frameworkChangeQuestionFormat, signedFramework, configFramework),
		Why:     frameworkChangeQuestionWhy,
		Default: sharedmodels.ConfirmAnswerNo,
	})
	var inputClosedError *sharederrors.ErrPromptInputClosed
	if errors.As(err, &inputClosedError) && ctx.Err() == nil {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return len(answer.Values) == 1 && answer.Values[0] == sharedmodels.ConfirmAnswerYes, nil
}

// asksPerson reports whether a person reads the prompter's questions. A prompter that does not say so has none.
func asksPerson(prompter types.Prompter) bool {
	personPrompter, saysWhoAnswers := prompter.(types.PersonPrompter)
	return saysWhoAnswers && personPrompter.AsksPerson()
}

// signForFramework starts intake again (this makes every later phase stale), then saves the contract with its new
// target and signature and passes the gate. A crash in between leaves intake running, so no stage can start.
func (service *frameworkChangeService) signForFramework(ctx context.Context, intent *intakemodels.IntentContract, framework string) error {
	if err := isIntakeCancelled(ctx); err != nil {
		return err
	}
	signedBy := intent.Signature.SignedBy
	setFramework(intent, framework)
	contentHash, err := service.intake.dependencies.IntentService.IntentHash(intentWithoutSignature(intent))
	if err != nil {
		return err
	}
	if err := service.intake.dependencies.PhaseService.StartPhase(sharedmodels.PhaseIntake); err != nil {
		return err
	}
	intent.Signature = &intakemodels.IntentSignature{SignedBy: signedBy, SignedAt: service.intake.currentTime().UTC(), ContentHash: contentHash}
	if err := service.intake.saveIntent(intent); err != nil {
		return err
	}
	if err := service.intake.passIntentSignedGate(contentHash); err != nil {
		return err
	}
	service.logger.Info("intent signed again for another framework", "framework", framework, "content_hash", contentHash)
	return nil
}

// emitLine sends one line from Forge itself to the event log and the screen, with its own run id.
func (service *frameworkChangeService) emitLine(line string) error {
	runID, err := NewIntakeRunID(service.intake.currentTime())
	if err != nil {
		return err
	}
	event, err := eventadapters.NewEvent(runID, eventadapters.EventTypeAssistantText, types.AssistantTextData{Text: line, Notice: true})
	if err != nil {
		return err
	}
	event.At = service.intake.currentTime()
	event.SchemaVersion = eventadapters.CurrentEventSchemaVersion
	return service.intake.dependencies.EventSink.Emit(event)
}
