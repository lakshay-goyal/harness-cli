package monitor_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	monitor "harness_cli/internal/services/monitor"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// claimRecheckChangedEntry returns a claim_changed audit entry for one claim at one time.
func claimRecheckChangedEntry(claimID string, at time.Time) sharedmodels.AuditEntry {
	return sharedmodels.AuditEntry{SchemaVersion: 1, At: at, Kind: monitor.AuditKindClaimChanged, Subject: claimID, Detail: "was: a; now: b", By: "forge"}
}

// claimRecheckGate returns a verify_thresholds gate decision.
func claimRecheckGate(decision string, decidedAt time.Time) sharedmodels.GateRecord {
	return sharedmodels.GateRecord{Gate: sharedmodels.GateVerifyThresholds, Decision: decision, DecidedBy: "verifier", DecidedAt: decidedAt}
}

// T17 (R21, R22; E25, E26, E27, E30, E31, E40): which changed or unconfirmed claims block a deploy.
func TestRecheckBeforeDeployBlocksOnPendingBoundChanges(t *testing.T) {
	noon := testutil.FixedTime
	dayBefore := noon.Add(-24 * time.Hour)
	later := noon.Add(time.Hour)
	otherZone := time.FixedZone("plus2", 2*60*60)
	testCases := []struct {
		name            string
		audit           []sharedmodels.AuditEntry
		gates           []sharedmodels.GateRecord
		noSpec          bool
		wantChanged     []string
		wantUnconfirmed []string
	}{
		{"E25 no gate and a bound change", []sharedmodels.AuditEntry{claimRecheckChangedEntry("C7", noon)}, nil, false, []string{"C7"}, nil},
		{"E31 a partial run adds no gate, so an older approved gate does not clear it", []sharedmodels.AuditEntry{claimRecheckChangedEntry("C7", noon)}, []sharedmodels.GateRecord{claimRecheckGate(sharedmodels.GateDecisionApproved, dayBefore)}, false, []string{"C7"}, nil},
		{"a later approved gate clears it", []sharedmodels.AuditEntry{claimRecheckChangedEntry("C7", noon)}, []sharedmodels.GateRecord{claimRecheckGate(sharedmodels.GateDecisionApproved, later)}, false, nil, nil},
		{"a later rejected gate does not clear it", []sharedmodels.AuditEntry{claimRecheckChangedEntry("C7", noon)}, []sharedmodels.GateRecord{claimRecheckGate(sharedmodels.GateDecisionApproved, dayBefore), claimRecheckGate(sharedmodels.GateDecisionRejected, later)}, false, []string{"C7"}, nil},
		{"a gate at the same instant stays pending (at or after the gate counts)", []sharedmodels.AuditEntry{claimRecheckChangedEntry("C7", noon)}, []sharedmodels.GateRecord{claimRecheckGate(sharedmodels.GateDecisionApproved, noon)}, false, []string{"C7"}, nil},
		{"another approved gate does not clear it", []sharedmodels.AuditEntry{claimRecheckChangedEntry("C7", noon)}, []sharedmodels.GateRecord{{Gate: sharedmodels.GateSimulationAccepted, Decision: sharedmodels.GateDecisionApproved, DecidedBy: "user", DecidedAt: later}}, false, []string{"C7"}, nil},
		{"a zero DecidedAt gate clears nothing", []sharedmodels.AuditEntry{claimRecheckChangedEntry("C7", noon)}, []sharedmodels.GateRecord{claimRecheckGate(sharedmodels.GateDecisionApproved, time.Time{})}, false, []string{"C7"}, nil},
		{"E26 a change no node binds", []sharedmodels.AuditEntry{claimRecheckChangedEntry("C99", noon)}, nil, false, nil, nil},
		{"audit time in another zone compares as an instant", []sharedmodels.AuditEntry{claimRecheckChangedEntry("C7", time.Date(2026, 11, 28, 10, 30, 0, 0, otherZone))}, []sharedmodels.GateRecord{claimRecheckGate(sharedmodels.GateDecisionApproved, noon)}, false, nil, nil},
		{"E30 no spec: nothing is bound", []sharedmodels.AuditEntry{claimRecheckChangedEntry("C7", noon)}, nil, true, nil, nil},
		{"the same claim twice is listed once", []sharedmodels.AuditEntry{claimRecheckChangedEntry("C7", noon), claimRecheckChangedEntry("C7", later)}, nil, false, []string{"C7"}, nil},
		{"unconfirmed audit entries do not count as pending changes", []sharedmodels.AuditEntry{{At: noon, Kind: monitor.AuditKindClaimUnconfirmed, Subject: "C7", By: "forge"}}, nil, false, nil, nil},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := claimRecheckTestLoadXPostingSpec(t)
			if testCase.noSpec {
				spec = nil
			}
			fixture := newClaimRecheckFixture(t, []researchmodels.Claim{claimRecheckTestCurrentClaim("C7", claimRecheckTestOldText)}, spec)
			fixture.phase.audit = testCase.audit
			fixture.phase.gates = testCase.gates

			_, err := fixture.service().RecheckBeforeDeploy(context.Background())

			if len(testCase.wantChanged) == 0 && len(testCase.wantUnconfirmed) == 0 {
				if err != nil {
					t.Errorf("expected the deploy to go on, got %v", err)
				}
				return
			}
			var blockError *monitorerrors.ErrClaimsBlockDeploy
			if !errors.As(err, &blockError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeBlocked {
				t.Fatalf("expected ErrClaimsBlockDeploy with exit 7, got %v", err)
			}
			if !reflect.DeepEqual(blockError.ChangedClaimIDs, testCase.wantChanged) {
				t.Errorf("expected changed %v, got %v", testCase.wantChanged, blockError.ChangedClaimIDs)
			}
		})
	}
}

// T17 (R21, R22; E32): a claim that changes during this very check blocks, and an unconfirmed claim blocks.
func TestRecheckBeforeDeployBlocksOnClaimsFoundByTheCheckItself(t *testing.T) {
	t.Run("changed now", func(t *testing.T) {
		claims := testutil.NewXPostingClaims()
		claims[0].Claim = claimRecheckTestOldText
		fixture := newClaimRecheckFixture(t, claims, claimRecheckTestLoadXPostingSpec(t))
		fixture.core.answers["C7"] = claimRecheckCoreAnswer{output: claimRecheckTestAnswer(researchmodels.ClaimFacetPlatform, claimRecheckTestNewText, researchmodels.ClaimLevelMust)}

		_, err := fixture.service().RecheckBeforeDeploy(context.Background())

		var blockError *monitorerrors.ErrClaimsBlockDeploy
		if !errors.As(err, &blockError) || !reflect.DeepEqual(blockError.ChangedClaimIDs, []string{"C7"}) || len(blockError.UnconfirmedClaimIDs) != 0 {
			t.Fatalf("expected a block naming changed C7, got %v", err)
		}
		if len(fixture.core.requests) != 1 {
			t.Errorf("expected one researcher run, got %d", len(fixture.core.requests))
		}
	})
	t.Run("unconfirmed, with a warn line of ids only", func(t *testing.T) {
		claim := claimRecheckTestDueClaim("C7", claimRecheckTestTextMarker)
		claim.Sources[0].Quote = claimRecheckTestQuoteMarker
		fixture := newClaimRecheckFixture(t, []researchmodels.Claim{claim}, claimRecheckTestLoadXPostingSpec(t))
		fixture.verifier.outcomes["C7"] = claimRecheckVerifierOutcome{status: researchmodels.ClaimStatusSingleSource}

		_, err := fixture.service().RecheckBeforeDeploy(context.Background())

		var blockError *monitorerrors.ErrClaimsBlockDeploy
		if !errors.As(err, &blockError) || !reflect.DeepEqual(blockError.UnconfirmedClaimIDs, []string{"C7"}) || len(blockError.ChangedClaimIDs) != 0 {
			t.Fatalf("expected a block naming unconfirmed C7, got %v", err)
		}
		logText := fixture.logBuffer.String()
		warnLine := ""
		for _, line := range strings.Split(logText, "\n") {
			if strings.Contains(line, "level=WARN") {
				warnLine = line
			}
		}
		if !strings.Contains(warnLine, "C7") {
			t.Errorf("expected one warn line naming C7, got log:\n%s", logText)
		}
		if strings.Contains(logText, claimRecheckTestTextMarker) || strings.Contains(logText, claimRecheckTestQuoteMarker) {
			t.Errorf("the log must not carry claim text or quotes:\n%s", logText)
		}
	})
	t.Run("nothing due and nothing pending lets the deploy go on", func(t *testing.T) {
		fixture := newClaimRecheckFixture(t, []researchmodels.Claim{claimRecheckTestCurrentClaim("C7", claimRecheckTestOldText)}, claimRecheckTestLoadXPostingSpec(t))

		result, err := fixture.service().RecheckBeforeDeploy(context.Background())

		if err != nil || result.TotalClaims != 1 || len(fixture.core.requests) != 0 {
			t.Errorf("expected no error and no agent run, got %v", err)
		}
	})
}

// T17 (R22, E27, E31): internal failures and re-check errors.
func TestRecheckBeforeDeployReportsInternalAndUpstreamErrors(t *testing.T) {
	t.Run("E27 CurrentState fails after the re-check", func(t *testing.T) {
		fixture := newClaimRecheckFixture(t, []researchmodels.Claim{claimRecheckTestCurrentClaim("C7", "fact")}, claimRecheckTestLoadXPostingSpec(t))
		fixture.phase.stateError = errors.New("state unreadable")
		fixture.phase.stateErrorOnCall = 2

		_, err := fixture.service().RecheckBeforeDeploy(context.Background())

		var internalError *monitorerrors.ErrClaimRecheckInternal
		if !errors.As(err, &internalError) || internalError.Reason != "current_state" || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
			t.Errorf("expected ErrClaimRecheckInternal current_state (exit 1), got %v", err)
		}
	})
	t.Run("the live spec is read once for the whole deploy check", func(t *testing.T) {
		fixture := newClaimRecheckFixture(t, []researchmodels.Claim{claimRecheckTestCurrentClaim("C7", "fact")}, claimRecheckTestLoadXPostingSpec(t))
		readsBefore := len(fixture.specs.getSpecPaths)

		_, err := fixture.service().RecheckBeforeDeploy(context.Background())

		if err != nil || len(fixture.specs.getSpecPaths)-readsBefore != 1 {
			t.Errorf("expected one spec read and no error, got %d reads and %v", len(fixture.specs.getSpecPaths)-readsBefore, err)
		}
	})
	t.Run("ListAudit fails", func(t *testing.T) {
		fixture := newClaimRecheckFixture(t, []researchmodels.Claim{claimRecheckTestCurrentClaim("C7", "fact")}, claimRecheckTestLoadXPostingSpec(t))
		fixture.phase.listError = errors.New("audit unreadable")

		_, err := fixture.service().RecheckBeforeDeploy(context.Background())

		var internalError *monitorerrors.ErrClaimRecheckInternal
		if !errors.As(err, &internalError) || internalError.Reason != "list_audit" {
			t.Errorf("expected ErrClaimRecheckInternal list_audit, got %v", err)
		}
	})
	t.Run("E31 an upstream outage blocks the deploy with its own error", func(t *testing.T) {
		fixture := newClaimRecheckFixture(t, []researchmodels.Claim{claimRecheckTestDueClaim("C7", "fact")}, claimRecheckTestLoadXPostingSpec(t))
		fixture.core.answers["C7"] = claimRecheckCoreAnswer{err: sharederrors.NewErrCoreUpstream("overloaded")}

		_, err := fixture.service().RecheckBeforeDeploy(context.Background())

		var upstreamError *sharederrors.ErrCoreUpstream
		if !errors.As(err, &upstreamError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
			t.Errorf("expected ErrCoreUpstream (exit 9) unchanged, got %v", err)
		}
	})
}

// T18 (R23, E28, E31): the decorator re-checks before Deploy only, and passes everything else straight through.
func TestClaimCheckedDeployServiceRechecksBeforeDeployOnly(t *testing.T) {
	t.Run("E28 a clean re-check calls inner once with the same target", func(t *testing.T) {
		recheck := &claimRecheckFakeRecheckService{}
		inner := &claimRecheckFakeDeployService{}

		_, err := monitor.NewClaimCheckedDeployService(inner, recheck).Deploy(context.Background(), "local-cron")

		if err != nil || recheck.calls != 1 || !reflect.DeepEqual(inner.targets, []string{"local-cron"}) {
			t.Errorf("expected one re-check and one inner Deploy(local-cron), got %v, %d, %v", err, recheck.calls, inner.targets)
		}
	})
	t.Run("a blocked re-check returns its error and never calls inner", func(t *testing.T) {
		blocked := monitorerrors.NewErrClaimsBlockDeploy([]string{"C7"}, nil)
		recheck := &claimRecheckFakeRecheckService{err: blocked}
		inner := &claimRecheckFakeDeployService{}

		_, err := monitor.NewClaimCheckedDeployService(inner, recheck).Deploy(context.Background(), "local-cron")

		if !errors.Is(err, blocked) || len(inner.calls) != 0 {
			t.Errorf("expected the block error and no inner call, got %v and %v", err, inner.calls)
		}
	})
	t.Run("E31 an upstream error also stops the deploy", func(t *testing.T) {
		outage := sharederrors.NewErrCoreUpstream("overloaded")
		recheck := &claimRecheckFakeRecheckService{err: outage}
		inner := &claimRecheckFakeDeployService{}

		_, err := monitor.NewClaimCheckedDeployService(inner, recheck).Deploy(context.Background(), "local-cron")

		if !errors.Is(err, outage) || len(inner.calls) != 0 {
			t.Errorf("expected the upstream error and no inner call, got %v and %v", err, inner.calls)
		}
	})
	t.Run("Undeploy, StartRun and DecideRun skip the re-check", func(t *testing.T) {
		recheck := &claimRecheckFakeRecheckService{err: errors.New("must not be called")}
		inner := &claimRecheckFakeDeployService{}
		decorated := monitor.NewClaimCheckedDeployService(inner, recheck)

		_, undeployError := decorated.Undeploy(context.Background())
		_, startError := decorated.StartRun(context.Background(), true)
		_, decideError := decorated.DecideRun(context.Background(), deploymodels.ApprovalDecision{})

		if undeployError != nil || startError != nil || decideError != nil || recheck.calls != 0 {
			t.Errorf("expected pass-through without a re-check, got %v %v %v and %d calls", undeployError, startError, decideError, recheck.calls)
		}
		if !reflect.DeepEqual(inner.calls, []string{"Undeploy", "StartRun", "DecideRun"}) {
			t.Errorf("expected all three calls on inner, got %v", inner.calls)
		}
	})
}
