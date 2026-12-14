package deploy_test

import (
	"context"
	"errors"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
)

// ADR 0008: a workflow with an llm or agent node is not deployed while no OpenRouter key is saved; nothing is
// installed and phase deploy does not start. The error tells the user to run forge login (exit 7).
func TestDeployOfAModelWorkflowWithoutASavedKeyIsRefused(t *testing.T) {
	for _, nodeKind := range []string{designmodels.NodeKindLLM, designmodels.NodeKindAgent} {
		t.Run(nodeKind, func(t *testing.T) {
			fixture := newDeployServiceFixture(t)
			fixture.specService.spec.Nodes[0].Kind = nodeKind
			fixture.loginService = &deployFakeLoginService{err: sharederrors.NewErrNotLoggedIn("/work/.forge")}
			deployService := fixture.build()

			_, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

			var notLoggedInError *sharederrors.ErrNotLoggedIn
			if !errors.As(err, &notLoggedInError) {
				t.Fatalf("expected ErrNotLoggedIn, got %v", err)
			}
			deployRequireExitCode(t, err, sharederrors.ExitCodeBlocked)
			deployRequireNothingInstalled(t, fixture)
			if fixture.phaseStatus(t, sharedmodels.PhaseDeploy).Status == sharedmodels.PhaseStatusRunning {
				t.Errorf("expected phase deploy not to start")
			}
		})
	}
}

// ADR 0008: a corrupt credentials file also stops the deploy, with the login service's own error.
func TestDeployOfAModelWorkflowWithAnUnreadableKeyReturnsThatError(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	fixture.specService.spec.Nodes[0].Kind = designmodels.NodeKindLLM
	fixture.loginService = &deployFakeLoginService{err: sharederrors.NewErrLoadingCredentials(errors.New("bad json"))}
	deployService := fixture.build()

	_, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

	var loadingError *sharederrors.ErrLoadingCredentials
	if !errors.As(err, &loadingError) {
		t.Fatalf("expected ErrLoadingCredentials, got %v", err)
	}
	deployRequireNothingInstalled(t, fixture)
}

// ADR 0008: a workflow without model nodes deploys without any saved key.
func TestDeployOfAWorkflowWithoutModelNodesNeedsNoKey(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	for index := range fixture.specService.spec.Nodes {
		if fixture.specService.spec.Nodes[index].Kind == designmodels.NodeKindLLM || fixture.specService.spec.Nodes[index].Kind == designmodels.NodeKindAgent {
			fixture.specService.spec.Nodes[index].Kind = designmodels.NodeKindTransform
		}
	}
	fixture.loginService = &deployFakeLoginService{err: sharederrors.NewErrNotLoggedIn("/work/.forge")}
	deployService := fixture.build()

	_, err := deployService.Deploy(context.Background(), deploymodels.DeployTargetLocalCron)

	if err != nil {
		t.Errorf("expected the deploy to succeed without a key, got %v", err)
	}
}
