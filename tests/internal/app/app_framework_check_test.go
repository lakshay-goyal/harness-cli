package app_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	app "harness_cli/internal/app"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// saveContractForN8n saves a contract signed for n8n in the store, with the framework in config.json given.
func saveContractForN8n(t *testing.T, forgeStore types.FileStore, configFramework string) {
	t.Helper()

	intentRepository := intakerepositories.NewIntentRepository(forgeStore)
	intent := testutil.NewXPostingIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "n8n", Hosting: sharedmodels.HostingN8nSelfHosted}
	contentHash, err := intake.NewIntentService(intentRepository, testutil.DiscardLogger()).IntentHash(intent)
	if err != nil {
		t.Fatalf("could not hash the intent: %v", err)
	}
	intent.Signature = &intakemodels.IntentSignature{SignedBy: "user", SignedAt: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC), ContentHash: contentHash}
	if err := intentRepository.SaveIntent(intent); err != nil {
		t.Fatalf("could not save the intent: %v", err)
	}
	configText := `{"schema_version":1,"framework":"` + configFramework + `","answers":[],"decisions":[]}`
	if err := forgeStore.WriteFile("config.json", []byte(configText)); err != nil {
		t.Fatalf("could not save config.json: %v", err)
	}
}

// m1: the real App gives every step that can work on a signed contract the framework check. Nothing else was
// made in this project, so a step without the check fails with another error.
func TestTheLiveAppChecksTheFrameworkInEveryStep(t *testing.T) {
	forgeStore := storage.NewMemoryFileStore()
	saveContractForN8n(t, forgeStore, "crewai")
	application, err := app.NewApplication(types.Config{ForgeDirectory: filepath.Join(t.TempDir(), ".forge")}, forgeStore, storage.NewMemoryFileStore(), testutil.DiscardLogger(), nil, testutil.FixedClock())
	if err != nil {
		t.Fatalf("could not build the application: %v", err)
	}
	steps := map[string]func() error{
		"start a stage": func() error { return application.PhaseService.StartPhase(sharedmodels.PhaseResearch) },
		"gaps --refresh": func() error {
			_, gapsError := application.GapService.LoadOrAnalyzeGaps(context.Background(), true)
			return gapsError
		},
		"gaps decide": func() error { return application.GapService.DecideGaps(nil) },
	}
	for name, runStep := range steps {
		t.Run(name, func(t *testing.T) {
			var mismatchError *sharederrors.ErrFrameworkMismatch
			if stepError := runStep(); !errors.As(stepError, &mismatchError) {
				t.Errorf("err = %v, want the framework mismatch", stepError)
			}
		})
	}
}
