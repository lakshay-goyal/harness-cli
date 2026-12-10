package verify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/config"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/shared"
)

// Limits of the evidence the builder sees (R08).
const (
	maxFixEvidenceFailures = 10
	maxFixAssertionLength  = 200
	maxFixMessageLength    = 500
	fixTextCutMark         = "…"
)

// Fixed texts of the target rules (S62 §4.4).
const (
	fixReasonLintFailed       = "L0 lint failed; fix spec.yaml (forge design), the builder cannot"
	fixReasonNoFailingLayer   = "the report has no failing layer"
	fixReasonNoNodeNamed      = "%s failed without naming a node"
	fixReasonNoBody           = "node %s (kind %s) has no builder-written body"
	fixReasonCriterionNoBody  = "criterion %s failed and no node with a body covers it"
	fixCriterionAssertion     = "criterion "
	fixAttemptNoteAssertion   = "earlier try %d"
	fixHashSeparator          = "\x00"
	fixBudgetFlagField        = "fix-budget"
	fixBudgetRangeFormat      = "must be between %d and %d"
	fixMinimumTriesValue      = 0
	fixProblemOnlyMarker      = "body_ts holds only the builder marker line"
	fixUnknownStopReasonCause = "the builder run stopped with reason "
)

// fixLadderLayers are the layers PickFixTarget walks, lowest first.
var fixLadderLayers = []string{verifymodels.LayerL0, verifymodels.LayerL1, verifymodels.LayerL2, verifymodels.LayerL3, verifymodels.LayerL4}

// errFixBuilderAborted is the cause of ErrVerificationCancelled when the builder stops with "aborted" (R22).
var errFixBuilderAborted = context.Canceled

// Validate checks the verify request's shape and the tries value: 0 to 10, or UseConfiguredFixTries (R01, R25).
func (request FixLoopRequest) Validate() error {
	if err := request.Verify.Validate(); err != nil {
		return err
	}
	if request.MaxTries == UseConfiguredFixTries {
		return nil
	}
	return ValidateFixTries(request.MaxTries)
}

// ValidateFixTries checks a tries value the user gave (--fix-budget): 0 to config.MaxFixTriesLimit (R25).
// It is the one home of this range rule and its message, so the command and the service never disagree.
func ValidateFixTries(maxTries int) error {
	if maxTries < fixMinimumTriesValue || maxTries > config.MaxFixTriesLimit {
		return sharederrors.NewErrInvalidInput(fixBudgetFlagField, fmt.Sprintf(fixBudgetRangeFormat, fixMinimumTriesValue, config.MaxFixTriesLimit))
	}
	return nil
}

// guardFixLoopWiring returns ErrFixMisconfigured naming the first missing dependency or bad setting.
func guardFixLoopWiring(dependencies FixLoopDependencies, settings FixLoopSettings) error {
	requiredDependencies := []struct {
		name    string
		missing bool
	}{
		{name: "VerifyService", missing: dependencies.VerifyService == nil},
		{name: shared.DependencyNamePhaseService, missing: dependencies.PhaseService == nil},
		{name: shared.DependencyNameSpecService, missing: dependencies.SpecService == nil},
		{name: "IntentService", missing: dependencies.IntentService == nil},
		{name: "ProfileService", missing: dependencies.ProfileService == nil},
		{name: "CoreAdapter", missing: dependencies.CoreAdapter == nil},
		{name: "EventSink", missing: dependencies.EventSink == nil},
		{name: shared.DependencyNameProjectFileStore, missing: dependencies.ProjectFileStore == nil},
		{name: "BlockedReportRepository", missing: dependencies.BlockedReportRepository == nil},
		{name: "DeploymentRepository", missing: dependencies.DeploymentRepository == nil},
		{name: "Clock", missing: dependencies.Clock == nil},
		{name: "RandomSource", missing: dependencies.RandomSource == nil},
		{name: shared.DependencyNameLogger, missing: dependencies.Logger == nil},
	}
	for _, dependency := range requiredDependencies {
		if dependency.missing {
			return verifyerrors.NewErrFixMisconfigured(dependency.name)
		}
	}
	return guardFixLoopSettings(settings)
}

// guardFixLoopSettings refuses a relative project folder and a budget outside the config ranges.
func guardFixLoopSettings(settings FixLoopSettings) error {
	if !filepath.IsAbs(settings.ProjectDirectory) {
		return verifyerrors.NewErrFixMisconfigured("ProjectDirectory (an absolute path)")
	}
	if settings.Budget.MaxTries < fixMinimumTriesValue || settings.Budget.MaxTries > config.MaxFixTriesLimit {
		return verifyerrors.NewErrFixMisconfigured("Budget.MaxTries (0 to 10)")
	}
	if settings.Budget.TokenBudget < config.MinFixTokenBudget || settings.Budget.TokenBudget > config.MaxFixTokenBudget {
		return verifyerrors.NewErrFixMisconfigured("Budget.TokenBudget (1000 to 10000000)")
	}
	return nil
}

// fixIsInfrastructureError says whether a verify run hit an infrastructure error (verdict error, exit 9).
func fixIsInfrastructureError(err error) bool {
	var infrastructureError *verifyerrors.ErrVerificationInfrastructure
	return errors.As(err, &infrastructureError)
}

// fixIsFailWithReport says whether a verify run failed (verdict fail) and came back with its report.
// Only such a run can be repaired (D01): a blocked verdict, an infrastructure error or any other error cannot.
func fixIsFailWithReport(err error, report *verifymodels.VerifyReport) bool {
	var failedError *verifyerrors.ErrVerificationFailed
	return errors.As(err, &failedError) && report != nil
}

// fixBuilderCancelled says whether the context is done or the builder stopped with "aborted" (R22).
func fixBuilderCancelled(ctx context.Context, runResult coreadapters.AgentRunResult, runError error) bool {
	if ctx.Err() != nil {
		return true
	}
	return runError == nil && runResult.StopReason == coreadapters.StopReasonAborted
}

// fixCancelCause is the context's error, or context.Canceled when the builder aborted on a live context.
func fixCancelCause(ctx context.Context) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return errFixBuilderAborted
}

// fixBuilderStopOutcome is the try outcome of a builder stop that leaves no answer to read: builder_turn_limit for
// max_turns and builder_budget for budget (R12), or "" when the builder completed.
func fixBuilderStopOutcome(runResult coreadapters.AgentRunResult) string {
	switch runResult.StopReason {
	case coreadapters.StopReasonMaxTurns:
		return verifymodels.FixOutcomeBuilderTurnLimit
	case coreadapters.StopReasonBudget:
		return verifymodels.FixOutcomeBuilderBudget
	}
	return ""
}

// fixBuilderFailure returns the cause when the builder run failed for an infrastructure reason (a call error, an
// "error" stop or a stop reason Forge does not know), or nil when the run ended in a way that counts as a try.
func fixBuilderFailure(runResult coreadapters.AgentRunResult, runError error) error {
	if runError != nil {
		return runError
	}
	switch runResult.StopReason {
	case coreadapters.StopReasonCompleted, coreadapters.StopReasonMaxTurns, coreadapters.StopReasonBudget:
		return nil
	}
	return errors.New(fixUnknownStopReasonCause + strconv.Quote(runResult.StopReason))
}

// FixTarget is the node the next try repairs and the failures that point at it.
type FixTarget struct {
	Layer     string
	NodeID    string
	NodeKind  string
	Failures  []sharedmodels.CheckFailure    // raw, before FixEvidenceFor
	Criterion *intakemodels.SuccessCriterion // L4 only
}

// PickFixTarget walks the report's layers L0..L4 and returns the first fixable target, or ok=false with the reason.
// The first layer whose effective status is fail decides. When it is not fixable, the target still names the layer
// (and the node, when one is known) so the blocked report can say where the run stopped.
func PickFixTarget(report *verifymodels.VerifyReport, spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) (target FixTarget, ok bool, reason string) {
	if report == nil {
		return FixTarget{}, false, fixReasonNoFailingLayer
	}
	for _, layerName := range fixLadderLayers {
		layer, present := report.Layers[layerName]
		if !present || shared.EffectiveLayerStatus(layer) != sharedmodels.CheckStatusFail {
			continue
		}
		return fixTargetInLayer(layerName, layer, spec, intent)
	}
	return FixTarget{}, false, fixReasonNoFailingLayer
}

// fixTargetInLayer applies the §4.4 rule of one failing layer.
func fixTargetInLayer(layerName string, layer verifymodels.LayerResult, spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) (FixTarget, bool, string) {
	switch layerName {
	case verifymodels.LayerL1:
		return fixTargetInNodes(layer, spec)
	case verifymodels.LayerL2:
		return fixTargetInEdges(layer, spec)
	case verifymodels.LayerL3:
		return fixTargetInSimulation(layer, spec)
	case verifymodels.LayerL4:
		return fixTargetInCriteria(layer, spec, intent)
	}
	return FixTarget{Layer: verifymodels.LayerL0, Failures: layer.Failures}, false, fixReasonLintFailed
}

// fixTargetInNodes is the first L1 node with status fail, in report order, with that node's failures.
func fixTargetInNodes(layer verifymodels.LayerResult, spec *designmodels.WorkflowSpec) (FixTarget, bool, string) {
	for _, nodeResult := range layer.Nodes {
		if shared.NormalizeCheckStatus(nodeResult.Status) == sharedmodels.CheckStatusFail {
			return fixTargetForNode(verifymodels.LayerL1, nodeResult.ID, nodeResult.Failures, spec)
		}
	}
	return FixTarget{Layer: verifymodels.LayerL1, Failures: layer.Failures}, false, fmt.Sprintf(fixReasonNoNodeNamed, verifymodels.LayerL1)
}

// fixTargetInEdges is the first failing L2 edge: the node of its first failure that names one, else the edge's From.
func fixTargetInEdges(layer verifymodels.LayerResult, spec *designmodels.WorkflowSpec) (FixTarget, bool, string) {
	for _, edge := range layer.Edges {
		if shared.NormalizeCheckStatus(edge.Status) != sharedmodels.CheckStatusFail {
			continue
		}
		nodeID := fixFirstNamedNode(edge.Failures)
		if nodeID == "" {
			nodeID = edge.From
		}
		return fixTargetForNode(verifymodels.LayerL2, nodeID, edge.Failures, spec)
	}
	return FixTarget{Layer: verifymodels.LayerL2, Failures: layer.Failures}, false, fmt.Sprintf(fixReasonNoNodeNamed, verifymodels.LayerL2)
}

// fixTargetInSimulation is the node of the first L3 failure that names one, with only that node's failures.
func fixTargetInSimulation(layer verifymodels.LayerResult, spec *designmodels.WorkflowSpec) (FixTarget, bool, string) {
	simulationFailures := layer.Failures
	if layer.Simulation != nil {
		simulationFailures = layer.Simulation.Failures
	}
	nodeID := fixFirstNamedNode(simulationFailures)
	if nodeID == "" {
		return FixTarget{Layer: verifymodels.LayerL3, Failures: simulationFailures}, false, fmt.Sprintf(fixReasonNoNodeNamed, verifymodels.LayerL3)
	}
	nodeFailures := []sharedmodels.CheckFailure{}
	for _, failure := range simulationFailures {
		if failure.NodeID == nodeID {
			nodeFailures = append(nodeFailures, failure)
		}
	}
	return fixTargetForNode(verifymodels.LayerL3, nodeID, nodeFailures, spec)
}

// fixTargetInCriteria is the first failing L4 criterion, repaired in the first node (spec order) that covers it and
// has a body. The builder sees the criterion id and the intent's text only, never the judge's note (D05).
func fixTargetInCriteria(layer verifymodels.LayerResult, spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) (FixTarget, bool, string) {
	for _, criterionResult := range layer.Criteria {
		if shared.NormalizeCheckStatus(criterionResult.Status) != sharedmodels.CheckStatusFail {
			continue
		}
		node, found := fixFirstCoveringBodyNode(spec, criterionResult.ID)
		if !found {
			return FixTarget{Layer: verifymodels.LayerL4}, false, fmt.Sprintf(fixReasonCriterionNoBody, criterionResult.ID)
		}
		criterion := fixFindCriterion(intent, criterionResult.ID)
		criterionText := ""
		if criterion != nil {
			criterionText = criterion.Text
		}
		failure := sharedmodels.CheckFailure{Assertion: fixCriterionAssertion + criterionResult.ID, Message: criterionText, NodeID: node.ID}
		return FixTarget{Layer: verifymodels.LayerL4, NodeID: node.ID, NodeKind: node.Kind, Failures: []sharedmodels.CheckFailure{failure}, Criterion: criterion}, true, ""
	}
	return FixTarget{Layer: verifymodels.LayerL4}, false, fmt.Sprintf(fixReasonNoNodeNamed, verifymodels.LayerL4)
}

// fixTargetForNode returns the target when the node is in the spec and its kind has a builder-written body.
func fixTargetForNode(layerName string, nodeID string, failures []sharedmodels.CheckFailure, spec *designmodels.WorkflowSpec) (FixTarget, bool, string) {
	node, found := fixFindSpecNode(spec, nodeID)
	target := FixTarget{Layer: layerName, NodeID: nodeID, NodeKind: node.Kind, Failures: failures}
	if !found || !build.NodeKindHasBody(node.Kind) {
		return target, false, fmt.Sprintf(fixReasonNoBody, nodeID, node.Kind)
	}
	return target, true, ""
}

// fixFirstNamedNode is the node id of the first failure that has one, or "".
func fixFirstNamedNode(failures []sharedmodels.CheckFailure) string {
	for _, failure := range failures {
		if failure.NodeID != "" {
			return failure.NodeID
		}
	}
	return ""
}

// fixFindSpecNode returns the spec node with the id.
func fixFindSpecNode(spec *designmodels.WorkflowSpec, nodeID string) (designmodels.SpecNode, bool) {
	if spec == nil {
		return designmodels.SpecNode{}, false
	}
	for _, node := range spec.Nodes {
		if node.ID == nodeID {
			return node, true
		}
	}
	return designmodels.SpecNode{}, false
}

// fixFirstCoveringBodyNode is the first node in spec order whose covers list the criterion and whose kind has a body.
func fixFirstCoveringBodyNode(spec *designmodels.WorkflowSpec, criterionID string) (designmodels.SpecNode, bool) {
	if spec == nil {
		return designmodels.SpecNode{}, false
	}
	for _, node := range spec.Nodes {
		if build.NodeKindHasBody(node.Kind) && fixCoversCriterion(node, criterionID) {
			return node, true
		}
	}
	return designmodels.SpecNode{}, false
}

// fixCoversCriterion says whether the node's covers list holds the criterion id.
func fixCoversCriterion(node designmodels.SpecNode, criterionID string) bool {
	for _, coveredID := range node.Covers {
		if coveredID == criterionID {
			return true
		}
	}
	return false
}

// fixFindCriterion returns a copy of the intent's success criterion with the id, or nil when the intent has none.
func fixFindCriterion(intent *intakemodels.IntentContract, criterionID string) *intakemodels.SuccessCriterion {
	if intent == nil {
		return nil
	}
	for _, criterion := range intent.SuccessCriteria {
		if criterion.ID == criterionID {
			criterionCopy := criterion
			return &criterionCopy
		}
	}
	return nil
}

// FixEvidenceFor returns the allowlisted failures given to the builder (R08), cut to the limits with a trailing "…".
// Only the assertion, the message and the node id are kept; the target's own list is never changed.
func FixEvidenceFor(target FixTarget) []sharedmodels.CheckFailure {
	evidence := []sharedmodels.CheckFailure{}
	for _, failure := range target.Failures {
		if len(evidence) == maxFixEvidenceFailures {
			break
		}
		evidence = append(evidence, sharedmodels.CheckFailure{
			Assertion: fixCutText(failure.Assertion, maxFixAssertionLength),
			Message:   fixCutText(failure.Message, maxFixMessageLength),
			NodeID:    failure.NodeID,
		})
	}
	return evidence
}

// fixCutText keeps the first maxRunes runes and adds "…" when the text is longer. It counts runes, so a cut never
// splits a UTF-8 sequence.
func fixCutText(text string, maxRunes int) string {
	runes := []rune(text)
	if len(runes) <= maxRunes {
		return text
	}
	return string(runes[:maxRunes]) + fixTextCutMark
}

// FixAttemptNotes turns earlier attempts into extra failures: {Assertion: "earlier try <n>", Message: "<outcome>"}.
func FixAttemptNotes(attempts []verifymodels.FixAttempt) []sharedmodels.CheckFailure {
	notes := []sharedmodels.CheckFailure{}
	for _, attempt := range attempts {
		notes = append(notes, sharedmodels.CheckFailure{Assertion: fmt.Sprintf(fixAttemptNoteAssertion, attempt.Number), Message: attempt.Outcome})
	}
	return notes
}

// FixBodyHash is the lowercase hex sha256 of body + "\x00" + prompt.
func FixBodyHash(body string, prompt string) string {
	sum := sha256.Sum256([]byte(body + fixHashSeparator + prompt))
	return hex.EncodeToString(sum[:])
}

// SummarizeBodyChange counts lines only in after (added) and only in before (removed), as multisets of lines.
func SummarizeBodyChange(before string, after string) (linesAdded int, linesRemoved int) {
	lineCounts := map[string]int{}
	for _, line := range fixSplitLines(before) {
		lineCounts[line]++
	}
	for _, line := range fixSplitLines(after) {
		if lineCounts[line] > 0 {
			lineCounts[line]--
			continue
		}
		linesAdded++
	}
	for _, count := range lineCounts {
		linesRemoved += count
	}
	return linesAdded, linesRemoved
}

// fixSplitLines splits text into lines; a final newline does not start an extra empty line, and "" has no lines.
func fixSplitLines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// fixBodyWithoutMarker removes every leading builder marker line for this node and spec hash. The body on disk
// carries the marker WriteNodeBody adds, and a builder may echo the body it was shown with that marker; without the
// markers both hash the same as the answer that produced them, so a repeated fix is caught (R14).
func fixBodyWithoutMarker(body string, nodeID string, specHash string) string {
	markerLine := build.BuilderMarkerLine(nodeID, specHash) + "\n"
	for strings.HasPrefix(body, markerLine) {
		body = strings.TrimPrefix(body, markerLine)
	}
	return body
}

// fixOutcomeAfterRerun is still_failing when the target node still fails in the target's layer of the newest
// report, and moved_on otherwise (R16).
func fixOutcomeAfterRerun(report *verifymodels.VerifyReport, target FixTarget, spec *designmodels.WorkflowSpec) string {
	if fixNodeStillFailsInLayer(report, target, spec) {
		return verifymodels.FixOutcomeStillFailing
	}
	return verifymodels.FixOutcomeMovedOn
}

// fixNodeStillFailsInLayer says whether the target's layer still fails and one of its failing results points at the
// target node: its L1 node result, an L2 edge from it or naming it, an L3 failure naming it, or an L4 criterion it
// covers.
func fixNodeStillFailsInLayer(report *verifymodels.VerifyReport, target FixTarget, spec *designmodels.WorkflowSpec) bool {
	if report == nil {
		return false
	}
	layer, present := report.Layers[target.Layer]
	if !present || shared.EffectiveLayerStatus(layer) != sharedmodels.CheckStatusFail {
		return false
	}
	switch target.Layer {
	case verifymodels.LayerL1:
		return fixNodeResultFails(layer, target.NodeID)
	case verifymodels.LayerL2:
		return fixEdgeOfNodeFails(layer, target.NodeID)
	case verifymodels.LayerL3:
		return fixSimulationNamesNode(layer, target.NodeID)
	case verifymodels.LayerL4:
		return fixCoveredCriterionFails(layer, target.NodeID, spec)
	}
	return false
}

// fixNodeResultFails says whether the L1 result of the node has status fail.
func fixNodeResultFails(layer verifymodels.LayerResult, nodeID string) bool {
	for _, nodeResult := range layer.Nodes {
		if nodeResult.ID == nodeID && shared.NormalizeCheckStatus(nodeResult.Status) == sharedmodels.CheckStatusFail {
			return true
		}
	}
	return false
}

// fixEdgeOfNodeFails says whether a failing L2 edge starts at the node or has a failure naming it.
func fixEdgeOfNodeFails(layer verifymodels.LayerResult, nodeID string) bool {
	for _, edge := range layer.Edges {
		if shared.NormalizeCheckStatus(edge.Status) != sharedmodels.CheckStatusFail {
			continue
		}
		if edge.From == nodeID || fixFailuresNameNode(edge.Failures, nodeID) {
			return true
		}
	}
	return false
}

// fixSimulationNamesNode says whether an L3 simulation failure names the node.
func fixSimulationNamesNode(layer verifymodels.LayerResult, nodeID string) bool {
	simulationFailures := layer.Failures
	if layer.Simulation != nil {
		simulationFailures = layer.Simulation.Failures
	}
	return fixFailuresNameNode(simulationFailures, nodeID)
}

// fixCoveredCriterionFails says whether a failing L4 criterion is one the node's covers list holds.
func fixCoveredCriterionFails(layer verifymodels.LayerResult, nodeID string, spec *designmodels.WorkflowSpec) bool {
	node, found := fixFindSpecNode(spec, nodeID)
	if !found {
		return false
	}
	for _, criterionResult := range layer.Criteria {
		if shared.NormalizeCheckStatus(criterionResult.Status) == sharedmodels.CheckStatusFail && fixCoversCriterion(node, criterionResult.ID) {
			return true
		}
	}
	return false
}

// fixFailuresNameNode says whether any failure names the node.
func fixFailuresNameNode(failures []sharedmodels.CheckFailure, nodeID string) bool {
	for _, failure := range failures {
		if failure.NodeID == nodeID {
			return true
		}
	}
	return false
}

// fixFirstFailure is the target's first failure, or an empty one.
func fixFirstFailure(target FixTarget) sharedmodels.CheckFailure {
	if len(target.Failures) == 0 {
		return sharedmodels.CheckFailure{}
	}
	return target.Failures[0]
}
