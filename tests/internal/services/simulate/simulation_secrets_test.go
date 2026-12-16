package simulate_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	simulate "harness_cli/internal/services/simulate"
	"harness_cli/internal/types"

	"harness_cli/internal/models/buildmodels"
)

// simulationFakeSecretService returns a fixed environment or error.
type simulationFakeSecretService struct {
	types.SecretEnvFileService
	environment buildmodels.SecretEnvironment
	err         error
}

// SecretEnvironment returns the fixed environment or error.
func (service *simulationFakeSecretService) SecretEnvironment() (buildmodels.SecretEnvironment, error) {
	return service.environment, service.err
}

func TestSimulateGivesTheHarnessTheFilledSecretValues(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	environment := []string{"PATH=/bin", "SMTP_PASSWORD=filled-in"}
	fixture.secretService = &simulationFakeSecretService{environment: buildmodels.SecretEnvironment{Variables: environment, SecretValues: []string{"filled-in"}}}

	_, _, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected a simulation, got %v", err)
	}
	if len(fixture.nodeRunner.runRequests) != 1 || !reflect.DeepEqual(fixture.nodeRunner.runRequests[0].Environment, environment) {
		t.Fatalf("expected the harness to get the secret environment, got %+v", fixture.nodeRunner.runRequests)
	}
}

func TestSimulateWithoutSecretServiceUsesForgesOwnEnvironment(t *testing.T) {
	fixture := newSimulationServiceFixture(t)

	_, _, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil || fixture.nodeRunner.runRequests[0].Environment != nil {
		t.Fatalf("expected a nil environment, got %v (err %v)", fixture.nodeRunner.runRequests[0].Environment, err)
	}
}

func TestSimulateStopsBeforeTheHarnessWhenSecretsCannotBeRead(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	readError := errors.New("cannot read .env")
	fixture.secretService = &simulationFakeSecretService{err: readError}

	_, _, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if !errors.Is(err, readError) {
		t.Fatalf("expected the read error, got %v", err)
	}
	if len(fixture.nodeRunner.runRequests) != 0 {
		t.Fatalf("expected no harness run, got %d", len(fixture.nodeRunner.runRequests))
	}
}

func TestSimulateHidesSecretValuesTheHarnessPrinted(t *testing.T) {
	fixture := newSimulationServiceFixture(t)
	fixture.nodeRunner.exitCode = simulate.HarnessExitAborted
	fixture.nodeRunner.stderr = "401 from smtp: bad password hunter22 for me@example.com\n"
	fixture.secretService = &simulationFakeSecretService{environment: buildmodels.SecretEnvironment{
		Variables: []string{"SMTP_PASSWORD=hunter22"}, SecretValues: []string{"hunter22", "me@example.com", "ab"},
	}}

	layer, runID, err := fixture.build().Simulate(context.Background(), simulationDefaultRequest())

	if err != nil {
		t.Fatalf("expected a judged run, got %v", err)
	}
	saved := fixture.savedRun(t, runID)
	for _, text := range []string{strings.Join(layer.Notes, "\n"), strings.Join(saved.Layer.Notes, "\n")} {
		if strings.Contains(text, "hunter22") || strings.Contains(text, "me@example.com") {
			t.Errorf("expected the secret values hidden, got %q", text)
		}
		if !strings.Contains(text, "[REDACTED]") || !strings.Contains(text, "bad password") {
			t.Errorf("expected the redacted stderr line, got %q", text)
		}
	}
}

// Feature 012 slice 3: the first failed run's text is printed and saved, so .env values in it are hidden too.
func TestSimulateHidesSecretValuesInTheFirstProblem(t *testing.T) {
	fixture := honestFailedFixture(t, func(int) honestFailureCause {
		return honestFailureCause{step: "fetch_news", code: "http_401", text: "bad key hunter22"}
	})
	fixture.secretService = &simulationFakeSecretService{environment: buildmodels.SecretEnvironment{
		Variables: []string{"NEWS_KEY=hunter22"}, SecretValues: []string{"hunter22"},
	}}

	_, err := fixture.build().SimulatePhase(context.Background(), simulationDefaultRequest())

	if err == nil || strings.Contains(err.Error(), "hunter22") || !strings.Contains(err.Error(), "http_401: bad key [REDACTED]") {
		t.Errorf("expected the secret value hidden in the error, got %v", err)
	}
}
