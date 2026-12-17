package shared_test

import (
	"strings"
	"testing"

	shared "harness_cli/internal/services/shared"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// frameworkErrorCode is the machine-readable code of a typed error, or "" when it has none.
func frameworkErrorCode(err error) string {
	coder, isCoder := err.(types.ErrorCoder)
	if !isCoder {
		return ""
	}
	return coder.ErrorCode()
}

// requireFrameworkIsFixed fails unless err is framework_is_fixed (exit 2) and names the file the user can edit.
func requireFrameworkIsFixed(t *testing.T, err error) {
	t.Helper()
	if frameworkErrorCode(err) != "framework_is_fixed" {
		t.Fatalf("err = %v, want framework_is_fixed", err)
	}
	exitCoder, isExitCoder := err.(interface{ ExitCode() int })
	if !isExitCoder || exitCoder.ExitCode() != 2 {
		t.Errorf("exit code of %v is not 2", err)
	}
	if !strings.Contains(err.Error(), ".forge/config.json") {
		t.Errorf("message %q does not name .forge/config.json", err.Error())
	}
}

// configWithFixedFramework is a config service whose project already saved crewai.
func configWithFixedFramework(t *testing.T) (types.ProjectConfigService, *storage.MemoryFileStore) {
	t.Helper()
	fileStore := storage.NewMemoryFileStore()
	service := newTestProjectConfigService(fileStore)
	if err := service.SetPreferences(map[string]string{"framework": "crewai"}); err != nil {
		t.Fatalf("saving the first framework: %v", err)
	}
	return service, fileStore
}

// T3 (S01-029): SetPreferences refuses another framework, keeps the saved one, and accepts the same one again.
func TestSetPreferencesRefusesToReplaceTheSavedFramework(t *testing.T) {
	service, fileStore := configWithFixedFramework(t)

	err := service.SetPreferences(map[string]string{"framework": "python", "model": "deepseek/deepseek-r1"})
	sameErr := service.SetPreferences(map[string]string{"framework": " CrewAI "})

	requireFrameworkIsFixed(t, err)
	if sameErr != nil {
		t.Errorf("the same framework again: %v", sameErr)
	}
	if config := readConfigFile(t, fileStore); config.Framework != "crewai" || config.Model != "" {
		t.Errorf("config = %+v, want crewai kept and nothing else saved by the refused call", config)
	}
}

// T3 (S01-030): RememberAnswer refuses another framework, accepts the same one, and ForgetAnswers cannot drop it.
func TestRememberAndForgetAnswersCannotChangeTheSavedFramework(t *testing.T) {
	service, fileStore := configWithFixedFramework(t)

	changeErr := service.RememberAnswer(sharedmodels.ConfigAnswer{Slot: "framework", Values: []string{"n8n"}})
	sameErr := service.RememberAnswer(sharedmodels.ConfigAnswer{Slot: "framework", Values: []string{"crewai"}})
	forgetErr := service.ForgetAnswers([]string{"schedule", "framework"})

	requireFrameworkIsFixed(t, changeErr)
	requireFrameworkIsFixed(t, forgetErr)
	if sameErr != nil {
		t.Errorf("the same framework again: %v", sameErr)
	}
	if config := readConfigFile(t, fileStore); config.Framework != "crewai" {
		t.Errorf("framework = %q, want crewai", config.Framework)
	}
}

// T4 (S01-031, 128): nothing writes a copy of the framework into preferences or answers any more.
func TestNothingWritesCopiesOfTheFramework(t *testing.T) {
	service, fileStore := configWithFixedFramework(t)
	if err := service.RememberAnswer(sharedmodels.ConfigAnswer{Slot: "framework", Values: []string{"crewai"}}); err != nil {
		t.Fatalf("RememberAnswer: %v", err)
	}

	config := readConfigFile(t, fileStore)

	if config.Framework != "crewai" {
		t.Errorf("framework = %q, want crewai", config.Framework)
	}
	if _, hasCopy := config.Preferences["framework"]; hasCopy {
		t.Errorf("preferences hold a copy: %v", config.Preferences)
	}
	for _, answer := range config.Answers {
		if answer.Slot == "framework" {
			t.Errorf("answers hold a copy: %+v", answer)
		}
	}
}

// T4 (S01-127): the top-level framework wins over different copies, and a manual edit takes effect.
func TestTopLevelFrameworkWinsOverDifferentCopies(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	oldFile := `{"schema_version":1,"framework":"crewai","preferences":{"framework":"python"},` +
		`"answers":[{"slot":"framework","values":["n8n"]}],"decisions":[]}`
	if err := fileStore.WriteFile("config.json", []byte(oldFile)); err != nil {
		t.Fatal(err)
	}
	service := newTestProjectConfigService(fileStore)

	answer, found, err := service.FindAnswerForSlot("framework")

	if err != nil || !found || answer.Values[0] != "crewai" {
		t.Fatalf("answer = %+v, found %v, err %v; want crewai", answer, found, err)
	}
}

// T4 (S01-127, 128): an old config with a blank framework takes the first copy once (preferences, then answers),
// saves it as the top-level framework, and later changes of the copies do not matter.
func TestOldConfigWithBlankFrameworkTakesTheFirstCopyOnce(t *testing.T) {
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
			fileStore := storage.NewMemoryFileStore()
			if err := fileStore.WriteFile("config.json", []byte(testCase.file)); err != nil {
				t.Fatal(err)
			}
			service := newTestProjectConfigService(fileStore)

			config, err := service.LoadConfig()

			if err != nil || config.Framework != testCase.want {
				t.Fatalf("framework = %q, err %v; want %q", config.Framework, err, testCase.want)
			}
			if saved := readConfigFile(t, fileStore); saved.Framework != testCase.want {
				t.Errorf("saved framework = %q, want %q written once", saved.Framework, testCase.want)
			}
			if sameErr := service.SetPreferences(map[string]string{"framework": testCase.want}); sameErr != nil {
				t.Errorf("same framework again: %v", sameErr)
			}
		})
	}
}

// F01 again: with a signed contract, a blank framework takes the signed one, never an old preferences copy, and loading
// writes nothing. Without a signed contract the copy is used and saved (the test above).
func TestSignedContractWinsOverAnOldCopyAndLoadingWritesNothing(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	oldFile := `{"schema_version":1,"preferences":{"framework":"python"},"answers":[{"slot":"framework","values":["n8n"]}]}`
	if err := fileStore.WriteFile("config.json", []byte(oldFile)); err != nil {
		t.Fatal(err)
	}
	service := shared.NewProjectConfigServiceWithSignedContract(sharedrepositories.NewProjectConfigRepository(fileStore), fakeSignedFramework("typescript"), testutil.DiscardLogger(), testutil.FixedClock())

	config, err := service.LoadConfig()

	if err != nil || config.Framework != "typescript" {
		t.Fatalf("framework = %q, err %v; want the signed typescript", config.Framework, err)
	}
	if after, _ := fileStore.ReadFile("config.json"); string(after) != oldFile {
		t.Errorf("loading changed config.json: %s", after)
	}
}
