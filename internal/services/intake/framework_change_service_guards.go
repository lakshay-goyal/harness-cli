package intake

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/types"
)

// The files the guard itself compares, as its events and errors name them.
const (
	frameworkSourceConfig = "config.json"
	frameworkSourceIntent = "intent.yaml"
	frameworkSourceSpec   = "spec.yaml"
)

// Why one of these files is no proof.
const (
	frameworkNoContractReason = "there is no signed contract"
	frameworkNoSpecReason     = "the file is missing or cannot be read"
)

// frameworkStatusFormat is the status line of the check: the signed framework, the one found, and the verdict.
const frameworkStatusFormat = "Framework   %s = %s, %s"

// GuardFrameworkMatches is the framework check of one stage, at its start or at its end. A mismatch stops the stage;
// nothing is repaired and no product file is changed. No setting can switch it off.
func (service *frameworkChangeService) GuardFrameworkMatches(ctx context.Context, prompter types.Prompter, stage string, moment string) error {
	return service.guardFrameworkMatches(ctx, prompter, stage, moment, true)
}

// ContinueFrameworkStage checks a stage that goes on. Its start event was already saved, so a passing check saves no
// event; a failed check still stops the stage and is saved.
func (service *frameworkChangeService) ContinueFrameworkStage(ctx context.Context, prompter types.Prompter, stage string) error {
	return service.guardFrameworkMatches(ctx, prompter, stage, FrameworkCheckStart, false)
}

// guardFrameworkMatches is the one framework check. persistPassed is false for a continuation of the same stage.
func (service *frameworkChangeService) guardFrameworkMatches(ctx context.Context, prompter types.Prompter, stage string, moment string, persistPassed bool) error {
	check := types.FrameworkCheckData{Stage: stage, Moment: moment}
	// 1. The contract must be the one that was signed, and config.json must agree. A person is asked once when it does
	//    not, and a yes signs the contract again.
	if err := service.checkContractAndConfig(ctx, prompter, stage); err != nil {
		return service.stopStage(check, err)
	}
	intent, err := service.findIntentOfStage(stage)
	if err != nil {
		return service.stopStage(check, err)
	}
	if intent == nil {
		return service.guardStageWithoutSignedContract(check, persistPassed)
	}
	return service.guardSignedStage(check, intent, moment, persistPassed)
}

// guardStageWithoutSignedContract handles a stage with no readable contract: live runs go on with what the product
// says, other stages stop when they end.
func (service *frameworkChangeService) guardStageWithoutSignedContract(check types.FrameworkCheckData, persistPassed bool) error {
	if check.Stage == FrameworkStageRun {
		return service.guardRunWithoutContract(check, persistPassed)
	}
	return service.guardStageWithoutContract(check)
}

// guardSignedStage compares every proof of a stage with its signed contract and saves the passing result.
func (service *frameworkChangeService) guardSignedStage(check types.FrameworkCheckData, intent *intakemodels.IntentContract, moment string, persistPassed bool) error {
	var err error
	if check.Expected, err = FrameworkOf(intent); err != nil {
		return service.stopStage(check, err)
	}
	// 2. A stage that works from the spec needs the spec of this contract.
	if stageReadsSpec(check.Stage, moment) {
		if err := service.CheckSpecTarget(); err != nil {
			return service.stopStage(check, err)
		}
	}
	// 3. Collect what the files and the product itself name.
	batch, err := service.collectEvidence(intent, check.Stage, moment)
	if err != nil {
		return service.stopStage(check, err)
	}
	// 4. Compare all of it with the contract.
	if err := CheckFrameworkMatch(intent, batch.Evidence); err != nil {
		return service.stopStage(check, err)
	}
	// 5. Save the result. A stage whose check is not saved does not go on. A continuation saves no second start.
	if !persistPassed {
		return nil
	}
	if err := service.savePassedCheck(check, batch); err != nil {
		return err
	}
	if moment == FrameworkCheckStart {
		service.AnnounceFramework()
	}
	return nil
}

// guardRunWithoutContract checks a live run whose signed contract is missing or cannot be read (D63, D75). The run
// goes on with a warning when the deployment and its product agree; evidence that names another framework still
// stops it (D104). The result is saved as one check, and a check that cannot be saved fails the stage.
func (service *frameworkChangeService) guardRunWithoutContract(check types.FrameworkCheckData, persistPassed bool) error {
	if service.evidenceSource == nil {
		return service.saveRunWarning(check, []FrameworkEvidence{{Stage: check.Stage, Source: frameworkSourceIntent}}, nil, persistPassed)
	}
	batch, err := service.evidenceSource.CollectFrameworkEvidence(check.Stage, check.Moment)
	if err != nil {
		return service.stopStage(check, err)
	}
	expected := ""
	problems := []sharederrors.FrameworkProblem{}
	for _, evidence := range batch.Evidence {
		if evidence.Framework == "" {
			continue
		}
		if expected == "" {
			expected = evidence.Framework
			continue
		}
		if evidence.Framework != expected {
			problems = append(problems, sharederrors.FrameworkProblem{
				Stage: check.Stage, Expected: expected, Found: evidence.Framework, Source: evidence.Source,
			})
		}
	}
	if len(problems) > 0 {
		return service.stopStage(check, sharederrors.NewErrFrameworkEvidenceMismatch(problems))
	}
	check.Expected = expected
	return service.saveRunWarning(check, batch.Evidence, batch.Warnings, persistPassed)
}

// saveRunWarning saves the warning result of a live run without a readable contract. It is no proof of the signed
// framework, but the live workflow keeps running (D63, D75).
func (service *frameworkChangeService) saveRunWarning(check types.FrameworkCheckData, evidence []FrameworkEvidence, warnings []string, persistPassed bool) error {
	if !persistPassed {
		return nil
	}
	check.Found, check.Result = check.Expected, frameworkResultWarning
	sources := []string{}
	for _, piece := range evidence {
		sources = append(sources, piece.Source)
	}
	check.Source = strings.Join(sources, ", ")
	if check.Source == "" {
		check.Source = frameworkSourceIntent
	}
	for _, warning := range warnings {
		service.logger.Warn("the framework check found no full proof; the stage goes on", "stage", check.Stage, "warning", warning)
	}
	return service.saveCheck(check)
}

// checkContractAndConfig runs the check of slice 4 for the stage: a run of the deployed workflow has its own, milder
// rules (the table above compareFrameworks) and puts the signed framework back into a config.json that lost it.
func (service *frameworkChangeService) checkContractAndConfig(ctx context.Context, prompter types.Prompter, stage string) error {
	if stage != FrameworkStageRun {
		return service.CheckFrameworkBeforeStage(ctx, prompter)
	}
	intent, err := service.findSignedIntent()
	if err != nil || intent == nil {
		return nil //nolint:nilerr // findIntentOfStage reports it, as a warning for a live run
	}
	signedFramework, verdict, err := service.compareContractAndConfigForRun(intent)
	if err != nil {
		return err
	}
	if verdict == configHasNoFramework {
		if err := service.writeFrameworkBackToConfig(signedFramework); err != nil {
			service.logger.Warn("the signed framework could not be saved in config.json; the run goes on", "error", err)
		}
	}
	return nil
}

// findIntentOfStage loads the signed contract, or nil when there is none. A contract that cannot be read never stops a
// live run (D75); every other stage stops.
func (service *frameworkChangeService) findIntentOfStage(stage string) (*intakemodels.IntentContract, error) {
	intent, err := service.findSignedIntent()
	if err != nil && stage == FrameworkStageRun {
		service.logger.Warn("intent.yaml could not be read; the run goes on without the framework check", "error", err)
		return nil, nil
	}
	return intent, err
}

// guardStageWithoutContract lets a stage without a signed contract start, because the stage itself says what is
// missing, and lets a run go on. Intake cannot end without the gate intent_signed, so signing has its own proof; it
// saves no check here, and the report then shows the signing as missing. No other stage can end without a contract:
// nothing would show what it worked for.
func (service *frameworkChangeService) guardStageWithoutContract(check types.FrameworkCheckData) error {
	if check.Moment == FrameworkCheckStart || check.Stage == FrameworkStageRun || check.Stage == FrameworkStageSign ||
		check.Stage == FrameworkStageReport {
		check.Expected, check.Found, check.Result, check.Source = "", "", frameworkResultNotProven, frameworkSourceIntent
		return service.saveCheck(check)
	}
	return service.stopStage(check, sharederrors.NewErrFrameworkNotProven([]sharederrors.FrameworkProblem{
		{Stage: check.Stage, Expected: "a signed framework", Source: frameworkSourceIntent, Reason: frameworkNoContractReason},
	}))
}

// stageReadsSpec reports whether spec.yaml must be for the signed framework at this moment. Research and the start of
// design come before the new spec; a live run keeps going after an edit of the spec (D61).
func stageReadsSpec(stage string, moment string) bool {
	switch stage {
	case FrameworkStageSign, FrameworkStageResearch, FrameworkStageRun:
		return false
	case FrameworkStageDesign:
		return moment == FrameworkCheckEnd
	}
	return true
}

// collectEvidence returns what config.json, the contract, the spec and the evidence source name. The first two agree
// already; they are listed, so the saved event says that they were compared.
func (service *frameworkChangeService) collectEvidence(intent *intakemodels.IntentContract, stage string, moment string) (FrameworkEvidenceBatch, error) {
	signedFramework, err := FrameworkOf(intent)
	if err != nil {
		return FrameworkEvidenceBatch{}, err
	}
	batch := FrameworkEvidenceBatch{}
	if stage != FrameworkStageRun {
		batch.Evidence = append(batch.Evidence, FrameworkEvidence{Stage: stage, Source: frameworkSourceConfig, Framework: signedFramework})
	}
	batch.Evidence = append(batch.Evidence, contractEvidence(intent, stage, signedFramework))
	if stageReadsSpec(stage, moment) {
		batch.Evidence = append(batch.Evidence, service.specEvidence(intent, stage)...)
	}
	if service.evidenceSource == nil {
		return batch, nil
	}
	productBatch, err := service.evidenceSource.CollectFrameworkEvidence(stage, moment)
	batch.Evidence = append(batch.Evidence, productBatch.Evidence...)
	batch.Warnings = append(batch.Warnings, productBatch.Warnings...)
	return batch, err
}

// contractEvidence is what the contract names. At the signing stage it is the answer of the interview, because one
// file can hold two different values: the target and that answer.
func contractEvidence(intent *intakemodels.IntentContract, stage string, signedFramework string) FrameworkEvidence {
	evidence := FrameworkEvidence{Stage: stage, Source: frameworkSourceIntent, Framework: signedFramework}
	assumption, isFound := FindAssumption(intent, intakemodels.FrameworkSlot)
	if stage == FrameworkStageSign && isFound && !IsBlank(assumption.Value) {
		evidence.Framework = strings.ToLower(strings.TrimSpace(assumption.Value))
	}
	return evidence
}

// specEvidence is the target of spec.yaml. CheckSpecTarget compared it already, so here only a missing spec is left.
// The design stage has no proof when it ends without one. Every later stage needs the spec's hash to check the product,
// so the evidence source fails there; a report may come before the design.
func (service *frameworkChangeService) specEvidence(intent *intakemodels.IntentContract, stage string) []FrameworkEvidence {
	if service.intake.dependencies.SpecRepository == nil {
		return nil
	}
	evidence := FrameworkEvidence{Stage: stage, Source: frameworkSourceSpec}
	_, err := service.intake.dependencies.SpecRepository.FindSpec(designmodels.DefaultSpecPath)
	if err != nil && stage != FrameworkStageDesign {
		return nil
	}
	if err != nil {
		evidence.Reason = frameworkNoSpecReason
		return []FrameworkEvidence{evidence}
	}
	evidence.Framework, _ = FrameworkOf(intent) // the caller has checked this name
	return []FrameworkEvidence{evidence}
}

// stopStage saves the failed check and returns its error with the name of the stage. A failed check whose event
// cannot be saved fails with the save error: the stage must never go on without its saved result.
func (service *frameworkChangeService) stopStage(check types.FrameworkCheckData, cause error) error {
	cause = nameStageInError(cause, check.Stage)
	check = describeFailedCheck(check, cause)
	service.logger.Warn("the framework check stopped the stage", "stage", check.Stage, "moment", check.Moment,
		"expected", check.Expected, "found", check.Found, "source", check.Source)
	if err := service.saveCheck(check); err != nil {
		service.logger.Error("the failed framework check was not saved", "stage", check.Stage, "error", err)
		return err
	}
	return cause
}

// nameStageInError puts the stage into the two errors of slice 4 that do not know it.
func nameStageInError(err error, stage string) error {
	var configMismatch *sharederrors.ErrFrameworkMismatch
	if errors.As(err, &configMismatch) {
		configMismatch.Stage = stage
	}
	var specMismatch *sharederrors.ErrSpecTargetMismatch
	if errors.As(err, &specMismatch) {
		specMismatch.Stage = stage
	}
	return err
}

// describeFailedCheck fills expected, found, source and result of the saved check from the error that stopped it.
func describeFailedCheck(check types.FrameworkCheckData, err error) types.FrameworkCheckData {
	var configMismatch *sharederrors.ErrFrameworkMismatch
	var specMismatch *sharederrors.ErrSpecTargetMismatch
	var evidenceMismatch *sharederrors.ErrFrameworkEvidenceMismatch
	var notProven *sharederrors.ErrFrameworkNotProven
	check.Result = frameworkResultNotProven
	switch {
	case errors.As(err, &configMismatch):
		check.Expected, check.Found, check.Source = configMismatch.SignedFramework, configMismatch.ConfigFramework, frameworkSourceConfig
		check.Result = frameworkResultMismatch
	case errors.As(err, &specMismatch):
		check.Source, check.Result = frameworkSourceSpec, frameworkResultMismatch
		if specMismatch.SpecTarget != nil {
			check.Found = specMismatch.SpecTarget.Framework
		}
	case errors.As(err, &evidenceMismatch):
		problem := firstMismatch(evidenceMismatch.Problems)
		check.Found, check.Source, check.Result = problem.Found, problem.Source, frameworkResultMismatch
	case errors.As(err, &notProven) && len(notProven.Problems) > 0:
		check.Source = notProven.Problems[0].Source
	default:
		// The contract was edited, or a file could not be read: nothing shows the framework.
		check.Source = frameworkSourceIntent
	}
	return check
}

// firstMismatch returns the first problem that names another framework; evidence that names none comes after it.
func firstMismatch(problems []sharederrors.FrameworkProblem) sharederrors.FrameworkProblem {
	for _, problem := range problems {
		if problem.Found != "" {
			return problem
		}
	}
	return sharederrors.FrameworkProblem{}
}

// savePassedCheck saves a check that found no problem. Evidence that an older product lacks is logged, and the result
// is then a warning (D104).
func (service *frameworkChangeService) savePassedCheck(check types.FrameworkCheckData, batch FrameworkEvidenceBatch) error {
	check.Found, check.Result = check.Expected, frameworkResultOK
	for _, warning := range batch.Warnings {
		service.logger.Warn("the framework check found no full proof; the stage goes on", "stage", check.Stage, "warning", warning)
		check.Result = frameworkResultWarning
	}
	sources := []string{}
	for _, evidence := range batch.Evidence {
		sources = append(sources, evidence.Source)
	}
	check.Source = strings.Join(sources, ", ")
	return service.saveCheck(check)
}

// saveCheck saves one framework_check event.
func (service *frameworkChangeService) saveCheck(check types.FrameworkCheckData) error {
	runID, err := NewIntakeRunID(service.intake.currentTime())
	if err == nil {
		err = eventadapters.EmitPayload(service.intake.dependencies.EventSink, runID, eventadapters.EventTypeFrameworkCheck, check)
	}
	if err != nil {
		return sharederrors.NewErrSavingFrameworkCheck(check.Stage, check.Moment, err)
	}
	return nil
}

// FrameworkStatusLine returns the framework line of the project status: the signed framework and the one in config.json. It only
// reads; without a signed contract, or with a config.json that cannot be read, there is no line.
func (service *frameworkChangeService) FrameworkStatusLine() string {
	finding, err := service.finder.FindFramework()
	if err != nil || finding.Signed == "" {
		return ""
	}
	found, verdict := finding.Config, frameworkResultOK
	if found == "" {
		found = finding.Signed // the next stage saves the signed framework in config.json again
	}
	if found != finding.Signed || !finding.SignatureFits {
		verdict = frameworkChainStopped
	}
	return fmt.Sprintf(frameworkStatusFormat, finding.Signed, found, verdict)
}
