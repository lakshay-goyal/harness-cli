package design

import (
	"fmt"
	"math"
	"strings"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
)

// Numbers and texts the scoring rules use.
const (
	claimCitationPrefix               = "research://claims/"
	approvalHundredthsPerApproval     = 100
	humanEffortZeroAtApprovalsPerWeek = 20
	pointsLostPerApprovalHundredth    = designmodels.MaxDesignPoints / (humanEffortZeroAtApprovalsPerWeek * approvalHundredthsPerApproval)
	runCostPointsLostAtTheBudget      = 5000
	daysInScoringMonth                = 30
	daysInScoringWeek                 = 7
	scoringWeightedScoreDivisor       = 1000000
	scoringReliabilitySubCheckCount   = 4
	scoringRiskHalfCount              = 2
	noSpecNote                        = "no spec to score"
	noIntentNote                      = "no intent to score against"
	noSuccessCriteriaNote             = "intent has no success criteria"
	noMustClaimsNote                  = "no must claims to implement"
	noStartNodeNote                   = "no start node, so no path can be proven gated"
	noCostProjectionNote              = "run cost unknown: no cost projection"
	noBudgetNote                      = "intent has no monthly budget"
	pricesStaleNote                   = "prices may be out of date"
	runsPerMonthUnknownNote           = "approvals per week unknown: runs per month unknown"
	noFailureNotificationNote         = "no failure notification in on_error"
)

// DesignScoringService scores a spec variant on the weighted design rubric (PRD §8 phase 2).
type DesignScoringService interface {
	ScoreVariant(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, claims []researchmodels.Claim, cost *sharedmodels.CostProjection) designmodels.DesignScore
}

type designScoringService struct {
	weights designmodels.DesignWeights
}

// designShare is how many nodes passed one check, out of how many were judged, and which ones failed.
type designShare struct {
	passed  int
	total   int
	failing []string
}

// DefaultDesignWeights returns the PRD weights: 30, 20, 15, 15, 10, 10.
func DefaultDesignWeights() designmodels.DesignWeights {
	return designmodels.DesignWeights{
		IntentCoverage: 30, Reliability: 20, BestPractice: 15,
		RiskCompliance: 15, RunCost: 10, HumanEffort: 10,
	}
}

// NewDesignScoringService checks the weights and builds the service.
func NewDesignScoringService(weights designmodels.DesignWeights) (DesignScoringService, error) {
	if err := checkDesignWeights(weights); err != nil {
		return nil, err
	}
	return &designScoringService{weights: weights}, nil
}

// ScoreVariant turns a spec, its intent, the research claims and the cost projection into a design score.
// It never fails: missing or bad inputs lower the score and leave a note.
func (service *designScoringService) ScoreVariant(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, claims []researchmodels.Claim, cost *sharedmodels.CostProjection) designmodels.DesignScore {
	// 1. Without a spec there is nothing to score.
	if spec == nil {
		return service.scoreMissingSpec()
	}
	// 2. A missing intent is scored as an empty intent, with a note on the criteria it affects.
	intentWasMissing := intent == nil
	if intentWasMissing {
		intent = &intakemodels.IntentContract{}
	}
	mustClaims := countedMustClaims(claims)

	// 3. Score the six criteria.
	coverage, uncovered := scoreIntentCoverage(spec, intent)
	reliability := scoreReliability(spec)
	bestPractice, unimplemented := scoreBestPractice(spec, mustClaims)
	risk, ungated := scoreRiskCompliance(spec, intent, mustClaims)
	runCost, monthlyCost, costKnown := scoreRunCost(intent, cost)
	humanEffort, approvalsPerWeek, approvalsKnown, oneTimeApprovals := scoreHumanEffort(spec, intent, cost)

	// 4. Say so when the intent was missing.
	if intentWasMissing {
		coverage.Notes = append(coverage.Notes, noIntentNote)
		runCost.Notes = append(runCost.Notes, noIntentNote)
		humanEffort.Notes = append(humanEffort.Notes, noIntentNote)
	}

	// 5. Apply the weights, add up the total and fill in the facts.
	criteria := []designmodels.DesignCriterionScore{coverage, reliability, bestPractice, risk, runCost, humanEffort}
	score := service.buildScore(spec.ID, criteria)
	score.CostKnown = costKnown
	score.MonthlyCostUSD = monthlyCost
	score.ApprovalsKnown = approvalsKnown
	score.ApprovalsPerWeek = approvalsPerWeek
	score.OneTimeApprovals = oneTimeApprovals
	score.UncoveredCriteria = uncovered
	score.UnimplementedMustClaims = unimplemented
	score.UngatedExternalWrites = ungated
	return score
}

// scoreMissingSpec scores a nil spec: every criterion gets 0 points and a note.
func (service *designScoringService) scoreMissingSpec() designmodels.DesignScore {
	criteria := []designmodels.DesignCriterionScore{}
	for _, name := range designCriterionNames() {
		criteria = append(criteria, newDesignCriterion(name, 0, noSpecNote, []string{noSpecNote}))
	}
	return service.buildScore("", criteria)
}

// buildScore sets each criterion's weight and weighted score, then adds up the total.
func (service *designScoringService) buildScore(specID string, criteria []designmodels.DesignCriterionScore) designmodels.DesignScore {
	weightValues := designWeightValues(service.weights)
	weightedSum := 0
	for position := range criteria {
		weight := weightValues[position]
		points := criteria[position].Points
		criteria[position].Weight = weight
		criteria[position].WeightedScore = float64(weight*points) / scoringWeightedScoreDivisor
		weightedSum += weight * points
	}
	return designmodels.DesignScore{
		SchemaVersion:           designmodels.CurrentDesignScoreSchemaVersion,
		SpecID:                  specID,
		Total:                   float64(weightedSum) / scoringWeightedScoreDivisor,
		Weights:                 service.weights,
		Criteria:                criteria,
		UncoveredCriteria:       []string{},
		UnimplementedMustClaims: []string{},
		UngatedExternalWrites:   []string{},
	}
}

// designCriterionNames lists the criteria in the order they are always reported.
func designCriterionNames() []string {
	return []string{
		designmodels.DesignCriterionIntentCoverage, designmodels.DesignCriterionReliability, designmodels.DesignCriterionBestPractice,
		designmodels.DesignCriterionRiskCompliance, designmodels.DesignCriterionRunCost, designmodels.DesignCriterionHumanEffort,
	}
}

// designWeightValues lists the weights in the same order as designCriterionNames.
func designWeightValues(weights designmodels.DesignWeights) []int {
	return []int{
		weights.IntentCoverage, weights.Reliability, weights.BestPractice,
		weights.RiskCompliance, weights.RunCost, weights.HumanEffort,
	}
}

// newDesignCriterion builds one criterion score; the weight is added later.
func newDesignCriterion(name string, points int, measured string, notes []string) designmodels.DesignCriterionScore {
	if notes == nil {
		notes = []string{}
	}
	return designmodels.DesignCriterionScore{
		Criterion: name,
		Points:    points,
		Score:     float64(points) / designmodels.MaxDesignPoints,
		Measured:  measured,
		Notes:     notes,
	}
}

// sharePoints turns "passed out of total" into points; nothing to judge gives the best score.
func sharePoints(passed int, total int) int {
	if total == 0 {
		return designmodels.MaxDesignPoints
	}
	share := float64(designmodels.MaxDesignPoints*passed) / float64(total)
	return int(math.Round(share))
}

// scoreIntentCoverage counts the success criteria that a node covers and tests.
func scoreIntentCoverage(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) (designmodels.DesignCriterionScore, []string) {
	identifiers := successCriterionIdentifiers(intent)
	uncovered := []string{}
	for _, identifier := range identifiers {
		if !specCoversWithTest(spec, identifier) {
			uncovered = append(uncovered, identifier)
		}
	}
	covered := len(identifiers) - len(uncovered)
	measured := fmt.Sprintf("%d of %d success criteria have a covering node with a planned test", covered, len(identifiers))
	if len(identifiers) == 0 {
		return newDesignCriterion(designmodels.DesignCriterionIntentCoverage, 0, measured, []string{noSuccessCriteriaNote}), uncovered
	}
	points := sharePoints(covered, len(identifiers))
	return newDesignCriterion(designmodels.DesignCriterionIntentCoverage, points, measured, nil), uncovered
}

// successCriterionIdentifiers lists the non-blank success criterion ids, the first one winning on repeats.
func successCriterionIdentifiers(intent *intakemodels.IntentContract) []string {
	identifiers := []string{}
	seen := map[string]bool{}
	for _, criterion := range intent.SuccessCriteria {
		if strings.TrimSpace(criterion.ID) == "" || seen[criterion.ID] {
			continue
		}
		seen[criterion.ID] = true
		identifiers = append(identifiers, criterion.ID)
	}
	return identifiers
}

// specCoversWithTest says whether some node covers the criterion and has a planned test.
func specCoversWithTest(spec *designmodels.WorkflowSpec, criterionIdentifier string) bool {
	for _, node := range spec.Nodes {
		if nodeCoversCriterion(node, criterionIdentifier) && nodeHasPlannedTest(node) {
			return true
		}
	}
	return false
}

// nodeCoversCriterion says whether the node lists the criterion in its covers.
func nodeCoversCriterion(node designmodels.SpecNode, criterionIdentifier string) bool {
	for _, covered := range node.Covers {
		if covered == criterionIdentifier {
			return true
		}
	}
	return false
}

// nodeHasPlannedTest says whether the node's verify block lists any test.
func nodeHasPlannedTest(node designmodels.SpecNode) bool {
	verify := node.Verify
	if len(verify.Fixtures) > 0 || len(verify.Assert) > 0 || len(verify.ContractTests) > 0 || len(verify.Mutants) > 0 {
		return true
	}
	return strings.TrimSpace(verify.Evals) != "" || strings.TrimSpace(verify.Rubric) != ""
}

// scoreReliability averages four sub-checks: retries, idempotency, failure notification, checked outputs.
func scoreReliability(spec *designmodels.WorkflowSpec) designmodels.DesignCriterionScore {
	retries := retrySubCheck(spec)
	idempotency := idempotencySubCheck(spec)
	checked := checkedOutputsSubCheck(spec)
	notified := spec.OnError != nil && strings.TrimSpace(spec.OnError.Notify) != ""

	notes := []string{}
	if len(retries.failing) > 0 {
		notes = append(notes, "no retry: "+strings.Join(retries.failing, ", "))
	}
	if len(idempotency.failing) > 0 {
		notes = append(notes, "no idempotency key: "+strings.Join(idempotency.failing, ", "))
	}
	notificationPoints := 0
	notificationText := "no"
	if notified {
		notificationPoints = designmodels.MaxDesignPoints
		notificationText = "yes"
	} else {
		notes = append(notes, noFailureNotificationNote)
	}
	if len(checked.failing) > 0 {
		notes = append(notes, "unchecked output: "+strings.Join(checked.failing, ", "))
	}

	sum := sharePoints(retries.passed, retries.total) + sharePoints(idempotency.passed, idempotency.total) +
		notificationPoints + sharePoints(checked.passed, checked.total)
	points := int(math.Round(float64(sum) / scoringReliabilitySubCheckCount))
	measured := fmt.Sprintf("retries %d/%d · idempotency keys %d/%d · failure notification %s · checked outputs %d/%d",
		retries.passed, retries.total, idempotency.passed, idempotency.total, notificationText, checked.passed, checked.total)
	return newDesignCriterion(designmodels.DesignCriterionReliability, points, measured, notes)
}

// retrySubCheck judges the nodes that can fail from outside: do they retry at least once?
func retrySubCheck(spec *designmodels.WorkflowSpec) designShare {
	share := designShare{failing: []string{}}
	for _, node := range spec.Nodes {
		if !nodeCanFailFromOutside(node) {
			continue
		}
		share.total++
		if node.Retry != nil && node.Retry.Max >= 1 {
			share.passed++
		} else {
			share.failing = append(share.failing, node.ID)
		}
	}
	return share
}

// nodeCanFailFromOutside is true for action, llm and agent nodes, and for nodes that read or write.
func nodeCanFailFromOutside(node designmodels.SpecNode) bool {
	switch node.Kind {
	case designmodels.NodeKindAction, designmodels.NodeKindLLM, designmodels.NodeKindAgent:
		return true
	}
	return nodeWrites(node) || node.Effects == designmodels.NodeEffectRead
}

// nodeWrites is true for write and external_write nodes.
func nodeWrites(node designmodels.SpecNode) bool {
	return node.Effects == designmodels.NodeEffectWrite || node.Effects == designmodels.NodeEffectExternalWrite
}

// idempotencySubCheck judges the writing nodes: do they have an idempotency key?
func idempotencySubCheck(spec *designmodels.WorkflowSpec) designShare {
	share := designShare{failing: []string{}}
	for _, node := range spec.Nodes {
		if !nodeWrites(node) {
			continue
		}
		share.total++
		if strings.TrimSpace(node.IdempotencyKey) != "" {
			share.passed++
		} else {
			share.failing = append(share.failing, node.ID)
		}
	}
	return share
}

// checkedOutputsSubCheck judges llm and agent nodes (output schema) and check nodes (on_fail).
func checkedOutputsSubCheck(spec *designmodels.WorkflowSpec) designShare {
	share := designShare{failing: []string{}}
	for _, node := range spec.Nodes {
		isModelNode := node.Kind == designmodels.NodeKindLLM || node.Kind == designmodels.NodeKindAgent
		if !isModelNode && node.Kind != designmodels.NodeKindCheck {
			continue
		}
		share.total++
		outputIsChecked := strings.TrimSpace(node.OnFail) != ""
		if isModelNode {
			outputIsChecked = strings.TrimSpace(node.Out.Schema) != ""
		}
		if outputIsChecked {
			share.passed++
		} else {
			share.failing = append(share.failing, node.ID)
		}
	}
	return share
}

// countedMustClaims keeps the must claims that are not rejected, the first one winning on repeated ids.
func countedMustClaims(claims []researchmodels.Claim) []researchmodels.Claim {
	counted := []researchmodels.Claim{}
	seen := map[string]bool{}
	for _, claim := range claims {
		if claim.Level != researchmodels.ClaimLevelMust || claim.Status == researchmodels.ClaimStatusRejected || seen[claim.ID] {
			continue
		}
		seen[claim.ID] = true
		counted = append(counted, claim)
	}
	return counted
}

// scoreBestPractice counts the must claims that the spec cites.
func scoreBestPractice(spec *designmodels.WorkflowSpec, mustClaims []researchmodels.Claim) (designmodels.DesignCriterionScore, []string) {
	unimplemented := []string{}
	for _, claim := range mustClaims {
		if !specCitesClaim(spec, claim.ID) {
			unimplemented = append(unimplemented, claim.ID)
		}
	}
	implemented := len(mustClaims) - len(unimplemented)
	measured := fmt.Sprintf("%d of %d must claims are cited by the spec", implemented, len(mustClaims))
	if len(mustClaims) == 0 {
		return newDesignCriterion(designmodels.DesignCriterionBestPractice, designmodels.MaxDesignPoints, measured, []string{noMustClaimsNote}), unimplemented
	}
	points := sharePoints(implemented, len(mustClaims))
	return newDesignCriterion(designmodels.DesignCriterionBestPractice, points, measured, nil), unimplemented
}

// specCitesClaim says whether a node cites the claim in rate_limit or in a rule.
func specCitesClaim(spec *designmodels.WorkflowSpec, claimIdentifier string) bool {
	citation := claimCitationPrefix + claimIdentifier
	for _, node := range spec.Nodes {
		if node.RateLimit == citation {
			return true
		}
		for _, rule := range node.Rules {
			if textContainsCitation(rule, citation) {
				return true
			}
		}
	}
	return false
}

// textContainsCitation finds the citation in the text where no digit follows it (C1 is not C12).
func textContainsCitation(text string, citation string) bool {
	searchFrom := 0
	for searchFrom <= len(text) {
		found := strings.Index(text[searchFrom:], citation)
		if found < 0 {
			return false
		}
		end := searchFrom + found + len(citation)
		if end >= len(text) || text[end] < '0' || text[end] > '9' {
			return true
		}
		searchFrom += found + 1
	}
	return false
}

// scoreRiskCompliance averages the share of gated external writes and the share of cited legal and platform claims.
func scoreRiskCompliance(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, mustClaims []researchmodels.Claim) (designmodels.DesignCriterionScore, []string) {
	externalWriteCount := countExternalWrites(spec)
	ungated, hasStartNode := ungatedExternalWrites(spec)
	notes := []string{}
	if autonomyGatesExternalWrites(intent.Autonomy) {
		ungated = []string{}
	} else if !hasStartNode && len(ungated) > 0 {
		notes = append(notes, noStartNodeNote)
	}
	gatedCount := externalWriteCount - len(ungated)

	complianceTotal, complianceCited := 0, 0
	for _, claim := range mustClaims {
		if claim.Facet != researchmodels.ClaimFacetLegal && claim.Facet != researchmodels.ClaimFacetPlatform {
			continue
		}
		complianceTotal++
		if specCitesClaim(spec, claim.ID) {
			complianceCited++
		}
	}

	sum := sharePoints(gatedCount, externalWriteCount) + sharePoints(complianceCited, complianceTotal)
	points := int(math.Round(float64(sum) / scoringRiskHalfCount))
	measured := fmt.Sprintf("%d of %d external writes gated · %d of %d legal and platform must claims cited",
		gatedCount, externalWriteCount, complianceCited, complianceTotal)
	return newDesignCriterion(designmodels.DesignCriterionRiskCompliance, points, measured, notes), ungated
}

// countExternalWrites counts the nodes that write to the outside world.
func countExternalWrites(spec *designmodels.WorkflowSpec) int {
	count := 0
	for _, node := range spec.Nodes {
		if node.Effects == designmodels.NodeEffectExternalWrite {
			count++
		}
	}
	return count
}

// autonomyGatesExternalWrites is true for L0 and L1: a person approves every external effect.
func autonomyGatesExternalWrites(autonomy intakemodels.AutonomyLevel) bool {
	return autonomy == intakemodels.AutonomyDraftOnly || autonomy == intakemodels.AutonomyApproveEach
}

// isGateNode says whether a person must approve at this node.
func isGateNode(node designmodels.SpecNode) bool {
	return node.Kind == designmodels.NodeKindHuman || node.Human != nil
}

// ungatedExternalWrites lists the external writes a run can reach without passing a gate, in spec order.
// The second value is false when the spec has nodes but no start node.
func ungatedExternalWrites(spec *designmodels.WorkflowSpec) ([]string, bool) {
	firstNodes := firstNodeByIdentifier(spec)
	followers, hasIncoming := followersOfEachNode(spec, firstNodes)
	startIdentifiers := []string{}
	seenStart := map[string]bool{}
	for _, node := range spec.Nodes {
		if !hasIncoming[node.ID] && !seenStart[node.ID] {
			seenStart[node.ID] = true
			startIdentifiers = append(startIdentifiers, node.ID)
		}
	}
	hasStartNode := len(startIdentifiers) > 0 || len(spec.Nodes) == 0
	reached := reachWithoutGate(startIdentifiers, followers, firstNodes)

	ungated := []string{}
	for _, node := range spec.Nodes {
		if node.Effects != designmodels.NodeEffectExternalWrite || isGateNode(node) {
			continue
		}
		if reached[node.ID] || !hasStartNode {
			ungated = append(ungated, node.ID)
		}
	}
	return ungated, hasStartNode
}

// firstNodeByIdentifier maps each node id to the first node that uses it.
func firstNodeByIdentifier(spec *designmodels.WorkflowSpec) map[string]designmodels.SpecNode {
	firstNodes := map[string]designmodels.SpecNode{}
	for _, node := range spec.Nodes {
		if _, exists := firstNodes[node.ID]; !exists {
			firstNodes[node.ID] = node
		}
	}
	return firstNodes
}

// followersOfEachNode reads the edges between known nodes: who follows whom, and who has an incoming edge.
func followersOfEachNode(spec *designmodels.WorkflowSpec, firstNodes map[string]designmodels.SpecNode) (map[string][]string, map[string]bool) {
	followers := map[string][]string{}
	hasIncoming := map[string]bool{}
	for _, edge := range spec.Edges {
		_, fromExists := firstNodes[edge[0]]
		_, toExists := firstNodes[edge[1]]
		if !fromExists || !toExists {
			continue
		}
		followers[edge[0]] = append(followers[edge[0]], edge[1])
		hasIncoming[edge[1]] = true
	}
	return followers, hasIncoming
}

// reachWithoutGate walks the graph breadth first from the start nodes and never walks on past a gate node.
func reachWithoutGate(startIdentifiers []string, followers map[string][]string, firstNodes map[string]designmodels.SpecNode) map[string]bool {
	reached := map[string]bool{}
	queue := []string{}
	for _, identifier := range startIdentifiers {
		reached[identifier] = true
		queue = append(queue, identifier)
	}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if isGateNode(firstNodes[current]) {
			continue
		}
		for _, next := range followers[current] {
			if reached[next] {
				continue
			}
			reached[next] = true
			queue = append(queue, next)
		}
	}
	return reached
}

// scoreRunCost compares the projected monthly cost with the intent's monthly budget.
func scoreRunCost(intent *intakemodels.IntentContract, cost *sharedmodels.CostProjection) (designmodels.DesignCriterionScore, float64, bool) {
	if cost == nil {
		return newDesignCriterion(designmodels.DesignCriterionRunCost, 0, "run cost unknown", []string{noCostProjectionNote}), 0, false
	}
	budget := intent.Budget.LLMUSDPerMonth
	measured := fmt.Sprintf("$%.2f per month against a $%.2f budget", cost.TotalUSDPerMonth, budget)
	notes := []string{}
	points := 0
	if budget > 0 {
		points = runCostPoints(cost.TotalUSDPerMonth, budget)
	} else {
		notes = append(notes, noBudgetNote)
	}
	if cost.PricesStale {
		notes = append(notes, pricesStaleNote)
	}
	return newDesignCriterion(designmodels.DesignCriterionRunCost, points, measured, notes), cost.TotalUSDPerMonth, true
}

// runCostPoints gives 10000 for free, 5000 at the budget and 0 above it.
func runCostPoints(monthlyCost float64, budget float64) int {
	ratio := monthlyCost / budget
	if ratio > 1 {
		return 0
	}
	// The explicit conversion stops the compiler from fusing multiply and subtract on arm64.
	lostPoints := float64(runCostPointsLostAtTheBudget * ratio)
	remaining := designmodels.MaxDesignPoints - lostPoints
	return int(math.Round(remaining))
}

// scoreHumanEffort counts the approvals a person gives each week.
func scoreHumanEffort(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, cost *sharedmodels.CostProjection) (designmodels.DesignCriterionScore, float64, bool, int) {
	approvalsPerRun := countApprovalsPerRun(spec, intent)
	oneTimeApprovals := countCanaryApprovals(spec, intent)
	if cost == nil && approvalsPerRun == 0 {
		best := newDesignCriterion(designmodels.DesignCriterionHumanEffort, designmodels.MaxDesignPoints, "0.00 approvals per week", nil)
		return best, 0, true, oneTimeApprovals
	}
	if cost == nil {
		unknown := newDesignCriterion(designmodels.DesignCriterionHumanEffort, 0, "approvals per week unknown", []string{runsPerMonthUnknownNote})
		return unknown, 0, false, oneTimeApprovals
	}
	hundredthsPerWeek := approvalHundredthsPerWeek(approvalsPerRun, cost.RunsPerMonth)
	points := designmodels.MaxDesignPoints - pointsLostPerApprovalHundredth*hundredthsPerWeek
	if points < 0 {
		points = 0
	}
	approvalsPerWeek := float64(hundredthsPerWeek) / approvalHundredthsPerApproval
	measured := fmt.Sprintf("%.2f approvals per week", approvalsPerWeek)
	return newDesignCriterion(designmodels.DesignCriterionHumanEffort, points, measured, nil), approvalsPerWeek, true, oneTimeApprovals
}

// countApprovalsPerRun counts one approval per gate node, plus one per plain external write unless L2 or L3.
func countApprovalsPerRun(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) int {
	autonomyIsAutomatic := intent.Autonomy == intakemodels.AutonomyApproveFirstRuns || intent.Autonomy == intakemodels.AutonomyAutomatic
	count := 0
	for _, node := range spec.Nodes {
		if isGateNode(node) {
			count++
		} else if !autonomyIsAutomatic && node.Effects == designmodels.NodeEffectExternalWrite {
			count++
		}
	}
	return count
}

// countCanaryApprovals is the one-time approvals of L2: every canary run approves each ungated external write.
func countCanaryApprovals(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) int {
	if intent.Autonomy != intakemodels.AutonomyApproveFirstRuns || intent.CanaryRuns <= 0 {
		return 0
	}
	ungated, _ := ungatedExternalWrites(spec)
	return intent.CanaryRuns * len(ungated)
}

// approvalHundredthsPerWeek turns approvals per run into hundredths of an approval per week.
func approvalHundredthsPerWeek(approvalsPerRun int, runsPerMonth int) int {
	if runsPerMonth <= 0 {
		return 0
	}
	hundredthsPerMonth := approvalHundredthsPerApproval * approvalsPerRun * runsPerMonth * daysInScoringWeek
	perWeek := float64(hundredthsPerMonth) / daysInScoringMonth
	return int(math.Round(perWeek))
}
