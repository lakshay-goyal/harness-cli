package app_test

import (
	"path/filepath"
	"testing"

	app "harness_cli/internal/app"

	"harness_cli/internal/config"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// ADR 0008: the live App reads the key from its own absolute forge folder.
func TestLiveAppReadsTheKeyFromItsForgeFolder(t *testing.T) {
	forgeDirectory := filepath.Join(t.TempDir(), ".forge")

	application, err := app.NewApplication(config.Config{ForgeDirectory: forgeDirectory}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger(), nil, testutil.FixedClock())

	if err != nil {
		t.Fatalf("could not build the application: %v", err)
	}
	if application.CredentialsDirectory != forgeDirectory || application.LoginService == nil {
		t.Errorf("expected credentials in %s and a login service, got %q and %v", forgeDirectory, application.CredentialsDirectory, application.LoginService)
	}
}

// ADR 0008 (review F01): an update candidate uses the live project's login and credentials folder, because forge
// login saves the key in the live forge folder only.
func TestCandidateAppUsesTheLiveLogin(t *testing.T) {
	live, err := app.NewApplication(config.Config{ForgeDirectory: filepath.Join(t.TempDir(), ".forge")}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger(), nil, testutil.FixedClock())
	if err != nil {
		t.Fatalf("could not build the live application: %v", err)
	}
	shared := &app.AgentAdapters{ProcessRunner: live.ProcessRunner, CoreAdapter: live.CoreAdapter, JudgeAdapter: live.JudgeAdapter,
		LoginService: live.LoginService, CredentialsDirectory: live.CredentialsDirectory}

	candidate, err := app.NewApplication(config.Config{ForgeDirectory: filepath.Join(t.TempDir(), "candidate", ".forge")}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger(), shared, testutil.FixedClock())

	if err != nil {
		t.Fatalf("could not build the candidate application: %v", err)
	}
	if candidate.LoginService != live.LoginService || candidate.CredentialsDirectory != live.CredentialsDirectory {
		t.Errorf("expected the live login and folder %q, got %q", live.CredentialsDirectory, candidate.CredentialsDirectory)
	}
}

// ADR 0008 (review F17): the update factory the live App builds hands candidates the live login and credentials
// folder, so forge update finds the key saved by forge login.
func TestUpdateFactoryHandsCandidatesTheLiveLogin(t *testing.T) {
	live, err := app.NewApplication(config.Config{ForgeDirectory: filepath.Join(t.TempDir(), ".forge")}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger(), nil, testutil.FixedClock())
	if err != nil {
		t.Fatalf("could not build the live application: %v", err)
	}

	factory, isFactory := live.CandidateServicesFactory.(app.CandidateServicesFactory)

	if !isFactory {
		t.Fatalf("expected a candidateServicesFactory, got %T", live.CandidateServicesFactory)
	}
	if factory.SharedAdapters.LoginService != live.LoginService || factory.SharedAdapters.CredentialsDirectory != live.CredentialsDirectory {
		t.Errorf("expected the live login and folder %q, got %q", live.CredentialsDirectory, factory.SharedAdapters.CredentialsDirectory)
	}
	if factory.SharedAdapters.CredentialsDirectory == "" {
		t.Error("expected a credentials folder, got none")
	}
}
