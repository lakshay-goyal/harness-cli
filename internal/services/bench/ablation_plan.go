package bench

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/pipeline"
	"harness_cli/internal/services/research"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/services/verify"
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
		return benchABLabelPrefix + benchmodels.ABArmCandidate
	}
	return benchmodels.ABCandidateLabelPrefix + name
}

// CapVerifyTopLayer returns a copy of request with TopLayer "L1" when it was "", "L2", "L3" or "L4".
// L0, L1 and values it does not know are kept, so the S54 request rule still refuses a bad value.
func CapVerifyTopLayer(request requests.VerifyRequest) requests.VerifyRequest {
	capped := request
	switch request.TopLayer {
	case "", verifymodels.LayerL2, verifymodels.LayerL3, verifymodels.LayerL4:
		capped.TopLayer = ablationTopLayer
	}
	return capped
}

// NoResearchServices are the services wiring builds with the no-research lint and traceability services (§8).
type NoResearchServices struct {
	GapService     research.GapService   // NewAblatedGapService(…, AblationNoResearch, …)
	DesignService  design.DesignService  // S80 NewDisclosingDesignService around NewDesignService with the no-research lint service
	FixLoopService verify.FixLoopService // NewFixLoopService over a VerifyService built with the no-research lint and traceability services
}

// AblatedPipelineDependencies returns a copy of dependencies with only the services the ablation names replaced (R23).
// Every safety service (use policy, tool gate, effect gate, autonomy) stays the same instance (R35).
func AblatedPipelineDependencies(dependencies pipeline.PipelineDependencies, name string, noResearch NoResearchServices) (pipeline.PipelineDependencies, error) {
	ablated := dependencies
	switch name {
	case benchmodels.AblationNoResearch:
		if err := guardNoResearchServicesWired(noResearch); err != nil {
			return pipeline.PipelineDependencies{}, err
		}
		ablated.ResearchFacetService = &ResearchSkippingFacetService{Inner: dependencies.ResearchFacetService, Logger: dependencies.Logger}
		ablated.GapService = noResearch.GapService
		ablated.DesignService = noResearch.DesignService
		ablated.FixLoopService = noResearch.FixLoopService
	case benchmodels.AblationL1Only:
		ablated.FixLoopService = &L1OnlyFixLoopService{Inner: dependencies.FixLoopService, PhaseService: dependencies.PhaseService, Logger: dependencies.Logger}
	default:
		return pipeline.PipelineDependencies{}, shared.NewErrUnknownAblation()
	}
	return ablated, nil
}

// NewAblatedPipelineServices builds one pipeline per name in models.Ablations (R24). S85 calls it once.
func NewAblatedPipelineServices(dependencies pipeline.PipelineDependencies, settings pipeline.PipelineSettings, noResearch NoResearchServices) (map[string]pipeline.PipelineService, error) {
	pipelines := map[string]pipeline.PipelineService{}
	for _, ablation := range benchmodels.Ablations {
		ablatedDependencies, err := AblatedPipelineDependencies(dependencies, ablation.Name, noResearch)
		if err != nil {
			return nil, err
		}
		pipelines[ablation.Name] = pipeline.NewPipelineService(ablatedDependencies, settings)
	}
	return pipelines, nil
}

// guardNoResearchServicesWired refuses a no-research pipeline when wiring left one of its services out.
func guardNoResearchServicesWired(noResearch NoResearchServices) error {
	if noResearch.GapService == nil {
		return bencherrors.NewErrAblationNotAvailable(benchmodels.AblationNoResearch, "gap service")
	}
	if noResearch.DesignService == nil {
		return bencherrors.NewErrAblationNotAvailable(benchmodels.AblationNoResearch, "design service")
	}
	if noResearch.FixLoopService == nil {
		return bencherrors.NewErrAblationNotAvailable(benchmodels.AblationNoResearch, "fix loop service")
	}
	return nil
}

// ResearchSkippingFacetService runs no research facet (R12).
type ResearchSkippingFacetService struct {
	Inner  research.ResearchFacetService
	Logger *slog.Logger
}

// RunFacets runs no facet and calls no agent: it logs the ablation and returns an empty claim list.
func (service *ResearchSkippingFacetService) RunFacets(ctx context.Context, intent *intakemodels.IntentContract) ([]researchmodels.Claim, error) {
	service.Logger.Info("ablation applied", "ablation", benchmodels.AblationNoResearch, "skipped", ablationSkippedResearchStep)
	return []researchmodels.Claim{}, nil
}

// ResetFacets goes straight to the wrapped service.
func (service *ResearchSkippingFacetService) ResetFacets() error {
	return service.Inner.ResetFacets()
}

// L1OnlyFixLoopService caps verify at L1 and decides the verify gate on that report (R19–R22).
type L1OnlyFixLoopService struct {
	Inner        verify.FixLoopService
	PhaseService shared.PhaseService
	Logger       *slog.Logger
}

// VerifyUntilGreen runs verify up to L1 only and records the verify gate as ablated, never as a full pass.
func (service *L1OnlyFixLoopService) VerifyUntilGreen(ctx context.Context, request requests.VerifyRequest) (*verifymodels.VerifyReport, *verifymodels.BlockedReport, error) {
	// 1. Start verify, so a build that has not passed stops here.
	if err := service.PhaseService.StartPhase(sharedmodels.PhaseVerify); err != nil {
		return nil, nil, service.logL1OnlyFailure("starting verify under the l1-only ablation failed", err)
	}

	// 2. Run the wrapped loop with the ladder capped at L1.
	service.Logger.Info("ablation applied", "ablation", benchmodels.AblationL1Only, "top_layer", ablationTopLayer)
	report, blocked, err := service.Inner.VerifyUntilGreen(ctx, CapVerifyTopLayer(request))

	// 3. A cancelled run changes no phase.
	if verify.IsVerifyCancellation(err) {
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
func (service *L1OnlyFixLoopService) RunFixLoop(ctx context.Context, fixLoopRequest verify.FixLoopRequest) (verify.FixLoopOutcome, error) {
	cappedRequest := fixLoopRequest
	cappedRequest.Verify = CapVerifyTopLayer(fixLoopRequest.Verify)
	return service.Inner.RunFixLoop(ctx, cappedRequest)
}

// isL1OnlyReportPassing reports whether a report came back with the verdict pass or pass_with_warnings.
func isL1OnlyReportPassing(report *verifymodels.VerifyReport) bool {
	if report == nil {
		return false
	}
	return report.Verdict == verifymodels.VerdictPass || report.Verdict == verifymodels.VerdictPassWithWarnings
}

// approveL1OnlyVerify writes the audit entry, the ablated gate and completes verify, stopping at the first error.
func (service *L1OnlyFixLoopService) approveL1OnlyVerify(report *verifymodels.VerifyReport) error {
	if err := service.PhaseService.AppendAudit(l1OnlyAuditEntry()); err != nil {
		return service.logL1OnlyFailure("writing the l1-only audit entry failed", err)
	}
	gate := sharedmodels.GateRecord{
		Gate:      sharedmodels.GateVerifyThresholds,
		Decision:  sharedmodels.GateDecisionApproved,
		DecidedBy: sharedmodels.GateDeciderVerifier,
		Note:      l1OnlyGateNote(report),
	}
	if err := service.PhaseService.RecordGate(gate); err != nil {
		return service.logL1OnlyFailure("recording the ablated verify gate failed", err)
	}
	if err := service.PhaseService.CompletePhase(sharedmodels.PhaseVerify); err != nil {
		return service.logL1OnlyFailure("completing verify under the l1-only ablation failed", err)
	}
	return nil
}

// logL1OnlyFailure logs a failed phase call of the l1-only ablation and returns the error unchanged.
func (service *L1OnlyFixLoopService) logL1OnlyFailure(message string, err error) error {
	service.Logger.Error(message, "ablation", benchmodels.AblationL1Only, "error", err)
	return err
}

// blockL1OnlyVerify writes the audit entry when a report came back and blocks verify. Failures are only logged,
// because the wrapped error is the one the caller must see.
func (service *L1OnlyFixLoopService) blockL1OnlyVerify(report *verifymodels.VerifyReport, verifyError error) {
	if report != nil {
		if err := service.PhaseService.AppendAudit(l1OnlyAuditEntry()); err != nil {
			service.Logger.Warn("could not write the l1-only audit entry", "error", err)
		}
	}
	reason := l1OnlyOutcomeText(report, verifyError) + l1OnlyBlockSuffix
	if err := service.PhaseService.BlockPhase(sharedmodels.PhaseVerify, reason); err != nil {
		service.Logger.Warn("could not block verify after the l1-only run", "reason", reason, "error", err)
	}
}

// l1OnlyAuditEntry is the audit line that records which layers the l1-only ablation skipped.
func l1OnlyAuditEntry() sharedmodels.AuditEntry {
	return sharedmodels.AuditEntry{Kind: benchmodels.AuditKindAblationApplied, Subject: l1OnlyAuditSubject, Detail: l1OnlyAuditDetail, By: shared.AuditAuthorForge}
}

// l1OnlyGateNote names the verdict and the mandatory layers the gate was decided on.
func l1OnlyGateNote(report *verifymodels.VerifyReport) string {
	mandatoryLayers := strings.Join(report.MandatoryLayers, l1OnlyLayerSeparator)
	return fmt.Sprintf(l1OnlyGateNoteFormat, report.Verdict, mandatoryLayers)
}

// l1OnlyOutcomeText is the report's verdict, else the error's code, else "no_report".
func l1OnlyOutcomeText(report *verifymodels.VerifyReport, verifyError error) string {
	if report != nil {
		return report.Verdict
	}
	var codedError sharederrors.ErrorCoder
	if errors.As(verifyError, &codedError) {
		return codedError.ErrorCode()
	}
	return l1OnlyNoReportOutcome
}
