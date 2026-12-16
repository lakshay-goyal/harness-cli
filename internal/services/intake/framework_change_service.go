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
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// FrameworkChangeQuestionID is the question a manual change of the framework in config.json leads to.
const FrameworkChangeQuestionID = "framework_change"

// The question's text and explanation, and the notice for a contract from before the target existed.
const (
	frameworkChangeQuestionFormat = "You changed the framework from %[1]s to %[2]s. The contract and the design are for %[1]s. Sign again for %[2]s?"
	frameworkChangeQuestionWhy    = "With yes, research, design and build start again for the new framework and the old product folder is kept. With no, nothing changes and Forge stops."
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

// CheckFrameworkBeforeStage stops a stage when the user edited the framework in config.json after signing. With a
// person (a prompter) it asks first and signs again on yes; without one, or on no, nothing is changed.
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
	isSameFramework := configFramework == "" || configFramework == signedFramework
	// 3. A contract that was edited after signing is refused first: signing again must not approve that edit.
	if err := service.guardSignatureStillMatches(intent, isSameFramework); err != nil {
		return err
	}
	if isSameFramework {
		return nil
	}
	// 4. Ask the person. No person and a no both change nothing.
	approved, err := askToSignForFramework(prompter, signedFramework, configFramework)
	if err != nil {
		return err
	}
	if !approved {
		service.logger.Warn("the framework in config.json is not the signed one", "signed", signedFramework, "config", configFramework)
		return sharederrors.NewErrFrameworkMismatch(signedFramework, configFramework)
	}
	// 5. Write the new target and sign again; every later phase becomes stale.
	return service.signForFramework(ctx, intent, configFramework)
}

// FrameworkToSign returns the framework that signing this draft fixes, so the sign question can show it.
func (service *frameworkChangeService) FrameworkToSign(intent *intakemodels.IntentContract) (string, error) {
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

// guardSignatureStillMatches refuses a contract whose content changed after it was signed, when that matters here:
// it has a target, or its framework differs. An old contract with the same framework is left to the stage.
func (service *frameworkChangeService) guardSignatureStillMatches(intent *intakemodels.IntentContract, isSameFramework bool) error {
	if intent.Target == nil && isSameFramework {
		return nil
	}
	contentHash, err := service.intake.dependencies.IntentService.IntentHash(intentWithoutSignature(intent))
	if err != nil || contentHash == intent.Signature.ContentHash {
		return err
	}
	_, err = service.intake.dependencies.IntentService.ValidateIntent()
	return err
}

// askToSignForFramework asks the one question; without a prompter the answer is no.
func askToSignForFramework(prompter types.Prompter, signedFramework string, configFramework string) (bool, error) {
	if prompter == nil {
		return false, nil
	}
	answer, err := prompter.Ask(sharedmodels.Question{
		ID:      FrameworkChangeQuestionID,
		Kind:    sharedmodels.QuestionKindConfirm,
		Text:    fmt.Sprintf(frameworkChangeQuestionFormat, signedFramework, configFramework),
		Why:     frameworkChangeQuestionWhy,
		Default: sharedmodels.ConfirmAnswerNo,
	})
	if err != nil {
		return false, err
	}
	return len(answer.Values) == 1 && answer.Values[0] == sharedmodels.ConfirmAnswerYes, nil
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
