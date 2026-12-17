//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// savedFrameworkCheck is the data of one framework_check event found anywhere in the forge folder.
type savedFrameworkCheck struct {
	Stage    string `json:"stage"`
	Moment   string `json:"moment"`
	Expected string `json:"expected"`
	Found    string `json:"found"`
	Source   string `json:"source"`
	Result   string `json:"result"`
}

// savedFrameworkChecks reads every framework_check event in the forge folder, wherever Forge keeps its event files.
func savedFrameworkChecks(t *testing.T, workingDirectory string) []savedFrameworkCheck {
	t.Helper()

	checks := []savedFrameworkCheck{}
	for _, text := range forgeFolderSnapshot(t, workingDirectory) {
		for _, line := range strings.Split(text, "\n") {
			if !strings.Contains(line, `"framework_check"`) {
				continue
			}
			var event struct {
				Type string              `json:"type"`
				Data savedFrameworkCheck `json:"data"`
			}
			if err := json.Unmarshal([]byte(line), &event); err == nil && event.Type == "framework_check" {
				checks = append(checks, event.Data)
			}
		}
	}
	return checks
}

// hasSavedCheck reports whether a check of the stage and moment with the result was saved.
func hasSavedCheck(checks []savedFrameworkCheck, stage string, moment string, result string) bool {
	for _, check := range checks {
		if check.Stage == stage && check.Moment == moment && check.Result == result {
			return true
		}
	}
	return false
}

// editProductLabel changes the forge section of the TypeScript product's package.json, like a person who edits the
// product between two stages. It returns the new file content.
func editProductLabel(t *testing.T, workingDirectory string, edit func(forgeSection map[string]any)) []byte {
	t.Helper()

	packagePath := filepath.Join(workingDirectory, "package.json")
	packageBytes, err := os.ReadFile(packagePath)
	if err != nil {
		t.Fatalf("could not read package.json: %v", err)
	}
	document := map[string]any{}
	if err := json.Unmarshal(packageBytes, &document); err != nil {
		t.Fatalf("package.json is not JSON: %v", err)
	}
	forgeSection, isSection := document["forge"].(map[string]any)
	if !isSection {
		t.Fatalf("package.json has no forge section: %s", packageBytes)
	}
	edit(forgeSection)
	changed, err := json.MarshalIndent(document, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(packagePath, changed, 0o644); err != nil {
		t.Fatalf("could not write package.json: %v", err)
	}
	return changed
}

// T5, T6 (S01-061, S01-074, S01-138): with the real binary, a stage start and a stage end each save a framework_check
// event. Gaps, design and build ran on a signed project, so research, design and build each have a start and an end
// check with the result ok, and the build check names the TypeScript product.
func TestEveryStageOfARealBuildSavesItsFrameworkChecksWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	waveSixPrepareBuiltXPostingProject(t, workingDirectory)

	checks := savedFrameworkChecks(t, workingDirectory)

	for _, stage := range []string{"research", "design", "build"} {
		for _, moment := range []string{"start", "end"} {
			count := 0
			for _, check := range checks {
				if check.Stage == stage && check.Moment == moment && check.Result == "ok" {
					count++
				}
			}
			if count != 1 {
				t.Errorf("saved %d framework_check events for %s %s, want exactly one; saved: %+v", count, stage, moment, checks)
			}
		}
	}
	for _, check := range checks {
		if check.Stage == "build" && check.Moment == "end" && (check.Expected != "typescript" || check.Found != "typescript") {
			t.Errorf("build end check = %+v, want typescript = typescript", check)
		}
	}
}

// T5, T7 (S01-069, S01-139): the product folder is changed between acceptance and deploy: the label in package.json
// now names another framework. Deploy stops with exit 6 and names the file, saves a mismatch event, deploys nothing
// and leaves the edited file as it is. With the label put back, the same deploy works.
func TestAProductChangedBetweenTwoStagesStopsTheDeployWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment, _ := waveSixAcceptedProject(t, workingDirectory)
	environment = append(environment, "FORGE_DEPLOYER=fake")
	waveEightScriptUnchangedRecheck(t, workingDirectory)
	editedBytes := editProductLabel(t, workingDirectory, func(forgeSection map[string]any) { forgeSection["target"] = "python" })

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "deploy")

	if exitCode != 6 || !strings.Contains(errorOutput, "package.json") {
		t.Errorf("exit = %d, stderr = %q; want exit 6 and the file named", exitCode, errorOutput)
	}
	if _, err := os.Stat(filepath.Join(workingDirectory, ".forge", "deploy", "deployment.json")); err == nil {
		t.Error("a deployment was saved")
	}
	if !hasSavedCheck(savedFrameworkChecks(t, workingDirectory), "deploy", "start", "mismatch") && !hasSavedCheck(savedFrameworkChecks(t, workingDirectory), "deploy", "start", "not_proven") {
		t.Errorf("no saved mismatch for the start of deploy: %+v", savedFrameworkChecks(t, workingDirectory))
	}
	if afterBytes, err := os.ReadFile(filepath.Join(workingDirectory, "package.json")); err != nil || !bytes.Equal(afterBytes, editedBytes) {
		t.Errorf("package.json changed after the refusal (%v)", err)
	}

	editProductLabel(t, workingDirectory, func(forgeSection map[string]any) { forgeSection["target"] = "typescript" })
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "deploy")
}

// T7, D104 (S01-069): a deployed product is changed after the tests, so the next run stops with exit 6. A product
// that only lacks its spec hash (made before slice 5) keeps running with a warning event: first the run goes on,
// then the label is changed too and the run stops.
func TestARunSeesAChangedProductAndWarnsAboutAnOldOneWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveTwelveDeployedProject(t, workingDirectory)
	environment = waveTwelveWithFakeNode(environment, waveTwelveNodeScript(t, workingDirectory, waveTwelveOtherFailureCode))

	editProductLabel(t, workingDirectory, func(forgeSection map[string]any) { delete(forgeSection, "spec_hash") })
	_, oldErrors, oldExit := runForgeWithEnvironment(t, workingDirectory, environment, "runs", "start")
	if oldExit == 6 {
		t.Errorf("a product without a spec hash: exit = %d, stderr = %q; want the run to go on", oldExit, oldErrors)
	}
	if !hasSavedCheck(savedFrameworkChecks(t, workingDirectory), "run", "start", "warning") {
		t.Errorf("no saved warning for the run of the old product: %+v", savedFrameworkChecks(t, workingDirectory))
	}

	editProductLabel(t, workingDirectory, func(forgeSection map[string]any) { forgeSection["target"] = "python" })
	_, changedErrors, changedExit := runForgeWithEnvironment(t, workingDirectory, environment, "runs", "start")
	if changedExit != 6 || !strings.Contains(changedErrors, "package.json") {
		t.Errorf("a product of another framework: exit = %d, stderr = %q; want exit 6 and the file named", changedExit, changedErrors)
	}
}
