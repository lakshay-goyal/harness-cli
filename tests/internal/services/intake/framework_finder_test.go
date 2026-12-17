package intake_test

import (
	"testing"

	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/types"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// D75: the one rule that finds the framework and says where it came from.
func TestTheFrameworkFinderAppliesOneRule(t *testing.T) {
	blankWithCopy := `{"schema_version":1,"preferences":{"framework":"python"},"answers":[],"decisions":[]}`
	testCases := []struct {
		name          string
		config        string
		prepare       func(t *testing.T, harness *intakeTestHarness)
		wantFramework string
		wantSource    string
	}{
		{"config.json first", `{"schema_version":1,"framework":"Crewai","answers":[],"decisions":[]}`, func(t *testing.T, harness *intakeTestHarness) {
			t.Helper()
			harness.saveSignedIntent(t, intakeSignableIntent())
		}, "crewai", types.FrameworkSourceConfig},
		{"the signed contract beats an old copy", blankWithCopy, func(t *testing.T, harness *intakeTestHarness) {
			t.Helper()
			harness.saveSignedIntent(t, intakeSignableIntent())
		}, "typescript", types.FrameworkSourceContract},
		{"an edited contract hides the framework", blankWithCopy, func(t *testing.T, harness *intakeTestHarness) {
			t.Helper()
			harness.saveSignedIntent(t, intakeSignableIntent())
			editIntent(t, harness, func(intent *intakemodels.IntentContract) { intent.FailurePolicy.Notify = "slack" })
		}, "", ""},
		{"an unsigned contract counts as a contract", blankWithCopy, func(t *testing.T, harness *intakeTestHarness) {
			t.Helper()
			harness.saveIntent(t, intakeSignableIntent())
		}, "", ""},
		{"a broken contract hides the framework", blankWithCopy, func(t *testing.T, harness *intakeTestHarness) {
			t.Helper()
			requireNoError(t, harness.memoryStore.WriteFile("intent.yaml", []byte(": : :\n\t-")), "breaking intent.yaml")
		}, "", ""},
		{"an old copy only without any contract", blankWithCopy, func(*testing.T, *intakeTestHarness) {}, "python", types.FrameworkSourceOldCopy},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
			requireNoError(t, harness.memoryStore.WriteFile("config.json", []byte(testCase.config)), "writing config.json")
			testCase.prepare(t, harness)
			finder := intake.NewFrameworkFinder(harness.config, harness.intentService, nil)

			finding, err := finder.FindFramework()

			requireNoError(t, err, "FindFramework")
			if finding.Framework != testCase.wantFramework || finding.Source != testCase.wantSource {
				t.Errorf("finding = %+v, want %q from %q", finding, testCase.wantFramework, testCase.wantSource)
			}
		})
	}
}

// D75: the credentials.json copy is the last resort, and only without a contract.
func TestTheFrameworkFinderReadsTheCredentialsCopyOnlyWithoutAContract(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	credentials := testutil.LoggedInCredentials()
	credentials.Framework = " Python "
	credentialsRepository := sharedrepositories.NewCredentialsRepository(storage.AsSecretFileStore(harness.memoryStore))
	requireNoError(t, credentialsRepository.SaveCredentials(credentials), "saving credentials")
	finder := intake.NewFrameworkFinder(harness.config, harness.intentService, credentialsRepository)

	finding, err := finder.FindFramework()
	requireNoError(t, err, "FindFramework")
	if finding.Framework != "python" || finding.Source != types.FrameworkSourceOldCopy {
		t.Errorf("without a contract: finding = %+v, want python from an old copy", finding)
	}

	harness.saveSignedIntent(t, intakeSignableIntent())
	finding, err = finder.FindFramework()
	requireNoError(t, err, "FindFramework")
	if finding.Framework != "typescript" || finding.Source != types.FrameworkSourceContract {
		t.Errorf("with a signed contract: finding = %+v, want typescript from the contract", finding)
	}
}

// T4 (S01-127, 128), D75 (this test was TestOldConfigWithBlankFrameworkTakesTheFirstCopyOnce): an old config with a
// blank framework keeps its copies. Loading does not fill the framework and does not write; the finder, with no
// contract, answers with the first copy (preferences before answers) and says it is an old copy. The copy is saved at
// the next login, signing or stage check.
func TestOldConfigWithBlankFrameworkIsFoundByTheFinderAndNeverWrittenByLoading(t *testing.T) {
	testCases := []struct {
		name string
		file string
		want string
	}{
		{"preferences first", `{"schema_version":1,"preferences":{"framework":"python"},"answers":[{"slot":"framework","values":["n8n"]}]}`, "python"},
		{"answers when no preference", `{"schema_version":1,"answers":[{"slot":"framework","values":["n8n"]}]}`, "n8n"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
			requireNoError(t, harness.memoryStore.WriteFile("config.json", []byte(testCase.file)), "writing config.json")

			config, loadErr := harness.config.LoadConfig()
			finding, findErr := intake.NewFrameworkFinder(harness.config, harness.intentService, nil).FindFramework()

			if loadErr != nil || findErr != nil || config.Framework != "" {
				t.Fatalf("config framework = %q, load %v, find %v; want blank and no errors", config.Framework, loadErr, findErr)
			}
			if finding.Framework != testCase.want || finding.Source != types.FrameworkSourceOldCopy {
				t.Errorf("finding = %+v, want %q from an old copy", finding, testCase.want)
			}
			if after := harness.fileBytes(t, "config.json"); string(after) != testCase.file {
				t.Errorf("reading changed config.json: %s", after)
			}
			requireNoError(t, harness.config.SetPreferences(map[string]string{"framework": testCase.want}), "saving the copy")
			if saved := configProjectOf(t, harness); saved.Framework != testCase.want {
				t.Errorf("saved framework = %q, want %q after the save", saved.Framework, testCase.want)
			}
		})
	}
}
