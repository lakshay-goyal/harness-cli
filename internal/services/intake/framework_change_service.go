package intake

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"harness_cli/internal/adapters/prompteradapters"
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

// FrameworkSigningQuestionID is the question signing asks when the contract and config.json name different frameworks.
const FrameworkSigningQuestionID = "framework_sign"

const (
	frameworkSigningQuestionFormat = "%[4]s %[1]s, %[3]s %[2]s. Sign for %[2]s?"
	signingSubjectContract         = "The contract says"
	signingSubjectShown            = "The question showed"
	signingSourceSettings          = "your settings say"
	signingSourceContractAnswer    = "its own framework answer says"
	frameworkSigningQuestionWhy    = "With yes, the contract is signed for %s. With no, nothing is signed."
)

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
	intake         *intakeService // saves and signs the contract the same way the intake does
	finder         types.FrameworkFinder
	evidenceSource FrameworkEvidenceSource // reads the product itself; nil compares only the files this package knows
	logger         *slog.Logger
}

// NewFrameworkChangeService builds the service. It uses the intake's phase, intent, config and event dependencies.
func NewFrameworkChangeService(dependencies types.IntakeDependencies, logger *slog.Logger, currentTime func() time.Time) types.FrameworkChangeService {
	return NewFrameworkChangeServiceWithEvidence(dependencies, logger, currentTime, nil)
}

// NewFrameworkChangeServiceWithEvidence builds the change service whose guard also compares what the source reads from
// the product. The source comes from outside, because this package may not import the compile targets.
func NewFrameworkChangeServiceWithEvidence(dependencies types.IntakeDependencies, logger *slog.Logger,
	currentTime func() time.Time, evidenceSource FrameworkEvidenceSource) types.FrameworkChangeService {
	return &frameworkChangeService{
		intake:         &intakeService{dependencies: dependencies, logger: logger, currentTime: currentTime},
		finder:         NewFrameworkFinder(dependencies.Config, dependencies.IntentService, nil),
		evidenceSource: evidenceSource,
		logger:         logger,
	}
}

// How the stage check and the run check treat each case. This is the one place that says it (D38, D43, D62, D63);
// both checks call compareFrameworks and then act as the table says.
//
//	case                              stage start (research ... deploy)     run of the deployed workflow
//	contract edited after signing     refused (also with equal names)       goes on; only a deleted target stops
//	config.json cannot be read        error                                  warning, goes on
//	config.json names an unknown one  refused, names listed              stops with the same error
//	config.json has no framework      written back (failure: error)         written back (failure: warning)
//	config.json differs, target       asks a person; no or nobody: exit 6   exit 6, nobody is asked
//	config.json differs, no target    asks a person; no or nobody: exit 6   warning, goes on (contract older than D37)
//	deployment differs from contract  exit 6 at the end of deploy           exit 6
type frameworkVerdict int

const (
	frameworksAgree frameworkVerdict = iota
	configHasNoFramework
	configDiffersFromContract
)

// compareFrameworks compares the framework of config.json ("" when none is saved) with the signed one.
func compareFrameworks(signedFramework string, configFramework string) frameworkVerdict {
	if configFramework == "" {
		return configHasNoFramework
	}
	if configFramework == signedFramework {
		return frameworksAgree
	}
	return configDiffersFromContract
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
	verdict := compareFrameworks(signedFramework, configFramework)
	if verdict == configHasNoFramework {
		return service.writeFrameworkBackToConfig(signedFramework)
	}
	if verdict == frameworksAgree {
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

// requireFrameworkCheck is the one place that handles a missing check service: it is an error, so a lost wire never
// means "no check".
func requireFrameworkCheck(changeService types.FrameworkChangeService) error {
	if changeService == nil {
		return sharederrors.NewErrFrameworkCheckMissing()
	}
	return nil
}

// GuardStage runs the framework check of a stage, at its start or its end, for a step that does not go through the
// phase service. It saves the result; a nil prompter means nobody can be asked.
func GuardStage(ctx context.Context, changeService types.FrameworkChangeService, prompter types.Prompter, stage string, moment string) error {
	if err := requireFrameworkCheck(changeService); err != nil {
		return err
	}
	return changeService.GuardFrameworkMatches(ctx, prompter, stage, moment)
}

// CheckFramework runs the framework check for a step outside the stage starts. A nil prompter means nobody can be asked.
func CheckFramework(ctx context.Context, changeService types.FrameworkChangeService, prompter types.Prompter) error {
	if err := requireFrameworkCheck(changeService); err != nil {
		return err
	}
	return changeService.CheckFrameworkBeforeStage(ctx, prompter)
}

// CheckFrameworkBeforeRun runs the run check of a deployed workflow.
func CheckFrameworkBeforeRun(changeService types.FrameworkChangeService, deployedFramework string) error {
	if err := requireFrameworkCheck(changeService); err != nil {
		return err
	}
	return changeService.CheckFrameworkBeforeRun(deployedFramework)
}

// FrameworkToSign returns the framework that signing the contract fixes, to show it in the sign question.
func FrameworkToSign(changeService types.FrameworkChangeService, intent *intakemodels.IntentContract) (string, bool, error) {
	if err := requireFrameworkCheck(changeService); err != nil {
		return "", false, err
	}
	return changeService.FrameworkToSign(intent)
}

// CheckFrameworkBeforeRun stops a run of the deployed workflow when config.json, the signed contract and the deployment
// record do not name one framework. An edit of another field of the contract never stops a live workflow (D43).
func (service *frameworkChangeService) CheckFrameworkBeforeRun(deployedFramework string) error {
	// 1. Load the signed contract. Without one there is nothing to compare: the run itself says what is missing. A
	//    contract that cannot be read is a warning for a live run (D63, D75), never a reason to use an old copy.
	intent, err := service.findSignedIntent()
	if err != nil {
		service.logger.Warn("intent.yaml could not be read; the run goes on without the framework check", "error", err)
		return nil
	}
	if intent == nil {
		return nil
	}
	// 2. The contract and config.json must agree, as the table above says.
	signedFramework, verdict, err := service.compareContractAndConfigForRun(intent)
	if err != nil {
		return err
	}
	// 3. The deployed workflow must be for the signed framework.
	if deployedFramework == "" {
		deployedFramework = intakemodels.FrameworkTypeScript
	}
	if deployedFramework != signedFramework {
		return sharederrors.NewErrDeployedFrameworkMismatch(deployedFramework, signedFramework)
	}
	// 4. Nothing saved in config.json: go on with the signed framework and try to save it there again.
	if verdict == configHasNoFramework {
		if err := service.writeFrameworkBackToConfig(signedFramework); err != nil {
			service.logger.Warn("the signed framework could not be saved in config.json; the run goes on", "error", err)
		}
	}
	return nil
}

// compareContractAndConfigForRun returns the signed framework and how config.json compares with it, for a run of the
// deployed workflow. A target deleted from the contract hides which framework was signed, so that is an error.
func (service *frameworkChangeService) compareContractAndConfigForRun(intent *intakemodels.IntentContract) (string, frameworkVerdict, error) {
	if err := service.guardTargetWasNotDeleted(intent); err != nil {
		return "", frameworksAgree, err
	}
	signedFramework, err := FrameworkOf(intent)
	if err != nil {
		return "", frameworksAgree, err
	}
	verdict, err := service.compareConfigForRun(intent, signedFramework)
	return signedFramework, verdict, err
}

// compareConfigForRun compares config.json with the signed framework for a run. It returns an error only where the
// table says a run stops: an unknown name, or another framework with a signed target. A file that cannot be read is
// logged (D63) and counts as agreeing, as does a difference with a contract that has no target (D62).
func (service *frameworkChangeService) compareConfigForRun(intent *intakemodels.IntentContract, signedFramework string) (frameworkVerdict, error) {
	finding, err := service.finder.FindFramework()
	if err != nil {
		service.logger.Warn("config.json could not be read; the run goes on with the signed framework", "error", err)
		return frameworksAgree, nil
	}
	configFramework, err := optionalKnownFramework(finding.Config)
	if err != nil {
		return frameworksAgree, err
	}
	verdict := compareFrameworks(signedFramework, configFramework)
	if verdict != configDiffersFromContract {
		return verdict, nil
	}
	if intent.Target != nil {
		return verdict, sharederrors.NewErrFrameworkMismatch(signedFramework, configFramework)
	}
	service.logger.Warn("the framework in config.json is not the one of the old contract; the run goes on", "signed", signedFramework, "config", configFramework)
	return frameworksAgree, nil
}

// guardTargetWasNotDeleted refuses a contract that was edited after signing and names no target, when the deployed spec
// still names one. A project from before the target existed has none in its spec either; its edits are other fields.
func (service *frameworkChangeService) guardTargetWasNotDeleted(intent *intakemodels.IntentContract) error {
	if intent.Target != nil || service.intake.dependencies.SpecRepository == nil {
		return nil
	}
	stillMatches, err := contractSignatureFits(service.intake.dependencies.IntentService, intent)
	if err != nil || stillMatches {
		return err
	}
	spec, err := service.intake.dependencies.SpecRepository.FindSpec(designmodels.DefaultSpecPath)
	if err != nil || spec.Target == nil {
		return nil //nolint:nilerr // the run itself reports a missing or broken spec
	}
	return sharederrors.NewErrSignedTargetMissing(spec.Target.Framework)
}

// CheckFrameworkAndSpec runs the full check for a step that works from the spec but starts no phase. Nobody is asked.
func CheckFrameworkAndSpec(ctx context.Context, changeService types.FrameworkChangeService) error {
	if err := CheckFramework(ctx, changeService, nil); err != nil {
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

// isSameTarget reports whether both targets name the same framework and place, or both are missing (a project from before
// the target existed). The version does not count: a newer Forge pins a newer one, and nothing may stop because of that.
func isSameTarget(first *sharedmodels.ProductTarget, second *sharedmodels.ProductTarget) bool {
	if first == nil || second == nil {
		return first == nil && second == nil
	}
	return first.Framework == second.Framework && first.Hosting == second.Hosting
}

// FrameworkToSign returns the framework that signing this contract fixes, so the sign question can show it. Signing a
// contract that is signed already and was not edited changes nothing, so that is the signed framework.
func (service *frameworkChangeService) FrameworkToSign(intent *intakemodels.IntentContract) (string, bool, error) {
	isSignedAlready, err := contractSignatureFits(service.intake.dependencies.IntentService, intent)
	if err != nil {
		return "", false, err
	}
	if !isSignedAlready {
		return service.intake.frameworkToSign(intent)
	}
	framework, err := FrameworkOf(intent)
	return framework, service.configNamesFramework(), err
}

// configNamesFramework reports whether config.json holds a framework; an unreadable config counts as none.
func (service *frameworkChangeService) configNamesFramework() bool {
	if service.intake.dependencies.Config == nil {
		return false
	}
	config, err := service.intake.dependencies.Config.LoadConfig()
	return err == nil && !IsBlank(config.Framework)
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

// frameworkNoticeFormat and frameworkNoticeUnreadableFormat are the status lines of D62 and D63.
const (
	frameworkNoticeFormat           = "Framework  %s (signed) · config.json says %s, used only after you sign again"
	frameworkNoticeUnreadableFormat = "Framework  %s (signed) · config.json cannot be read; fix it before the next stage"
)

// FrameworkNotice returns the status line when config.json does not agree with the signed contract, else "". It
// only reads, and any error means no line: the stages report their own errors.
func (service *frameworkChangeService) FrameworkNotice() string {
	finding, err := service.finder.FindFramework()
	if finding.Signed == "" && err == nil {
		return ""
	}
	if err != nil {
		return service.unreadableNotice()
	}
	if compareFrameworks(finding.Signed, finding.Config) != configDiffersFromContract {
		return ""
	}
	return fmt.Sprintf(frameworkNoticeFormat, finding.Signed, finding.Config)
}

// unreadableNotice is the notice for a config.json that cannot be read, when a contract is signed.
func (service *frameworkChangeService) unreadableNotice() string {
	intent, err := service.findSignedIntent()
	if err != nil || intent == nil {
		return ""
	}
	return fmt.Sprintf(frameworkNoticeUnreadableFormat, rawFrameworkOf(intent))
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

// loadBothFrameworks returns the framework of the signed contract and the one in config.json ("" when none is saved),
// both from the finder, both checked against the known names.
func (service *frameworkChangeService) loadBothFrameworks(intent *intakemodels.IntentContract) (string, string, error) {
	finding, err := service.finder.FindFramework()
	if err != nil {
		return "", "", err
	}
	configFramework, err := optionalKnownFramework(finding.Config)
	if err != nil {
		return "", "", err
	}
	signedFramework, err := FrameworkOf(intent)
	return signedFramework, configFramework, err
}

// optionalKnownFramework returns "" for a blank name and refuses a name Forge cannot build.
func optionalKnownFramework(name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", nil
	}
	return knownFramework(name)
}

// guardSignatureStillMatches refuses a contract whose content changed after it was signed.
func (service *frameworkChangeService) guardSignatureStillMatches(intent *intakemodels.IntentContract) error {
	stillMatches, err := contractSignatureFits(service.intake.dependencies.IntentService, intent)
	if err != nil || stillMatches {
		return err
	}
	_, err = service.intake.dependencies.IntentService.ValidateIntent()
	return err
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
	return askPersonToConfirm(ctx, prompter, sharedmodels.Question{
		ID:      FrameworkChangeQuestionID,
		Kind:    sharedmodels.QuestionKindConfirm,
		Text:    fmt.Sprintf(frameworkChangeQuestionFormat, signedFramework, configFramework),
		Why:     frameworkChangeQuestionWhy,
		Default: sharedmodels.ConfirmAnswerNo,
	})
}

// askPersonToConfirm asks a yes/no question that only a person can answer yes: without one the answer is no.
func askPersonToConfirm(ctx context.Context, prompter types.Prompter, question sharedmodels.Question) (bool, error) {
	if !prompteradapters.AsksPerson(prompter) {
		return false, nil
	}
	answer, err := prompter.Ask(question)
	var inputClosedError *sharederrors.ErrPromptInputClosed
	if errors.As(err, &inputClosedError) && ctx.Err() == nil {
		return false, nil
	}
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
	SetFramework(intent, framework)
	contentHash, err := service.intake.dependencies.IntentService.IntentHash(intentWithoutSignature(intent))
	if err != nil {
		return err
	}
	if err := service.intake.dependencies.PhaseService.StartPhase(sharedmodels.PhaseIntake); err != nil {
		return err
	}
	if err := service.intake.signSaveAndPassGate(intent, signedBy, contentHash); err != nil {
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
	return shared.EmitNotice(service.intake.dependencies.EventSink, runID, service.intake.currentTime(), line)
}

// uncheckedFrameworkService is the explicit "no framework check": every check passes. Only a deploy that restores the
// version that ran before an update uses it, because that must never be blocked by the check (D38).
type uncheckedFrameworkService struct{}

// NewUncheckedFrameworkService builds the check that never stops anything.
func NewUncheckedFrameworkService() types.FrameworkChangeService {
	return uncheckedFrameworkService{}
}

func (uncheckedFrameworkService) CheckFrameworkBeforeStage(context.Context, types.Prompter) error {
	return nil
}
func (uncheckedFrameworkService) CheckFrameworkBeforeRun(string) error { return nil }
func (uncheckedFrameworkService) CheckSpecTarget() error               { return nil }
func (uncheckedFrameworkService) FrameworkToSign(intent *intakemodels.IntentContract) (string, bool, error) {
	framework, err := FrameworkOf(intent)
	return framework, true, err
}
func (uncheckedFrameworkService) AnnounceFramework()      {}
func (uncheckedFrameworkService) FrameworkNotice() string { return "" }

// GuardFrameworkMatches never stops anything and saves nothing.
func (uncheckedFrameworkService) GuardFrameworkMatches(context.Context, types.Prompter, string, string) error {
	return nil
}

// ContinueFrameworkStage never stops anything and saves nothing.
func (uncheckedFrameworkService) ContinueFrameworkStage(context.Context, types.Prompter, string) error {
	return nil
}

// SetFrameworkCheckPhaseService lets the app give the change service the wrapped PhaseService after wiring it, so a
// signing again also checks and saves its sign end.
func SetFrameworkCheckPhaseService(changeService types.FrameworkChangeService, phaseService types.PhaseService) {
	if service, isChangeService := changeService.(*frameworkChangeService); isChangeService {
		service.intake.dependencies.PhaseService = phaseService
	}
}
