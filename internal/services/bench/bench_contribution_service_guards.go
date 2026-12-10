package bench

import (
	"fmt"
	"strings"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/simulate"
)

// The reasons CheckContributionDraft gives (S76 §4.6). They hold ids, labels and counts, never intent text.
const (
	contributionReasonBadTaskID       = "task id %q must match [a-z0-9][a-z0-9-]*"
	contributionReasonSchemaVersion   = "schema_version is %d, expected 1"
	contributionReasonBlankRequest    = "request is blank"
	contributionReasonBadCategory     = "category %q is not a ForgeBench category"
	contributionReasonBadDifficulty   = "difficulty %q is not easy, medium or hard"
	contributionReasonBadFeasibility  = "feasibility %q is not feasible, underspecified or partly_infeasible"
	contributionReasonNoGap           = "a draft needs at least one must-catch gap"
	contributionReasonGapNoKeyword    = "must-catch gap %s has no keyword (the failed run names no failed node and no error code)"
	contributionReasonPersonaMissing  = "persona is missing"
	contributionReasonSpecMissing     = "reference spec is missing"
	contributionReasonNoOracleCheck   = "the state oracle has no check: no write node has a ledger: assertion or a simulated-clock criterion"
	contributionReasonRuleNotParsed   = "oracle check %s rule is not a recognised ledger rule"
	contributionReasonNoMatchingWrite = "oracle check %s names %s/%s, which no write node of the reference spec uses"
)

// guardConsentGiven stops the feature before any read when the user did not pass --consent (R01).
func (service *benchContributionService) guardConsentGiven(request requests.BenchContributeRequest) error {
	if request.Consent {
		return nil
	}
	service.logger.Info("bench contribution refused: no consent")
	return bencherrors.NewErrBenchContributionConsentRequired(request.RunID)
}

// guardRunIsFailed refuses a run that is not in the index, or whose last line is not "failed" (R03).
func guardRunIsFailed(runID string, lastEntry *deploymodels.RunIndexEntry) error {
	if lastEntry == nil {
		return bencherrors.NewErrBenchContributionRunNotFound(runID)
	}
	if lastEntry.Status != deploymodels.RunStatusFailed {
		return bencherrors.NewErrBenchContributionRunNotFailed(runID, lastEntry.Status)
	}
	return nil
}

// guardSpecUnchanged refuses a spec.yaml whose hash is not the one the failed run used (R06). The hashes are
// compared byte for byte, so a blank or "sha256:"-prefixed fixture hash never matches.
func guardSpecUnchanged(fixtureSpecHash string, currentSpecHash string) error {
	if fixtureSpecHash != currentSpecHash {
		return bencherrors.NewErrBenchContributionSpecChanged(fixtureSpecHash, currentSpecHash)
	}
	return nil
}

// guardContributionIsNew refuses a run whose draft is already complete (R08). A failed exists check names
// contribution.json and writes nothing.
func (service *benchContributionService) guardContributionIsNew(taskID string) error {
	recordExists, err := service.benchContributionRepository.ContributionRecordExists(taskID)
	if err != nil {
		recordPath := benchrepositories.BenchContributionFilePath(taskID, benchrepositories.BenchContributionRecordFileName)
		return service.inputLoadError(recordPath, err)
	}
	if recordExists {
		return bencherrors.NewErrBenchContributionExists(taskID, service.benchContributionRepository.ContributionFolder(taskID))
	}
	return nil
}

// CheckContributionDraft runs S59's task checks on a draft; the first broken rule is returned as
// ErrBenchContributionDraftInvalid (exit 6).
func CheckContributionDraft(task *benchmodels.BenchTask, specService design.SpecService) error {
	reason := firstBrokenTaskRule(task)
	if reason == "" {
		reason = firstBrokenPersonaOrSpecRule(task, specService)
	}
	if reason == "" {
		reason = firstBrokenOracleRule(task)
	}
	if reason == "" {
		return nil
	}
	return bencherrors.NewErrBenchContributionDraftInvalid(task.ID, reason)
}

// firstBrokenTaskRule checks rules 1–5 of §4.6: id, schema version, request, labels and gaps.
func firstBrokenTaskRule(task *benchmodels.BenchTask) string {
	if !benchRunnerTaskIDPattern.MatchString(task.ID) {
		return fmt.Sprintf(contributionReasonBadTaskID, task.ID)
	}
	if task.SchemaVersion != benchmodels.CurrentBenchTaskSchemaVersion {
		return fmt.Sprintf(contributionReasonSchemaVersion, task.SchemaVersion)
	}
	if strings.TrimSpace(task.Request) == "" {
		return contributionReasonBlankRequest
	}
	if !benchRunnerListHolds(benchRunnerCategories, task.Category) {
		return fmt.Sprintf(contributionReasonBadCategory, task.Category)
	}
	if !benchRunnerListHolds(benchRunnerDifficulties, task.Difficulty) {
		return fmt.Sprintf(contributionReasonBadDifficulty, task.Difficulty)
	}
	if !benchRunnerListHolds(benchRunnerFeasibilities, task.Feasibility) {
		return fmt.Sprintf(contributionReasonBadFeasibility, task.Feasibility)
	}
	return firstBrokenGapRule(task.MustCatchGaps)
}

// firstBrokenGapRule checks rule 5: at least one gap, and each gap has a non-blank keyword (S66 gap recall).
func firstBrokenGapRule(gaps []benchmodels.BenchGap) string {
	if len(gaps) == 0 {
		return contributionReasonNoGap
	}
	for _, gap := range gaps {
		if !hasNonBlankText(gap.Keywords) {
			return fmt.Sprintf(contributionReasonGapNoKeyword, gap.ID)
		}
	}
	return ""
}

// hasNonBlankText reports whether at least one text is not blank.
func hasNonBlankText(texts []string) bool {
	for _, text := range texts {
		if strings.TrimSpace(text) != "" {
			return true
		}
	}
	return false
}

// firstBrokenPersonaOrSpecRule checks rules 6 and 7: the persona passes CheckPersona and the reference spec has
// no S05 problem.
func firstBrokenPersonaOrSpecRule(task *benchmodels.BenchTask, specService design.SpecService) string {
	if task.Persona == nil {
		return contributionReasonPersonaMissing
	}
	if err := prompteradapters.CheckPersona(task.Persona); err != nil {
		return "persona: " + err.Error()
	}
	if task.ReferenceSpec == nil {
		return contributionReasonSpecMissing
	}
	problems := specService.CheckSpec(task.ReferenceSpec)
	if len(problems) == 0 {
		return ""
	}
	reason := fmt.Sprintf("reference spec: %s: %s", problems[0].Path, problems[0].Message)
	if len(problems) > 1 {
		reason += fmt.Sprintf(" (and %d more)", len(problems)-1)
	}
	return reason
}

// firstBrokenOracleRule checks rules 8–10: at least one check, every rule parses, and every check names an
// operation of a write node, except an "exactly 0 … in total" rule (S59 R16).
func firstBrokenOracleRule(task *benchmodels.BenchTask) string {
	if len(task.StateOracle.Checks) == 0 {
		return contributionReasonNoOracleCheck
	}
	writeOperations := contributionWriteOperations(task.ReferenceSpec)
	for _, check := range task.StateOracle.Checks {
		ledgerRules, recognised := simulate.ParseLedgerRules(check.Rule)
		if !recognised {
			return fmt.Sprintf(contributionReasonRuleNotParsed, check.ID)
		}
		if writeOperations[check.Connector+"/"+check.Operation] || isExactlyZeroInTotal(ledgerRules) {
			continue
		}
		return fmt.Sprintf(contributionReasonNoMatchingWrite, check.ID, check.Connector, check.Operation)
	}
	return ""
}

// contributionWriteOperations lists "<connector>/<operation>" of every write node of the spec that uses an
// mcp: connector.
func contributionWriteOperations(spec *designmodels.WorkflowSpec) map[string]bool {
	writeOperations := map[string]bool{}
	for _, node := range spec.Nodes {
		connector, operation, isWriteNode := contributionWriteNodeOperation(node)
		if isWriteNode {
			writeOperations[connector+"/"+operation] = true
		}
	}
	return writeOperations
}

// contributionWriteNodeOperation returns the connector and operation of a write node with
// "uses: mcp:<connector>/<operation>"; ok is false for any other node.
func contributionWriteNodeOperation(node designmodels.SpecNode) (connector string, operation string, ok bool) {
	if node.Effects != designmodels.NodeEffectWrite && node.Effects != designmodels.NodeEffectExternalWrite {
		return "", "", false
	}
	return splitContributionMCPUses(node.Uses)
}

// splitContributionMCPUses splits "mcp:<connector>/<operation>" at the first "/" after "mcp:". Both parts must be
// non-blank.
func splitContributionMCPUses(uses string) (connector string, operation string, ok bool) {
	if !strings.HasPrefix(uses, contributionMCPUsesPrefix) {
		return "", "", false
	}
	connector, operation, found := strings.Cut(strings.TrimPrefix(uses, contributionMCPUsesPrefix), "/")
	if !found || strings.TrimSpace(connector) == "" || strings.TrimSpace(operation) == "" {
		return "", "", false
	}
	return connector, operation, true
}

// isExactlyZeroInTotal reports whether the rules are the one rule "exactly 0 … in total", which may name an
// operation no node performs (S59 R16).
func isExactlyZeroInTotal(ledgerRules []simulate.LedgerRule) bool {
	return len(ledgerRules) == 1 && ledgerRules[0].Kind == simulate.LedgerRuleExactlyInTotal && ledgerRules[0].Count == 0
}
