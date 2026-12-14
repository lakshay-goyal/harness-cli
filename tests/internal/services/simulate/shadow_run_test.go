package simulate_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	simulate "harness_cli/internal/services/simulate"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/testutil"
)

// shadowTestStart is the minute both shadow simulations start at.
var shadowTestStart = time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)

// shadowTestEntry is one ledger write at a minute offset from shadowTestStart.
func shadowTestEntry(minute int, nodeID string, connector string, operation string, payload string) verifymodels.LedgerEntry {
	return verifymodels.LedgerEntry{
		SchemaVersion:  1,
		At:             shadowTestStart.Add(time.Duration(minute) * time.Minute),
		RunID:          fmt.Sprintf("fire-%d", minute),
		NodeID:         nodeID,
		Connector:      connector,
		Operation:      operation,
		Effects:        "external_write",
		Payload:        json.RawMessage(payload),
		IdempotencyKey: fmt.Sprintf("key-%d-%s", minute, payload),
	}
}

// shadowTestLedger is three fires of the live x-posting workflow: publish then record.
func shadowTestLedger() []verifymodels.LedgerEntry {
	return []verifymodels.LedgerEntry{
		shadowTestEntry(0, "publish", "x", "create_post", `{"text":"a"}`),
		shadowTestEntry(0, "record", "google-sheets", "update_row", `{"row":"1"}`),
		shadowTestEntry(240, "publish", "x", "create_post", `{"text":"b"}`),
		shadowTestEntry(240, "record", "google-sheets", "update_row", `{"row":"2"}`),
	}
}

// T06 (R22; spec E21, E22; finder E36): ledgers are compared by (at in UTC, node, connector, operation) counts;
// payload, run id and idempotency key are ignored; a difference is expected only on an expected node; differences
// are sorted by time, node, connector, operation.
func TestCompareShadowLedgersMarksExpectedAndUnexpectedDifferences(t *testing.T) {
	berlin := time.FixedZone("CET", 60*60)
	sameInstantOtherZone := shadowTestLedger()
	for index := range sameInstantOtherZone {
		sameInstantOtherZone[index].At = sameInstantOtherZone[index].At.In(berlin)
	}
	payloadChanged := shadowTestLedger()
	payloadChanged[0].Payload = json.RawMessage(`{"text":"completely different"}`)
	payloadChanged[0].RunID = "other-run"
	payloadChanged[0].IdempotencyKey = "other-key"
	withLinkedIn := append(shadowTestLedger(),
		shadowTestEntry(240, "publish_linkedin", "linkedin", "create_post", `{}`),
		shadowTestEntry(0, "publish_linkedin", "linkedin", "create_post", `{}`),
	)
	doubledPublish := append(shadowTestLedger(), shadowTestEntry(0, "publish", "x", "create_post", `{"text":"again"}`))

	testCases := []struct {
		name            string
		baseline        []verifymodels.LedgerEntry
		candidate       []verifymodels.LedgerEntry
		expectedNodeIDs []string
		want            []monitormodels.ShadowDifference
	}{
		{name: "equal", baseline: shadowTestLedger(), candidate: shadowTestLedger(), want: nil},
		{name: "both empty", baseline: nil, candidate: []verifymodels.LedgerEntry{}, want: nil},
		{name: "E22 payload only", baseline: shadowTestLedger(), candidate: payloadChanged, want: nil},
		{name: "same instant in another zone", baseline: shadowTestLedger(), candidate: sameInstantOtherZone, want: nil},
		{
			name:      "E21 missing record write",
			baseline:  shadowTestLedger(),
			candidate: shadowTestLedger()[:3],
			want: []monitormodels.ShadowDifference{
				{At: shadowTestStart.Add(240 * time.Minute), NodeID: "record", Connector: "google-sheets", Operation: "update_row", BaselineCount: 1, CandidateCount: 0},
			},
		},
		{
			name:            "new node expected, sorted by time",
			baseline:        shadowTestLedger(),
			candidate:       withLinkedIn,
			expectedNodeIDs: []string{"publish_linkedin"},
			want: []monitormodels.ShadowDifference{
				{At: shadowTestStart, NodeID: "publish_linkedin", Connector: "linkedin", Operation: "create_post", BaselineCount: 0, CandidateCount: 1, Expected: true},
				{At: shadowTestStart.Add(240 * time.Minute), NodeID: "publish_linkedin", Connector: "linkedin", Operation: "create_post", BaselineCount: 0, CandidateCount: 1, Expected: true},
			},
		},
		{
			name:      "count 2 against 1",
			baseline:  shadowTestLedger(),
			candidate: doubledPublish,
			want: []monitormodels.ShadowDifference{
				{At: shadowTestStart, NodeID: "publish", Connector: "x", Operation: "create_post", BaselineCount: 1, CandidateCount: 2},
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			differences := simulate.CompareShadowLedgers(testCase.baseline, testCase.candidate, testCase.expectedNodeIDs)

			if len(differences) != len(testCase.want) {
				t.Fatalf("expected %d differences, got %+v", len(testCase.want), differences)
			}
			for index, want := range testCase.want {
				got := differences[index]
				if !got.At.Equal(want.At) || got.At.Location() != time.UTC {
					t.Errorf("difference %d: expected at %v in UTC, got %v", index, want.At, got.At)
				}
				got.At = want.At
				if got != want {
					t.Errorf("difference %d: expected %+v, got %+v", index, want, got)
				}
			}
		})
	}

	t.Run("sorted by time, node, connector, operation", func(t *testing.T) {
		candidate := []verifymodels.LedgerEntry{
			shadowTestEntry(5, "zeta", "b", "op", `{}`),
			shadowTestEntry(5, "alpha", "b", "write", `{}`),
			shadowTestEntry(5, "alpha", "b", "append", `{}`),
			shadowTestEntry(5, "alpha", "a", "write", `{}`),
			shadowTestEntry(1, "zeta", "z", "op", `{}`),
		}

		differences := simulate.CompareShadowLedgers(nil, candidate, nil)

		wantOrder := []string{"1 zeta z op", "5 alpha a write", "5 alpha b append", "5 alpha b write", "5 zeta b op"}
		if len(differences) != len(wantOrder) {
			t.Fatalf("expected %d differences, got %+v", len(wantOrder), differences)
		}
		for index, difference := range differences {
			minute := int(difference.At.Sub(shadowTestStart) / time.Minute)
			key := fmt.Sprintf("%d %s %s %s", minute, difference.NodeID, difference.Connector, difference.Operation)
			if key != wantOrder[index] {
				t.Errorf("position %d: expected %q, got %q", index, wantOrder[index], key)
			}
		}
	})
}

// shadowFakeSimulationService answers Simulate with a scripted layer, run id and error, and records each call.
type shadowFakeSimulationService struct {
	side      string
	callOrder *[]string
	layer     verifymodels.LayerResult
	runID     string
	err       error
	requests  []requests.SimulateRequest
	contexts  []context.Context
}

func (service *shadowFakeSimulationService) Simulate(ctx context.Context, request requests.SimulateRequest) (verifymodels.LayerResult, string, error) {
	if service.callOrder != nil {
		*service.callOrder = append(*service.callOrder, "Simulate "+service.side)
	}
	service.requests = append(service.requests, request)
	service.contexts = append(service.contexts, ctx)
	return service.layer, service.runID, service.err
}

func (service *shadowFakeSimulationService) SimulatePhase(ctx context.Context, request requests.SimulateRequest) (*verifymodels.SimulationRun, error) {
	return nil, errors.New("shadow fake: SimulatePhase must not be called")
}

func (service *shadowFakeSimulationService) FindLatestSimulation() (*verifymodels.SimulationRun, error) {
	return nil, errors.New("shadow fake: FindLatestSimulation must not be called")
}

// shadowFakeSimulationRepository returns a scripted ledger for one run id.
type shadowFakeSimulationRepository struct {
	ledger      []verifymodels.LedgerEntry
	err         error
	askedRunIDs []string
}

func (repository *shadowFakeSimulationRepository) FindOutputs(runID string) (*verifymodels.SimulationOutputs, error) {
	repository.askedRunIDs = append(repository.askedRunIDs, runID)
	if repository.err != nil {
		return nil, repository.err
	}
	return &verifymodels.SimulationOutputs{Ledger: repository.ledger}, nil
}

func (repository *shadowFakeSimulationRepository) FindRun(runID string) (*verifymodels.SimulationRun, error) {
	return nil, errors.New("shadow fake: FindRun must not be called")
}

func (repository *shadowFakeSimulationRepository) FindLatestRun() (*verifymodels.SimulationRun, error) {
	return nil, errors.New("shadow fake: FindLatestRun must not be called")
}

func (repository *shadowFakeSimulationRepository) CompiledEntryExists() (bool, error) {
	return true, nil
}

func (repository *shadowFakeSimulationRepository) SaveFaultPlan(runID string, plan verifymodels.FaultPlan) (string, error) {
	return "", errors.New("shadow fake: SaveFaultPlan must not be called")
}

func (repository *shadowFakeSimulationRepository) SaveRun(run *verifymodels.SimulationRun) error {
	return errors.New("shadow fake: SaveRun must not be called")
}

// shadowTestSides builds a baseline and a candidate that both pass with the given ledgers.
func shadowTestSides(callOrder *[]string, baselineLedger []verifymodels.LedgerEntry, candidateLedger []verifymodels.LedgerEntry) (*shadowFakeSimulationService, *shadowFakeSimulationRepository, *shadowFakeSimulationService, *shadowFakeSimulationRepository) {
	baselineSimulation := &shadowFakeSimulationService{side: "baseline", callOrder: callOrder, layer: verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass}, runID: "run-20261128T090000-111111"}
	candidateSimulation := &shadowFakeSimulationService{side: "candidate", callOrder: callOrder, layer: verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass}, runID: "run-20261128T090000-222222"}
	return baselineSimulation, &shadowFakeSimulationRepository{ledger: baselineLedger}, candidateSimulation, &shadowFakeSimulationRepository{ledger: candidateLedger}
}

// shadowTestManyLinkedInWrites is a candidate ledger with count extra expected writes on publish_linkedin.
func shadowTestManyLinkedInWrites(count int) []verifymodels.LedgerEntry {
	ledger := shadowTestLedger()
	for minute := 0; minute < count; minute++ {
		ledger = append(ledger, shadowTestEntry(1000+minute, "publish_linkedin", "linkedin", "create_post", `{}`))
	}
	return ledger
}

// T07 (R21, R23, R24; spec E20, E21, E23; finder E35): RunShadow simulates the baseline then the candidate with
// 7d, no faults, seed 1, reads both ledgers and maps every outcome: infra errors name their side (exit 9), an unusable
// baseline is exit 7, a failing candidate or an unexpected difference is exit 6, warn counts as usable, and only 50
// differences are kept while the counts hold the totals.
func TestRunShadowMapsSimulationOutcomes(t *testing.T) {
	infraCause := errors.New("node crashed")

	t.Run("pass with expected differences", func(t *testing.T) {
		callOrder := []string{}
		baselineSimulation, baselineRepository, candidateSimulation, candidateRepository := shadowTestSides(&callOrder, shadowTestLedger(), shadowTestManyLinkedInWrites(2))
		service := simulate.NewShadowRunService(testutil.DiscardLogger())

		comparison, err := service.RunShadow(context.Background(), simulate.ShadowRunRequest{
			Baseline:        simulate.ShadowSide{SimulationService: baselineSimulation, SimulationRepository: baselineRepository},
			Candidate:       simulate.ShadowSide{SimulationService: candidateSimulation, SimulationRepository: candidateRepository},
			ExpectedNodeIDs: []string{"publish_linkedin"},
		})

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(callOrder) != 2 || callOrder[0] != "Simulate baseline" || callOrder[1] != "Simulate candidate" {
			t.Errorf("expected the baseline simulated first, got %v", callOrder)
		}
		wantRequest := requests.SimulateRequest{Window: requests.DefaultSimulationWindow, Faults: false, Seed: 1}
		if baselineSimulation.requests[0] != wantRequest || candidateSimulation.requests[0] != wantRequest {
			t.Errorf("expected %+v on both sides, got %+v and %+v", wantRequest, baselineSimulation.requests, candidateSimulation.requests)
		}
		if baselineRepository.askedRunIDs[0] != "run-20261128T090000-111111" || candidateRepository.askedRunIDs[0] != "run-20261128T090000-222222" {
			t.Errorf("expected each ledger read by its own run id, got %v and %v", baselineRepository.askedRunIDs, candidateRepository.askedRunIDs)
		}
		if !comparison.Passed || comparison.ExpectedDifferences != 2 || comparison.UnexpectedDifferences != 0 {
			t.Errorf("expected a passed shadow with 2 expected differences, got %+v", comparison)
		}
		if comparison.BaselineEffects != 4 || comparison.CandidateEffects != 6 {
			t.Errorf("expected 4 and 6 effects, got %d and %d", comparison.BaselineEffects, comparison.CandidateEffects)
		}
		if comparison.BaselineRunID != "run-20261128T090000-111111" || comparison.CandidateRunID != "run-20261128T090000-222222" {
			t.Errorf("expected both run ids kept, got %+v", comparison)
		}
		if comparison.BaselineStatus != "pass" || comparison.CandidateStatus != "pass" {
			t.Errorf("expected both statuses pass, got %q and %q", comparison.BaselineStatus, comparison.CandidateStatus)
		}
	})

	t.Run("E23 more than 50 differences", func(t *testing.T) {
		baselineSimulation, baselineRepository, candidateSimulation, candidateRepository := shadowTestSides(nil, shadowTestLedger(), shadowTestManyLinkedInWrites(60))
		service := simulate.NewShadowRunService(testutil.DiscardLogger())

		comparison, err := service.RunShadow(context.Background(), simulate.ShadowRunRequest{
			Baseline:        simulate.ShadowSide{SimulationService: baselineSimulation, SimulationRepository: baselineRepository},
			Candidate:       simulate.ShadowSide{SimulationService: candidateSimulation, SimulationRepository: candidateRepository},
			ExpectedNodeIDs: []string{"publish_linkedin"},
		})

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(comparison.Differences) != 50 || comparison.ExpectedDifferences != 60 {
			t.Errorf("expected 50 kept and 60 counted, got %d kept and %d counted", len(comparison.Differences), comparison.ExpectedDifferences)
		}
	})

	passingCases := []struct {
		name            string
		baselineStatus  sharedmodels.CheckStatus
		candidateStatus sharedmodels.CheckStatus
		baselineLedger  []verifymodels.LedgerEntry
		candidateLedger []verifymodels.LedgerEntry
	}{
		{name: "candidate warn", baselineStatus: sharedmodels.CheckStatusPass, candidateStatus: sharedmodels.CheckStatusWarn, baselineLedger: shadowTestLedger(), candidateLedger: shadowTestLedger()},
		{name: "baseline warn", baselineStatus: sharedmodels.CheckStatusWarn, candidateStatus: sharedmodels.CheckStatusPass, baselineLedger: shadowTestLedger(), candidateLedger: shadowTestLedger()},
		{name: "both ledgers empty", baselineStatus: sharedmodels.CheckStatusPass, candidateStatus: sharedmodels.CheckStatusPass, baselineLedger: nil, candidateLedger: nil},
	}
	for _, testCase := range passingCases {
		t.Run(testCase.name, func(t *testing.T) {
			baselineSimulation, baselineRepository, candidateSimulation, candidateRepository := shadowTestSides(nil, testCase.baselineLedger, testCase.candidateLedger)
			baselineSimulation.layer.Status = testCase.baselineStatus
			candidateSimulation.layer.Status = testCase.candidateStatus
			service := simulate.NewShadowRunService(testutil.DiscardLogger())

			comparison, err := service.RunShadow(context.Background(), simulate.ShadowRunRequest{
				Baseline:  simulate.ShadowSide{SimulationService: baselineSimulation, SimulationRepository: baselineRepository},
				Candidate: simulate.ShadowSide{SimulationService: candidateSimulation, SimulationRepository: candidateRepository},
			})

			if err != nil || !comparison.Passed {
				t.Errorf("expected a passed shadow, got %+v and %v", comparison, err)
			}
		})
	}

	failingCases := []struct {
		name              string
		baselineStatus    sharedmodels.CheckStatus
		baselineError     error
		baselineReadError error
		candidateStatus   sharedmodels.CheckStatus
		candidateError    error
		candidateLedger   []verifymodels.LedgerEntry
		wantExitCode      int
		wantSide          string
		wantCause         error
		wantBaselineState string
		wantCandidateFail string
		wantUnexpected    int
	}{
		{name: "E20 baseline error_infra", baselineStatus: sharedmodels.CheckStatusErrorInfra, candidateStatus: sharedmodels.CheckStatusPass, wantExitCode: sharederrors.ExitCodeDependencyUnavailable, wantSide: "baseline"},
		{name: "baseline Simulate error", baselineStatus: sharedmodels.CheckStatusPass, baselineError: infraCause, candidateStatus: sharedmodels.CheckStatusPass, wantExitCode: sharederrors.ExitCodeDependencyUnavailable, wantSide: "baseline", wantCause: infraCause},
		{name: "baseline ledger unreadable", baselineStatus: sharedmodels.CheckStatusPass, baselineReadError: infraCause, candidateStatus: sharedmodels.CheckStatusPass, wantExitCode: sharederrors.ExitCodeDependencyUnavailable, wantSide: "baseline", wantCause: infraCause},
		{name: "candidate Simulate error", baselineStatus: sharedmodels.CheckStatusPass, candidateStatus: sharedmodels.CheckStatusPass, candidateError: infraCause, wantExitCode: sharederrors.ExitCodeDependencyUnavailable, wantSide: "candidate", wantCause: infraCause},
		{name: "candidate error_infra", baselineStatus: sharedmodels.CheckStatusPass, candidateStatus: sharedmodels.CheckStatusErrorInfra, wantExitCode: sharederrors.ExitCodeDependencyUnavailable, wantSide: "candidate"},
		{name: "baseline fail", baselineStatus: sharedmodels.CheckStatusFail, candidateStatus: sharedmodels.CheckStatusPass, wantExitCode: sharederrors.ExitCodeBlocked, wantBaselineState: "fail"},
		{name: "baseline unknown", baselineStatus: sharedmodels.CheckStatusUnknown, candidateStatus: sharedmodels.CheckStatusPass, wantExitCode: sharederrors.ExitCodeBlocked, wantBaselineState: "unknown"},
		{name: "baseline skipped", baselineStatus: sharedmodels.CheckStatusSkipped, candidateStatus: sharedmodels.CheckStatusPass, wantExitCode: sharederrors.ExitCodeBlocked, wantBaselineState: "skipped"},
		{name: "candidate fail", baselineStatus: sharedmodels.CheckStatusPass, candidateStatus: sharedmodels.CheckStatusFail, wantExitCode: sharederrors.ExitCodeCheckFailed, wantCandidateFail: "fail"},
		{name: "E21 unexpected difference", baselineStatus: sharedmodels.CheckStatusPass, candidateStatus: sharedmodels.CheckStatusPass, candidateLedger: shadowTestLedger()[:3], wantExitCode: sharederrors.ExitCodeCheckFailed, wantCandidateFail: "pass", wantUnexpected: 1},
	}
	for _, testCase := range failingCases {
		t.Run(testCase.name, func(t *testing.T) {
			candidateLedger := testCase.candidateLedger
			if candidateLedger == nil {
				candidateLedger = shadowTestLedger()
			}
			baselineSimulation, baselineRepository, candidateSimulation, candidateRepository := shadowTestSides(nil, shadowTestLedger(), candidateLedger)
			baselineSimulation.layer.Status = testCase.baselineStatus
			baselineSimulation.err = testCase.baselineError
			baselineRepository.err = testCase.baselineReadError
			candidateSimulation.layer.Status = testCase.candidateStatus
			candidateSimulation.err = testCase.candidateError
			service := simulate.NewShadowRunService(testutil.DiscardLogger())

			_, err := service.RunShadow(context.Background(), simulate.ShadowRunRequest{
				Baseline:  simulate.ShadowSide{SimulationService: baselineSimulation, SimulationRepository: baselineRepository},
				Candidate: simulate.ShadowSide{SimulationService: candidateSimulation, SimulationRepository: candidateRepository},
			})

			if sharederrors.ExitCodeFor(err) != testCase.wantExitCode {
				t.Fatalf("expected exit %d, got %d (%v)", testCase.wantExitCode, sharederrors.ExitCodeFor(err), err)
			}
			shadowAssertFailure(t, err, testCase.wantSide, testCase.wantCause, testCase.wantBaselineState, testCase.wantCandidateFail, testCase.wantUnexpected)
		})
	}
}

// shadowAssertFailure checks the typed error of one failing shadow case.
func shadowAssertFailure(t *testing.T, err error, wantSide string, wantCause error, wantBaselineState string, wantCandidateFail string, wantUnexpected int) {
	t.Helper()

	if wantSide != "" {
		var infraError *monitorerrors.ErrShadowRunInfrastructure
		if !errors.As(err, &infraError) || infraError.Side != wantSide {
			t.Errorf("expected ErrShadowRunInfrastructure side %s, got %v", wantSide, err)
		}
		if wantCause != nil && !errors.Is(err, wantCause) {
			t.Errorf("expected the cause kept, got %v", err)
		}
	}
	if wantBaselineState != "" {
		var unusableError *monitorerrors.ErrShadowBaselineUnusable
		if !errors.As(err, &unusableError) || unusableError.Status != wantBaselineState {
			t.Errorf("expected ErrShadowBaselineUnusable %s, got %v", wantBaselineState, err)
		}
	}
	if wantCandidateFail != "" {
		var failedError *monitorerrors.ErrShadowRunFailed
		if !errors.As(err, &failedError) || failedError.CandidateStatus != wantCandidateFail || failedError.Unexpected != wantUnexpected {
			t.Errorf("expected ErrShadowRunFailed %s with %d unexpected, got %v", wantCandidateFail, wantUnexpected, err)
		}
	}
}
