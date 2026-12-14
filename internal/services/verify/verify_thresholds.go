package verify

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/shared"
)

// These are the pure rules of the verification ladder (S54): which layers are mandatory, when the fast
// path applies, how a node's thresholds are checked, and how errors and verdicts become statuses and
// typed errors. They read no file and log nothing, so the verify service and later specs share them.

// Notes S54 writes into layers (exact prefixes, so S50, S56 and S62 can read them).
const (
	VerifyNoteFastPath   = "fast path: "        // + reasons joined with "; " (L1..L4 and L0)
	VerifyNoteNotRun     = "not run: "          // + "<layer> is <status>"
	VerifyNoteNoDataEdge = "no data edges"      // L2 skipped
	VerifyNoteCarried    = "carried: "          // + "<node> from the report of <RFC 3339 time>"
	VerifyNotePartial    = "partial run: "      // + "up to <layer>" or "node <id>"; the gate is not recorded
	VerifyNoteScoped     = "scoped re-verify: " // + "<n> re-run, <m> carried"
)

// Failure assertions S54 adds.
const (
	VerifyAssertionNoResult   = "no_result"
	VerifyAssertionThreshold  = "threshold"
	VerifyAssertionUnmeasured = "threshold_unmeasured"
	MaxVerifyLayerFailures    = 20
	defaultVerifySpecPath     = designmodels.DefaultSpecPath
)

// Fixed texts of the fast-path decision (§4.3).
const (
	verifyFastPathEligibleReason     = "read-only, no llm or agent node, no irreversible action"
	verifyFastPathIrreversibleReason = "the intent lists irreversible actions"
	verifyFastPathNoIntentReason     = "the intent is missing"
	verifyNotRunAssertionSuffix      = "_not_run"
	verifyFractionPartCount          = 2
)

// verifyLadderOrder is every layer the ladder can run, bottom-up. L5 (the canary) is never part of verify.
var verifyLadderOrder = []string{verifymodels.LayerL0, verifymodels.LayerL1, verifymodels.LayerL2, verifymodels.LayerL3, verifymodels.LayerL4}

// FastPathDecision says whether the L0-only fast path applies and, when not, why.
type FastPathDecision struct {
	Eligible bool
	Reasons  []string // eligible: the facts that made it eligible; not eligible: one per broken rule F1..F4
}

// DecideFastPath applies rules F1..F4 (R09). Pure.
func DecideFastPath(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) FastPathDecision {
	reasons := []string{}
	// F1: read-only means no node writes anything.
	for _, node := range spec.Nodes {
		if node.Effects == designmodels.NodeEffectWrite || node.Effects == designmodels.NodeEffectExternalWrite {
			reasons = append(reasons, fmt.Sprintf("node %s has effects %s", node.ID, node.Effects))
		}
	}
	// F2: low-blast means no llm or agent node, whose checks L0 cannot see.
	for _, node := range spec.Nodes {
		if node.Kind == designmodels.NodeKindLLM || node.Kind == designmodels.NodeKindAgent {
			reasons = append(reasons, fmt.Sprintf("node %s is an %s node", node.ID, node.Kind))
		}
	}
	// F3 and F4 come from the intent.
	reasons = append(reasons, intentFastPathReasons(intent)...)

	if len(reasons) > 0 {
		return FastPathDecision{Eligible: false, Reasons: reasons}
	}
	return FastPathDecision{Eligible: true, Reasons: []string{verifyFastPathEligibleReason}}
}

// intentFastPathReasons returns the broken rules F3 (irreversible actions) and F4 (regulated domain).
// A missing intent is never eligible.
func intentFastPathReasons(intent *intakemodels.IntentContract) []string {
	if intent == nil {
		return []string{verifyFastPathNoIntentReason}
	}
	reasons := []string{}
	if len(intent.IrreversibleActions) > 0 {
		reasons = append(reasons, verifyFastPathIrreversibleReason)
	}
	if strings.TrimSpace(intent.RegulatedDomain) != "" {
		reasons = append(reasons, "the intent is in the regulated domain "+intent.RegulatedDomain)
	}
	return reasons
}

// HasDataEdges reports whether any node input is bound to another node's output (S43 NodeInputBindings).
func HasDataEdges(spec *designmodels.WorkflowSpec) bool {
	for _, node := range spec.Nodes {
		for _, binding := range build.NodeInputBindings(node) {
			if binding.Producer != node.ID {
				return true
			}
		}
	}
	return false
}

// MandatoryVerifyLayers returns the mandatory layers for a run, in ladder order.
func MandatoryVerifyLayers(topLayer string, fastPath bool, dataEdges bool) []string {
	if fastPath {
		return []string{verifymodels.LayerL0}
	}
	mandatoryLayers := []string{}
	for _, layerName := range verifyLadderOrder {
		// Without a data edge L2 has nothing to test, so it is optional (D05).
		if layerName != verifymodels.LayerL2 || dataEdges {
			mandatoryLayers = append(mandatoryLayers, layerName)
		}
		if layerName == topLayer {
			break
		}
	}
	return mandatoryLayers
}

// LadderMayContinue reports whether the ladder may start the next layer after this one.
func LadderMayContinue(layer verifymodels.LayerResult) bool {
	status := shared.EffectiveLayerStatus(layer)
	return status == sharedmodels.CheckStatusPass || status == sharedmodels.CheckStatusWarn
}

// ParseVerifyMetricValue reads "0.92", "1", "9/9" (as 1.0), "true" (1.0) and "false" (0.0). ok is false for anything else, "n/a",
// a fraction with a zero or negative denominator, or a value that is not finite.
func ParseVerifyMetricValue(text string) (value float64, ok bool) {
	if text == "true" {
		return 1, true
	}
	if text == "false" {
		return 0, true
	}
	if strings.Contains(text, "/") {
		return parseVerifyMetricFraction(text)
	}
	return parseVerifyMetricNumber(text)
}

// parseVerifyMetricFraction reads "a/b" with a ≥ 0 and b > 0.
func parseVerifyMetricFraction(text string) (float64, bool) {
	parts := strings.Split(text, "/")
	if len(parts) != verifyFractionPartCount {
		return 0, false
	}
	numerator, numeratorOK := parseVerifyMetricNumber(parts[0])
	denominator, denominatorOK := parseVerifyMetricNumber(parts[1])
	if !numeratorOK || !denominatorOK || numerator < 0 || denominator <= 0 {
		return 0, false
	}
	return numerator / denominator, true
}

// parseVerifyMetricNumber reads one finite number; spaces, NaN and infinities are not measured values.
func parseVerifyMetricNumber(text string) (float64, bool) {
	value, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, false
	}
	return value, true
}

// CheckNodeThresholds applies the cross-check of R12 and returns the updated result. Pure.
// A threshold without a measured value makes the node at least unknown; a value below it makes the node fail.
func CheckNodeThresholds(node designmodels.SpecNode, result verifymodels.NodeResult) verifymodels.NodeResult {
	statuses := []sharedmodels.CheckStatus{result.Status}
	newFailures := []sharedmodels.CheckFailure{}
	for _, metricName := range sortedThresholdNames(node.Verify.Thresholds) {
		threshold := node.Verify.Thresholds[metricName]
		metricText, found := result.Metrics[metricName]
		value, measured := ParseVerifyMetricValue(metricText)
		if !found || !measured {
			statuses = append(statuses, sharedmodels.CheckStatusUnknown)
			message := fmt.Sprintf("%s has no measured value for its threshold %s", metricName, formatVerifyThreshold(threshold))
			newFailures = append(newFailures, sharedmodels.CheckFailure{Assertion: VerifyAssertionUnmeasured, Message: message, NodeID: node.ID})
			continue
		}
		if value < threshold {
			statuses = append(statuses, sharedmodels.CheckStatusFail)
			message := fmt.Sprintf("%s %s is below %s", metricName, metricText, formatVerifyThreshold(threshold))
			newFailures = append(newFailures, sharedmodels.CheckFailure{Assertion: VerifyAssertionThreshold, Message: message, NodeID: node.ID})
		}
	}
	if len(newFailures) == 0 {
		return result
	}

	checked := result
	checked.Status = shared.CombineCheckStatuses(statuses)
	allFailures := append([]sharedmodels.CheckFailure{}, result.Failures...)
	allFailures = append(allFailures, newFailures...)
	checked.Failures = limitVerifyFailures(allFailures)
	return checked
}

// sortedThresholdNames returns the threshold names in a fixed order, so failures are always listed the same way.
func sortedThresholdNames(thresholds map[string]float64) []string {
	names := []string{}
	for name := range thresholds {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// formatVerifyThreshold prints a threshold in its shortest form ("0.9", "1").
func formatVerifyThreshold(threshold float64) string {
	return strconv.FormatFloat(threshold, 'g', -1, 64)
}

// limitVerifyFailures keeps at most maxVerifyLayerFailures failures.
func limitVerifyFailures(failures []sharedmodels.CheckFailure) []sharedmodels.CheckFailure {
	if len(failures) <= MaxVerifyLayerFailures {
		return failures
	}
	return failures[:MaxVerifyLayerFailures]
}

// MergeNodeResults joins the runner's and the eval's result for one node (R11). Pure.
// Either may be nil; when both are nil the node has no evidence and is unknown.
func MergeNodeResults(node designmodels.SpecNode, runnerResult *verifymodels.NodeResult, evalResult *verifymodels.NodeResult) verifymodels.NodeResult {
	if runnerResult == nil && evalResult == nil {
		return verifyNoResult(node)
	}
	merged := verifymodels.NodeResult{ID: node.ID, Kind: node.Kind}
	statuses := []sharedmodels.CheckStatus{}
	// The runner comes first, so an eval metric with the same key wins and runner failures are listed first.
	for _, source := range []*verifymodels.NodeResult{runnerResult, evalResult} {
		if source == nil {
			continue
		}
		statuses = append(statuses, source.Status)
		for metricName, metricValue := range source.Metrics {
			if merged.Metrics == nil {
				merged.Metrics = map[string]string{}
			}
			merged.Metrics[metricName] = metricValue
		}
		merged.Failures = append(merged.Failures, source.Failures...)
	}
	merged.Status = shared.CombineCheckStatuses(statuses)
	return merged
}

// verifyNoResult is the result of a node that got no result from any source it should have.
func verifyNoResult(node designmodels.SpecNode) verifymodels.NodeResult {
	failure := sharedmodels.CheckFailure{Assertion: VerifyAssertionNoResult, Message: "no result for node " + node.ID, NodeID: node.ID}
	return verifymodels.NodeResult{ID: node.ID, Kind: node.Kind, Status: sharedmodels.CheckStatusUnknown, Failures: []sharedmodels.CheckFailure{failure}}
}

// LayerResultFromError turns a layer service error into a layer result (R16). ok is false for cancellation.
func LayerResultFromError(layer string, err error) (result verifymodels.LayerResult, ok bool) {
	if IsVerifyCancellation(err) {
		return verifymodels.LayerResult{}, false
	}
	status := sharedmodels.CheckStatusUnknown
	exitCode := sharederrors.ExitCodeFor(err)
	if exitCode == sharederrors.ExitCodeDependencyUnavailable {
		status = sharedmodels.CheckStatusErrorInfra
	}
	// A full run already passed StartPhase(verify), so a simulation precondition error means a broken environment (D10).
	if layer == verifymodels.LayerL3 && exitCode == sharederrors.ExitCodeGateNotPassed {
		status = sharedmodels.CheckStatusErrorInfra
	}
	failure := sharedmodels.CheckFailure{Assertion: layer + verifyNotRunAssertionSuffix, Message: err.Error()}
	return verifymodels.LayerResult{Status: status, Failures: []sharedmodels.CheckFailure{failure}}, true
}

// IsVerifyCancellation reports whether an error means the run was cancelled: a context error or exit code 10.
func IsVerifyCancellation(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var exitCoder sharederrors.ExitCoder
	return errors.As(err, &exitCoder) && exitCoder.ExitCode() == sharederrors.ExitCodeCancelled
}

// VerdictError returns the typed error for a verdict (nil for pass and pass_with_warnings).
func VerdictError(report *verifymodels.VerifyReport, reportPath string) error {
	switch report.Verdict {
	case verifymodels.VerdictPass, verifymodels.VerdictPassWithWarnings:
		return nil
	case verifymodels.VerdictFail:
		return verifyerrors.NewErrVerificationFailed(reportPath, failingVerifyLayers(report))
	case verifymodels.VerdictError:
		return verifyerrors.NewErrVerificationInfrastructure(reportPath, mandatoryVerifyLayersWith(report, sharedmodels.CheckStatusErrorInfra))
	default:
		// blocked, and any verdict Forge does not know, fails closed as blocked.
		return verifyerrors.NewErrVerificationBlocked(reportPath, mandatoryVerifyLayersWith(report, sharedmodels.CheckStatusUnknown, sharedmodels.CheckStatusSkipped))
	}
}

// failingVerifyLayers lists, in ladder order, every layer of the report whose effective status is fail.
func failingVerifyLayers(report *verifymodels.VerifyReport) []string {
	layerNames := []string{}
	for _, layerName := range verifyLadderOrder {
		layer, found := report.Layers[layerName]
		if found && shared.EffectiveLayerStatus(layer) == sharedmodels.CheckStatusFail {
			layerNames = append(layerNames, layerName)
		}
	}
	return layerNames
}

// mandatoryVerifyLayersWith lists, in ladder order, the mandatory layers whose effective status is one of
// the wanted ones. A mandatory layer missing from the report counts as unknown.
func mandatoryVerifyLayersWith(report *verifymodels.VerifyReport, wantedStatuses ...sharedmodels.CheckStatus) []string {
	layerNames := []string{}
	for _, layerName := range verifyLadderOrder {
		if !shared.ContainsLayerName(report.MandatoryLayers, layerName) {
			continue
		}
		status := sharedmodels.CheckStatusUnknown
		if layer, found := report.Layers[layerName]; found {
			status = shared.EffectiveLayerStatus(layer)
		}
		if shared.HasCheckStatus([]sharedmodels.CheckStatus{status}, wantedStatuses...) {
			layerNames = append(layerNames, layerName)
		}
	}
	return layerNames
}
