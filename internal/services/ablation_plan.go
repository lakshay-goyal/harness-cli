package services

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/models"
	"harness_cli/internal/requests"
)

// ablationTopLayer is the highest verify layer the l1-only ablation runs.
const ablationTopLayer = "L1"

// ablationArgumentFlag is the forge exec flag that names an ablation (S75 R06).
const ablationArgumentFlag = "--ablation"

// ablationArgumentPosition is where the flag goes in a child argv: right after "<binary> exec" (S75 D14).
const ablationArgumentPosition = 2

// ablationSkippedResearchStep is what the no-research facet wrapper logs as skipped.
const ablationSkippedResearchStep = "research_facets"

// Texts the l1-only wrapper writes into the audit log, the gate note and the block reason (S75 R20, R21).
const (
	l1OnlyAuditSubject    = "verify"
	l1OnlyAuditDetail     = "L2, L3, L4 skipped: ablation l1-only; verify_thresholds decided on mandatory layers L0, L1"
	l1OnlyGateNoteFormat  = "ablated (l1-only): verdict %s on mandatory layers %s; L2, L3, L4 skipped (ablation)"
	l1OnlyBlockSuffix     = " (ablation l1-only): see the latest verify report"
	l1OnlyNoReportOutcome = "no_report"
	l1OnlyLayerSeparator  = ", "
)

// FindAblation returns the ablation with exactly this name, and false when there is none.
func FindAblation(name string) (models.Ablation, bool) {
	for _, ablation := range models.Ablations {
		if ablation.Name == name {
			return ablation, true
		}
	}
	return models.Ablation{}, false
}

// AblationNameList returns "no-research, l1-only" for messages.
func AblationNameList() string {
	names := []string{}
	for _, ablation := range models.Ablations {
		names = append(names, ablation.Name)
	}
	return strings.Join(names, ", ")
}

// CheckAblationName returns nil for "" or a known name, else ErrInvalidInput field "ablation".
func CheckAblationName(name string) error {
	if name == "" {
		return nil
	}
	if _, found := FindAblation(name); found {
		return nil
	}
	return newErrUnknownAblation()
}

// newErrUnknownAblation is the exit-2 error every unknown ablation name gets (S75 R02, D15).
func newErrUnknownAblation() error {
	return apperrors.NewErrInvalidInput("ablation", "must be one of "+AblationNameList())
}

// WithAblationArgument returns a new argv with "--ablation", name inserted after argv[1]; "" returns a copy.
// Never modifies argv. A shorter argv gets the flag at its end.
func WithAblationArgument(argv []string, name string) []string {
	result := make([]string, 0, len(argv)+2)
	if name == "" {
		return append(result, argv...)
	}
	position := ablationArgumentPosition
	if len(argv) < position {
		position = len(argv)
	}
	result = append(result, argv[:position]...)
	result = append(result, ablationArgumentFlag, name)
	return append(result, argv[position:]...)
}

// ABCandidateLabel returns "ab-candidate" for "" and "ab-candidate-<name>" otherwise.
func ABCandidateLabel(name string) string {
	if name == "" {
		return benchABLabelPrefix + models.ABArmCandidate
	}
	return models.ABCandidateLabelPrefix + name
}

// CapVerifyTopLayer returns a copy of request with TopLayer "L1" when it was "", "L2", "L3" or "L4".
// L0, L1 and values it does not know are kept, so the S54 request rule still refuses a bad value.
func CapVerifyTopLayer(request requests.VerifyRequest) requests.VerifyRequest {
	capped := request
	switch request.TopLayer {
	case "", models.LayerL2, models.LayerL3, models.LayerL4:
		capped.TopLayer = ablationTopLayer
	}
	return capped
}

// NoResearchServices are the services wiring builds with the no-research lint and traceability services (§8).
type NoResearchServices struct {
	GapService     GapService     // NewAblatedGapService(…, AblationNoResearch, …)
	DesignService  DesignService  // S80 NewDisclosingDesignService around NewDesignService with the no-research lint service
	FixLoopService FixLoopService // NewFixLoopService over a VerifyService built with the no-research lint and traceability services
}

// AblatedPipelineDependencies returns a copy of dependencies with only the services the ablation names replaced (R23).
// Every safety service (use policy, tool gate, effect gate, autonomy) stays the same instance (R35).
func AblatedPipelineDependencies(dependencies PipelineDependencies, name string, noResearch NoResearchServices) (PipelineDependencies, error) {
	ablated := dependencies
	switch name {
	case models.AblationNoResearch:
		if err := guardNoResearchServicesWired(noResearch); err != nil {
			return PipelineDependencies{}, err
		}
		ablated.ResearchFacetService = &researchSkippingFacetService{inner: dependencies.ResearchFacetService, logger: dependencies.Logger}
		ablated.GapService = noResearch.GapService
		ablated.DesignService = noResearch.DesignService
		ablated.FixLoopService = noResearch.FixLoopService
	case models.AblationL1Only:
		ablated.FixLoopService = &l1OnlyFixLoopService{inner: dependencies.FixLoopService, phaseService: dependencies.PhaseService, logger: dependencies.Logger}
	default:
		return PipelineDependencies{}, newErrUnknownAblation()
	}
	return ablated, nil
}

// NewAblatedPipelineServices builds one pipeline per name in models.Ablations (R24). S85 calls it once.
func NewAblatedPipelineServices(dependencies PipelineDependencies, settings PipelineSettings, noResearch NoResearchServices) (map[string]PipelineService, error) {
	pipelines := map[string]PipelineService{}
	for _, ablation := range models.Ablations {
		ablatedDependencies, err := AblatedPipelineDependencies(dependencies, ablation.Name, noResearch)
		if err != nil {
			return nil, err
		}
		pipelines[ablation.Name] = NewPipelineService(ablatedDependencies, settings)
	}
	return pipelines, nil
}

// guardNoResearchServicesWired refuses a no-research pipeline when wiring left one of its services out.
func guardNoResearchServicesWired(noResearch NoResearchServices) error {
	if noResearch.GapService == nil {
		return apperrors.NewErrAblationNotAvailable(models.AblationNoResearch, "gap service")
	}
	if noResearch.DesignService == nil {
		return apperrors.NewErrAblationNotAvailable(models.AblationNoResearch, "design service")
	}
	if noResearch.FixLoopService == nil {
		return apperrors.NewErrAblationNotAvailable(models.AblationNoResearch, "fix loop service")
	}
	return nil
}

// researchSkippingFacetService runs no research facet (R12).
type researchSkippingFacetService struct {
	inner  ResearchFacetService
	logger *slog.Logger
}

// RunFacets runs no facet and calls no agent: it logs the ablation and returns an empty claim list.
func (service *researchSkippingFacetService) RunFacets(ctx context.Context, intent *models.IntentContract) ([]models.Claim, error) {
	service.logger.Info("ablation applied", "ablation", models.AblationNoResearch, "skipped", ablationSkippedResearchStep)
	return []models.Claim{}, nil
}

// ResetFacets goes straight to the wrapped service.
func (service *researchSkippingFacetService) ResetFacets() error {
	return service.inner.ResetFacets()
}

// l1OnlyFixLoopService caps verify at L1 and decides the verify gate on that report (R19–R22).
type l1OnlyFixLoopService struct {
	inner        FixLoopService
	phaseService PhaseService
	logger       *slog.Logger
}

// VerifyUntilGreen runs verify up to L1 only and records the verify gate as ablated, never as a full pass.
func (service *l1OnlyFixLoopService) VerifyUntilGreen(ctx context.Context, request requests.VerifyRequest) (*models.VerifyReport, *models.BlockedReport, error) {
	// 1. Start verify, so a build that has not passed stops here.
	if err := service.phaseService.StartPhase(models.PhaseVerify); err != nil {
		return nil, nil, service.logL1OnlyFailure("starting verify under the l1-only ablation failed", err)
	}

	// 2. Run the wrapped loop with the ladder capped at L1.
	service.logger.Info("ablation applied", "ablation", models.AblationL1Only, "top_layer", ablationTopLayer)
	report, blocked, err := service.inner.VerifyUntilGreen(ctx, CapVerifyTopLayer(request))

	// 3. A cancelled run changes no phase.
	if isVerifyCancellation(err) {
		return report, blocked, err
	}

	// 4. A passing report decides the verify gate on its mandatory layers.
	if err == nil && isL1OnlyReportPassing(report) {
		return report, blocked, service.approveL1OnlyVerify(report)
	}

	// 5. Anything else blocks verify; the wrapped results are returned unchanged.
	service.blockL1OnlyVerify(report, err)
	return report, blocked, err
}

// RunFixLoop passes a copy whose verify request is capped at L1; it makes no phase call.
func (service *l1OnlyFixLoopService) RunFixLoop(ctx context.Context, fixLoopRequest FixLoopRequest) (FixLoopOutcome, error) {
	cappedRequest := fixLoopRequest
	cappedRequest.Verify = CapVerifyTopLayer(fixLoopRequest.Verify)
	return service.inner.RunFixLoop(ctx, cappedRequest)
}

// isL1OnlyReportPassing reports whether a report came back with the verdict pass or pass_with_warnings.
func isL1OnlyReportPassing(report *models.VerifyReport) bool {
	if report == nil {
		return false
	}
	return report.Verdict == models.VerdictPass || report.Verdict == models.VerdictPassWithWarnings
}

// approveL1OnlyVerify writes the audit entry, the ablated gate and completes verify, stopping at the first error.
func (service *l1OnlyFixLoopService) approveL1OnlyVerify(report *models.VerifyReport) error {
	if err := service.phaseService.AppendAudit(l1OnlyAuditEntry()); err != nil {
		return service.logL1OnlyFailure("writing the l1-only audit entry failed", err)
	}
	gate := models.GateRecord{
		Gate:      models.GateVerifyThresholds,
		Decision:  models.GateDecisionApproved,
		DecidedBy: models.GateDeciderVerifier,
		Note:      l1OnlyGateNote(report),
	}
	if err := service.phaseService.RecordGate(gate); err != nil {
		return service.logL1OnlyFailure("recording the ablated verify gate failed", err)
	}
	if err := service.phaseService.CompletePhase(models.PhaseVerify); err != nil {
		return service.logL1OnlyFailure("completing verify under the l1-only ablation failed", err)
	}
	return nil
}

// logL1OnlyFailure logs a failed phase call of the l1-only ablation and returns the error unchanged.
func (service *l1OnlyFixLoopService) logL1OnlyFailure(message string, err error) error {
	service.logger.Error(message, "ablation", models.AblationL1Only, "error", err)
	return err
}

// blockL1OnlyVerify writes the audit entry when a report came back and blocks verify. Failures are only logged,
// because the wrapped error is the one the caller must see.
func (service *l1OnlyFixLoopService) blockL1OnlyVerify(report *models.VerifyReport, verifyError error) {
	if report != nil {
		if err := service.phaseService.AppendAudit(l1OnlyAuditEntry()); err != nil {
			service.logger.Warn("could not write the l1-only audit entry", "error", err)
		}
	}
	reason := l1OnlyOutcomeText(report, verifyError) + l1OnlyBlockSuffix
	if err := service.phaseService.BlockPhase(models.PhaseVerify, reason); err != nil {
		service.logger.Warn("could not block verify after the l1-only run", "reason", reason, "error", err)
	}
}

// l1OnlyAuditEntry is the audit line that records which layers the l1-only ablation skipped.
func l1OnlyAuditEntry() models.AuditEntry {
	return models.AuditEntry{Kind: models.AuditKindAblationApplied, Subject: l1OnlyAuditSubject, Detail: l1OnlyAuditDetail, By: auditAuthorForge}
}

// l1OnlyGateNote names the verdict and the mandatory layers the gate was decided on.
func l1OnlyGateNote(report *models.VerifyReport) string {
	mandatoryLayers := strings.Join(report.MandatoryLayers, l1OnlyLayerSeparator)
	return fmt.Sprintf(l1OnlyGateNoteFormat, report.Verdict, mandatoryLayers)
}

// l1OnlyOutcomeText is the report's verdict, else the error's code, else "no_report".
func l1OnlyOutcomeText(report *models.VerifyReport, verifyError error) string {
	if report != nil {
		return report.Verdict
	}
	var codedError apperrors.ErrorCoder
	if errors.As(verifyError, &codedError) {
		return codedError.ErrorCode()
	}
	return l1OnlyNoReportOutcome
}
