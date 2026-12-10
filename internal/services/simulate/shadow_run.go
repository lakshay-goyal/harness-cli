package simulate

import (
	"context"
	"log/slog"
	"sort"
	"time"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/simulaterepositories"
	"harness_cli/internal/requests"
)

// shadowSeed is the simulation seed both sides use, so their fixtures are the same.
const shadowSeed = 1

// maxShadowDifferencesKept is how many differences a comparison keeps; its counts always hold the totals.
const maxShadowDifferencesKept = 50

// The two sides of a shadow run, as error messages name them.
const (
	shadowSideBaseline  = "baseline"
	shadowSideCandidate = "candidate"
)

// ShadowSide is one version's simulation services.
type ShadowSide struct {
	SimulationService    SimulationService
	SimulationRepository simulaterepositories.SimulationRepository
}

// ShadowRunRequest asks for one paired simulation.
type ShadowRunRequest struct {
	Baseline        ShadowSide
	Candidate       ShadowSide
	ExpectedNodeIDs []string
}

// ShadowRunService runs the candidate beside the live version and compares their effects.
type ShadowRunService interface {
	RunShadow(ctx context.Context, request ShadowRunRequest) (monitormodels.ShadowComparison, error)
}

type shadowRunService struct {
	logger *slog.Logger
}

// NewShadowRunService creates a ShadowRunService.
func NewShadowRunService(logger *slog.Logger) ShadowRunService {
	return &shadowRunService{logger: logger}
}

// shadowSideOutcome is what one simulated side produced.
type shadowSideOutcome struct {
	status sharedmodels.CheckStatus
	runID  string
	ledger []verifymodels.LedgerEntry
}

// RunShadow simulates the live version and then the candidate on the same window and seed, and compares their
// ledgers. The candidate must pass or warn and every difference must be on an expected node.
func (service *shadowRunService) RunShadow(ctx context.Context, request ShadowRunRequest) (monitormodels.ShadowComparison, error) {
	// 1. Simulate the live version; it must run and pass (or warn), or there is nothing to compare with.
	baseline, err := simulateShadowSide(ctx, request.Baseline, shadowSideBaseline)
	if err != nil {
		return monitormodels.ShadowComparison{}, err
	}
	if err := guardShadowBaselineUsable(baseline.status); err != nil {
		return monitormodels.ShadowComparison{}, err
	}

	// 2. Simulate the candidate the same way.
	candidate, err := simulateShadowSide(ctx, request.Candidate, shadowSideCandidate)
	if err != nil {
		return monitormodels.ShadowComparison{}, err
	}

	// 3. Compare the two ledgers by time, node, connector and operation.
	differences := CompareShadowLedgers(baseline.ledger, candidate.ledger, request.ExpectedNodeIDs)
	comparison := buildShadowComparison(baseline, candidate, differences)
	service.logger.Info("shadow run compared", "baseline_run_id", baseline.runID, "candidate_run_id", candidate.runID,
		"expected_differences", comparison.ExpectedDifferences, "unexpected_differences", comparison.UnexpectedDifferences)

	// 4. The candidate must pass or warn, and no difference may be unexpected.
	if !comparison.Passed {
		return comparison, monitorerrors.NewErrShadowRunFailed(comparison.CandidateStatus, comparison.UnexpectedDifferences)
	}
	return comparison, nil
}

// simulateShadowSide runs one side and reads its ledger. Every failure to run is an infrastructure error naming the
// side, except a cancellation, which is returned unchanged.
func simulateShadowSide(ctx context.Context, side ShadowSide, sideName string) (shadowSideOutcome, error) {
	simulateRequest := requests.SimulateRequest{Window: requests.DefaultSimulationWindow, Faults: false, Seed: shadowSeed}
	layer, runID, err := side.SimulationService.Simulate(ctx, simulateRequest)
	if err != nil && ctx.Err() != nil {
		return shadowSideOutcome{}, err
	}
	if err != nil {
		return shadowSideOutcome{}, monitorerrors.NewErrShadowRunInfrastructure(sideName, err)
	}
	if layer.Status == sharedmodels.CheckStatusErrorInfra {
		return shadowSideOutcome{}, monitorerrors.NewErrShadowRunInfrastructure(sideName, nil)
	}
	outputs, err := side.SimulationRepository.FindOutputs(runID)
	if err != nil {
		return shadowSideOutcome{}, monitorerrors.NewErrShadowRunInfrastructure(sideName, err)
	}
	return shadowSideOutcome{status: layer.Status, runID: runID, ledger: outputs.Ledger}, nil
}

// guardShadowBaselineUsable refuses a live simulation that did not pass or warn (fail, unknown or skipped).
func guardShadowBaselineUsable(status sharedmodels.CheckStatus) error {
	if status == sharedmodels.CheckStatusPass || status == sharedmodels.CheckStatusWarn {
		return nil
	}
	return monitorerrors.NewErrShadowBaselineUnusable(string(status))
}

// buildShadowComparison counts the differences, keeps the first 50 and decides whether the shadow passed.
func buildShadowComparison(baseline shadowSideOutcome, candidate shadowSideOutcome, differences []monitormodels.ShadowDifference) monitormodels.ShadowComparison {
	comparison := monitormodels.ShadowComparison{
		BaselineRunID:    baseline.runID,
		CandidateRunID:   candidate.runID,
		BaselineStatus:   string(baseline.status),
		CandidateStatus:  string(candidate.status),
		BaselineEffects:  len(baseline.ledger),
		CandidateEffects: len(candidate.ledger),
		Differences:      []monitormodels.ShadowDifference{},
	}
	for _, difference := range differences {
		if difference.Expected {
			comparison.ExpectedDifferences++
		} else {
			comparison.UnexpectedDifferences++
		}
		if len(comparison.Differences) < maxShadowDifferencesKept {
			comparison.Differences = append(comparison.Differences, difference)
		}
	}
	candidatePassed := candidate.status == sharedmodels.CheckStatusPass || candidate.status == sharedmodels.CheckStatusWarn
	comparison.Passed = candidatePassed && comparison.UnexpectedDifferences == 0
	return comparison
}

// shadowLedgerKey is what makes two ledger writes "the same effect": payload, run id and idempotency key are ignored.
type shadowLedgerKey struct {
	atUnixNano int64
	nodeID     string
	connector  string
	operation  string
}

// CompareShadowLedgers counts the writes of each ledger by (time in UTC, node, connector, operation) and returns one
// difference per key whose counts differ, marked expected when its node is in expectedNodeIDs, sorted by time, node,
// connector and operation.
func CompareShadowLedgers(baseline []verifymodels.LedgerEntry, candidate []verifymodels.LedgerEntry, expectedNodeIDs []string) []monitormodels.ShadowDifference {
	baselineCounts := countShadowLedger(baseline)
	candidateCounts := countShadowLedger(candidate)
	expected := map[string]bool{}
	for _, nodeID := range expectedNodeIDs {
		expected[nodeID] = true
	}

	var differences []monitormodels.ShadowDifference
	for key := range unionShadowKeys(baselineCounts, candidateCounts) {
		if baselineCounts[key] == candidateCounts[key] {
			continue
		}
		differences = append(differences, monitormodels.ShadowDifference{
			At:             time.Unix(0, key.atUnixNano).UTC(),
			NodeID:         key.nodeID,
			Connector:      key.connector,
			Operation:      key.operation,
			BaselineCount:  baselineCounts[key],
			CandidateCount: candidateCounts[key],
			Expected:       expected[key.nodeID],
		})
	}
	sortShadowDifferences(differences)
	return differences
}

// countShadowLedger counts the writes of one ledger by key.
func countShadowLedger(ledger []verifymodels.LedgerEntry) map[shadowLedgerKey]int {
	counts := map[shadowLedgerKey]int{}
	for _, entry := range ledger {
		key := shadowLedgerKey{atUnixNano: entry.At.UnixNano(), nodeID: entry.NodeID, connector: entry.Connector, operation: entry.Operation}
		counts[key]++
	}
	return counts
}

// unionShadowKeys returns every key that appears in either count.
func unionShadowKeys(first map[shadowLedgerKey]int, second map[shadowLedgerKey]int) map[shadowLedgerKey]bool {
	keys := map[shadowLedgerKey]bool{}
	for key := range first {
		keys[key] = true
	}
	for key := range second {
		keys[key] = true
	}
	return keys
}

// sortShadowDifferences orders differences by time, then node, then connector, then operation.
func sortShadowDifferences(differences []monitormodels.ShadowDifference) {
	sort.Slice(differences, func(left int, right int) bool {
		first, second := differences[left], differences[right]
		if !first.At.Equal(second.At) {
			return first.At.Before(second.At)
		}
		if first.NodeID != second.NodeID {
			return first.NodeID < second.NodeID
		}
		if first.Connector != second.Connector {
			return first.Connector < second.Connector
		}
		return first.Operation < second.Operation
	})
}

// FixedClock returns a clock that always answers at, so both shadow sides start at the same minute (S44 Q09).
func FixedClock(at time.Time) func() time.Time {
	return func() time.Time { return at }
}
