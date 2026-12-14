// Tests of the deploy decorator NewProbeCheckedDeployService. It lives in live_probe_service.go, next to the probe
// feature it calls (beginner-first style, D39), so there is no probe_checked_deploy.go.
package deploy_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	deploy "harness_cli/internal/services/deploy"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/requests"
)

// T22 (R23; spec E23): Deploy, Undeploy, StartRun and DecideRun go straight to inner, and no probe runs.
func TestProbeCheckedDeployServicePassesCallsThroughWithoutProbing(t *testing.T) {
	deployment := &deploymodels.Deployment{EntryID: "forge-1a2b3c4d5e6f", Status: deploymodels.DeploymentStatusCanary}
	inner := &liveProbeFakeDeployService{deployment: deployment}
	liveProbeService := &liveProbeFakeService{record: liveProbeTestPassedRecord()}
	probeDeployService := deploy.NewProbeCheckedDeployService(inner, liveProbeService)

	deployed, deployError := probeDeployService.Deploy(context.Background(), "local-cron")
	_, undeployError := probeDeployService.Undeploy(context.Background())
	startOutcome, startError := probeDeployService.StartRun(context.Background(), true)
	decideOutcome, decideError := probeDeployService.DecideRun(context.Background(), deploymodels.ApprovalDecision{RunID: "run-20261128T090000-0a1b2d", NodeID: "approve", Decision: "approved"})

	if deployError != nil || undeployError != nil || startError != nil || decideError != nil {
		t.Fatalf("expected no errors, got %v, %v, %v, %v", deployError, undeployError, startError, decideError)
	}
	if !reflect.DeepEqual(inner.calls, []string{"Deploy", "Undeploy", "StartRun", "DecideRun"}) || !reflect.DeepEqual(inner.targets, []string{"local-cron"}) {
		t.Errorf("expected every call passed to inner once, got %v and %v", inner.calls, inner.targets)
	}
	if deployed != deployment || startOutcome.RunID != "run-20261128T090000-0a1b2c" || decideOutcome.RunID != "run-20261128T090000-0a1b2d" {
		t.Errorf("expected inner's results unchanged, got %+v, %+v, %+v", deployed, startOutcome, decideOutcome)
	}
	if liveProbeService.calls() != 0 {
		t.Errorf("expected no probe, got %d calls", liveProbeService.calls())
	}

	t.Run("an inner error comes back unchanged", func(t *testing.T) {
		innerError := deployerrors.NewErrAlreadyDeployed("forge-1a2b3c4d5e6f", deploymodels.DeploymentStatusCanary)
		failingInner := &liveProbeFakeDeployService{err: innerError}

		_, err := deploy.NewProbeCheckedDeployService(failingInner, liveProbeService).Deploy(context.Background(), "local-cron")

		if !errors.Is(err, innerError) {
			t.Errorf("expected the inner error unchanged, got %v", err)
		}
	})
}

// T23 (R24; spec E21, E22; finder E57): DeployWithProbe probes the live project with trigger deploy first, deploys
// once only after a passed probe, and returns the probe record with every result.
func TestDeployWithProbeDeploysOnlyAfterAPassingProbe(t *testing.T) {
	t.Run("a failed probe returns the record and its error, and never deploys", func(t *testing.T) {
		probeError := deployerrors.NewErrLiveProbeFailed(liveProbeTestRunID, deploymodels.LiveProbeStatusFailed, []string{"fetch_mentions scope_missing (unauthorized 403)"})
		liveProbeService := &liveProbeFakeService{record: liveProbeTestFailedRecord(), err: probeError}
		inner := &liveProbeFakeDeployService{deployment: &deploymodels.Deployment{EntryID: "forge-1a2b3c4d5e6f"}}

		probed, err := deploy.NewProbeCheckedDeployService(inner, liveProbeService).DeployWithProbe(context.Background(), "local-cron")

		if !errors.Is(err, probeError) {
			t.Fatalf("expected the probe error unchanged, got %v", err)
		}
		if probed == nil || probed.Probe != liveProbeService.record || probed.Deployment != nil {
			t.Errorf("expected the failed probe record and no deployment, got %+v", probed)
		}
		if len(inner.calls) != 0 {
			t.Errorf("expected no inner call, got %v", inner.calls)
		}
		if !reflect.DeepEqual(liveProbeService.liveRequests, []requests.ProbeRequest{{Trigger: deploymodels.LiveProbeTriggerDeploy}}) {
			t.Errorf("expected one ProbeLive with trigger deploy and no node, got %+v", liveProbeService.liveRequests)
		}
	})

	t.Run("a passed probe, then Deploy once", func(t *testing.T) {
		callOrder := []string{}
		deployment := &deploymodels.Deployment{EntryID: "forge-1a2b3c4d5e6f", Status: deploymodels.DeploymentStatusCanary}
		liveProbeService := &liveProbeFakeService{callOrder: &callOrder, record: liveProbeTestPassedRecord()}
		inner := &liveProbeFakeDeployService{callOrder: &callOrder, deployment: deployment}

		probed, err := deploy.NewProbeCheckedDeployService(inner, liveProbeService).DeployWithProbe(context.Background(), "local-cron")

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if !reflect.DeepEqual(callOrder, []string{"ProbeLive", "Deploy"}) || !reflect.DeepEqual(inner.targets, []string{"local-cron"}) {
			t.Errorf("expected ProbeLive then Deploy(local-cron), got %v and %v", callOrder, inner.targets)
		}
		if probed == nil || probed.Probe != liveProbeService.record || probed.Deployment != deployment {
			t.Errorf("expected both results, got %+v", probed)
		}
	})

	t.Run("E22 a deploy error comes back unchanged with the probe record", func(t *testing.T) {
		deployError := deployerrors.NewErrAlreadyDeployed("forge-1a2b3c4d5e6f", deploymodels.DeploymentStatusLive)
		liveProbeService := &liveProbeFakeService{record: liveProbeTestPassedRecord()}
		inner := &liveProbeFakeDeployService{err: deployError}

		probed, err := deploy.NewProbeCheckedDeployService(inner, liveProbeService).DeployWithProbe(context.Background(), "local-cron")

		if !errors.Is(err, deployError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeConflict {
			t.Fatalf("expected ErrAlreadyDeployed (exit 4) unchanged, got %v", err)
		}
		if probed == nil || probed.Probe != liveProbeService.record {
			t.Errorf("expected the probe record with the deploy error, got %+v", probed)
		}
		if len(inner.calls) != 1 {
			t.Errorf("expected one Deploy, got %v", inner.calls)
		}
	})

	t.Run("E21 a probe that saved nothing returns no record and never deploys", func(t *testing.T) {
		savingError := deployerrors.NewErrSavingLiveProbe(errors.New("disk full"))
		liveProbeService := &liveProbeFakeService{err: savingError}
		inner := &liveProbeFakeDeployService{}

		probed, err := deploy.NewProbeCheckedDeployService(inner, liveProbeService).DeployWithProbe(context.Background(), "local-cron")

		if !errors.Is(err, savingError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
			t.Fatalf("expected ErrSavingLiveProbe (exit 1) unchanged, got %v", err)
		}
		if probed != nil && (probed.Probe != nil || probed.Deployment != nil) {
			t.Errorf("expected no record and no deployment, got %+v", probed)
		}
		if len(inner.calls) != 0 {
			t.Errorf("expected no inner call, got %v", inner.calls)
		}
	})

	t.Run("finder E57 inner Deploy returning nil and no error is no deployment, not a crash", func(t *testing.T) {
		liveProbeService := &liveProbeFakeService{record: liveProbeTestPassedRecord()}
		inner := &liveProbeFakeDeployService{}

		probed, err := deploy.NewProbeCheckedDeployService(inner, liveProbeService).DeployWithProbe(context.Background(), "local-cron")

		if err != nil || probed == nil || probed.Probe != liveProbeService.record || probed.Deployment != nil {
			t.Errorf("expected the record and a nil deployment, got %+v and %v", probed, err)
		}
	})
}
