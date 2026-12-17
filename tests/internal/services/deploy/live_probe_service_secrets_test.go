package deploy_test

import (
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/repositories/buildrepositories"
	"harness_cli/internal/services/build"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// liveProbeTestEnvFileValue is a fake secret the user filled in .env.
const liveProbeTestEnvFileValue = "env-file-probe-token-0123456789"

// liveProbeSheetsOnly is an environment that exports only the sheets secret.
var liveProbeSheetsOnly = []string{"PATH=/usr/bin", "GOOGLE_SHEETS_TOKEN=sheets-token-value"}

// Feature 006: forge probe and forge deploy --probe find a secret the user filled in .env and give it to node.
func TestProbeLiveReadsASecretTheUserFilledInEnv(t *testing.T) {
	fixture := newLiveProbeFixture(t)
	fixture.environment = map[string]string{}
	fixture.useEnvFile(t, liveProbeSheetsOnly, "X_API_TOKEN="+liveProbeTestEnvFileValue+"\n")

	_, err := fixture.probeLive(t)

	if err != nil {
		t.Fatalf("expected the probe to pass, got %v", err)
	}
	value, found := deployEnvironmentValue(fixture.runner.requests[0].Environment, "X_API_TOKEN")
	if !found || value != liveProbeTestEnvFileValue {
		t.Errorf("expected node to get the .env value, got %q (found %v)", value, found)
	}
	if _, found := deployEnvironmentValue(fixture.runner.requests[0].Environment, "PATH"); !found {
		t.Error("expected Forge's own environment to be kept")
	}
}

func TestProbeLiveRefusesWhenEnvLeavesASecretBlank(t *testing.T) {
	fixture := newLiveProbeFixture(t)
	fixture.useEnvFile(t, liveProbeSheetsOnly, "X_API_TOKEN=\n")

	_, err := fixture.probeLive(t)

	var secretError *deployerrors.ErrLiveProbeSecretMissing
	if !errors.As(err, &secretError) || len(secretError.Names) != 1 || secretError.Names[0] != "X_API_TOKEN" {
		t.Fatalf("expected ErrLiveProbeSecretMissing for X_API_TOKEN, got %v", err)
	}
	if len(fixture.runner.requests) != 0 {
		t.Error("expected node not to start")
	}
}

func TestProbeLiveStopsWhenEnvCannotBeRead(t *testing.T) {
	fixture := newLiveProbeFixture(t)
	fixture.dependencies.SecretEnvFileService = build.NewSecretEnvFileService(nil,
		buildrepositories.NewSecretEnvFileRepository(testutil.FailingSecretFileStore{}), types.SecretEnvFileSettings{}, testutil.DiscardLogger())

	_, err := fixture.probeLive(t)

	var readError *builderrors.ErrReadingSecretEnvFile
	if !errors.As(err, &readError) {
		t.Fatalf("expected ErrReadingSecretEnvFile, got %T %v", err, err)
	}
	if len(fixture.runner.requests) != 0 {
		t.Error("expected node not to start")
	}
}

func TestProbeLiveHidesAnEnvValueNodePrinted(t *testing.T) {
	fixture := newLiveProbeFixture(t)
	fixture.useEnvFile(t, liveProbeSheetsOnly, "X_API_TOKEN="+liveProbeTestEnvFileValue+"\n")
	fixture.runner.exitCode = 2 // neither passed nor not passed: the error carries the last stderr line
	fixture.runner.stderr = "forge probe: 401 for token " + liveProbeTestEnvFileValue + "\n"

	_, err := fixture.probeLive(t)

	if err == nil {
		t.Fatal("expected the probe to fail on a bad exit code")
	}
	if strings.Contains(err.Error(), liveProbeTestEnvFileValue) || strings.Contains(fixture.logBuffer.String(), liveProbeTestEnvFileValue) {
		t.Errorf("the .env value must reach no error and no log line: %v", err)
	}
	if !strings.Contains(err.Error(), "[REDACTED]") {
		t.Errorf("expected the redacted stderr line in the error, got %v", err)
	}
}

// Review N01 (D72): the report is complete text. A connector named like the start of a value is a name, not a cut value.
func TestProbeLiveKeepsConnectorNamesThatLookLikeTheStartOfAnEnvValue(t *testing.T) {
	testCases := []struct {
		connector string
		envText   string
	}{
		{connector: "github", envText: "X_API_TOKEN=github_pat_abc123XYZ789\n"},
		{connector: "postgres", envText: "X_API_TOKEN=postgres://user:pw@host/db\n"},
		{connector: "google-sheets", envText: "X_API_TOKEN=google-sheets-key-Ab12\n"},
		{connector: "google-sheets", envText: "X_API_TOKEN=" + liveProbeTestEnvFileValue + "\nGOOGLE_SHEETS_TOKEN=sheets-token-value\n"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.connector+" "+strings.SplitN(testCase.envText, "\n", 2)[0], func(t *testing.T) {
			fixture := newLiveProbeFixture(t)
			fixture.runner.reportNodes = []deploymodels.LiveProbeNodeResult{liveProbeOKNode("next_post", testCase.connector, "read_rows")}
			fixture.useEnvFile(t, liveProbeSheetsOnly, testCase.envText)

			record, err := fixture.probeLive(t)

			if err != nil || record == nil || len(record.Nodes) != 1 || record.Nodes[0].Connector != testCase.connector {
				t.Errorf("expected the probe to pass with connector %q, got %+v (%v)", testCase.connector, record, err)
			}
		})
	}
}
