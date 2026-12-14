package app_test

import (
	"os"
	"path/filepath"
	"testing"

	app "harness_cli/internal/app"
	"harness_cli/internal/types"

	"harness_cli/internal/config"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// waveThreeBuildApp builds the App on memory stores with the given settings and fails the test on an error.
func waveThreeBuildApp(t *testing.T, appConfig types.Config) *app.App {
	t.Helper()

	application, err := app.NewAppWithDependencies(appConfig, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())
	if err != nil {
		t.Fatalf("could not build the app: %v", err)
	}
	return application
}

// S28 T09 (R04, R05, D05, E02, E03, E04, E05, E40): the helper model is FORGE_HELPER_MODEL, or the default when the core settings are bad.
func TestHelperModelNameReadsTheEnvironmentOrFallsBackToTheDefault(t *testing.T) {
	testCases := []struct {
		name          string
		core          string
		helperModel   string
		expectedModel string
	}{
		{name: "valid model is used", core: "", helperModel: "claude-sonnet-5-5", expectedModel: "claude-sonnet-5-5"},
		{name: "unset gives the default", core: "", helperModel: "", expectedModel: config.DefaultHelperModel},
		{name: "unicode model name is passed through", core: "", helperModel: "claude-größe-é", expectedModel: "claude-größe-é"},
		{name: "bad core falls back to the default", core: "nope", helperModel: "claude-sonnet-5-5", expectedModel: config.DefaultHelperModel},
		{name: "scripted core without a script falls back to the default", core: "scripted", helperModel: "claude-sonnet-5-5", expectedModel: config.DefaultHelperModel},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv("FORGE_CORE", testCase.core)
			t.Setenv("FORGE_CORE_SCRIPT", "")
			t.Setenv("FORGE_HELPER_MODEL", testCase.helperModel)

			if model := app.HelperModelName(""); model != testCase.expectedModel {
				t.Errorf("expected %q, got %q", testCase.expectedModel, model)
			}
		})
	}
}

// S28 T10 (R04, D11, E07, E08, E40): a relative project folder, one with a space and a unicode one are made absolute once.
func TestAppKeepsTheProjectDirectoryAsOneAbsolutePath(t *testing.T) {
	baseDirectory := t.TempDir()
	if err := os.MkdirAll(filepath.Join(baseDirectory, "with space é"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(baseDirectory)

	testCases := []struct {
		name             string
		projectDirectory string
		expectedPath     string
	}{
		{name: "relative", projectDirectory: "out/project", expectedPath: filepath.Join(baseDirectory, "out", "project")},
		{name: "space and unicode", projectDirectory: "with space é", expectedPath: filepath.Join(baseDirectory, "with space é")},
		{name: "absolute is unchanged", projectDirectory: filepath.Join(baseDirectory, "abs dir"), expectedPath: filepath.Join(baseDirectory, "abs dir")},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			application := waveThreeBuildApp(t, types.Config{ProjectDirectory: testCase.projectDirectory})

			if !filepath.IsAbs(application.AbsoluteProjectDirectory) {
				t.Fatalf("expected an absolute path, got %q", application.AbsoluteProjectDirectory)
			}
			expectedResolved, _ := filepath.EvalSymlinks(filepath.Dir(testCase.expectedPath))
			actualResolved, _ := filepath.EvalSymlinks(filepath.Dir(application.AbsoluteProjectDirectory))
			if filepath.Base(application.AbsoluteProjectDirectory) != filepath.Base(testCase.expectedPath) || actualResolved != expectedResolved {
				t.Errorf("expected %q, got %q", testCase.expectedPath, application.AbsoluteProjectDirectory)
			}
		})
	}
}

// D1695: the model `forge login` saved is used for helper and builder calls unless the environment names one.
func TestHelperAndBuilderModelsPreferTheEnvironmentThenTheLoginModel(t *testing.T) {
	testCases := []struct {
		name          string
		environment   string
		loginModel    string
		expectedModel string
	}{
		{name: "login model when the environment is empty", environment: "", loginModel: "deepseek/deepseek-v4.1-flash", expectedModel: "deepseek/deepseek-v4.1-flash"},
		{name: "environment beats the login model", environment: "claude-sonnet-5-5", loginModel: "deepseek/deepseek-v4.1-flash", expectedModel: "claude-sonnet-5-5"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv("FORGE_CORE", "")
			t.Setenv("FORGE_HELPER_MODEL", testCase.environment)
			t.Setenv("FORGE_BUILDER_MODEL", testCase.environment)

			helperModel := app.HelperModelName(testCase.loginModel)
			builderModel := app.BuilderModelName(testCase.loginModel)

			if helperModel != testCase.expectedModel || builderModel != testCase.expectedModel {
				t.Errorf("helper = %q, builder = %q, want %q", helperModel, builderModel, testCase.expectedModel)
			}
		})
	}
}
