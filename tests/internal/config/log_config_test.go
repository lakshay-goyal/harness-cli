package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"harness_cli/internal/config"
)

// OB-5: the session log is one file in the person's cache folder.
func TestSessionLogFilePathIsInTheCacheFolder(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", "")
	cacheFolder, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}

	logFilePath, err := config.SessionLogFilePath()

	if err != nil || logFilePath != filepath.Join(cacheFolder, "forge", "logs", "session.log") {
		t.Errorf("expected session.log in %q, got %q (%v)", cacheFolder, logFilePath, err)
	}
}

// OB-5: without a home folder there is no cache folder, so there is no session log.
func TestSessionLogFilePathFailsWithoutACacheFolder(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("XDG_CACHE_HOME", "")

	if logFilePath, err := config.SessionLogFilePath(); err == nil {
		t.Errorf("expected an error without a home folder, got %q", logFilePath)
	}
}

// OB-5: the run folders are in the forge folder, also when FORGE_DIR moves it.
func TestRunsFolderPathFollowsTheForgeFolder(t *testing.T) {
	workingDirectory := t.TempDir()
	t.Chdir(workingDirectory)
	currentDirectory, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	testCases := []struct {
		name           string
		forgeDirectory string
		expectedPath   string
	}{
		{name: "default", forgeDirectory: "", expectedPath: filepath.Join(currentDirectory, ".forge", "runs")},
		{name: "relative", forgeDirectory: "state", expectedPath: filepath.Join(currentDirectory, "state", "runs")},
		{name: "absolute", forgeDirectory: "/tmp/forge-state", expectedPath: "/tmp/forge-state/runs"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv("FORGE_DIR", testCase.forgeDirectory)

			runsFolderPath, err := config.RunsFolderPath()

			if err != nil || runsFolderPath != testCase.expectedPath {
				t.Errorf("expected %q, got %q (%v)", testCase.expectedPath, runsFolderPath, err)
			}
		})
	}
}
