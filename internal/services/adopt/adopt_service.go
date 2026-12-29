package adopt

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"strings"
	"time"

	"harness_cli/internal/apperrors/adopterrors"
	"harness_cli/internal/models/adoptmodels"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Adopt kinds.
const (
	AdoptKindAuto   = "auto"
	AdoptKindN8n    = "n8n"
	AdoptKindScript = "script"
)

// Limits of adopt.
const (
	MaxAdoptN8nBytes      = 1 << 20
	MaxAdoptScriptBytes   = 256 << 10
	maxAdoptNodes         = 200
	MaxAdoptProblemsShown = 20
)

// Values the adopted intent gets (spec §4.5). Each one is recorded as assumed.
const (
	adoptDefaultTimezone      = "UTC"
	adoptDefaultSuccessText   = "Every run finishes without a node error"
	adoptDefaultCriterionID   = "SC1"
	AdoptDefaultBudgetUSD     = 10.0
	adoptDefaultBudgetText    = "10"
	AdoptDefaultFailureNotify = shared.DefaultFailureNotify
	adoptDefaultFailureEvent  = "run_failed"
	adoptAuditKind            = "adopted"
	adoptAuditAuthor          = "user"
	adoptVerifyTopLayer       = "L0"
)

// AdoptServiceImpl is the default AdoptService implementation.
type AdoptServiceImpl struct {
	phaseService           types.PhaseService
	specService            types.SpecService
	specRepository         types.SpecRepository
	intentService          types.IntentService
	intentRepository       types.IntentRepository
	frameworkChangeService types.FrameworkChangeService
	verifyService          types.VerifyService
	profileService         types.ProfileService
	coreAdapter            types.CoreAdapter
	eventSink              types.EventSink
	secretScanner          types.SecretScanner
	projectFileStore       types.FileStore
	forgeFileStore         types.FileStore
	catalog                buildmodels.N8nNodeTypeCatalog
	logger                 *slog.Logger
	currentTime            func() time.Time
}

// NewAdoptService is the factory for AdoptService. A nil dependency returns ErrAdoptMisconfigured naming it.
func NewAdoptService(dependencies types.AdoptDependencies) (types.AdoptService, error) {
	if missing := findMissingAdoptDependency(dependencies); missing != "" {
		return nil, adopterrors.NewErrAdoptMisconfigured(missing)
	}
	catalog, err := ParseN8nNodeTypeCatalog(dependencies.N8nNodeTypesJSON)
	if err != nil {
		return nil, err
	}
	return &AdoptServiceImpl{
		phaseService:           dependencies.PhaseService,
		specService:            dependencies.SpecService,
		specRepository:         dependencies.SpecRepository,
		intentService:          dependencies.IntentService,
		intentRepository:       dependencies.IntentRepository,
		frameworkChangeService: dependencies.FrameworkChangeService,
		verifyService:          dependencies.VerifyService,
		profileService:         dependencies.ProfileService,
		coreAdapter:            dependencies.CoreAdapter,
		eventSink:              dependencies.EventSink,
		secretScanner:          dependencies.SecretScanner,
		projectFileStore:       dependencies.ProjectFileStore,
		forgeFileStore:         dependencies.ForgeFileStore,
		catalog:                catalog,
		logger:                 dependencies.Logger,
		currentTime:            dependencies.CurrentTime,
	}, nil
}

// Adopt reads an n8n export or a script, builds a spec and an intent, saves them and runs L0 (R01).
func (service *AdoptServiceImpl) Adopt(ctx context.Context, request types.AdoptRequest) (adoptmodels.AdoptOutcome, error) {
	// 1. Check the shape of the request.
	if err := ValidateAdoptRequest(request); err != nil {
		return adoptmodels.AdoptOutcome{}, err
	}

	// 2. Check there is a project that is still new: no intake, no intent.yaml, no spec.yaml.
	if err := service.guardAdoptCanStart(); err != nil {
		return adoptmodels.AdoptOutcome{}, err
	}

	// 3. Work out what kind of file it is, then read it.
	kind, sourceData, err := service.loadAdoptSource(request)
	if err != nil {
		return adoptmodels.AdoptOutcome{}, err
	}
	service.logger.Info("adopt started", "kind", kind)

	// 4. Build the workflow: an n8n file by the reverse table, a script through the architect.
	workflow, err := service.buildAdoptedWorkflow(ctx, request, kind, sourceData)
	if err != nil {
		return adoptmodels.AdoptOutcome{}, err
	}

	// 5. Check the spec, then build the intent and check it too.
	if err := service.guardAdoptedSpecIsValid(workflow.Spec); err != nil {
		return adoptmodels.AdoptOutcome{}, err
	}
	intent, err := service.buildCheckedAdoptedIntent(workflow, kind)
	if err != nil {
		return adoptmodels.AdoptOutcome{}, err
	}

	// 6. Last checks before writing: not cancelled, no prompt file in the way.
	if err := service.guardAdoptCanWrite(ctx, workflow.Prompts); err != nil {
		return adoptmodels.AdoptOutcome{}, err
	}

	// 7. Save the prompt files, intent.yaml and spec.yaml. A failed save deletes what was written.
	writtenFiles, err := service.saveAdoption(workflow, intent)
	if err != nil {
		return adoptmodels.AdoptOutcome{}, err
	}
	outcome := buildAdoptOutcome(request, kind, workflow, intent, writtenFiles)
	service.logger.Info("adopt saved", "spec_id", outcome.SpecID, "nodes", outcome.NodeCount, "assumptions", len(outcome.Assumptions), "findings", len(outcome.NotImported))

	// 8. Record the audit entry, then run L0 only. Phases stay unchanged.
	if err := service.appendAdoptAudit(outcome); err != nil {
		return outcome, err
	}
	return service.runAdoptVerification(ctx, outcome)
}

// findMissingAdoptDependency returns the name of the first nil dependency, or "".
func findMissingAdoptDependency(dependencies types.AdoptDependencies) string {
	checks := []struct {
		name      string
		isMissing bool
	}{
		{shared.DependencyNamePhaseService, dependencies.PhaseService == nil},
		{shared.DependencyNameSpecService, dependencies.SpecService == nil},
		{"SpecRepository", dependencies.SpecRepository == nil},
		{"IntentService", dependencies.IntentService == nil},
		{"IntentRepository", dependencies.IntentRepository == nil},
		{"FrameworkChangeService", dependencies.FrameworkChangeService == nil},
		{"VerifyService", dependencies.VerifyService == nil},
		{"ProfileService", dependencies.ProfileService == nil},
		{"CoreAdapter", dependencies.CoreAdapter == nil},
		{"EventSink", dependencies.EventSink == nil},
		{"SecretScanner", dependencies.SecretScanner == nil},
		{shared.DependencyNameProjectFileStore, dependencies.ProjectFileStore == nil},
		{"ForgeFileStore", dependencies.ForgeFileStore == nil},
		{"N8nNodeTypesJSON", len(dependencies.N8nNodeTypesJSON) == 0},
		{shared.DependencyNameLogger, dependencies.Logger == nil},
		{"CurrentTime", dependencies.CurrentTime == nil},
	}
	for _, check := range checks {
		if check.isMissing {
			return check.name
		}
	}
	return ""
}

// buildAdoptedWorkflow builds the workflow of an n8n file or a script and gives it its spec id and source name.
func (service *AdoptServiceImpl) buildAdoptedWorkflow(ctx context.Context, request types.AdoptRequest, kind string, sourceData []byte) (adoptmodels.AdoptedWorkflow, error) {
	fileName := path.Base(strings.ReplaceAll(request.SourcePath, `\`, "/"))
	specID := request.Name
	if specID == "" {
		specID = AdoptSpecID(adoptFileLabel(request.SourcePath))
	}
	if kind == AdoptKindScript {
		workflow, err := service.InferSpecFromScript(ctx, request.SourcePath, string(sourceData), specID)
		workflow.SourceName = fileName
		return workflow, err
	}
	workflow, err := ImportN8nWorkflow(sourceData, specID, service.catalog, service.redactText)
	if err != nil {
		return adoptmodels.AdoptedWorkflow{}, putPathIntoInvalidSource(err, request.SourcePath)
	}
	if workflow.SourceName == "" {
		workflow.SourceName = fileName
	} else if request.Name == "" {
		workflow.Spec.ID = AdoptSpecID(workflow.SourceName)
	}
	return workflow, nil
}

// putPathIntoInvalidSource writes the real file path into an ErrAdoptSourceInvalid from the importer.
func putPathIntoInvalidSource(err error, sourcePath string) error {
	var invalidSource *adopterrors.ErrAdoptSourceInvalid
	if !errors.As(err, &invalidSource) {
		return err
	}
	return adopterrors.NewErrAdoptSourceInvalid(sourcePath, invalidSource.Reason)
}

// buildCheckedAdoptedIntent builds the intent, gives it and the spec the target that signing will fix, and checks it.
func (service *AdoptServiceImpl) buildCheckedAdoptedIntent(workflow adoptmodels.AdoptedWorkflow, kind string) (*intakemodels.IntentContract, error) {
	intent := buildAdoptedIntent(workflow, kind)
	if err := service.giveContractAndSpecTheSigningTarget(intent, workflow.Spec); err != nil {
		return nil, err
	}
	return intent, service.guardAdoptedIntentIsValid(intent)
}

// giveContractAndSpecTheSigningTarget gives the contract the target that signing will fix and the spec the same one, so
// the first stage after signing does not refuse the spec (CheckSpecTarget). The spec then gets the rules of a new design.
func (service *AdoptServiceImpl) giveContractAndSpecTheSigningTarget(intent *intakemodels.IntentContract, spec *designmodels.WorkflowSpec) error {
	framework, _, err := service.frameworkChangeService.FrameworkToSign(intent)
	if err != nil {
		return err
	}
	intake.SetFramework(intent, framework)
	// Forge picked the framework, not the user, so the contract lists it as assumed like every other adopted guess.
	for index := range intent.Assumptions {
		if intent.Assumptions[index].Slot == intakemodels.FrameworkSlot {
			intent.Assumptions[index].Assumed = true
		}
	}
	specTarget := *intent.Target
	spec.Target = &specTarget
	// A missing approval policy is filled from the signed level, the same as a new design.
	policy := designmodels.HumanGatePolicyEveryRun
	if intent.Autonomy == intakemodels.AutonomyApproveFirstRuns || intent.Autonomy == intakemodels.AutonomyAutomatic {
		policy = designmodels.HumanGatePolicyFirstRuns
	}
	for index := range spec.Nodes {
		if spec.Nodes[index].Kind == designmodels.NodeKindHuman && spec.Nodes[index].Human != nil && spec.Nodes[index].Human.Policy == "" {
			spec.Nodes[index].Human.Policy = policy
		}
	}
	return nil
}

// buildAdoptedIntent builds the unsigned intent of §4.5. Every guessed field is listed as assumed.
func buildAdoptedIntent(workflow adoptmodels.AdoptedWorkflow, kind string) *intakemodels.IntentContract {
	goal := workflow.Goal
	if kind == AdoptKindN8n {
		goal = `Run the n8n workflow "` + workflow.SourceName + `" as the Forge workflow ` + workflow.Spec.ID
	}
	timezone := workflow.Timezone
	assumptions := dedupeAdoptAssumptions(workflow.Assumptions)
	assumptions = appendAdoptAssumption(assumptions, "intent.goal", goal)
	if timezone == "" {
		timezone = adoptDefaultTimezone
		assumptions = appendAdoptAssumption(assumptions, "intent.owner_timezone", timezone)
	}
	assumptions = appendAdoptAssumption(assumptions, "intent.autonomy", string(intakemodels.AutonomyDraftOnly))
	assumptions = appendAdoptAssumption(assumptions, "intent.success_criteria", adoptDefaultCriterionID)
	assumptions = appendAdoptAssumption(assumptions, "intent.budget", adoptDefaultBudgetText)
	assumptions = appendAdoptAssumption(assumptions, "intent.failure_policy", AdoptDefaultFailureNotify)
	return &intakemodels.IntentContract{
		SchemaVersion: intakemodels.CurrentIntentSchemaVersion,
		Goal:          goal,
		OwnerTimezone: timezone,
		Trigger:       intakemodels.IntentTrigger{Type: workflow.Spec.Trigger.Type, Cron: workflow.Spec.Trigger.Cron, Every: workflow.Spec.Trigger.Every},
		Autonomy:      intakemodels.AutonomyDraftOnly,
		SuccessCriteria: []intakemodels.SuccessCriterion{
			{ID: adoptDefaultCriterionID, Text: adoptDefaultSuccessText, Check: intakemodels.CriterionCheckDeterministic},
		},
		Budget:        intakemodels.IntentBudget{LLMUSDPerMonth: AdoptDefaultBudgetUSD},
		FailurePolicy: intakemodels.FailurePolicy{Notify: AdoptDefaultFailureNotify, On: []string{adoptDefaultFailureEvent}},
		Assumptions:   assumptions,
	}
}

// dedupeAdoptAssumptions keeps the first assumption of each slot.
func dedupeAdoptAssumptions(assumptions []intakemodels.Assumption) []intakemodels.Assumption {
	kept := []intakemodels.Assumption{}
	for _, assumption := range assumptions {
		kept = appendAdoptAssumption(kept, assumption.Slot, assumption.Value)
	}
	return kept
}

// appendAdoptAssumption adds an assumed value unless the slot is already there.
func appendAdoptAssumption(assumptions []intakemodels.Assumption, slot string, value string) []intakemodels.Assumption {
	for _, assumption := range assumptions {
		if assumption.Slot == slot {
			return assumptions
		}
	}
	return append(assumptions, intakemodels.Assumption{Slot: slot, Value: value, Assumed: true})
}

// saveAdoption writes the prompt files, then intent.yaml, then spec.yaml (R19).
// When a write fails it deletes every file this run wrote and returns ErrSavingAdoption naming the failed path.
func (service *AdoptServiceImpl) saveAdoption(workflow adoptmodels.AdoptedWorkflow, intent *intakemodels.IntentContract) ([]string, error) {
	writtenFiles := []string{}
	for _, prompt := range workflow.Prompts {
		if err := service.projectFileStore.WriteFile(prompt.Path, []byte(prompt.Text)); err != nil {
			return nil, service.failAdoptSave(prompt.Path, err, writtenFiles)
		}
		writtenFiles = append(writtenFiles, prompt.Path)
	}
	if err := service.intentRepository.SaveIntent(intent); err != nil {
		return nil, service.failAdoptSave(adoptIntentPath, err, writtenFiles)
	}
	writtenFiles = append(writtenFiles, adoptIntentPath)
	if err := service.specRepository.SaveSpec(adoptSpecFileName, workflow.Spec); err != nil {
		return nil, service.failAdoptSave(adoptSpecFileName, err, writtenFiles)
	}
	return append(writtenFiles, adoptSpecFileName), nil
}

// failAdoptSave logs the failure, deletes the files written so far and returns ErrSavingAdoption.
func (service *AdoptServiceImpl) failAdoptSave(failedPath string, saveError error, writtenFiles []string) error {
	service.logger.Error("adopt save failed", "path", failedPath, "error", saveError)
	for _, writtenFile := range writtenFiles {
		store := service.projectFileStore
		if writtenFile == adoptIntentPath || writtenFile == adoptSpecFileName {
			store = service.forgeFileStore
		}
		if err := store.DeleteFile(writtenFile); err != nil {
			service.logger.Error("adopt cleanup failed", "path", writtenFile, "error", err)
		}
	}
	return adopterrors.NewErrSavingAdoption(failedPath, saveError)
}

// buildAdoptOutcome collects what the command prints.
func buildAdoptOutcome(request types.AdoptRequest, kind string, workflow adoptmodels.AdoptedWorkflow, intent *intakemodels.IntentContract, writtenFiles []string) adoptmodels.AdoptOutcome {
	return adoptmodels.AdoptOutcome{
		SourcePath:   request.SourcePath,
		Kind:         kind,
		SourceName:   workflow.SourceName,
		SpecID:       workflow.Spec.ID,
		NodeCount:    len(workflow.Spec.Nodes),
		EdgeCount:    len(workflow.Spec.Edges),
		Assumptions:  intent.Assumptions,
		NotImported:  workflow.NotImported,
		WrittenFiles: writtenFiles,
	}
}

// appendAdoptAudit records the `adopted` audit entry (R20).
func (service *AdoptServiceImpl) appendAdoptAudit(outcome adoptmodels.AdoptOutcome) error {
	detail := adoptAuditDetail(outcome)
	return service.phaseService.AppendAudit(sharedmodels.AuditEntry{Kind: adoptAuditKind, Subject: outcome.SpecID, Detail: detail, By: adoptAuditAuthor})
}

// adoptAuditDetail writes "<kind>: <n> nodes, <a> assumptions, <u> not imported".
func adoptAuditDetail(outcome adoptmodels.AdoptOutcome) string {
	return fmt.Sprintf("%s: %d nodes, %d assumptions, %d not imported", outcome.Kind, outcome.NodeCount, len(outcome.Assumptions), len(outcome.NotImported))
}

// runAdoptVerification runs the first rung of the ladder (L0). Its error comes back unchanged, with the outcome (R21).
func (service *AdoptServiceImpl) runAdoptVerification(ctx context.Context, outcome adoptmodels.AdoptOutcome) (adoptmodels.AdoptOutcome, error) {
	verifyOutcome, err := service.verifyService.RunVerification(ctx, requests.VerifyRequest{TopLayer: adoptVerifyTopLayer})
	if verifyOutcome.Report != nil {
		outcome.VerifyVerdict = verifyOutcome.Report.Verdict
	}
	outcome.ReportPath = verifyOutcome.ReportPath
	return outcome, err
}
