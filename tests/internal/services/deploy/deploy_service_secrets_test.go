package deploy_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	deploy "harness_cli/internal/services/deploy"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/buildrepositories"
	"harness_cli/internal/services/build"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// deployTestEnvFileValue is a fake secret the user filled in .env; it must never reach output.log or the index.
const deployTestEnvFileValue = "env-file-x-token-0123456789"

// deployEnvironmentWithoutXToken is a scheduler-like environment: no workflow secret is exported.
var deployEnvironmentWithoutXToken = []string{"HOME=/Users/ana", "PATH=/usr/bin:/bin", "ANTHROPIC_API_KEY=" + deployTestSecretValue}

// useEnvFile writes envText as the project's .env and reads it through the real secret service, on top of the
// fixture's base environment.
func (fixture *deployServiceFixture) useEnvFile(t *testing.T, envText string) {
	t.Helper()

	if err := fixture.projectStore.WriteFile(buildmodels.SecretEnvFileName, []byte(envText)); err != nil {
		t.Fatal(err)
	}
	fixture.secretEnvFileService = build.NewSecretEnvFileService(nil,
		buildrepositories.NewSecretEnvFileRepository(storage.AsSecretFileStore(fixture.projectStore)),
		types.SecretEnvFileSettings{BaseEnvironment: fixture.settings.BaseEnvironment}, testutil.DiscardLogger())
}

// deployEnvironmentValue returns the last value of name in environment, as a child process sees it.
func deployEnvironmentValue(environment []string, name string) (string, bool) {
	value, found := "", false
	for _, variable := range environment {
		variableName, variableValue, _ := strings.Cut(variable, "=")
		if variableName == name {
			value, found = variableValue, true
		}
	}
	return value, found
}

// Feature 006: a live run started by the scheduler, whose environment has no workflow secret, finds the secret in
// .env, gives it to node and hides it in output.log.
func TestStartRunReadsASecretTheUserFilledInEnv(t *testing.T) {
	fixture := deployDueFixture(t)
	fixture.settings.BaseEnvironment = deployEnvironmentWithoutXToken
	fixture.useEnvFile(t, "X_API_TOKEN="+deployTestEnvFileValue+"\n")
	fixture.nodeRunner.steps = []deployNodeStep{{
		exitCode: 0,
		stdout:   "posting with " + deployTestEnvFileValue + "\n" + deploySummaryLine(deploymodels.RunStatusSucceeded, "", ""),
		stderr:   "debug: token " + deployTestEnvFileValue + "\n",
	}}

	outcome, err := fixture.build().StartRun(context.Background(), true)

	if err != nil || outcome.Status != deploymodels.RunStatusSucceeded {
		t.Fatalf("expected a succeeded run, got %+v, %v", outcome, err)
	}
	if len(fixture.nodeRunner.requests) != 1 {
		t.Fatalf("expected one node run, got %d", len(fixture.nodeRunner.requests))
	}
	value, found := deployEnvironmentValue(fixture.nodeRunner.requests[0].Environment, "X_API_TOKEN")
	if !found || value != deployTestEnvFileValue {
		t.Errorf("expected node to get the .env value, got %q (found %v)", value, found)
	}
	output := fixture.runOutput(t, outcome.RunID)
	if strings.Contains(output, deployTestEnvFileValue) || strings.Count(output, sharedmodels.SecretRedactionMarker) < 2 {
		t.Errorf("expected both copies of the .env value redacted, got %q", output)
	}
	indexText, _ := fixture.forgeMemory.ReadFile("deploy/runs.jsonl")
	if strings.Contains(string(indexText), deployTestEnvFileValue) || strings.Contains(fixture.logOutput.String(), deployTestEnvFileValue) {
		t.Error("the .env value must reach no index line and no log line")
	}
}

func TestStartRunKeepsTheShellValueOverEnv(t *testing.T) {
	fixture := deployDueFixture(t)
	fixture.useEnvFile(t, "X_API_TOKEN="+deployTestEnvFileValue+"\n")

	_, err := fixture.build().StartRun(context.Background(), true)

	if err != nil {
		t.Fatalf("expected the run to start, got %v", err)
	}
	value, _ := deployEnvironmentValue(fixture.nodeRunner.requests[0].Environment, "X_API_TOKEN")
	if value != "x-token-value" {
		t.Errorf("expected the shell value to win, got %q", value)
	}
}

func TestStartRunRefusesWhenEnvLeavesTheSecretBlank(t *testing.T) {
	fixture := deployDueFixture(t)
	fixture.settings.BaseEnvironment = deployEnvironmentWithoutXToken
	fixture.useEnvFile(t, "# filled in later\nX_API_TOKEN=\n")

	_, err := fixture.build().StartRun(context.Background(), true)

	var secretError *deployerrors.ErrRunSecretMissing
	if !errors.As(err, &secretError) || len(secretError.Names) != 1 || secretError.Names[0] != "X_API_TOKEN" {
		t.Fatalf("expected ErrRunSecretMissing for X_API_TOKEN, got %v", err)
	}
	if len(fixture.nodeRunner.requests) != 0 {
		t.Error("expected node not to start")
	}
}

func TestStartRunFailsWhenEnvCannotBeRead(t *testing.T) {
	fixture := deployDueFixture(t)
	fixture.secretEnvFileService = build.NewSecretEnvFileService(nil,
		buildrepositories.NewSecretEnvFileRepository(testutil.FailingSecretFileStore{}), types.SecretEnvFileSettings{}, testutil.DiscardLogger())

	_, err := fixture.build().StartRun(context.Background(), true)

	var readError *builderrors.ErrReadingSecretEnvFile
	if !errors.As(err, &readError) {
		t.Fatalf("expected ErrReadingSecretEnvFile, got %T %v", err, err)
	}
	if len(fixture.nodeRunner.requests) != 0 {
		t.Error("expected node not to start")
	}
	final := deployLastIndexEntry(t, fixture)
	if final.Status != deploymodels.RunStatusFailed || final.ErrorCode != deploy.LiveRunErrorSecretEnvUnreadable {
		t.Errorf("expected failed / secret_env_unreadable, got %+v", final)
	}
	deployRequireLockReleased(t, fixture)
}
