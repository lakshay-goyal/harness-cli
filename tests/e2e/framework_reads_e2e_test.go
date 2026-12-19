//go:build e2e

package e2e

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/intakerepositories"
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
				var written sharedmodels.ProjectConfig
				if err := json.Unmarshal(readForgeFile(t, workingDirectory, "config.json"), &written); err != nil || written.Framework != "typescript" || noticeCount(t, workingDirectory) == 0 {
					t.Errorf("after the run: config = %s, notices = %d; want typescript written back with a notice", readForgeFile(t, workingDirectory, "config.json"), noticeCount(t, workingDirectory))
				}
			})
		}
	}
}

// D62, D63, S08-081: forge status always shows the framework line. It says "ok" and warns of nothing when config.json
// and the signed contract agree; it shows the notice when config.json says another framework or cannot be read.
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

	if !strings.Contains(agreeing, "Framework   typescript = typescript, ok") || strings.Contains(agreeing, "config.json") {
		t.Errorf("agreeing status = %q, want the framework line with ok and no warning", agreeing)
	}
	if !strings.Contains(different, "Framework  typescript") || !strings.Contains(different, "config.json says python") {
		t.Errorf("different status = %q", different)
	}
	if !strings.Contains(unreadable, "Framework  typescript") || !strings.Contains(unreadable, "cannot be read") {
		t.Errorf("unreadable status = %q", unreadable)
	}
}

// noticeCount counts the written-back notices in every file under .forge.
func noticeCount(t *testing.T, workingDirectory string) int {
	t.Helper()

	count := 0
	for _, text := range forgeFolderSnapshot(t, workingDirectory) {
		count += strings.Count(text, "No framework was saved in .forge/config.json")
	}
	return count
}

// R02, D75: config.json is blank and an old copy says python. A stage writes the signed framework back and says so; a
// second stage says nothing more. Then intent.yaml is deleted and the user interviews again: the saved framework is
// used, the old copy is never signed.
func TestAStageWritesTheSignedFrameworkBackAndANewIntakeNeverSignsTheOldCopy(t *testing.T) {
	workingDirectory, environment := frameworkSignedProject(t)
	var signed sharedmodels.ProjectConfig
	if err := json.Unmarshal(readForgeFile(t, workingDirectory, "config.json"), &signed); err != nil || signed.Framework == "" {
		t.Fatalf("config after signing = %+v (%v)", signed, err)
	}
	oldCopy := `{"schema_version":1,"preferences":{"framework":"python"},"answers":[],"decisions":[]}`
	if err := os.WriteFile(filepath.Join(workingDirectory, ".forge", "config.json"), []byte(oldCopy), 0o600); err != nil {
		t.Fatal(err)
	}

	runForgeWithInputAndEnvironment(t, workingDirectory, "", environment, "research")
	afterFirstStage := noticeCount(t, workingDirectory)
	runForgeWithInputAndEnvironment(t, workingDirectory, "", environment, "research")

	var written sharedmodels.ProjectConfig
	if err := json.Unmarshal(readForgeFile(t, workingDirectory, "config.json"), &written); err != nil || written.Framework != signed.Framework {
		t.Fatalf("config after the stage = %+v (%v), want the signed %q", written, err, signed.Framework)
	}
	if afterFirstStage == 0 || noticeCount(t, workingDirectory) != afterFirstStage {
		t.Errorf("notices after the first stage = %d, after the second = %d; want some, then no more", afterFirstStage, noticeCount(t, workingDirectory))
	}

	if err := os.Remove(filepath.Join(workingDirectory, ".forge", "intent.yaml")); err != nil {
		t.Fatal(err)
	}
	answersPath := waveFourWriteAnswers(t, workingDirectory, waveFourFullAnswers)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "intake", waveFourGoal, "--answers", answersPath)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "intent", "sign")
	if text := string(readForgeFile(t, workingDirectory, "intent.yaml")); strings.Contains(text, "python") {
		t.Errorf("the new contract names python, the old copy:\n%s", text)
	}
}

// R03, D75: a deployed project whose contract is broken (a merge marker), a blank config and an old python copy. Nothing
// is written while the contract is broken, the run goes on, and after the repair the run still goes on and writes
// the signed framework, never python.
func TestABrokenContractNeverLetsAnOldCopyIntoConfigWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveTwelveDeployedProject(t, workingDirectory)
	environment = waveTwelveWithFakeNode(environment, waveTwelveNodeScript(t, workingDirectory, waveTwelveOtherFailureCode))
	frameworkGiveContractATarget(t, workingDirectory)
	intentPath := filepath.Join(workingDirectory, ".forge", "intent.yaml")
	good := readForgeFile(t, workingDirectory, "intent.yaml")
	oldCopy := `{"schema_version":1,"preferences":{"framework":"python"},"answers":[],"decisions":[]}`
	configPath := filepath.Join(workingDirectory, ".forge", "config.json")
	if err := os.WriteFile(configPath, []byte(oldCopy), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(intentPath, append([]byte("<<<<<<< HEAD\n"), good...), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, arguments := range [][]string{{"version"}, {"status"}, {"runs", "start"}} {
		_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, arguments...)
		if exitCode == 6 {
			t.Errorf("forge %v: exit = 6, stderr = %q; want it to go on", arguments, errorOutput)
		}
		if string(readForgeFile(t, workingDirectory, "config.json")) != oldCopy {
			t.Fatalf("forge %v wrote config.json while the contract was broken: %s", arguments, readForgeFile(t, workingDirectory, "config.json"))
		}
	}

	if err := os.WriteFile(intentPath, good, 0o600); err != nil {
		t.Fatal(err)
	}
	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "runs", "start")
	var config sharedmodels.ProjectConfig
	if err := json.Unmarshal(readForgeFile(t, workingDirectory, "config.json"), &config); err != nil || exitCode == 6 || config.Framework != "typescript" {
		t.Errorf("after the repair: exit = %d, stderr = %q, config = %s; want it to go on with typescript written", exitCode, errorOutput, readForgeFile(t, workingDirectory, "config.json"))
	}
}

// R03, D75: a blank config and a target edited by hand in the signed contract. A stage refuses the edited contract,
// signing asks for nothing it can answer and refuses too, and neither writes crewai anywhere.
func TestAHandEditedTargetWithABlankConfigIsNeverSignedWithTheRealBinary(t *testing.T) {
	workingDirectory, environment := frameworkSignedProject(t)
	if err := os.WriteFile(filepath.Join(workingDirectory, ".forge", "config.json"), []byte(`{"schema_version":1,"answers":[],"decisions":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	intentPath := filepath.Join(workingDirectory, ".forge", "intent.yaml")
	text := string(readForgeFile(t, workingDirectory, "intent.yaml"))
	index := strings.Index(text, "target:")
	edited := text[:index] + strings.Replace(text[index:], "framework: typescript", "framework: crewai", 1)
	if err := os.WriteFile(intentPath, []byte(edited), 0o600); err != nil {
		t.Fatal(err)
	}

	_, researchErrors, researchExit := runForgeWithInputAndEnvironment(t, workingDirectory, "", environment, "research")
	_, signErrors, signExit := runForgeWithEnvironment(t, workingDirectory, environment, "intent", "sign")

	if researchExit == 0 || signExit != 6 {
		t.Errorf("research exit = %d (%s), sign exit = %d (%s); want a refused stage and exit 6 for signing", researchExit, researchErrors, signExit, signErrors)
	}
	if string(readForgeFile(t, workingDirectory, "intent.yaml")) != edited {
		t.Error("the refused signing changed intent.yaml")
	}
	if strings.Contains(string(readForgeFile(t, workingDirectory, "config.json")), "crewai") {
		t.Errorf("config.json names crewai: %s", readForgeFile(t, workingDirectory, "config.json"))
	}
}

// M2, D89: a deployed project, a blank config and a contract edited after signing. Login (with a local key server, never
// the real OpenRouter) asks no framework and saves none; the next run works and writes the signed framework back.
func TestLoginWithAnEditedContractAndABlankConfigKeepsTheWorkflowRunningWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveTwelveDeployedProject(t, workingDirectory)
	environment = waveTwelveWithFakeNode(environment, waveTwelveNodeScript(t, workingDirectory, waveTwelveOtherFailureCode))
	keyServer := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.WriteHeader(http.StatusOK)
	}))
	defer keyServer.Close()
	environment = append(environment, "FORGE_AGENT_API_BASE_URL="+keyServer.URL+"/api")
	intentRepository := intakerepositories.NewIntentRepository(storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge")))
	intent, err := intentRepository.FindIntent()
	if err != nil {
		t.Fatal(err)
	}
	intent.FailurePolicy.On = []string{"budget_80pct"} // an edit after signing: the signature no longer fits
	if err := intentRepository.SaveIntent(intent); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(workingDirectory, ".forge", "config.json")); err != nil {
		t.Fatal(err)
	}

	output, errorOutput, exitCode := runForgeWithInputAndEnvironment(t, workingDirectory, testutil.TestOpenRouterAPIKey+"\n\n", environment, "login")

	if exitCode != 0 || strings.Contains(output, "Framework Forge builds") || !strings.Contains(output, "The framework is settled when you sign the contract.") {
		t.Fatalf("login: exit %d, stdout %q, stderr %q; want no framework question and the settled-at-signing line", exitCode, output, errorOutput)
	}
	if strings.Contains(string(readForgeFile(t, workingDirectory, "config.json")), `"framework"`) && !strings.Contains(string(readForgeFile(t, workingDirectory, "config.json")), `"framework": ""`) {
		var saved sharedmodels.ProjectConfig
		if json.Unmarshal(readForgeFile(t, workingDirectory, "config.json"), &saved) == nil && saved.Framework != "" {
			t.Errorf("login saved the framework %q", saved.Framework)
		}
	}
	_, runErrors, runExit := runForgeWithEnvironment(t, workingDirectory, environment, "runs", "start")
	var after sharedmodels.ProjectConfig
	if err := json.Unmarshal(readForgeFile(t, workingDirectory, "config.json"), &after); err != nil || runExit == 6 || after.Framework != "typescript" {
		t.Errorf("run: exit = %d, stderr = %q, config = %s; want the run to go on and typescript written back", runExit, runErrors, readForgeFile(t, workingDirectory, "config.json"))
	}
}

// M1, D89 with the real binary: the contract is for typescript, config.json now says crewai. `intent sign` in a
// terminal asks once; with no input it stops with exit 6 and names both; with a typed yes it signs crewai.
func TestSigningAfterTheConfigChangedAsksInTheTerminalWithTheRealBinary(t *testing.T) {
	workingDirectory, environment := waveFourIntakeDraft(t)
	frameworkWriteConfig(t, workingDirectory, "crewai")
	_, silentErrors, silentExit := runForgeWithInputAndEnvironment(t, workingDirectory, "", environment, "intent", "sign")
	output, answeredErrors, answeredExit := runForgeWithInputAndEnvironment(t, workingDirectory, "yes\n", environment, "intent", "sign")

	if silentExit != 6 || !strings.Contains(silentErrors, "the contract says") || !strings.Contains(silentErrors, "crewai") {
		t.Errorf("without input: exit = %d, stderr = %q; want 6 naming both frameworks", silentExit, silentErrors)
	}
	if answeredExit != 0 || !strings.Contains(output, "Sign for crewai?") {
		t.Errorf("with yes: exit = %d, stdout = %q, stderr = %q; want the question and a signed contract", answeredExit, output, answeredErrors)
	}
	if text := string(readForgeFile(t, workingDirectory, "intent.yaml")); !strings.Contains(text, "framework: crewai") {
		t.Errorf("intent.yaml after the yes does not name crewai:\n%s", text)
	}
}
