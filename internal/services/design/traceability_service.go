package design

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"strings"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
)

// Cover ids the matrix uses. S48 and S54 can name them.
const (
	NodeTestCoverPrefix  = "L1:"                // + node id
	SimulationCoverID    = "L3:simulation"      // the L3 ledger assertions
	HolisticJudgeCoverID = "L4:holistic_judge"  // the holistic judge answers per criterion
	ClaimReferencePrefix = "research://claims/" // S05 rate_limit format
)

// Layer notes with fixed text (spec §4.4, R12, R14).
const (
	traceabilityNoCriteriaNote  = "the intent has no success criteria, so nothing can be traced"
	traceabilityMissingGapsNote = "research/gaps.json is missing, so adopted gaps were not re-checked"
	traceabilityNoResearchNote  = "ablated (no-research): adopted gaps were not re-checked against research" // S75 R18
)

// TraceabilityService builds, scores and saves the L4 traceability matrix (PRD §10.4).
type TraceabilityService interface {
	// BuildMatrix builds the matrix from the intent and the spec with no evidence (all unknown) and saves it.
	BuildMatrix(ctx context.Context) (*designmodels.TraceabilityMatrix, error)
	// ScoreMatrix rebuilds the matrix, scores it from the evidence, re-checks adopted gaps, saves it and returns the result.
	ScoreMatrix(ctx context.Context, evidence TraceabilityEvidence) (TraceabilityOutcome, error)
}

// TraceabilityEvidence is what the lower layers and the holistic judge found. A nil layer was not run.
type TraceabilityEvidence struct {
	NodeTests  *verifymodels.LayerResult // L1 (S42): Nodes
	Simulation *verifymodels.LayerResult // L3 (S44)
	Judge      *verifymodels.LayerResult // holistic judge (S48): Criteria
}

// GapCheck is the L4 re-check of one adopted or pending research gap.
type GapCheck struct {
	GapID   string
	Status  sharedmodels.CheckStatus
	NodeIDs []string // implementing nodes, spec order; empty when none
	Note    string   // empty when Status is pass
}

// TraceabilityOutcome is the scored matrix, the gap checks and the L4 traceability layer part.
type TraceabilityOutcome struct {
	Matrix    *designmodels.TraceabilityMatrix
	GapChecks []GapCheck
	Layer     verifymodels.LayerResult // Status, Criteria, Notes only
}

type traceabilityService struct {
	intentService          intake.IntentService
	specService            SpecService
	researchRepository     researchrepositories.ResearchRepository
	traceabilityRepository designrepositories.TraceabilityRepository
	logger                 *slog.Logger
	ablation               string // "" = none; no-research adds the R18 note (S75)
}

// NewTraceabilityService builds the service. It needs no clock: the matrix holds no time.
func NewTraceabilityService(
	intentService intake.IntentService,
	specService SpecService,
	researchRepository researchrepositories.ResearchRepository,
	traceabilityRepository designrepositories.TraceabilityRepository,
	logger *slog.Logger,
) TraceabilityService {
	return NewAblatedTraceabilityService(intentService, specService, researchRepository, traceabilityRepository, logger, "")
}

// NewAblatedTraceabilityService is NewTraceabilityService plus the R18 note for no-research (S75).
func NewAblatedTraceabilityService(intentService intake.IntentService, specService SpecService,
	researchRepository researchrepositories.ResearchRepository, traceabilityRepository designrepositories.TraceabilityRepository,
	logger *slog.Logger, ablation string) TraceabilityService {
	return &traceabilityService{
		intentService:          intentService,
		specService:            specService,
		researchRepository:     researchRepository,
		traceabilityRepository: traceabilityRepository,
		logger:                 logger,
		ablation:               ablation,
	}
}

// BuildMatrix maps every success criterion to the nodes, tests and judge that cover it, before any evidence exists.
func (service *traceabilityService) BuildMatrix(ctx context.Context) (*designmodels.TraceabilityMatrix, error) {
	// 1. Stop at once when the caller has already given up.
	if err := guardTraceabilityContextNotDone(ctx); err != nil {
		return nil, err
	}
	// 2. Load the intent and the spec; their errors already carry exit codes.
	intent, spec, err := service.loadIntentAndSpec()
	if err != nil {
		return nil, err
	}
	// 3. Build the covers. With no evidence yet, every test, judge and criterion is unknown.
	matrix := &designmodels.TraceabilityMatrix{
		SchemaVersion: designmodels.CurrentTraceabilitySchemaVersion,
		Criteria:      buildTracedCriteria(intent, spec),
	}
	// 4. Save the matrix as traceability.json and log it.
	if err := service.saveMatrix(matrix, sharedmodels.CheckStatusUnknown, 0); err != nil {
		return nil, err
	}
	return matrix, nil
}

// ScoreMatrix answers L4's "does it meet the user's expectation?": it scores every criterion from the evidence,
// re-checks the adopted research gaps and saves the scored matrix.
func (service *traceabilityService) ScoreMatrix(ctx context.Context, evidence TraceabilityEvidence) (TraceabilityOutcome, error) {
	// 1. Stop at once when the caller has already given up.
	if err := guardTraceabilityContextNotDone(ctx); err != nil {
		return TraceabilityOutcome{}, err
	}
	// 2. Load the intent, the spec and the research gap list (a missing gap list is allowed).
	intent, spec, err := service.loadIntentAndSpec()
	if err != nil {
		return TraceabilityOutcome{}, err
	}
	gapList, gapListFound, err := service.loadGapList()
	if err != nil {
		return TraceabilityOutcome{}, err
	}
	// 3. Rebuild the covers from the current intent and spec, so the matrix never goes stale.
	tracedCriteria := buildTracedCriteria(intent, spec)
	// 4. Score every criterion from the node tests, the simulation and the holistic judge.
	scoredCriteria, criterionResults := scoreTracedCriteria(tracedCriteria, evidence)
	// 5. Re-check every adopted or pending research gap.
	gapChecks := checkGaps(gapList, spec, evidence)
	// 6. Collect the notes and the status of this part of the L4 layer.
	layer := buildTraceabilityLayer(intent, spec, criterionResults, gapChecks, gapListFound)
	layer = addNoResearchTraceabilityNote(layer, service.ablation)
	// 7. Save the scored matrix as traceability.json and log it.
	matrix := &designmodels.TraceabilityMatrix{
		SchemaVersion: designmodels.CurrentTraceabilitySchemaVersion,
		Criteria:      scoredCriteria,
	}
	if err := service.saveMatrix(matrix, layer.Status, len(gapChecks)); err != nil {
		return TraceabilityOutcome{}, err
	}
	return TraceabilityOutcome{Matrix: matrix, GapChecks: gapChecks, Layer: layer}, nil
}

// loadIntentAndSpec loads the intent and the default spec, returning their errors unchanged.
func (service *traceabilityService) loadIntentAndSpec() (*intakemodels.IntentContract, *designmodels.WorkflowSpec, error) {
	intent, err := service.intentService.GetIntent()
	if err != nil {
		return nil, nil, err
	}
	spec, err := service.specService.GetSpec("")
	if err != nil {
		return nil, nil, err
	}
	return intent, spec, nil
}

// loadGapList loads research/gaps.json. The bool is false when the file is missing, which is not an error.
func (service *traceabilityService) loadGapList() (*researchmodels.GapList, bool, error) {
	gapList, err := service.researchRepository.FindGaps()
	if err == nil {
		return gapList, true, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return &researchmodels.GapList{Gaps: []researchmodels.Gap{}}, false, nil
	}
	service.logger.Error("loading research gaps failed", "file", researchrepositories.ResearchGapsFile, "error", err)
	var corruptError *researcherrors.ErrResearchFileCorrupt
	var unsupportedError *researcherrors.ErrUnsupportedResearchVersion
	if errors.As(err, &corruptError) || errors.As(err, &unsupportedError) {
		return nil, false, err
	}
	return nil, false, researcherrors.NewErrLoadingResearch(researchrepositories.ResearchGapsFile, err)
}

// buildTracedCriteria builds one traced criterion per intent success criterion, in intent order, with no evidence.
func buildTracedCriteria(intent *intakemodels.IntentContract, spec *designmodels.WorkflowSpec) []designmodels.TracedCriterion {
	tracedCriteria := []designmodels.TracedCriterion{}
	for _, criterion := range intent.SuccessCriteria {
		tracedCriteria = append(tracedCriteria, designmodels.TracedCriterion{
			ID:     criterion.ID,
			Text:   criterion.Text,
			Covers: buildTraceabilityCovers(criterion, spec),
			Status: sharedmodels.CheckStatusUnknown,
		})
	}
	return tracedCriteria
}

// buildTraceabilityCovers lists, in order: node covers, L1 node-test covers, the simulation cover and the judge cover.
func buildTraceabilityCovers(criterion intakemodels.SuccessCriterion, spec *designmodels.WorkflowSpec) []designmodels.CoverRef {
	coveringNodes := nodesCoveringCriterion(criterion.ID, spec)
	covers := []designmodels.CoverRef{}
	for _, node := range coveringNodes {
		// A node cover only says the node exists, so it is always pass.
		covers = append(covers, designmodels.CoverRef{Kind: designmodels.CoverKindNode, ID: node.ID, Status: sharedmodels.CheckStatusPass})
	}
	for _, node := range coveringNodes {
		if hasVerifyBlock(node) {
			covers = append(covers, newUnknownCover(designmodels.CoverKindTest, NodeTestCoverPrefix+node.ID))
		}
	}
	if isCheckedBySimulation(criterion) {
		covers = append(covers, newUnknownCover(designmodels.CoverKindTest, SimulationCoverID))
	}
	covers = append(covers, newUnknownCover(designmodels.CoverKindJudge, HolisticJudgeCoverID))
	return covers
}

// nodesCoveringCriterion returns the spec nodes, in spec order, whose covers list the criterion id.
// A node that lists the id twice is returned once.
func nodesCoveringCriterion(criterionID string, spec *designmodels.WorkflowSpec) []designmodels.SpecNode {
	coveringNodes := []designmodels.SpecNode{}
	for _, node := range spec.Nodes {
		if containsTraceabilityText(node.Covers, criterionID) {
			coveringNodes = append(coveringNodes, node)
		}
	}
	return coveringNodes
}

// newUnknownCover is a test or judge cover that has no evidence yet.
func newUnknownCover(kind string, coverID string) designmodels.CoverRef {
	return designmodels.CoverRef{Kind: kind, ID: coverID, Status: sharedmodels.CheckStatusUnknown}
}

// scoreTracedCriteria scores every criterion and returns the scored criteria with their layer results.
func scoreTracedCriteria(tracedCriteria []designmodels.TracedCriterion, evidence TraceabilityEvidence) ([]designmodels.TracedCriterion, []verifymodels.CriterionResult) {
	scoredCriteria := []designmodels.TracedCriterion{}
	criterionResults := []verifymodels.CriterionResult{}
	for _, criterion := range tracedCriteria {
		scoredCriterion, criterionResult := scoreCriterion(criterion, evidence)
		scoredCriteria = append(scoredCriteria, scoredCriterion)
		criterionResults = append(criterionResults, criterionResult)
	}
	return scoredCriteria, criterionResults
}

// scoreCriterion sets every cover from its evidence, then the criterion status and its one note.
func scoreCriterion(criterion designmodels.TracedCriterion, evidence TraceabilityEvidence) (designmodels.TracedCriterion, verifymodels.CriterionResult) {
	scoredCovers := []designmodels.CoverRef{}
	judgeNote := ""
	for _, cover := range criterion.Covers {
		switch {
		case cover.Kind == designmodels.CoverKindNode:
			// The node exists: nothing to score.
		case cover.Kind == designmodels.CoverKindJudge:
			cover.Status, judgeNote = judgeCriterion(criterion.ID, evidence)
		case cover.ID == SimulationCoverID:
			cover.Status = simulationStatus(evidence)
		default:
			cover.Status = nodeTestStatus(strings.TrimPrefix(cover.ID, NodeTestCoverPrefix), evidence)
		}
		scoredCovers = append(scoredCovers, cover)
	}
	criterion.Covers = scoredCovers
	criterion.Status = traceabilityCriterionStatus(criterion)
	criterionResult := verifymodels.CriterionResult{
		ID:     criterion.ID,
		Status: criterion.Status,
		Note:   traceabilityCriterionNote(criterion, judgeNote),
	}
	return criterion, criterionResult
}

// nodeTestStatus is the L1 status of the first result for the node; missing or skipped evidence is unknown.
func nodeTestStatus(nodeID string, evidence TraceabilityEvidence) sharedmodels.CheckStatus {
	if evidence.NodeTests == nil {
		return sharedmodels.CheckStatusUnknown
	}
	for _, nodeResult := range evidence.NodeTests.Nodes {
		if nodeResult.ID == nodeID {
			return unknownWhenSkipped(shared.NormalizeCheckStatus(nodeResult.Status))
		}
	}
	return sharedmodels.CheckStatusUnknown
}

// simulationStatus is the effective L3 status, counting failed children; missing or skipped L3 is unknown.
func simulationStatus(evidence TraceabilityEvidence) sharedmodels.CheckStatus {
	if evidence.Simulation == nil {
		return sharedmodels.CheckStatusUnknown
	}
	return unknownWhenSkipped(shared.EffectiveLayerStatus(*evidence.Simulation))
}

// judgeCriterion is the holistic judge's status and note for the first entry with the criterion id.
func judgeCriterion(criterionID string, evidence TraceabilityEvidence) (sharedmodels.CheckStatus, string) {
	if evidence.Judge == nil {
		return sharedmodels.CheckStatusUnknown, ""
	}
	for _, judgeResult := range evidence.Judge.Criteria {
		if judgeResult.ID == criterionID {
			return unknownWhenSkipped(shared.NormalizeCheckStatus(judgeResult.Status)), judgeResult.Note
		}
	}
	return sharedmodels.CheckStatusUnknown, ""
}

// unknownWhenSkipped turns skipped into unknown: evidence that was not gathered is never a pass.
func unknownWhenSkipped(status sharedmodels.CheckStatus) sharedmodels.CheckStatus {
	if status == sharedmodels.CheckStatusSkipped {
		return sharedmodels.CheckStatusUnknown
	}
	return status
}

// buildTraceabilityLayer collects the criterion results, the notes in R14 order and the combined status.
func buildTraceabilityLayer(intent *intakemodels.IntentContract, spec *designmodels.WorkflowSpec, criterionResults []verifymodels.CriterionResult, gapChecks []GapCheck, gapListFound bool) verifymodels.LayerResult {
	notes := []string{}
	statuses := []sharedmodels.CheckStatus{}
	if len(intent.SuccessCriteria) == 0 {
		notes = append(notes, traceabilityNoCriteriaNote)
		statuses = append(statuses, sharedmodels.CheckStatusUnknown)
	}
	for _, criterionResult := range criterionResults {
		statuses = append(statuses, criterionResult.Status)
	}
	for _, gapCheck := range gapChecks {
		statuses = append(statuses, gapCheck.Status)
		if gapCheck.Note != "" {
			notes = append(notes, gapCheck.Note)
		}
	}
	warningNotes := orphanCoverNotes(intent, spec)
	if !gapListFound {
		warningNotes = append([]string{traceabilityMissingGapsNote}, warningNotes...)
	}
	for _, warningNote := range warningNotes {
		notes = append(notes, warningNote)
		statuses = append(statuses, sharedmodels.CheckStatusWarn)
	}
	return verifymodels.LayerResult{Status: shared.CombineCheckStatuses(statuses), Criteria: criterionResults, Notes: notes}
}

// addNoResearchTraceabilityNote adds the S75 R18 note as a warning under no-research, so L4 never passes only
// because research was skipped. Any other ablation returns the layer unchanged.
func addNoResearchTraceabilityNote(layer verifymodels.LayerResult, ablation string) verifymodels.LayerResult {
	if ablation != benchmodels.AblationNoResearch {
		return layer
	}
	layer.Notes = append(layer.Notes, traceabilityNoResearchNote)
	layer.Status = shared.CombineCheckStatuses([]sharedmodels.CheckStatus{layer.Status, sharedmodels.CheckStatusWarn})
	return layer
}

// orphanCoverNotes reports, once per node and id, every node that covers an id the intent does not define.
func orphanCoverNotes(intent *intakemodels.IntentContract, spec *designmodels.WorkflowSpec) []string {
	definedCriterionIDs := []string{}
	for _, criterion := range intent.SuccessCriteria {
		definedCriterionIDs = append(definedCriterionIDs, criterion.ID)
	}
	notes := []string{}
	for _, node := range spec.Nodes {
		reportedIDs := []string{}
		for _, coveredID := range node.Covers {
			if containsTraceabilityText(definedCriterionIDs, coveredID) || containsTraceabilityText(reportedIDs, coveredID) {
				continue
			}
			reportedIDs = append(reportedIDs, coveredID)
			notes = append(notes, "node "+node.ID+" covers "+coveredID+", which the intent does not define")
		}
	}
	return notes
}

// saveMatrix writes traceability.json; a failed write is logged and becomes ErrSavingTraceability.
func (service *traceabilityService) saveMatrix(matrix *designmodels.TraceabilityMatrix, status sharedmodels.CheckStatus, gapCheckCount int) error {
	if err := service.traceabilityRepository.SaveMatrix(matrix); err != nil {
		service.logger.Error("saving traceability matrix failed", "file", designrepositories.TraceabilityFile, "error", err)
		return designerrors.NewErrSavingTraceability(err)
	}
	service.logger.Info("traceability matrix saved",
		"criteria", len(matrix.Criteria), "status", string(status), "gap_checks", gapCheckCount)
	return nil
}

// containsTraceabilityText reports whether the list holds the exact text.
func containsTraceabilityText(texts []string, wantedText string) bool {
	for _, text := range texts {
		if text == wantedText {
			return true
		}
	}
	return false
}
