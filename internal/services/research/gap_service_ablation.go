package research

import (
	"context"
	"log/slog"
	"time"

	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// ablatedResearchBrief is the brief.md the no-research ablation saves (S75 §4.4).
const ablatedResearchBrief = "# Research brief\n\nResearch was skipped by the ablation no-research. There are no claims, no reference steps and no gaps.\n"

// Texts the no-research gap service writes into the audit log and the gate note (S75 R14).
const (
	noResearchAuditSubject = "research"
	noResearchAuditDetail  = "research skipped by ablation no-research: 0 claims, 0 gaps; gaps_acknowledged decided by forge, not acknowledged by the user"
	noResearchGateNote     = "ablated (no-research): research skipped, zero gaps"
)

// noResearchGapService is the gap service of the no-research ablation: empty research, no agent call, and a
// gaps_acknowledged gate decided by Forge and marked as ablated. It reuses the S37 service's load helpers.
type noResearchGapService struct {
	gapService *gapService
}

// NewAblatedGapService returns a GapService that writes empty research artifacts and never calls an agent.
// Only models.AblationNoResearch is accepted; any other name returns ErrInvalidInput field "ablation".
func NewAblatedGapService(dependencies types.GapDependencies, ablation string, logger *slog.Logger, currentTime func() time.Time) (types.GapService, error) {
	if ablation != benchmodels.AblationNoResearch {
		return nil, shared.NewErrUnknownAblation()
	}
	plainGapService := &gapService{dependencies: dependencies, logger: logger, currentTime: currentTime}
	return &noResearchGapService{gapService: plainGapService}, nil
}

// AnalyzeGaps saves the empty reference.json, brief.md and gaps.json and returns the empty gap list.
func (service *noResearchGapService) AnalyzeGaps(ctx context.Context) (*researchmodels.GapList, error) {
	analysis, err := service.saveEmptyResearch()
	if err != nil {
		return nil, err
	}
	return analysis.Gaps, nil
}

// LoadOrAnalyzeGaps returns the saved analysis, or saves the empty research when none is saved or refresh is true.
func (service *noResearchGapService) LoadOrAnalyzeGaps(ctx context.Context, refresh bool) (types.GapAnalysis, error) {
	// 1. --refresh always writes the empty research again.
	if refresh {
		return service.saveEmptyResearch()
	}

	// 2. Without a saved gaps.json nothing was written yet, so write it now.
	savedGaps, found, err := service.gapService.findGapsForSignedTarget()
	if err != nil {
		return types.GapAnalysis{}, err
	}
	if !found {
		return service.saveEmptyResearch()
	}

	// 3. Otherwise show the saved analysis, exactly like S37.
	return service.loadSavedAnalysis(savedGaps)
}

// DecideGaps records the gaps_acknowledged gate as decided by Forge under the ablation; it asks the user nothing.
func (service *noResearchGapService) DecideGaps(prompter types.Prompter) error {
	// 1. Load the saved gaps; without gaps.json there is nothing to decide.
	gapList, err := service.gapService.loadGapsToDecide()
	if err != nil {
		return err
	}

	// 2. Refuse, changing nothing, when research has passed or real gaps were analysed.
	state, err := service.gapService.dependencies.PhaseService.CurrentState()
	if err != nil {
		return service.gapService.logGapFailure("reading the project state failed", err)
	}
	if err := guardAblatedGapsCanBeDecided(state, gapList); err != nil {
		return service.gapService.logGapFailure("the no-research ablation cannot decide research", err)
	}

	// 3. Write the audit entry, approve the gate as ablated and pass research, stopping at the first error.
	return service.approveNoResearchGate()
}

// LoadSavedGaps returns the saved gaps.json only (ErrResearchArtifactNotFound when missing).
func (service *noResearchGapService) LoadSavedGaps() (*researchmodels.GapList, error) {
	return service.gapService.loadGapsToDecide()
}

// saveEmptyResearch saves reference.json, brief.md and gaps.json, in that order, with no steps and no gaps.
func (service *noResearchGapService) saveEmptyResearch() (types.GapAnalysis, error) {
	reference := &researchmodels.ReferenceWorkflow{SchemaVersion: researchmodels.CurrentReferenceWorkflowSchemaVersion, Steps: []researchmodels.ReferenceStep{}}
	gapList := &researchmodels.GapList{SchemaVersion: researchmodels.CurrentGapListSchemaVersion, Gaps: []researchmodels.Gap{}}
	intent, err := service.gapService.dependencies.IntentService.GetIntent()
	if err != nil {
		return types.GapAnalysis{}, service.gapService.logGapFailure("loading the intent for the empty research failed", err)
	}
	reference.Target, gapList.Target = intent.Target, intent.Target
	if err := service.saveEmptyResearchFiles(reference, gapList); err != nil {
		return types.GapAnalysis{}, err
	}
	service.gapService.logger.Info("ablation applied", "ablation", benchmodels.AblationNoResearch, "skipped", "gap_analysis")
	return types.GapAnalysis{Reference: reference, Gaps: gapList, Claims: []researchmodels.Claim{}}, nil
}

// saveEmptyResearchFiles saves reference.json, then brief.md, then gaps.json (gaps last, as S37 D09), so a run that
// fails part way leaves no gaps.json and the next run writes all three again.
func (service *noResearchGapService) saveEmptyResearchFiles(reference *researchmodels.ReferenceWorkflow, gapList *researchmodels.GapList) error {
	researchRepository := service.gapService.dependencies.ResearchRepository
	if err := researchRepository.SaveReference(reference); err != nil {
		return service.gapService.logGapFailure("saving reference.json failed", researcherrors.NewErrSavingResearch(researchrepositories.ReferenceLocation(researchRepository), err))
	}
	if err := researchRepository.SaveBrief([]byte(ablatedResearchBrief)); err != nil {
		return service.gapService.logGapFailure("saving brief.md failed", researcherrors.NewErrSavingResearch(researchrepositories.ResearchBriefFile, err))
	}
	return service.gapService.saveDecidedGaps(gapList)
}

// loadSavedAnalysis loads reference.json and the cited claims that go with the saved gaps.json.
func (service *noResearchGapService) loadSavedAnalysis(savedGaps *researchmodels.GapList) (types.GapAnalysis, error) {
	reference, err := service.gapService.loadGapReference()
	if err != nil {
		return types.GapAnalysis{}, err
	}
	citedClaims, err := service.gapService.loadCitedGapClaims(reference, savedGaps)
	if err != nil {
		return types.GapAnalysis{}, err
	}
	researchPassed, err := service.gapService.researchHasPassed()
	if err != nil {
		return types.GapAnalysis{}, err
	}
	return types.GapAnalysis{Reference: reference, Gaps: savedGaps, Claims: citedClaims, ResearchPassed: researchPassed}, nil
}

// approveNoResearchGate appends the audit entry, records the ablated gate and completes research.
func (service *noResearchGapService) approveNoResearchGate() error {
	phaseService := service.gapService.dependencies.PhaseService
	auditEntry := sharedmodels.AuditEntry{Kind: benchmodels.AuditKindAblationApplied, Subject: noResearchAuditSubject, Detail: noResearchAuditDetail, By: shared.AuditAuthorForge}
	if err := phaseService.AppendAudit(auditEntry); err != nil {
		return service.gapService.logGapFailure("writing the no-research audit entry failed", err)
	}
	gate := sharedmodels.GateRecord{
		Gate:      sharedmodels.GateGapsAcknowledged,
		Decision:  sharedmodels.GateDecisionApproved,
		DecidedBy: sharedmodels.GateDeciderVerifier,
		Note:      noResearchGateNote,
	}
	if err := phaseService.RecordGate(gate); err != nil {
		return service.gapService.logGapFailure("recording the ablated research gate failed", err)
	}
	if err := phaseService.CompletePhase(sharedmodels.PhaseResearch); err != nil {
		return service.gapService.logGapFailure("completing research under the ablation failed", err)
	}
	return nil
}
