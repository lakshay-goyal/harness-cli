package verify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"strings"

	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/simulaterepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/shared"
)

// Fixed values of labelled eval cases (S79 §4.4).
const (
	acceptanceCaseIDHexLength   = 12
	labelHeldOutModulus         = 4 // same share as S40 HeldOutEveryNth
	maximumExpectationTextRunes = 500
	expectationTruncationSuffix = " … (truncated)"
)

// What ErrLoadingLabelEvalInputs names when the labels or the recorded node inputs cannot be read.
const (
	labelEvalWhatAcceptanceLabels = "acceptance labels"
	labelEvalWhatNodeInputs       = "node inputs"
)

// LabelEvalCaseService turns the user's acceptance labels into eval cases of the llm node behind each output.
type LabelEvalCaseService interface {
	// ExtendEvalSets adds or updates one eval case per usable label and returns what changed.
	ExtendEvalSets(ctx context.Context) (verifymodels.LabelEvalCaseResult, error)
}

type labelEvalCaseService struct {
	specService          design.SpecService
	acceptanceRepository verifyrepositories.AcceptanceRepository
	nodeInputReader      simulaterepositories.SimulationNodeInputReader
	evalRepository       verifyrepositories.EvalRepository
	secretScanner        shared.SecretScanner
	logger               *slog.Logger
}

// NewLabelEvalCaseService creates a LabelEvalCaseService. A nil secretScanner means NewSecretScanner().
func NewLabelEvalCaseService(
	specService design.SpecService,
	acceptanceRepository verifyrepositories.AcceptanceRepository,
	nodeInputReader simulaterepositories.SimulationNodeInputReader,
	evalRepository verifyrepositories.EvalRepository,
	secretScanner shared.SecretScanner,
	logger *slog.Logger,
) LabelEvalCaseService {
	return &labelEvalCaseService{
		specService:          specService,
		acceptanceRepository: acceptanceRepository,
		nodeInputReader:      nodeInputReader,
		evalRepository:       evalRepository,
		secretScanner:        secretScanner,
		logger:               logger,
	}
}

// labelledCaseCandidate is one label that became a case, before the case is merged into its node's eval set.
type labelledCaseCandidate struct {
	labelIndex     int // position among the used labels, so skips can be reported in file order
	label          verifymodels.AcceptanceLabel
	canonicalInput []byte
	evalCase       verifymodels.EvalCase
}

// labelledCaseNodePlan is a node's visible and held-out cases after the merge, and what changed in them.
type labelledCaseNodePlan struct {
	nodeID         string
	visibleCases   []verifymodels.EvalCase
	heldOutCases   []verifymodels.EvalCase
	visibleChanged bool
	heldOutChanged bool
	change         verifymodels.LabelEvalCaseNodeChange
	unchanged      int
}

// ExtendEvalSets turns every usable acceptance label into an eval case of the llm node behind the labelled output.
// Everything is read and planned before the first write, and a file is written only when it changed.
func (service *labelEvalCaseService) ExtendEvalSets(ctx context.Context) (verifymodels.LabelEvalCaseResult, error) {
	// 1. Read every acceptance label; without labels there is nothing to do.
	labels, err := service.acceptanceRepository.FindAcceptanceLabels()
	if err != nil {
		return verifymodels.LabelEvalCaseResult{}, service.labelsReadFailed(err)
	}
	if len(labels) == 0 {
		return verifymodels.LabelEvalCaseResult{}, nil
	}
	// 2. Keep only the labels of each simulation run's newest acceptance session.
	usedLabels := newestSessionLabels(labels)
	// 3. Load the spec, so each label can be traced back to its llm node.
	spec, err := service.specService.GetSpec("")
	if err != nil {
		return verifymodels.LabelEvalCaseResult{}, err
	}
	// 4. Turn each usable label into a candidate case; skipReasons remembers why the others were skipped.
	skipReasons := make([]string, len(usedLabels))
	candidates, err := service.buildCandidates(spec, usedLabels, skipReasons)
	if err != nil {
		return verifymodels.LabelEvalCaseResult{}, err
	}
	// 5. When several labels give the same case, keep the newest label.
	winners := pickWinningCases(candidates, skipReasons)
	// 6. Merge the cases into each node's visible and held-out eval sets, in memory only.
	plans, err := service.planNodeMerges(spec, winners, skipReasons)
	if err != nil {
		return verifymodels.LabelEvalCaseResult{}, err
	}
	// 7. Stop before the first write when the run was cancelled.
	if err := ctx.Err(); err != nil {
		return verifymodels.LabelEvalCaseResult{}, verifyerrors.NewErrLabelEvalCasesCancelled(err)
	}
	// 8. Write only the files that changed, in spec node order.
	if err := service.saveNodePlans(plans); err != nil {
		return verifymodels.LabelEvalCaseResult{}, err
	}
	// 9. Report and log the counts.
	result := buildLabelEvalCaseResult(labels, usedLabels, plans, skipReasons)
	service.logResult(labels, result)
	return result, nil
}

// labelsReadFailed turns a bad labels line into ErrAcceptanceLabelsCorrupt and any other failure into
// ErrLoadingLabelEvalInputs (R09).
func (service *labelEvalCaseService) labelsReadFailed(err error) error {
	service.logger.Error("could not read the acceptance labels", "error", err)
	var decodeError *verifyrepositories.AcceptanceDecodeError
	if errors.As(err, &decodeError) {
		return verifyerrors.NewErrAcceptanceLabelsCorrupt(decodeError.Path, decodeError.Line, decodeError.Err)
	}
	return verifyerrors.NewErrLoadingLabelEvalInputs(labelEvalWhatAcceptanceLabels, err)
}

// newestSessionLabels keeps, for each simulation run, the labels of its highest session, in file order (R10).
func newestSessionLabels(labels []verifymodels.AcceptanceLabel) []verifymodels.AcceptanceLabel {
	newestSessionByRun := map[string]int{}
	for _, label := range labels {
		if label.Session > newestSessionByRun[label.SimulationRunID] {
			newestSessionByRun[label.SimulationRunID] = label.Session
		}
	}
	usedLabels := []verifymodels.AcceptanceLabel{}
	for _, label := range labels {
		if label.Session == newestSessionByRun[label.SimulationRunID] {
			usedLabels = append(usedLabels, label)
		}
	}
	return usedLabels
}

// buildCandidates turns each used label into a candidate case, or writes its skip reason into skipReasons.
func (service *labelEvalCaseService) buildCandidates(spec *designmodels.WorkflowSpec, usedLabels []verifymodels.AcceptanceLabel, skipReasons []string) ([]labelledCaseCandidate, error) {
	candidates := []labelledCaseCandidate{}
	for index, label := range usedLabels {
		candidate, skipReason, err := service.candidateForLabel(spec, label)
		if err != nil {
			return nil, err
		}
		if skipReason != "" {
			skipReasons[index] = skipReason
			continue
		}
		candidate.labelIndex = index
		candidates = append(candidates, candidate)
	}
	return candidates, nil
}

// candidateForLabel checks one label, finds its llm node and that node's recorded input, and builds the case.
func (service *labelEvalCaseService) candidateForLabel(spec *designmodels.WorkflowSpec, label verifymodels.AcceptanceLabel) (labelledCaseCandidate, string, error) {
	if skipReason := guardLabelUsable(label); skipReason != "" {
		return labelledCaseCandidate{}, skipReason, nil
	}
	targetNodeID, skipReason := FindTargetLLMNode(spec, label.NodeID)
	if skipReason != "" {
		return labelledCaseCandidate{}, skipReason, nil
	}
	records, err := service.nodeInputReader.FindNodeInputs(label.SimulationRunID, label.FireRunID)
	if err != nil {
		return labelledCaseCandidate{}, "", service.nodeInputsReadFailed(err)
	}
	rawInput, skipReason := PickNodeInput(records, targetNodeID)
	if skipReason != "" {
		return labelledCaseCandidate{}, skipReason, nil
	}
	canonicalInput, err := CanonicalJSON(rawInput, service.secretScanner)
	if err != nil {
		return labelledCaseCandidate{}, "", service.nodeInputsReadFailed(err)
	}
	evalCase := BuildLabelledCase(label, targetNodeID, canonicalInput, service.secretScanner)
	return labelledCaseCandidate{label: label, canonicalInput: canonicalInput, evalCase: evalCase}, "", nil
}

// nodeInputsReadFailed returns an unreadable inputs line unchanged and wraps any other failure (R15).
func (service *labelEvalCaseService) nodeInputsReadFailed(err error) error {
	service.logger.Error("could not read the recorded node inputs", "error", err)
	var unreadableError *simulateerrors.ErrSimulationOutputUnreadable
	if errors.As(err, &unreadableError) {
		return err
	}
	return verifyerrors.NewErrLoadingLabelEvalInputs(labelEvalWhatNodeInputs, err)
}

// CanonicalJSON decodes an input (numbers kept exactly), redacts every string value at every depth, and encodes
// it with sorted keys, no spaces, no HTML escaping and no trailing newline (R17).
func CanonicalJSON(raw json.RawMessage, secretScanner shared.SecretScanner) ([]byte, error) {
	value, err := decodeJSONKeepingNumbers(raw)
	if err != nil {
		return nil, err
	}
	return encodeCanonicalJSON(redactJSONStrings(value, secretScanner))
}

// canonicalStoredInput is a stored case's input in canonical form without redaction (§4.5). Input that cannot be
// decoded is compared as it is.
func canonicalStoredInput(raw json.RawMessage) []byte {
	value, err := decodeJSONKeepingNumbers(raw)
	if err != nil {
		return raw
	}
	canonical, err := encodeCanonicalJSON(value)
	if err != nil {
		return raw
	}
	return canonical
}

// decodeJSONKeepingNumbers decodes JSON with UseNumber, so a large integer is never rounded through float64.
func decodeJSONKeepingNumbers(raw json.RawMessage) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, err
	}
	return value, nil
}

// redactJSONStrings replaces every string value (not object keys) with its redacted text, at every depth.
func redactJSONStrings(value any, secretScanner shared.SecretScanner) any {
	switch typedValue := value.(type) {
	case string:
		return shared.RedactText(typedValue, secretScanner)
	case map[string]any:
		for key, item := range typedValue {
			typedValue[key] = redactJSONStrings(item, secretScanner)
		}
		return typedValue
	case []any:
		for index, item := range typedValue {
			typedValue[index] = redactJSONStrings(item, secretScanner)
		}
		return typedValue
	default:
		return value
	}
}

// encodeCanonicalJSON writes a decoded value with sorted keys (encoding/json sorts map keys), no HTML escaping
// and no trailing newline.
func encodeCanonicalJSON(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}

// AcceptanceCaseIdentity returns the case id (acceptance- + 12 hex of the digest) and whether the case is held out
// (the digest's first byte is a multiple of 4), from the node id and the canonical input (R18).
func AcceptanceCaseIdentity(nodeID string, canonicalInput []byte) (string, bool) {
	digest := sha256.Sum256([]byte(nodeID + "\n" + string(canonicalInput)))
	caseID := verifymodels.AcceptanceEvalCaseIDPrefix + hex.EncodeToString(digest[:])[:acceptanceCaseIDHexLength]
	heldOut := digest[0]%labelHeldOutModulus == 0
	return caseID, heldOut
}

// BuildLabelledCase builds the eval case of one label for the target node (R19, §4.5).
func BuildLabelledCase(label verifymodels.AcceptanceLabel, targetNodeID string, canonicalInput []byte, secretScanner shared.SecretScanner) verifymodels.EvalCase {
	caseID, heldOut := AcceptanceCaseIdentity(targetNodeID, canonicalInput)
	category := verifymodels.EvalCategoryGolden
	if label.Kind == verifymodels.AcceptanceSampleKindEdge {
		category = verifymodels.EvalCategoryBoundary
	}
	return verifymodels.EvalCase{
		SchemaVersion: verifymodels.CurrentEvalCaseSchemaVersion,
		ID:            caseID,
		NodeID:        targetNodeID,
		Category:      category,
		Source:        verifymodels.EvalSourceUserExample,
		Input:         json.RawMessage(canonicalInput),
		Expectation:   buildExpectation(label, secretScanner),
		HeldOut:       heldOut,
		Label: &verifymodels.EvalCaseLabel{
			SimulationRunID: label.SimulationRunID,
			Session:         label.Session,
			SampleID:        label.SampleID,
			OutputID:        label.OutputID,
			FireRunID:       label.FireRunID,
			ProducerNodeID:  label.NodeID,
			Verdict:         label.Verdict,
			Reason:          shared.RedactText(label.Reason, secretScanner),
			LabeledAt:       label.LabeledAt,
		},
	}
}

// buildExpectation tells the judge what the user said about the output, and shows that output when there is one.
// The reason and the output are redacted again and each cut to 500 runes (§4.5).
func buildExpectation(label verifymodels.AcceptanceLabel, secretScanner shared.SecretScanner) string {
	opening := "User rejected this output: "
	if label.Verdict == verifymodels.AcceptanceVerdictPass {
		opening = "User accepted this output: "
	}
	expectation := opening + cutToExpectationLength(shared.RedactText(label.Reason, secretScanner))
	if strings.TrimSpace(label.Output) == "" {
		return expectation
	}
	return expectation + "\nOutput shown: " + cutToExpectationLength(shared.RedactText(label.Output, secretScanner))
}

// cutToExpectationLength keeps the first 500 runes of a text and marks a cut text with " … (truncated)".
func cutToExpectationLength(text string) string {
	runes := []rune(text)
	if len(runes) <= maximumExpectationTextRunes {
		return text
	}
	return string(runes[:maximumExpectationTextRunes]) + expectationTruncationSuffix
}

// pickWinningCases keeps one candidate per case id: the newest label wins (R20). Every loser is marked
// superseded in skipReasons. Winners keep the order in which their case id was first seen.
func pickWinningCases(candidates []labelledCaseCandidate, skipReasons []string) []labelledCaseCandidate {
	winners := []labelledCaseCandidate{}
	for _, candidate := range candidates {
		winnerIndex := candidateIndexByCaseID(winners, candidate.evalCase.ID)
		if winnerIndex < 0 {
			winners = append(winners, candidate)
			continue
		}
		if isNewerLabelCandidate(candidate, winners[winnerIndex]) {
			skipReasons[winners[winnerIndex].labelIndex] = verifymodels.LabelSkipSuperseded
			winners[winnerIndex] = candidate
			continue
		}
		skipReasons[candidate.labelIndex] = verifymodels.LabelSkipSuperseded
	}
	return winners
}

// candidateIndexByCaseID returns the index of the candidate with that case id, or -1.
func candidateIndexByCaseID(candidates []labelledCaseCandidate, caseID string) int {
	for index, candidate := range candidates {
		if candidate.evalCase.ID == caseID {
			return index
		}
	}
	return -1
}

// isNewerLabelCandidate compares the latest labeled_at (as an instant), then the higher session, then the
// later file position.
func isNewerLabelCandidate(candidate labelledCaseCandidate, current labelledCaseCandidate) bool {
	if !candidate.label.LabeledAt.Equal(current.label.LabeledAt) {
		return candidate.label.LabeledAt.After(current.label.LabeledAt)
	}
	if candidate.label.Session != current.label.Session {
		return candidate.label.Session > current.label.Session
	}
	return candidate.labelIndex > current.labelIndex
}

// planNodeMerges merges the winning cases into the eval sets of their nodes, in spec node order.
func (service *labelEvalCaseService) planNodeMerges(spec *designmodels.WorkflowSpec, winners []labelledCaseCandidate, skipReasons []string) ([]labelledCaseNodePlan, error) {
	plans := []labelledCaseNodePlan{}
	for _, node := range spec.Nodes {
		nodeCandidates := candidatesOfNode(winners, node.ID)
		if len(nodeCandidates) == 0 {
			continue
		}
		plan, err := service.planNodeMerge(node, nodeCandidates, skipReasons)
		if err != nil {
			return nil, err
		}
		plans = append(plans, plan)
	}
	return plans, nil
}

// candidatesOfNode returns the candidates whose case belongs to the node.
func candidatesOfNode(candidates []labelledCaseCandidate, nodeID string) []labelledCaseCandidate {
	nodeCandidates := []labelledCaseCandidate{}
	for _, candidate := range candidates {
		if candidate.evalCase.NodeID == nodeID {
			nodeCandidates = append(nodeCandidates, candidate)
		}
	}
	return nodeCandidates
}

// planNodeMerge reads one node's eval sets and merges its candidates into them. A node without a visible eval
// set is skipped and its file is not created, so S40 still generates the set (R22, D13).
func (service *labelEvalCaseService) planNodeMerge(node designmodels.SpecNode, candidates []labelledCaseCandidate, skipReasons []string) (labelledCaseNodePlan, error) {
	visiblePath, err := EvalSetPathForNode(node)
	if err != nil {
		return labelledCaseNodePlan{}, err
	}
	plan := labelledCaseNodePlan{nodeID: node.ID, change: verifymodels.LabelEvalCaseNodeChange{NodeID: node.ID, VisiblePath: visiblePath}}
	plan.visibleCases, err = service.evalRepository.FindEvalCases(visiblePath)
	if errors.Is(err, fs.ErrNotExist) {
		for _, candidate := range candidates {
			skipReasons[candidate.labelIndex] = verifymodels.LabelSkipNoEvalSet
		}
		return plan, nil
	}
	if err != nil {
		return labelledCaseNodePlan{}, service.evalSetReadFailed(visiblePath, err)
	}
	plan.heldOutCases, err = service.evalRepository.FindHeldOutCases(node.ID)
	if err != nil {
		return labelledCaseNodePlan{}, service.evalSetReadFailed(verifyrepositories.EvalHeldOutPath(node.ID), err)
	}
	for _, candidate := range candidates {
		mergeNodeCases(&plan, candidate, skipReasons)
	}
	return plan, nil
}

// evalSetReadFailed turns a bad eval set line into ErrEvalSetCorrupt and any other failure into
// ErrLoadingLabelEvalInputs naming the file (R22).
func (service *labelEvalCaseService) evalSetReadFailed(evalSetPath string, err error) error {
	service.logger.Error("could not read an eval set", "path", evalSetPath, "error", err)
	var decodeError *verifyrepositories.EvalDecodeError
	if errors.As(err, &decodeError) {
		return verifyerrors.NewErrEvalSetCorrupt(decodeError.Path, decodeError.Line, decodeError.Err.Error())
	}
	return verifyerrors.NewErrLoadingLabelEvalInputs(evalSetPath, err)
}

// mergeNodeCases merges one candidate into its node's plan (R23, R24). A stored case keeps its file and is
// replaced in place only when it changed; a new case is skipped when an existing case has the same input,
// else it is appended to the held-out or the visible cases, as its digest says.
func mergeNodeCases(plan *labelledCaseNodePlan, candidate labelledCaseCandidate, skipReasons []string) {
	newCase := candidate.evalCase
	if visibleIndex := evalCaseIndexByID(plan.visibleCases, newCase.ID); visibleIndex >= 0 {
		newCase.HeldOut = false
		if casesEqual(plan.visibleCases[visibleIndex], newCase) {
			plan.unchanged++
			return
		}
		plan.visibleCases[visibleIndex] = newCase
		plan.visibleChanged = true
		plan.change.VisibleUpdated++
		return
	}
	if heldOutIndex := evalCaseIndexByID(plan.heldOutCases, newCase.ID); heldOutIndex >= 0 {
		newCase.HeldOut = true
		if casesEqual(plan.heldOutCases[heldOutIndex], newCase) {
			plan.unchanged++
			return
		}
		plan.heldOutCases[heldOutIndex] = newCase
		plan.heldOutChanged = true
		plan.change.HeldOutUpdated++
		return
	}
	if hasCaseWithInput(plan.visibleCases, candidate.canonicalInput) || hasCaseWithInput(plan.heldOutCases, candidate.canonicalInput) {
		skipReasons[candidate.labelIndex] = verifymodels.LabelSkipDuplicateInput
		return
	}
	appendNewCase(plan, newCase)
}

// appendNewCase adds a new case at the end of the held-out cases when its digest holds it out, else at the end
// of the visible cases. A held-out case never reaches the visible file.
func appendNewCase(plan *labelledCaseNodePlan, newCase verifymodels.EvalCase) {
	if newCase.HeldOut {
		plan.heldOutCases = append(plan.heldOutCases, newCase)
		plan.heldOutChanged = true
		plan.change.HeldOutAdded++
		return
	}
	plan.visibleCases = append(plan.visibleCases, newCase)
	plan.visibleChanged = true
	plan.change.VisibleAdded++
}

// evalCaseIndexByID returns the index of the case with that id, or -1.
func evalCaseIndexByID(cases []verifymodels.EvalCase, caseID string) int {
	for index, evalCase := range cases {
		if evalCase.ID == caseID {
			return index
		}
	}
	return -1
}

// hasCaseWithInput reports whether a case's canonical input equals the given canonical input.
func hasCaseWithInput(cases []verifymodels.EvalCase, canonicalInput []byte) bool {
	for _, evalCase := range cases {
		if bytes.Equal(canonicalStoredInput(evalCase.Input), canonicalInput) {
			return true
		}
	}
	return false
}

// casesEqual reports whether two cases encode to the same JSON once each input is in canonical form (§4.5).
func casesEqual(storedCase verifymodels.EvalCase, newCase verifymodels.EvalCase) bool {
	storedCase.Input = canonicalStoredInput(storedCase.Input)
	newCase.Input = canonicalStoredInput(newCase.Input)
	storedJSON, storedErr := json.Marshal(storedCase)
	newJSON, newErr := json.Marshal(newCase)
	if storedErr != nil || newErr != nil {
		return false
	}
	return bytes.Equal(storedJSON, newJSON)
}

// saveNodePlans writes, node by node, the visible file and then the held-out file, each only when it changed.
// Files already saved stay saved when a later save fails (R26).
func (service *labelEvalCaseService) saveNodePlans(plans []labelledCaseNodePlan) error {
	for _, plan := range plans {
		if plan.visibleChanged {
			if err := service.evalRepository.SaveEvalCases(plan.change.VisiblePath, plan.visibleCases); err != nil {
				return service.savingFailed(plan.nodeID, err)
			}
		}
		if plan.heldOutChanged {
			if err := service.evalRepository.SaveHeldOutCases(plan.nodeID, plan.heldOutCases); err != nil {
				return service.savingFailed(plan.nodeID, err)
			}
		}
	}
	return nil
}

// savingFailed logs a failed save and returns ErrSavingLabelEvalCases with its cause.
func (service *labelEvalCaseService) savingFailed(nodeID string, err error) error {
	service.logger.Error("could not save labelled eval cases", "node_id", nodeID, "error", err)
	return verifyerrors.NewErrSavingLabelEvalCases(nodeID, err)
}

// buildLabelEvalCaseResult adds up the counts, lists the skips in label file order and the changed nodes in
// spec node order (R28).
func buildLabelEvalCaseResult(labels []verifymodels.AcceptanceLabel, usedLabels []verifymodels.AcceptanceLabel, plans []labelledCaseNodePlan, skipReasons []string) verifymodels.LabelEvalCaseResult {
	result := verifymodels.LabelEvalCaseResult{
		LabelsRead: len(labels),
		LabelsUsed: len(usedLabels),
		Skipped:    []verifymodels.LabelEvalCaseSkip{},
		Nodes:      []verifymodels.LabelEvalCaseNodeChange{},
	}
	for index, skipReason := range skipReasons {
		if skipReason == "" {
			continue
		}
		label := usedLabels[index]
		skip := verifymodels.LabelEvalCaseSkip{
			SimulationRunID: label.SimulationRunID,
			SampleID:        label.SampleID,
			Reason:          skipReason,
		}
		result.Skipped = append(result.Skipped, skip)
	}
	for _, plan := range plans {
		added := plan.change.VisibleAdded + plan.change.HeldOutAdded
		updated := plan.change.VisibleUpdated + plan.change.HeldOutUpdated
		result.Added += added
		result.AddedHeldOut += plan.change.HeldOutAdded
		result.Updated += updated
		result.Unchanged += plan.unchanged
		if added+updated > 0 {
			result.Nodes = append(result.Nodes, plan.change)
		}
	}
	return result
}

// logResult logs one info line of counts. It holds no input, output, reason or case id (R27).
func (service *labelEvalCaseService) logResult(labels []verifymodels.AcceptanceLabel, result verifymodels.LabelEvalCaseResult) {
	simulationRuns := map[string]bool{}
	for _, label := range labels {
		simulationRuns[label.SimulationRunID] = true
	}
	service.logger.Info("labelled eval cases merged",
		"simulation_runs", len(simulationRuns),
		"labels_read", result.LabelsRead,
		"labels_used", result.LabelsUsed,
		"added", result.Added,
		"added_held_out", result.AddedHeldOut,
		"updated", result.Updated,
		"unchanged", result.Unchanged,
		"skipped", len(result.Skipped),
	)
}
