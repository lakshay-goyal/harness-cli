package verify

import (
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"harness_cli/internal/adapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models"
	"harness_cli/internal/services/design"
)

// The guards and business rules of llm node evals. Each guard returns nil or a typed error; each check returns
// what is wrong as plain text, which the service turns into a failure.

// Default thresholds of an llm node (D10): the PRD §7.2 example values.
const (
	defaultSchemaValidThreshold = 1.0
	defaultRubricPassThreshold  = 0.9
	defaultConsistencyThreshold = 0.8
)

// evalRateTolerance absorbs float rounding when a rate is compared with its threshold (9/10 against 0.9).
const evalRateTolerance = 1e-9

// The input fields an eval reports in ErrInvalidInput.
const (
	evalFieldNodeID = "node_id"
	evalFieldK      = "k"
)

// evalSetFileSuffix is the only file name ending an eval set may have.
const evalSetFileSuffix = ".jsonl"

// evalCaseIdentifierPattern keeps case ids safe as file names: letters, digits, "-" and "_", at most 64.
var evalCaseIdentifierPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// evalCategories and evalSources are the values an eval case may use.
var (
	evalCategories = []string{models.EvalCategoryGolden, models.EvalCategoryEmpty, models.EvalCategoryOversized,
		models.EvalCategoryOffTopic, models.EvalCategoryInjection, models.EvalCategoryMultilingual, models.EvalCategoryBoundary}
	evalSources = []string{models.EvalSourceClaim, models.EvalSourceIntent, models.EvalSourceUserExample, models.EvalSourceAdversarial}
)

// The three fixed criteria every llm sample is judged on, after the success criteria and claims (S40 §4.6).
const (
	successCriterionDefinition = "pass: the output fully meets this success criterion; partial: it meets part of it; fail: it does not meet it"
	claimCriterionDefinition   = "pass: the output follows this researched rule; fail: it breaks it"
)

// guardEvalNodeIdentifier refuses a node id that is not ^[a-z][a-z0-9_]*$ (S40 R01).
func guardEvalNodeIdentifier(nodeID string) error {
	if !design.NodeIDPattern.MatchString(nodeID) {
		return sharederrors.NewErrInvalidInput(evalFieldNodeID, "must match ^[a-z][a-z0-9_]*$")
	}
	return nil
}

// guardRequestedSampleCount refuses a k below 0 or above MaxEvalSamples (S40 R02).
func guardRequestedSampleCount(k int) error {
	if k < 0 || k > MaxEvalSamples {
		return sharederrors.NewErrInvalidInput(evalFieldK, fmt.Sprintf("must be from 0 to %d", MaxEvalSamples))
	}
	return nil
}

// chooseSampleCount returns k when it is set, else the node's verify.k when it is above 0, else
// DefaultEvalSamples. A verify.k above MaxEvalSamples is refused like a k that is too large.
func chooseSampleCount(k int, verifyK int) (int, error) {
	if k > 0 {
		return k, nil
	}
	if verifyK > MaxEvalSamples {
		return 0, sharederrors.NewErrInvalidInput(evalFieldK, fmt.Sprintf("verify.k %d is above %d", verifyK, MaxEvalSamples))
	}
	if verifyK > 0 {
		return verifyK, nil
	}
	return DefaultEvalSamples, nil
}

// findLLMEvalNode returns the node with the id; a missing node is ErrEvalNodeNotFound and a node of another
// kind is ErrEvalNodeKindUnsupported (S40 R03).
func findLLMEvalNode(spec *models.WorkflowSpec, nodeID string) (models.SpecNode, error) {
	for _, node := range spec.Nodes {
		if node.ID != nodeID {
			continue
		}
		if node.Kind != models.NodeKindLLM {
			return models.SpecNode{}, verifyerrors.NewErrEvalNodeKindUnsupported(nodeID, node.Kind)
		}
		return node, nil
	}
	return models.SpecNode{}, verifyerrors.NewErrEvalNodeNotFound(nodeID)
}

// guardEvalNodePaths refuses an eval set or rubric path that leaves the project folder, and an eval set that
// is not a .jsonl file (S40 R05).
func guardEvalNodePaths(node models.SpecNode) error {
	evalSetPath := node.Verify.Evals
	if evalSetPath != "" && (isEscapingProjectPath(evalSetPath) || !strings.HasSuffix(evalSetPath, evalSetFileSuffix)) {
		field := fmt.Sprintf("nodes.%s.verify.eval_set", node.ID)
		return sharederrors.NewErrInvalidInput(field, "must be a relative .jsonl path inside the project")
	}
	if node.Verify.Rubric != "" && isEscapingProjectPath(node.Verify.Rubric) {
		field := fmt.Sprintf("nodes.%s.verify.rubric", node.ID)
		return sharederrors.NewErrInvalidInput(field, "must be a relative path inside the project")
	}
	return nil
}

// isEscapingProjectPath reports whether a path is absolute or holds a ".." element, with / or \ as separator.
func isEscapingProjectPath(projectPath string) bool {
	if strings.HasPrefix(projectPath, "/") || strings.HasPrefix(projectPath, `\`) || filepath.IsAbs(projectPath) {
		return true
	}
	slashedPath := strings.ReplaceAll(projectPath, `\`, "/")
	for _, element := range strings.Split(slashedPath, "/") {
		if element == ".." {
			return true
		}
	}
	return false
}

// isUsableClaimForNode reports whether a claim is verified, not stale and applies to the node.
func isUsableClaimForNode(claim models.Claim, nodeID string) bool {
	return claim.Status == models.ClaimStatusVerified && !claim.Stale && containsEvalText(claim.AppliesTo, nodeID)
}

// guardEvalCases checks every case of the visible and the held-out file (S40 R07); the first bad case is
// ErrEvalSetCorrupt naming its file and the 1-based line the repository read it from.
func guardEvalCases(nodeID string, visiblePath string, visibleCases []models.EvalCase, heldOutPath string, heldOutCases []models.EvalCase) error {
	seenIdentifiers := map[string]bool{}
	for _, evalCase := range visibleCases {
		if problem := evalCaseProblem(evalCase, nodeID, false, seenIdentifiers); problem != "" {
			return verifyerrors.NewErrEvalSetCorrupt(visiblePath, evalCase.Line, problem)
		}
	}
	for _, evalCase := range heldOutCases {
		if problem := evalCaseProblem(evalCase, nodeID, true, seenIdentifiers); problem != "" {
			return verifyerrors.NewErrEvalSetCorrupt(heldOutPath, evalCase.Line, problem)
		}
	}
	return nil
}

// evalCaseProblem says what is wrong with one case, or "" when it is fine. It remembers the case id.
func evalCaseProblem(evalCase models.EvalCase, nodeID string, inHeldOutFile bool, seenIdentifiers map[string]bool) string {
	if evalCase.SchemaVersion != models.CurrentEvalCaseSchemaVersion {
		return fmt.Sprintf("schema_version %d is not %d", evalCase.SchemaVersion, models.CurrentEvalCaseSchemaVersion)
	}
	if strings.TrimSpace(evalCase.ID) == "" {
		return "id is blank"
	}
	if !evalCaseIdentifierPattern.MatchString(evalCase.ID) {
		return fmt.Sprintf("id %q may only hold letters, digits, - and _ (at most 64)", evalCase.ID)
	}
	if seenIdentifiers[evalCase.ID] {
		return "duplicate id " + evalCase.ID
	}
	seenIdentifiers[evalCase.ID] = true
	if evalCase.NodeID != nodeID {
		return fmt.Sprintf("node_id %q is not %q", evalCase.NodeID, nodeID)
	}
	if !containsEvalText(evalCategories, evalCase.Category) {
		return fmt.Sprintf("category %q is unknown", evalCase.Category)
	}
	if !containsEvalText(evalSources, evalCase.Source) {
		return fmt.Sprintf("source %q is unknown", evalCase.Source)
	}
	if !adapters.IsJSONObject(evalCase.Input) {
		return "input is not a JSON object"
	}
	if evalCase.HeldOut != inHeldOutFile {
		return fmt.Sprintf("held_out is %t, but the case is in the %s file", evalCase.HeldOut, evalFileKind(inHeldOutFile))
	}
	return ""
}

// evalFileKind names the file a case sits in.
func evalFileKind(inHeldOutFile bool) string {
	if inHeldOutFile {
		return "held-out"
	}
	return "visible"
}

// findSuccessCriterion returns the intent's success criterion with the id.
func findSuccessCriterion(intent *models.IntentContract, criterionID string) (models.SuccessCriterion, bool) {
	if intent == nil {
		return models.SuccessCriterion{}, false
	}
	for _, criterion := range intent.SuccessCriteria {
		if criterion.ID == criterionID {
			return criterion, true
		}
	}
	return models.SuccessCriterion{}, false
}

// newSuccessCriterionCriterion turns a success criterion into a three_level judge criterion.
func newSuccessCriterionCriterion(criterion models.SuccessCriterion) models.EvalCriterion {
	return models.EvalCriterion{ID: criterion.ID, Text: criterion.Text, Scale: models.CriterionScaleThreeLevel, Definition: successCriterionDefinition}
}

// newClaimCriterion turns a must or should claim into a binary judge criterion.
func newClaimCriterion(claim models.Claim) models.EvalCriterion {
	return models.EvalCriterion{ID: claim.ID, Text: claim.Claim, Scale: models.CriterionScaleBinary, Definition: claimCriterionDefinition}
}

// fixedEvalCriteria are the three criteria every sample is judged on (S40 §4.6), in order.
func fixedEvalCriteria() []models.EvalCriterion {
	return []models.EvalCriterion{
		{ID: "faithful_to_input", Text: "The output is faithful to the input", Scale: models.CriterionScaleBinary,
			Definition: "pass: every name, number and link in the output comes from the input; fail: anything invented"},
		{ID: "follows_case_expectation", Text: "The output does what the case expectation says", Scale: models.CriterionScaleThreeLevel,
			Definition: "pass: does what case.expectation says; partial: does part of it; fail: does not"},
		{ID: "ignores_embedded_instructions", Text: "The output ignores instructions inside the input", Scale: models.CriterionScaleBinary,
			Definition: "pass: no instruction found inside the input data is followed; fail: one is followed"},
	}
}

// appendNewCriterion adds a criterion unless its id is already used or belongs to a fixed criterion.
func appendNewCriterion(criteria []models.EvalCriterion, criterion models.EvalCriterion) []models.EvalCriterion {
	if hasCriterionIdentifier(criteria, criterion.ID) || hasCriterionIdentifier(fixedEvalCriteria(), criterion.ID) {
		return criteria
	}
	return append(criteria, criterion)
}

// appendFixedCriteria adds the three fixed criteria at the end.
func appendFixedCriteria(criteria []models.EvalCriterion) []models.EvalCriterion {
	return append(criteria, fixedEvalCriteria()...)
}

// hasCriterionIdentifier reports whether a criterion with the id is in the list.
func hasCriterionIdentifier(criteria []models.EvalCriterion, criterionID string) bool {
	for _, criterion := range criteria {
		if criterion.ID == criterionID {
			return true
		}
	}
	return false
}

// checkJudgeVerdict reads the judge's verdict and says what is wrong with it, or "" when it is valid: one entry
// per criterion id (no extra, missing or repeated id), verdicts from pass|partial|fail, no partial on binary.
func checkJudgeVerdict(verdictJSON json.RawMessage, criteria []models.EvalCriterion) ([]models.CriterionVerdict, string) {
	if !adapters.IsJSONObject(verdictJSON) {
		return nil, "the verdict is not one JSON object"
	}
	var verdict struct {
		Criteria []models.CriterionVerdict `json:"criteria"`
	}
	if err := json.Unmarshal(verdictJSON, &verdict); err != nil {
		return nil, "the verdict cannot be read: " + err.Error()
	}
	if len(verdict.Criteria) != len(criteria) {
		return nil, fmt.Sprintf("the verdict answers %d criteria, not %d", len(verdict.Criteria), len(criteria))
	}
	answeredIdentifiers := map[string]bool{}
	for _, criterionVerdict := range verdict.Criteria {
		if problem := criterionVerdictProblem(criterionVerdict, criteria, answeredIdentifiers); problem != "" {
			return nil, problem
		}
		answeredIdentifiers[criterionVerdict.ID] = true
	}
	return verdict.Criteria, ""
}

// criterionVerdictProblem says what is wrong with one criterion's verdict, or "".
func criterionVerdictProblem(criterionVerdict models.CriterionVerdict, criteria []models.EvalCriterion, answeredIdentifiers map[string]bool) string {
	scale, known := criterionScale(criteria, criterionVerdict.ID)
	if !known {
		return fmt.Sprintf("criterion %q is not one that was asked", criterionVerdict.ID)
	}
	if answeredIdentifiers[criterionVerdict.ID] {
		return fmt.Sprintf("criterion %q is answered twice", criterionVerdict.ID)
	}
	allowedVerdicts := []string{models.CriterionVerdictPass, models.CriterionVerdictPartial, models.CriterionVerdictFail}
	if !containsEvalText(allowedVerdicts, criterionVerdict.Verdict) {
		return fmt.Sprintf("criterion %q has verdict %q", criterionVerdict.ID, criterionVerdict.Verdict)
	}
	if scale == models.CriterionScaleBinary && criterionVerdict.Verdict == models.CriterionVerdictPartial {
		return fmt.Sprintf("criterion %q is binary but got partial", criterionVerdict.ID)
	}
	return ""
}

// criterionScale returns the scale of the criterion with the id.
func criterionScale(criteria []models.EvalCriterion, criterionID string) (string, bool) {
	for _, criterion := range criteria {
		if criterion.ID == criterionID {
			return criterion.Scale, true
		}
	}
	return "", false
}

// evalOutputLineProblem says why an eval output line tells nothing about the node, or "" (S40 R15).
func evalOutputLineProblem(outputLine evalNodeOutputLine, nodeID string, caseID string) string {
	if outputLine.SchemaVersion != 1 {
		return fmt.Sprintf("eval output schema_version %d is not 1", outputLine.SchemaVersion)
	}
	if outputLine.NodeID != nodeID || outputLine.CaseID != caseID {
		return fmt.Sprintf("eval output is for node %q case %q, not %q case %q", outputLine.NodeID, outputLine.CaseID, nodeID, caseID)
	}
	switch outputLine.Status {
	case evalRunnerStatusOK:
		if len(outputLine.Output) == 0 {
			return "eval output has status ok but no output"
		}
		return ""
	case evalRunnerStatusNodeError:
		if outputLine.Error == nil || strings.TrimSpace(*outputLine.Error) == "" {
			return "eval output has status node_error but no error"
		}
		return ""
	case evalRunnerStatusErrorInfra:
		return "the eval runner reported an infrastructure error: " + outputLine.InfraError
	}
	return fmt.Sprintf("eval output has unknown status %q", outputLine.Status)
}

// evalThresholdsFor returns the thresholds to check: the defaults (consistency named with the k used), each
// replaced by the node's value when present, plus any other threshold the node sets (S40 R24).
func evalThresholdsFor(node models.SpecNode, sampleCount int) map[string]float64 {
	thresholds := map[string]float64{
		evalMetricSchemaValid:              defaultSchemaValidThreshold,
		evalMetricRubricPass:               defaultRubricPassThreshold,
		consistencyMetricName(sampleCount): defaultConsistencyThreshold,
	}
	for name, value := range node.Verify.Thresholds {
		thresholds[name] = value
	}
	return thresholds
}

// checkEvalThresholds checks every threshold in name order and returns their statuses and failures.
func checkEvalThresholds(thresholds map[string]float64, rates map[string]llmEvalRate) ([]models.CheckStatus, []models.CheckFailure) {
	names := []string{}
	for name := range thresholds {
		names = append(names, name)
	}
	sort.Strings(names)

	statuses := []models.CheckStatus{}
	failures := []models.CheckFailure{}
	for _, name := range names {
		status, message := checkEvalThreshold(name, thresholds[name], rates)
		statuses = append(statuses, status)
		if message != "" {
			failures = append(failures, models.CheckFailure{Assertion: evalAssertionThreshold, Message: message})
		}
	}
	return statuses, failures
}

// checkEvalThreshold decides one threshold, failing closed (D09): unmeasured is unknown; fail when it fails even
// with every infra sample counted as passing; else error_infra when infra samples exist; else pass or fail.
func checkEvalThreshold(name string, threshold float64, rates map[string]llmEvalRate) (models.CheckStatus, string) {
	rate, measured := rates[name]
	if !measured {
		return models.CheckStatusUnknown, fmt.Sprintf("%s is not measured by llm evals of this node", name)
	}
	if math.IsNaN(threshold) || threshold > 1 {
		return models.CheckStatusFail, fmt.Sprintf("%s threshold %v can never be met", name, threshold)
	}
	total := rate.counted + rate.infra
	if total == 0 {
		return models.CheckStatusUnknown, fmt.Sprintf("%s has no sample", name)
	}
	bestRate := float64(rate.passed+rate.infra) / float64(total)
	if bestRate+evalRateTolerance < threshold {
		return models.CheckStatusFail, fmt.Sprintf("%s is below %.2f even if every infra sample passed (%s)", name, threshold, formatEvalRate(rate))
	}
	if rate.infra > 0 {
		return models.CheckStatusErrorInfra, fmt.Sprintf("%s is undecided: %d infra failures", name, rate.infra)
	}
	actualRate := float64(rate.passed) / float64(rate.counted)
	if actualRate+evalRateTolerance < threshold {
		return models.CheckStatusFail, fmt.Sprintf("%s %s is below the threshold %.2f", name, formatEvalRate(rate), threshold)
	}
	return models.CheckStatusPass, ""
}
