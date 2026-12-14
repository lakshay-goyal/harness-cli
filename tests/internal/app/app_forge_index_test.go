package app_test

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	app "harness_cli/internal/app"

	"harness_cli/internal/assets"
	"harness_cli/internal/config"
	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Fixed texts the rows below look for. The read-failed text is a copy of the unexported constant
// profileDecoratorReadFailedLog of package shared.
const (
	forgeIndexOpenTag            = `<project_index file="FORGE.md">`
	forgeIndexOpenTagPrefix      = "<project_index"
	forgeIndexReadFailedLog      = "FORGE.md could not be read; the agent runs without it"
	forgeIndexLiveGoal           = "post to X"
	forgeIndexLiveGoalMarker     = "LIVE-GOAL-TEXT"
	forgeIndexCandidateMarker    = "CANDIDATE-FOLDER-MARKER"
	forgeIndexSecretSentinel     = "S06-SENTINEL-NOT-A-KEY"
	forgeIndexIntentPointPath    = ".forge/intent.yaml"
	forgeIndexCandidateForgePath = "updates/current/candidate/project/.forge"
	forgeIndexCandidateProject   = "updates/current/candidate/project"
)

// buildLiveForgeIndexApplication builds the live App with newApplication over LocalFileStores in a temp folder
// (<tmp>/project and <tmp>/project/.forge), saves state.json and writes FORGE.md with the live ForgeIndexService.
func buildLiveForgeIndexApplication(t *testing.T, goal string, logger *slog.Logger) (live *app.App, projectDirectory string) {
	t.Helper()

	projectDirectory = filepath.Join(t.TempDir(), "project")
	forgeDirectory := filepath.Join(projectDirectory, ".forge")
	if err := os.MkdirAll(forgeDirectory, 0o755); err != nil {
		t.Fatalf("could not create the live folders: %v", err)
	}
	liveConfig := config.Config{ForgeDirectory: forgeDirectory, ProjectDirectory: projectDirectory}
	forgeStore := storage.NewLocalFileStore(forgeDirectory)
	projectStore := storage.NewLocalFileStore(projectDirectory)
	live, err := app.NewApplication(liveConfig, forgeStore, projectStore, logger, nil, testutil.FixedClock())
	if err != nil {
		t.Fatalf("could not build the live application: %v", err)
	}
	state := sharedmappers.ToNewProjectState(requests.InitProjectRequest{Name: "demo", Goal: goal}, testutil.FixedTime)
	if err := sharedrepositories.NewProjectRepository(forgeStore).SaveProjectState(state); err != nil {
		t.Fatalf("could not save the live state: %v", err)
	}
	if _, err := live.ForgeIndexService.CreateForgeIndex("demo", goal); err != nil {
		t.Fatalf("could not write the live FORGE.md: %v", err)
	}
	return live, projectDirectory
}

// prepareCandidateFolders creates the candidate workspace folders under the live forge folder and copies the live
// state.json into the candidate forge folder. It returns the absolute candidate forge and project folders.
func prepareCandidateFolders(t *testing.T, live *app.App) (candidateForgeDirectory string, candidateProjectDirectory string) {
	t.Helper()

	candidateForgeDirectory = filepath.Join(live.Config.ForgeDirectory, filepath.FromSlash(forgeIndexCandidateForgePath))
	candidateProjectDirectory = filepath.Join(live.Config.ForgeDirectory, filepath.FromSlash(forgeIndexCandidateProject))
	if err := os.MkdirAll(candidateForgeDirectory, 0o755); err != nil {
		t.Fatalf("could not create the candidate folders: %v", err)
	}
	stateBytes, err := os.ReadFile(filepath.Join(live.Config.ForgeDirectory, "state.json"))
	if err != nil {
		t.Fatalf("could not read the live state: %v", err)
	}
	if err := os.WriteFile(filepath.Join(candidateForgeDirectory, "state.json"), stateBytes, 0o644); err != nil {
		t.Fatalf("could not copy the state into the candidate: %v", err)
	}
	return candidateForgeDirectory, candidateProjectDirectory
}

// buildCandidateApplication builds a candidate App over the update workspace folders with the live factory's own
// shared adapters, as OpenWorkspace does, after copying state.json in.
func buildCandidateApplication(t *testing.T, live *app.App, logger *slog.Logger) (candidate *app.App, candidateProjectDirectory string) {
	t.Helper()

	factory, isFactory := live.CandidateServicesFactory.(app.CandidateServicesFactory)
	if !isFactory {
		t.Fatalf("expected a candidateServicesFactory, got %T", live.CandidateServicesFactory)
	}
	candidateForgeDirectory, candidateProjectDirectory := prepareCandidateFolders(t, live)
	candidateConfig := factory.LiveConfig
	candidateConfig.ForgeDirectory = candidateForgeDirectory
	candidateConfig.ProjectDirectory = candidateProjectDirectory
	candidate, err := app.NewApplication(candidateConfig, storage.NewLocalFileStore(candidateForgeDirectory),
		storage.NewLocalFileStore(candidateProjectDirectory), logger, &factory.SharedAdapters, testutil.FixedClock())
	if err != nil {
		t.Fatalf("could not build the candidate application: %v", err)
	}
	return candidate, candidateProjectDirectory
}

// systemPromptOf returns the system prompt of the named profile from the given ProfileService, loading the full
// profile first, as the real call sites do.
func systemPromptOf(t *testing.T, profileService shared.ProfileService, profileName string) string {
	t.Helper()

	profile, err := profileService.GetProfile(profileName)
	if err != nil {
		t.Fatalf("could not load profile %s: %v", profileName, err)
	}
	prompt, err := profileService.GetSystemPrompt(*profile)
	if err != nil {
		t.Fatalf("could not get the prompt of %s: %v", profileName, err)
	}
	return prompt
}

// completeIntake starts intake, records the approved intent gate and completes the phase.
func completeIntake(t *testing.T, phaseService shared.PhaseService) {
	t.Helper()

	if err := phaseService.StartPhase(sharedmodels.PhaseIntake); err != nil {
		t.Fatalf("could not start intake: %v", err)
	}
	gate := sharedmodels.GateRecord{Gate: sharedmodels.GateIntentSigned, Decision: "approved", DecidedBy: "user"}
	if err := phaseService.RecordGate(gate); err != nil {
		t.Fatalf("could not record the intent gate: %v", err)
	}
	if err := phaseService.CompletePhase(sharedmodels.PhaseIntake); err != nil {
		t.Fatalf("expected CompletePhase(intake) to return nil, got %v", err)
	}
}

// readFileBytes returns the bytes of a file or fails the test.
func readFileBytes(t *testing.T, path string) []byte {
	t.Helper()

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("could not read %s: %v", path, err)
	}
	return content
}

// writeFileBytes writes a file or fails the test.
func writeFileBytes(t *testing.T, path string, content string) {
	t.Helper()

	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("could not write %s: %v", path, err)
	}
}

// requireNoFile fails the test when the path exists.
func requireNoFile(t *testing.T, path string) {
	t.Helper()

	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("expected no file at %s, got err=%v", path, err)
	}
}

// replaceWithLinkToSecret removes the file and puts a symbolic link to a sentinel file in its place. It skips the
// test when links are not supported.
func replaceWithLinkToSecret(t *testing.T, linkPath string, secretPath string) {
	t.Helper()

	writeFileBytes(t, secretPath, forgeIndexSecretSentinel)
	if err := os.Remove(linkPath); err != nil {
		t.Fatalf("could not remove %s: %v", linkPath, err)
	}
	if err := os.Symlink(secretPath, linkPath); err != nil {
		t.Skip("NOT RUN (symbolic links unsupported)")
	}
}

// S06 T08 (R08.3, E04, E08, E09, E11): a candidate's builder prompt carries the live FORGE.md, never the one in the
// candidate folder; judge and verifier prompts carry no block.
func TestCandidateBuilderPromptCarriesTheLiveForgeMd(t *testing.T) {
	t.Run("live file present", func(t *testing.T) {
		live, _ := buildLiveForgeIndexApplication(t, forgeIndexLiveGoal, testutil.DiscardLogger())
		candidate, candidateProjectDirectory := buildCandidateApplication(t, live, testutil.DiscardLogger())
		writeFileBytes(t, filepath.Join(candidateProjectDirectory, "FORGE.md"), forgeIndexCandidateMarker)

		builderPrompt := systemPromptOf(t, candidate.ProfileService, sharedmodels.ProfileBuilder)
		judgePrompt := systemPromptOf(t, candidate.ProfileService, sharedmodels.ProfileJudge)
		verifierPrompt := systemPromptOf(t, candidate.ProfileService, sharedmodels.ProfileVerifier)

		if !strings.Contains(builderPrompt, forgeIndexOpenTag) || !strings.Contains(builderPrompt, forgeIndexLiveGoal) {
			t.Errorf("expected the live FORGE.md block in the builder prompt")
		}
		if strings.Contains(builderPrompt, forgeIndexCandidateMarker) {
			t.Error("the builder prompt must not carry the candidate folder's FORGE.md")
		}
		if strings.Contains(judgePrompt, forgeIndexOpenTagPrefix) || strings.Contains(verifierPrompt, forgeIndexOpenTagPrefix) {
			t.Error("judge and verifier prompts must carry no project_index block")
		}
	})

	t.Run("live file deleted", func(t *testing.T) {
		live, liveProjectDirectory := buildLiveForgeIndexApplication(t, forgeIndexLiveGoal, testutil.DiscardLogger())
		candidate, candidateProjectDirectory := buildCandidateApplication(t, live, testutil.DiscardLogger())
		if err := os.Remove(filepath.Join(liveProjectDirectory, "FORGE.md")); err != nil {
			t.Fatalf("could not delete the live FORGE.md: %v", err)
		}
		candidateForgeStore := storage.NewLocalFileStore(candidate.Config.ForgeDirectory)
		innerService := shared.NewProfileService(sharedrepositories.NewProfileRepository(candidateForgeStore, assets.ProfileFiles), testutil.DiscardLogger())

		builderPrompt := systemPromptOf(t, candidate.ProfileService, sharedmodels.ProfileBuilder)

		if builderPrompt != systemPromptOf(t, innerService, sharedmodels.ProfileBuilder) {
			t.Error("expected the builder prompt to equal the inner prompt when the live FORGE.md is missing")
		}
		requireNoFile(t, filepath.Join(liveProjectDirectory, "FORGE.md"))
		requireNoFile(t, filepath.Join(candidateProjectDirectory, "FORGE.md"))
	})
}

// S06 T09 (R08.4, X05): the update factory hands candidates the live ForgeIndexService, and a candidate's own
// factory keeps pointing at the live one.
func TestUpdateFactoryHandsCandidatesTheLiveForgeIndexService(t *testing.T) {
	live, _ := buildLiveForgeIndexApplication(t, forgeIndexLiveGoal, testutil.DiscardLogger())

	candidate, _ := buildCandidateApplication(t, live, testutil.DiscardLogger())

	factory, isFactory := live.CandidateServicesFactory.(app.CandidateServicesFactory)
	candidateFactory, candidateHasFactory := candidate.CandidateServicesFactory.(app.CandidateServicesFactory)
	if !isFactory {
		t.Fatalf("expected a candidateServicesFactory, got %T", live.CandidateServicesFactory)
	}
	if factory.SharedAdapters.ForgeIndexService == nil || factory.SharedAdapters.ForgeIndexService != live.ForgeIndexService {
		t.Error("expected the factory's shared adapters to hold the live ForgeIndexService")
	}
	if !candidateHasFactory {
		t.Fatalf("expected the candidate to hold a candidateServicesFactory, got %T", candidate.CandidateServicesFactory)
	}
	if candidateFactory.SharedAdapters.ForgeIndexService != live.ForgeIndexService {
		t.Error("expected a nested factory to keep the live ForgeIndexService")
	}
}

// S06 T10 (R12.3, R12.5, E04, E08): a candidate phase leaves the live FORGE.md and the candidate folder's FORGE.md
// byte-identical, while the live PhaseService still grows the live file.
func TestCandidatePhaseLeavesTheLiveForgeMdByteIdentical(t *testing.T) {
	live, liveProjectDirectory := buildLiveForgeIndexApplication(t, forgeIndexLiveGoal, testutil.DiscardLogger())
	_, candidateProjectDirectory := prepareCandidateFolders(t, live)
	candidateForgeMdPath := filepath.Join(candidateProjectDirectory, "FORGE.md")
	writeFileBytes(t, candidateForgeMdPath, forgeIndexCandidateMarker)
	liveForgeMdPath := filepath.Join(liveProjectDirectory, "FORGE.md")
	liveBefore := readFileBytes(t, liveForgeMdPath)
	if bytes.Contains(liveBefore, []byte(forgeIndexIntentPointPath)) {
		t.Fatalf("the fresh live FORGE.md must not list the intent file yet")
	}
	workspace := monitormodels.UpdateWorkspace{Name: "candidate", ForgeDirectory: forgeIndexCandidateForgePath,
		ProjectDirectory: forgeIndexCandidateProject}

	services, err := live.CandidateServicesFactory.OpenWorkspace(workspace, testutil.FixedClock())
	if err != nil {
		t.Fatalf("could not open the workspace: %v", err)
	}
	completeIntake(t, services.PhaseService)

	candidateState, err := services.PhaseService.CurrentState()
	if err != nil {
		t.Fatalf("could not read the candidate state: %v", err)
	}
	if candidateState.Phases[sharedmodels.PhaseIntake].Status != sharedmodels.PhaseStatusPassed {
		t.Errorf("expected the candidate intake passed, got %s", candidateState.Phases[sharedmodels.PhaseIntake].Status)
	}
	if !bytes.Equal(liveBefore, readFileBytes(t, liveForgeMdPath)) {
		t.Error("the live FORGE.md changed after a candidate phase")
	}
	if string(readFileBytes(t, candidateForgeMdPath)) != forgeIndexCandidateMarker {
		t.Error("the candidate folder's FORGE.md changed after a candidate phase")
	}

	// R12.5: the live PhaseService still grows the live file.
	t.Run("the live PhaseService still grows the live file", func(t *testing.T) {
		completeIntake(t, live.PhaseService)
		if !strings.Contains(string(readFileBytes(t, liveForgeMdPath)), forgeIndexIntentPointPath) {
			t.Error("expected the live PhaseService to add .forge/intent.yaml to the live FORGE.md")
		}
	})
}

// S06 T11 (R12.4, E10): a candidate never reads a live FORGE.md that is a symbolic link; it logs one warning.
func TestCandidateNeverReadsALinkedLiveForgeMd(t *testing.T) {
	var logBuffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	live, liveProjectDirectory := buildLiveForgeIndexApplication(t, forgeIndexLiveGoal, logger)
	candidate, _ := buildCandidateApplication(t, live, logger)
	linkPath := filepath.Join(liveProjectDirectory, "FORGE.md")
	secretPath := filepath.Join(live.Config.ForgeDirectory, "credentials.json")
	replaceWithLinkToSecret(t, linkPath, secretPath)
	logBuffer.Reset()

	builderPrompt := systemPromptOf(t, candidate.ProfileService, sharedmodels.ProfileBuilder)

	if strings.Contains(builderPrompt, forgeIndexSecretSentinel) || strings.Contains(builderPrompt, forgeIndexOpenTagPrefix) {
		t.Error("the builder prompt must carry neither the secret nor a project_index block")
	}
	if strings.Contains(logBuffer.String(), forgeIndexSecretSentinel) {
		t.Error("the log must not carry the secret")
	}
	warningLineCount := 0
	for _, line := range strings.Split(logBuffer.String(), "\n") {
		if strings.Contains(line, forgeIndexReadFailedLog) && strings.Contains(line, "level=WARN") {
			warningLineCount++
		}
	}
	if warningLineCount != 1 {
		t.Errorf("expected exactly one warn line %q, got %d in:\n%s", forgeIndexReadFailedLog, warningLineCount, logBuffer.String())
	}
	linkInfo, err := os.Lstat(linkPath)
	if err != nil || linkInfo.Mode()&os.ModeSymlink == 0 {
		t.Errorf("expected FORGE.md to stay a symbolic link, got %v (err=%v)", linkInfo, err)
	}
	if string(readFileBytes(t, secretPath)) != forgeIndexSecretSentinel {
		t.Error("the link target's bytes changed")
	}
}

// S06 T12 (R08.5, E07): shared adapters without a ForgeIndexService still build a candidate that keeps its own
// index service and an unwrapped PhaseService.
func TestCandidateWithoutASharedForgeIndexServiceStillBuilds(t *testing.T) {
	live, liveProjectDirectory := buildLiveForgeIndexApplication(t, forgeIndexLiveGoalMarker, testutil.DiscardLogger())
	candidateForgeDirectory, candidateProjectDirectory := prepareCandidateFolders(t, live)
	candidateForgeMdPath := filepath.Join(candidateProjectDirectory, "FORGE.md")
	writeFileBytes(t, candidateForgeMdPath, forgeIndexCandidateMarker)
	liveForgeMdPath := filepath.Join(liveProjectDirectory, "FORGE.md")
	liveBefore := readFileBytes(t, liveForgeMdPath)
	sharedWithoutIndex := &app.AgentAdapters{ProcessRunner: live.ProcessRunner, CoreAdapter: live.CoreAdapter, JudgeAdapter: live.JudgeAdapter,
		LoginService: live.LoginService, CredentialsDirectory: live.CredentialsDirectory}

	candidate, err := app.NewApplication(config.Config{ForgeDirectory: candidateForgeDirectory, ProjectDirectory: candidateProjectDirectory},
		storage.NewLocalFileStore(candidateForgeDirectory), storage.NewLocalFileStore(candidateProjectDirectory),
		testutil.DiscardLogger(), sharedWithoutIndex, testutil.FixedClock())

	if err != nil {
		t.Fatalf("could not build the candidate application: %v", err)
	}
	builderPrompt := systemPromptOf(t, candidate.ProfileService, sharedmodels.ProfileBuilder)
	if strings.Contains(builderPrompt, forgeIndexLiveGoalMarker) {
		t.Error("the builder prompt must not carry the live goal")
	}
	completeIntake(t, candidate.PhaseService)
	if string(readFileBytes(t, candidateForgeMdPath)) != forgeIndexCandidateMarker {
		t.Error("the candidate FORGE.md changed: its PhaseService must be unwrapped")
	}
	if !bytes.Equal(liveBefore, readFileBytes(t, liveForgeMdPath)) {
		t.Error("the live FORGE.md changed")
	}
}
