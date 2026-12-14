package pipeline_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	pipeline "harness_cli/internal/services/pipeline"

	"harness_cli/internal/apperrors/pipelineerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/pipelinemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/build"
)

// pipelineFakeSecretEnvFileService answers PrepareSecretEnvFiles from a script: one answer per call, the last repeats.
type pipelineFakeSecretEnvFileService struct {
	build.SecretEnvFileService
	missingByCall [][]string
	findError     error
	calls         int
}

// PrepareSecretEnvFiles returns the scripted missing names of this call.
func (service *pipelineFakeSecretEnvFileService) PrepareSecretEnvFiles() (buildmodels.SecretEnvFiles, error) {
	service.calls++
	if service.findError != nil {
		return buildmodels.SecretEnvFiles{}, service.findError
	}
	index := min(service.calls, len(service.missingByCall)) - 1
	return buildmodels.SecretEnvFiles{MissingNames: service.missingByCall[index]}, nil
}

// WriteSecretEnvFiles is never called by the pipeline.
func (service *pipelineFakeSecretEnvFileService) WriteSecretEnvFiles(*designmodels.WorkflowSpec) (buildmodels.SecretEnvFiles, error) {
	return buildmodels.SecretEnvFiles{}, errors.New("the pipeline must not write secret files")
}

// newServiceWithSecrets builds the pipeline with the fake secret service.
func (fixture *pipelineTestFixture) newServiceWithSecrets(secretService build.SecretEnvFileService) pipeline.PipelineService {
	dependencies := fixture.dependencies()
	dependencies.SecretEnvFileService = secretService
	return pipeline.NewPipelineService(dependencies, pipeline.PipelineSettings{ProjectDirectory: pipelineTestProjectDirectory})
}

func TestPipelinePausesAfterBuildUntilEverySecretIsFilledIn(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.saveStatuses(pipelinePassedUpTo(sharedmodels.PhaseDesign))
	fixture.intentService.intent = pipelineSignedIntent()
	secretService := &pipelineFakeSecretEnvFileService{missingByCall: [][]string{{"GMAIL_USER", "SMTP_PASSWORD"}}}

	err := fixture.newServiceWithSecrets(secretService).Resume(context.Background(), fixture.prompter, fixture.sink)

	var pausedError *pipelineerrors.ErrPipelinePaused
	if !errors.As(err, &pausedError) || pausedError.Phase != string(sharedmodels.PhaseVerify) {
		t.Fatalf("expected a pause at verify, got %v", err)
	}
	pipelineAssertExitCode(t, err, sharederrors.ExitCodeGateNotPassed)
	if !strings.Contains(pausedError.Hint, "GMAIL_USER, SMTP_PASSWORD") || !strings.Contains(pausedError.Hint, ".env") || !strings.Contains(pausedError.Hint, "forge resume") {
		t.Errorf("expected the hint to name the secrets, .env and forge resume, got %q", pausedError.Hint)
	}
	if !reflect.DeepEqual(fixture.calls, []string{"Build"}) {
		t.Errorf("expected only the build to run, got %v", fixture.calls)
	}
	if status := fixture.phaseStatus(sharedmodels.PhaseBuild); status != sharedmodels.PhaseStatusPassed {
		t.Errorf("expected build passed, got %s", status)
	}
	if status := fixture.phaseStatus(sharedmodels.PhaseVerify); status != sharedmodels.PhaseStatusPending {
		t.Errorf("expected verify still pending, got %s", status)
	}
}

func TestResumeRunsVerifyAndSimulateOnceSecretsAreFilledIn(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.saveStatuses(pipelinePassedUpTo(sharedmodels.PhaseBuild))
	fixture.intentService.intent = pipelineSignedIntent()
	secretService := &pipelineFakeSecretEnvFileService{missingByCall: [][]string{{}}}

	err := fixture.newServiceWithSecrets(secretService).Resume(context.Background(), fixture.prompter, fixture.sink)

	if err != nil {
		t.Fatalf("expected the run to finish, got %v", err)
	}
	if len(fixture.calls) < 2 || fixture.calls[0] != "VerifyUntilGreen" || fixture.calls[1] != "SimulatePhase" {
		t.Errorf("expected verify then simulate, got %v", fixture.calls)
	}
	if secretService.calls != 2 {
		t.Errorf("expected one secret check before verify and one before simulate, got %d", secretService.calls)
	}
	if status := fixture.phaseStatus(sharedmodels.PhaseSimulate); status != sharedmodels.PhaseStatusPassed {
		t.Errorf("expected simulate passed, got %s", status)
	}
}

func TestResumeAtSimulatePausesWhenASecretWasEmptiedAgain(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.saveStatuses(pipelinePassedUpTo(sharedmodels.PhaseVerify))
	fixture.intentService.intent = pipelineSignedIntent()
	secretService := &pipelineFakeSecretEnvFileService{missingByCall: [][]string{{"SMTP_PASSWORD"}}}

	err := fixture.newServiceWithSecrets(secretService).Resume(context.Background(), fixture.prompter, fixture.sink)

	var pausedError *pipelineerrors.ErrPipelinePaused
	if !errors.As(err, &pausedError) || pausedError.Phase != string(sharedmodels.PhaseSimulate) {
		t.Fatalf("expected a pause at simulate, got %v", err)
	}
	if len(fixture.calls) != 0 {
		t.Errorf("expected no simulation, got %v", fixture.calls)
	}
}

func TestResumeStopsWhenTheSecretCheckFails(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.saveStatuses(pipelinePassedUpTo(sharedmodels.PhaseBuild))
	fixture.intentService.intent = pipelineSignedIntent()
	checkError := errors.New("cannot read .env")
	secretService := &pipelineFakeSecretEnvFileService{findError: checkError}

	err := fixture.newServiceWithSecrets(secretService).Resume(context.Background(), fixture.prompter, fixture.sink)

	if !errors.Is(err, checkError) {
		t.Fatalf("expected the check error, got %v", err)
	}
	if len(fixture.calls) != 0 {
		t.Errorf("expected no verify, got %v", fixture.calls)
	}
}

func TestGuardSecretsFilledPassesWithNoMissingName(t *testing.T) {
	if err := pipeline.GuardSecretsFilled(sharedmodels.PhaseVerify, []string{}); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if err := pipeline.GuardSecretsFilled(sharedmodels.PhaseVerify, nil); err != nil {
		t.Fatalf("expected no error for nil, got %v", err)
	}
}

func TestUnattendedRunWritesSecretFilesButDoesNotPause(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.saveStatuses(pipelinePassedUpTo(sharedmodels.PhaseBuild))
	fixture.intentService.intent = pipelineSignedIntent()
	secretService := &pipelineFakeSecretEnvFileService{missingByCall: [][]string{{"SMTP_PASSWORD"}}}
	request := pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeResume, SkipSecretsWait: true}

	_, err := fixture.newServiceWithSecrets(secretService).RunPipeline(context.Background(), request, fixture.prompter, fixture.sink)

	if err != nil {
		t.Fatalf("expected an unattended run not to pause, got %v", err)
	}
	if !pipelineCallsContain(fixture.calls, "VerifyUntilGreen") || !pipelineCallsContain(fixture.calls, "SimulatePhase") {
		t.Errorf("expected verify and simulate to run, got %v", fixture.calls)
	}
	if secretService.calls != 2 {
		t.Errorf("expected the secret files prepared before verify and simulate, got %d calls", secretService.calls)
	}
}

func TestUnattendedRunStopsWhenSecretFilesCannotBeWritten(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	fixture.saveStatuses(pipelinePassedUpTo(sharedmodels.PhaseBuild))
	fixture.intentService.intent = pipelineSignedIntent()
	writeError := errors.New("disk full")
	secretService := &pipelineFakeSecretEnvFileService{findError: writeError}
	request := pipelinemodels.PipelineRequest{Mode: pipelinemodels.PipelineModeResume, SkipSecretsWait: true}

	_, err := fixture.newServiceWithSecrets(secretService).RunPipeline(context.Background(), request, fixture.prompter, fixture.sink)

	if !errors.Is(err, writeError) {
		t.Fatalf("expected the write error, got %v", err)
	}
	if pipelineCallsContain(fixture.calls, "VerifyUntilGreen") {
		t.Errorf("expected verify not to run, got %v", fixture.calls)
	}
}
