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

// S01-061, S01-138: a partial verify with the real binary saves both its start and its end check.
func TestAPartialVerifySavesStartAndEndChecksWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSevenFullLadderEnvironment(t, workingDirectory)

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "verify", "--layer", "L1")

	checks := savedFrameworkChecks(t, workingDirectory)
	for _, moment := range []string{"start", "end"} {
		count := 0
		for _, check := range checks {
			if check.Stage == "verify" && check.Moment == moment && check.Result == "ok" {
				count++
			}
		}
		if count != 1 {
			t.Errorf("saved %d verify %s checks, want exactly one: %+v", count, moment, checks)
		}
	}
}

// S01-070, S01-138: `forge report` with another framework in config.json stops at the report start, saves the
// mismatch and writes no page.
func TestReportStopsAtAnotherFrameworkWithTheRealBinary(t *testing.T) {
	workingDirectory, environment := frameworkSignedProject(t)
	frameworkWriteConfig(t, workingDirectory, "crewai")

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "report")

	if exitCode != 6 || !strings.Contains(errorOutput, "crewai") {
		t.Errorf("exit = %d, stderr = %q; want 6 and the framework named", exitCode, errorOutput)
	}
	if !hasSavedCheck(savedFrameworkChecks(t, workingDirectory), "report", "start", "mismatch") {
		t.Errorf("no saved mismatch for the start of report: %+v", savedFrameworkChecks(t, workingDirectory))
	}
	pages, _ := filepath.Glob(filepath.Join(workingDirectory, ".forge", "reports", "*.html"))
	if len(pages) != 0 {
		t.Errorf("wrote report pages %v after the refusal", pages)
	}
}

// S01-019: the real stage commands show the framework line of the signed contract.
func TestStageCommandsWriteTheFrameworkLineWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	waveSixDesignedProject(t, workingDirectory)

	notices := 0
	for _, text := range forgeFolderSnapshot(t, workingDirectory) {
		for _, line := range strings.Split(text, "\n") {
			if strings.Contains(line, "Framework: typescript (from your login)") ||
				strings.Contains(line, "This contract was made before the framework was saved in the contract; it counts as typescript.") {
				notices++
			}
		}
	}
	if notices < 3 {
		t.Errorf("found %d framework notices after gaps, gaps decide and design, want at least three", notices)
	}
}

// S01-061, D120: simulate and acceptance each save one start and one end check; continuing simulate in acceptance
// saves no second simulate start.
func TestSimulateAndAcceptSaveOneStartCheckEachWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	waveSixAcceptedProject(t, workingDirectory)

	checks := savedFrameworkChecks(t, workingDirectory)
	for _, want := range []struct{ stage, moment string }{
		{"simulate", "start"}, {"simulate", "end"}, {"acceptance", "start"}, {"acceptance", "end"},
	} {
		count := 0
		for _, check := range checks {
			if check.Stage == want.stage && check.Moment == want.moment && check.Result == "ok" {
				count++
			}
		}
		if count != 1 {
			t.Errorf("saved %d %s %s checks, want exactly one: %+v", count, want.stage, want.moment, checks)
		}
	}
}

// D120, slice 5 nit: signing again for another framework saves the sign end check too.
func TestSigningAgainSavesTheSignEndCheckWithTheRealBinary(t *testing.T) {
	workingDirectory, environment := frameworkSignedProject(t)
	frameworkWriteConfig(t, workingDirectory, "crewai")

	_, _, _ = runForgeWithInputAndEnvironment(t, workingDirectory, "yes\n", environment, "research")

	if !hasSavedCheck(savedFrameworkChecks(t, workingDirectory), "sign", "end", "ok") {
		t.Errorf("no saved sign end check after signing again: %+v", savedFrameworkChecks(t, workingDirectory))
	}
}

// S01-138: a failed live run is still checked at its end and saves the run end check.
func TestAFailedRunSavesItsRunEndCheckWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveTwelveDeployedProject(t, workingDirectory)
	environment = waveTwelveWithFakeNode(environment, waveTwelveNodeScript(t, workingDirectory, waveTwelveAuthFailureCode))

	_, _, _ = runForgeWithEnvironment(t, workingDirectory, environment, "runs", "start")

	checks := savedFrameworkChecks(t, workingDirectory)
	for _, check := range checks {
		if check.Stage == "run" && check.Moment == "end" && check.Result == "ok" {
			return
		}
	}
	t.Errorf("no saved run end check after the failed run: %+v", checks)
}

// S01-061, S01-138: proposing variants and then picking in a later process saves one design start check and one end.
func TestDesignProposeThenPickSavesOneStartCheckWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveFiveSeedGapsAndDecide(t, workingDirectory, false)

	waveFiveRunExpecting(t, workingDirectory, environment, 0, "design", "--variants", "3", "--no-pick")
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "design", "pick", "b")

	checks := savedFrameworkChecks(t, workingDirectory)
	for _, moment := range []string{"start", "end"} {
		count := 0
		for _, check := range checks {
			if check.Stage == "design" && check.Moment == moment && check.Result == "ok" {
				count++
			}
		}
		if count != 1 {
			t.Errorf("saved %d design %s checks, want exactly one: %+v", count, moment, checks)
		}
	}
}

// S01-138, S01-139: rejecting a simulation checks acceptance end and simulate end before blocking.
func TestARejectedAcceptanceSavesItsEndChecksWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment, runID := waveSixSimulatedProject(t, workingDirectory)
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "reject_answers.json", waveSixAnswersText("no"))

	waveFiveRunExpecting(t, workingDirectory, environment, 7, "accept", "--run", runID, "--answers", answersPath)

	checks := savedFrameworkChecks(t, workingDirectory)
	for _, want := range []struct{ stage, moment string }{{"acceptance", "end"}, {"simulate", "end"}} {
		found := false
		for _, check := range checks {
			if check.Stage == want.stage && check.Moment == want.moment && check.Result == "ok" {
				found = true
			}
		}
		if !found {
			t.Errorf("no saved %s %s check after the rejection: %+v", want.stage, want.moment, checks)
		}
	}
}
