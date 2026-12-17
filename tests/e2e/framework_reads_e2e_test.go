//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// forgeFolderSnapshot reads every file under .forge, so a test can see that a command wrote nothing.
func forgeFolderSnapshot(t *testing.T, workingDirectory string) map[string]string {
	t.Helper()

	snapshot := map[string]string{}
	root := filepath.Join(workingDirectory, ".forge")
	walkError := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil || entry.IsDir() {
			return walkErr
		}
		fileBytes, readErr := os.ReadFile(path)
		snapshot[path] = string(fileBytes)
		return readErr
	})
	if walkError != nil {
		t.Fatalf("could not read the forge folder: %v", walkError)
	}
	return snapshot
}

// F01: old credentials name python, the deployed project is signed for typescript and has no config.json. Commands
// that only read leave the folder as it is, and the next run goes on and writes the signed framework back.
func TestReadingCommandsNeverWriteTheConfigAndTheRunWritesTheSignedFrameworkBack(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveTwelveDeployedProject(t, workingDirectory)
	environment = waveTwelveWithFakeNode(environment, waveTwelveNodeScript(t, workingDirectory, waveTwelveOtherFailureCode))
	oldCredentials := testutil.LoggedInCredentials()
	oldCredentials.Framework = "python"
	forgeStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
	if err := sharedrepositories.NewCredentialsRepository(forgeStore).SaveCredentials(oldCredentials); err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(workingDirectory, ".forge", "config.json")
	if err := os.Remove(configPath); err != nil {
		t.Fatal(err)
	}

	for _, arguments := range [][]string{{"version"}, {"status"}} {
		before := forgeFolderSnapshot(t, workingDirectory)
		_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, arguments...)
		if exitCode != 0 {
			t.Errorf("forge %s: exit = %d, stderr = %q", arguments[0], exitCode, errorOutput)
		}
		if after := forgeFolderSnapshot(t, workingDirectory); !reflect.DeepEqual(before, after) {
			t.Errorf("forge %s changed the forge folder", arguments[0])
		}
	}

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "runs", "start")
	if exitCode == 6 || strings.Contains(errorOutput, "python") {
		t.Errorf("runs start: exit = %d, stderr = %q; want the run to go on", exitCode, errorOutput)
	}
	var config sharedmodels.ProjectConfig
	if err := json.Unmarshal(readForgeFile(t, workingDirectory, "config.json"), &config); err != nil || config.Framework != "typescript" {
		t.Errorf("config.json framework = %q (%v), want the signed typescript written back", config.Framework, err)
	}
}

// F01 again: the project is signed for typescript, config.json has no framework, and an old copy in preferences or
// answers says python. The signed framework wins, runs go on, and commands that only read change no file. Once for a
// contract with a target and once for one without.
func TestAnOldConfigCopyNeverBeatsTheSignedFrameworkWithTheRealBinary(t *testing.T) {
	copies := map[string]string{
		"preferences": `{"schema_version":1,"preferences":{"framework":"python"},"answers":[],"decisions":[]}`,
		"answers":     `{"schema_version":1,"answers":[{"slot":"framework","values":["python"]}],"decisions":[]}`,
	}
	for _, withTarget := range []bool{false, true} {
		for copyName, configText := range copies {
			t.Run(fmt.Sprintf("%s copy, target %v", copyName, withTarget), func(t *testing.T) {
				workingDirectory := t.TempDir()
				environment := waveTwelveDeployedProject(t, workingDirectory)
				environment = waveTwelveWithFakeNode(environment, waveTwelveNodeScript(t, workingDirectory, waveTwelveOtherFailureCode))
				if withTarget {
					frameworkGiveContractATarget(t, workingDirectory)
				}
				configPath := filepath.Join(workingDirectory, ".forge", "config.json")
				if err := os.WriteFile(configPath, []byte(configText), 0o600); err != nil {
					t.Fatal(err)
				}

				for _, arguments := range [][]string{{"version"}, {"status"}} {
					before := forgeFolderSnapshot(t, workingDirectory)
					_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, arguments...)
					if exitCode != 0 {
						t.Errorf("forge %s: exit = %d, stderr = %q", arguments[0], exitCode, errorOutput)
					}
					if !reflect.DeepEqual(before, forgeFolderSnapshot(t, workingDirectory)) {
						t.Errorf("forge %s changed the forge folder", arguments[0])
					}
				}
				_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "runs", "start")
				if exitCode == 6 || strings.Contains(errorOutput, "python") {
					t.Errorf("runs start: exit = %d, stderr = %q; want the run to go on", exitCode, errorOutput)
				}
			})
		}
	}
}

// D62, D63: forge status shows one line when config.json says another framework than the signed contract, and none
// when they agree.
func TestStatusShowsTheFrameworkNoticeWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveTwelveDeployedProject(t, workingDirectory)
	frameworkWriteConfig(t, workingDirectory, "typescript")
	agreeing, _, _ := runForgeWithEnvironment(t, workingDirectory, environment, "status")
	frameworkWriteConfig(t, workingDirectory, "python")
	different, _, _ := runForgeWithEnvironment(t, workingDirectory, environment, "status")
	if err := os.WriteFile(filepath.Join(workingDirectory, ".forge", "config.json"), []byte(`{"schema_version":1,`), 0o600); err != nil {
		t.Fatal(err)
	}
	unreadable, _, _ := runForgeWithEnvironment(t, workingDirectory, environment, "status")

	if strings.Contains(agreeing, "Framework  ") {
		t.Errorf("agreeing status = %q, want no framework line", agreeing)
	}
	if !strings.Contains(different, "Framework  typescript") || !strings.Contains(different, "config.json says python") {
		t.Errorf("different status = %q", different)
	}
	if !strings.Contains(unreadable, "Framework  typescript") || !strings.Contains(unreadable, "cannot be read") {
		t.Errorf("unreadable status = %q", unreadable)
	}
}
