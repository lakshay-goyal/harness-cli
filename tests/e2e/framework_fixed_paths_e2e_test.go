//go:build e2e

package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// frameworkWriteConfig edits the framework in .forge/config.json like the user does with an editor.
func frameworkWriteConfig(t *testing.T, workingDirectory string, framework string) {
	t.Helper()

	text := `{"schema_version":1,"framework":"` + framework + `","answers":[],"decisions":[]}`
	if err := os.WriteFile(filepath.Join(workingDirectory, ".forge", "config.json"), []byte(text), 0o600); err != nil {
		t.Fatalf("could not edit config.json: %v", err)
	}
}

// frameworkSignedProject runs init, intake and intent sign with the real binary.
func frameworkSignedProject(t *testing.T) (string, []string) {
	t.Helper()

	workingDirectory, environment := waveFourIntakeDraft(t)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "intent", "sign")
	return workingDirectory, environment
}

// frameworkDeploymentStatus reads the status in deploy/deployment.json.
func frameworkDeploymentStatus(t *testing.T, workingDirectory string) string {
	t.Helper()

	var deployment struct {
		Status string `json:"status"`
	}
	if err := json.Unmarshal(readForgeFile(t, workingDirectory, filepath.Join("deploy", "deployment.json")), &deployment); err != nil {
		t.Fatalf("deployment.json is not JSON: %v", err)
	}
	return deployment.Status
}

// M1: the target is deleted from a signed contract and all names say python. The hash gives it away: the build stops.
func TestAContractWithoutItsTargetStopsTheBuildWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSixDesignedProject(t, workingDirectory)
	waveSixWriteFixtures(t, workingDirectory)
	intentRepository := intakerepositories.NewIntentRepository(storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge")))
	intent, err := intentRepository.FindIntent()
	if err != nil {
		t.Fatalf("could not read the contract: %v", err)
	}
	intent.Target = nil
	intent.Assumptions = append(intent.Assumptions, intakemodels.Assumption{Slot: intakemodels.FrameworkSlot, Value: "python"})
	if err := intentRepository.SaveIntent(intent); err != nil {
		t.Fatalf("could not edit the contract: %v", err)
	}
	frameworkWriteConfig(t, workingDirectory, "python")

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "build")

	if exitCode != 2 || !strings.Contains(errorOutput, "the intent contract has 1 problem") {
		t.Errorf("exit = %d, stderr = %q; want the changed contract refused", exitCode, errorOutput)
	}
	waveFiveRequireNoFile(t, filepath.Join(workingDirectory, "exports", "python", "main.py"))
}

// M2: a project from before the target existed is signed again for n8n after a yes. Its saved research names no
// framework and belongs to the old contract: resume starts research again, also on the second try.
func TestResumeStartsResearchAgainAfterAYesWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	waveFiveSeedSignedXPostingProject(t, workingDirectory)
	environment := waveFiveWriteScript(t, workingDirectory, waveSixBuildScript(t))
	facets := []string{}
	for _, facetName := range researchmodels.ResearchFacetNames() {
		facets = append(facets, `{"facet":"`+facetName+`","status":"`+researchmodels.FacetStatusAppended+`","attempts":1}`)
	}
	oldProgress := `{"schema_version":1,"intent_hash":"` + strings.Repeat("a", 64) + `","created_at":"2026-01-05T00:00:00Z","updated_at":"2026-01-05T00:00:00Z","facets":[` + strings.Join(facets, ",") + `]}`
	waveSixWriteForgeSubfolderFile(t, workingDirectory, filepath.Join("research", "facets.json"), oldProgress)
	frameworkWriteConfig(t, workingDirectory, "n8n")

	for _, attempt := range []string{"first", "second"} {
		_, errorOutput, _ := runForgeWithInputAndEnvironment(t, workingDirectory, "yes\n", environment, "resume")

		// The script has no researcher, so every facet that starts fails. That proves that research started again.
		if strings.Contains(errorOutput, "another intent") || !strings.Contains(errorOutput, "research facets failed") {
			t.Errorf("%s resume: stderr = %q; want the facets to run again", attempt, errorOutput)
		}
	}
	if intentText := string(readForgeFile(t, workingDirectory, "intent.yaml")); !strings.Contains(intentText, "framework: n8n") {
		t.Errorf("intent.yaml = %s, want it signed for n8n", intentText)
	}
}

// m3: with an empty standard input there is no person: research and resume stop with exit 6 and change nothing.
func TestResearchAndResumeWithoutAPersonExitSixWithTheRealBinary(t *testing.T) {
	workingDirectory, environment := frameworkSignedProject(t)
	frameworkWriteConfig(t, workingDirectory, "crewai")
	intentBefore := readForgeFile(t, workingDirectory, "intent.yaml")

	for _, stage := range []string{"research", "resume"} {
		_, errorOutput, exitCode := runForgeWithInputAndEnvironment(t, workingDirectory, "", environment, stage)

		if exitCode != 6 || !strings.Contains(errorOutput, "crewai") {
			t.Errorf("%s: exit = %d, stderr = %q; want 6 and the framework named", stage, exitCode, errorOutput)
		}
	}
	if !bytes.Equal(intentBefore, readForgeFile(t, workingDirectory, "intent.yaml")) {
		t.Error("the stopped stages changed intent.yaml")
	}
}

// m2: an answers file cannot say yes for the person.
func TestAnAnswersFileCannotSignForAnotherFrameworkWithTheRealBinary(t *testing.T) {
	workingDirectory, environment := frameworkSignedProject(t)
	frameworkWriteConfig(t, workingDirectory, "crewai")
	answersPath := waveFourWriteAnswers(t, workingDirectory, `{"schema_version":1,"answers":{"framework_change":"yes"}}`)
	intentBefore := readForgeFile(t, workingDirectory, "intent.yaml")

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "research", "--answers", answersPath)

	if exitCode != 6 || !bytes.Equal(intentBefore, readForgeFile(t, workingDirectory, "intent.yaml")) {
		t.Errorf("exit = %d, stderr = %q; want 6 and the contract unchanged", exitCode, errorOutput)
	}
}

// m7: a target edited in spec.yaml only stops the build and names the file.
func TestAnEditedSpecTargetStopsTheBuildWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSixDesignedProject(t, workingDirectory)
	waveSixWriteFixtures(t, workingDirectory)
	specRepository := designrepositories.NewSpecRepository(storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge")))
	spec, err := specRepository.FindSpec(designmodels.DefaultSpecPath)
	if err != nil {
		t.Fatalf("could not read the spec: %v", err)
	}
	spec.Target = &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer}
	if err := specRepository.SaveSpec(designmodels.DefaultSpecPath, spec); err != nil {
		t.Fatalf("could not edit the spec: %v", err)
	}

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "build")

	if exitCode != 6 || !strings.Contains(errorOutput, ".forge/spec.yaml") {
		t.Errorf("exit = %d, stderr = %q; want 6 and the file named", exitCode, errorOutput)
	}
}

// m1: the scripting commands that pick a variant and analyse or decide the gaps stop too, and change nothing.
func TestGapsAndDesignPickStopAfterAConfigChangeWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveSixDesignedProject(t, workingDirectory)
	frameworkWriteConfig(t, workingDirectory, "crewai")
	specBefore := readForgeFile(t, workingDirectory, "spec.yaml")

	for _, arguments := range [][]string{{"design", "pick", "a"}, {"gaps", "--refresh"}, {"gaps", "decide"}} {
		_, errorOutput, exitCode := runForgeWithInputAndEnvironment(t, workingDirectory, "", environment, arguments...)

		if exitCode != 6 || !strings.Contains(errorOutput, "crewai") {
			t.Errorf("forge %s: exit = %d, stderr = %q; want 6 and the framework named", strings.Join(arguments, " "), exitCode, errorOutput)
		}
	}
	if !bytes.Equal(specBefore, readForgeFile(t, workingDirectory, "spec.yaml")) {
		t.Error("a stopped command changed spec.yaml")
	}
}

// m8: config.json is gone after signing. The stage goes on and the framework is written back.
func TestAMissingConfigIsWrittenBackWithTheRealBinary(t *testing.T) {
	workingDirectory, environment := frameworkSignedProject(t)
	var before, after sharedmodels.ProjectConfig
	if err := json.Unmarshal(readForgeFile(t, workingDirectory, "config.json"), &before); err != nil {
		t.Fatalf("config.json: %v", err)
	}
	if err := os.Remove(filepath.Join(workingDirectory, ".forge", "config.json")); err != nil {
		t.Fatal(err)
	}

	_, errorOutput, exitCode := runForgeWithInputAndEnvironment(t, workingDirectory, "", environment, "research")

	if exitCode == 6 {
		t.Errorf("exit = 6, stderr = %q; want the stage to go on", errorOutput)
	}
	if err := json.Unmarshal(readForgeFile(t, workingDirectory, "config.json"), &after); err != nil || after.Framework == "" || after.Framework != before.Framework {
		t.Errorf("config.json framework = %q (%v), want %q written back", after.Framework, err, before.Framework)
	}
}

// M3 and m4: config.json is edited while the workflow is deployed. An update is refused and the workflow stays live;
// a scheduled run is refused and the user can see why; an update in its canary can still be aborted.
func TestADeployedWorkflowStaysLiveAfterAConfigChangeWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := append(waveSevenAcceptedProject(t, workingDirectory), "FORGE_DEPLOYER=fake")
	waveEightScriptUnchangedRecheck(t, workingDirectory)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "deploy")
	waveEightMarkDeploymentLive(t, workingDirectory)
	configBefore := readForgeFile(t, workingDirectory, "config.json")

	// 1. An update is refused before it touches live.
	frameworkWriteConfig(t, workingDirectory, "crewai")
	_, updateErrors, updateExit := runForgeWithEnvironment(t, workingDirectory, environment, "update", "also post to LinkedIn")
	if updateExit != 6 || frameworkDeploymentStatus(t, workingDirectory) != "live" {
		t.Errorf("update: exit = %d, deployment = %s, stderr = %q; want 6 and live", updateExit, frameworkDeploymentStatus(t, workingDirectory), updateErrors)
	}

	// 2. With the config set back the update reaches its canary; then the config changes again and the abort works.
	if err := os.WriteFile(filepath.Join(workingDirectory, ".forge", "config.json"), configBefore, 0o600); err != nil {
		t.Fatal(err)
	}
	frameworkScriptUpdate(t, workingDirectory)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "update", "also post to LinkedIn")
	frameworkWriteConfig(t, workingDirectory, "crewai")
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "update", "--abort")
	if status := frameworkDeploymentStatus(t, workingDirectory); status != "live" && status != "canary" {
		t.Errorf("deployment after --abort = %s, want it deployed", status)
	}

	// 3. A scheduled run that is due is refused, and status, runs and monitor say why. The test project's contract is
	// from before the target existed, and D62 lets such a run go on (see the test below); a signed target makes this
	// the contract every project signed by Forge has.
	frameworkGiveContractATarget(t, workingDirectory)
	frameworkMakeARunDue(t, workingDirectory)
	_, runErrors, runExit := runForgeWithEnvironment(t, workingDirectory, environment, "runs", "start", "--scheduled")
	if runExit != 6 {
		t.Fatalf("scheduled run: exit = %d, stderr = %q; want 6", runExit, runErrors)
	}
	for _, arguments := range [][]string{{"status"}, {"runs"}, {"monitor"}} {
		output, errorOutput, _ := runForgeWithEnvironment(t, workingDirectory, environment, arguments...)
		if !strings.Contains(output, "crewai") {
			t.Errorf("forge %s: stdout = %q, stderr = %q; want the reason of the refused run", arguments[0], output, errorOutput)
		}
	}
}

// D43: an old project runs on typescript. While its update is in the canary, the user signs the contract again for
// crewai. The abort must bring the typescript version back, although there is no crewai product; its runs then say why
// they stop.
func TestAbortAfterSigningAgainRestoresTheOldFrameworkWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := append(waveSevenAcceptedProject(t, workingDirectory), "FORGE_DEPLOYER=fake")
	waveEightScriptUnchangedRecheck(t, workingDirectory)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "deploy")
	waveEightMarkDeploymentLive(t, workingDirectory)
	frameworkScriptUpdate(t, workingDirectory)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "update", "also post to LinkedIn")

	frameworkWriteConfig(t, workingDirectory, "crewai")
	_, resumeErrors, _ := runForgeWithInputAndEnvironment(t, workingDirectory, "yes\n", environment, "resume")
	if intentText := string(readForgeFile(t, workingDirectory, "intent.yaml")); !strings.Contains(intentText, "framework: crewai") {
		t.Fatalf("the contract was not signed again for crewai: %s\n%s", resumeErrors, intentText)
	}
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "update", "--abort")

	deploymentText := string(readForgeFile(t, workingDirectory, filepath.Join("deploy", "deployment.json")))
	if strings.Contains(deploymentText, "crewai") || strings.Contains(deploymentText, "undeployed_at") {
		t.Errorf("deployment.json = %s, want the typescript version deployed", deploymentText)
	}
	_, runErrors, runExit := runForgeWithEnvironment(t, workingDirectory, environment, "runs", "start")
	if runExit != 6 || !strings.Contains(runErrors, "the deployed workflow runs on typescript") {
		t.Errorf("run: exit = %d, stderr = %q; want 6 and the deployed framework named", runExit, runErrors)
	}
}

// D43: after a config change an approval of a waiting run is refused and stays pending; a reject still finishes the run.
func TestApproveStopsAndRejectFinishesAfterAConfigChangeWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveTwelveDeployedProject(t, workingDirectory)
	runID := frameworkWaitingRun(t, workingDirectory, environment)
	frameworkGiveContractATarget(t, workingDirectory) // a contract without a target lets the approval go on (D62)
	frameworkWriteConfig(t, workingDirectory, "crewai")
	failingEnvironment := waveTwelveWithFakeNode(environment, waveTwelveNodeScript(t, workingDirectory, waveTwelveOtherFailureCode))

	_, approveErrors, approveExit := runForgeWithEnvironment(t, workingDirectory, failingEnvironment, "approve", runID)
	approvalText := string(readForgeFile(t, workingDirectory, filepath.Join("approvals", runID+".json")))
	if approveExit != 6 || !strings.Contains(approveErrors, "crewai") || !strings.Contains(approvalText, "pending") {
		t.Errorf("approve: exit = %d, stderr = %q, approval = %s; want 6 and still pending", approveExit, approveErrors, approvalText)
	}

	rejectOutput, rejectErrors, rejectExit := runForgeWithEnvironment(t, workingDirectory, failingEnvironment, "reject", runID, "--reason", "not the right post")
	if rejectExit != 0 || !strings.Contains(rejectOutput, "run failed") {
		t.Errorf("reject: exit = %d, stdout = %q, stderr = %q; want the run finished", rejectExit, rejectOutput, rejectErrors)
	}
}

// frameworkWaitingRun starts a live run whose fake node asks for one approval; it returns the run id.
func frameworkWaitingRun(t *testing.T, workingDirectory string, environment []string) string {
	t.Helper()

	approvalFolder := filepath.Join(workingDirectory, ".forge", "approvals")
	// The deadline is relative to now, so the approval never expires because of the date the test runs on.
	requestedAt := time.Now().UTC().Format(time.RFC3339)
	timeoutAt := time.Now().UTC().Add(24 * time.Hour).Format(time.RFC3339)
	entry := `{"node_id":"approve_post","status":"pending","channel":"email","summary":"post","payload":null,"requested_at":"` + requestedAt + `","timeout_at":"` + timeoutAt + `"}`
	scriptText := "#!/bin/sh\nfor lastArgument; do :; done\nmkdir -p '" + approvalFolder + "'\n" +
		`printf '{"schema_version":1,"run_id":"%s","entries":[` + entry + `]}' "$lastArgument" > '` + approvalFolder + `'/"$lastArgument".json` + "\nexit 3\n"
	scriptPath := filepath.Join(workingDirectory, "fake-node-waiting.sh")
	if err := os.WriteFile(scriptPath, []byte(scriptText), 0o755); err != nil {
		t.Fatal(err)
	}
	output, errorOutput, _ := runForgeWithEnvironment(t, workingDirectory, waveTwelveWithFakeNode(environment, scriptPath), "runs", "start")
	match := waveSixWaitingRunPattern.FindStringSubmatch(output)
	if match == nil {
		t.Fatalf("no waiting run: stdout = %s, stderr = %s", output, errorOutput)
	}
	return match[1]
}

// A partial verify and an acceptance in a simulate phase that is already running start no phase; they stop too.
func TestPartialVerifyAndResumedAcceptanceStopAfterAConfigChangeWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment, runID := waveSixSimulatedProject(t, workingDirectory)
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "accept_answers.json", waveSixAnswersText("yes"))
	if status := waveSevenPhaseStatus(t, workingDirectory, environment, "simulate"); status != "running" {
		t.Fatalf("simulate is %s, want running", status)
	}
	frameworkWriteConfig(t, workingDirectory, "crewai")

	for _, arguments := range [][]string{{"verify", "--node", "publish"}, {"verify", "--layer", "L1"}, {"accept", "--run", runID, "--answers", answersPath}} {
		_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, arguments...)

		if exitCode != 6 || !strings.Contains(errorOutput, "crewai") {
			t.Errorf("forge %s: exit = %d, stderr = %q; want 6 and the framework named", strings.Join(arguments, " "), exitCode, errorOutput)
		}
	}
	waveFiveRequireNoFile(t, filepath.Join(workingDirectory, ".forge", "acceptance", "labels.jsonl"))
}

// frameworkScriptUpdate scripts the architect and the builder of one update.
func frameworkScriptUpdate(t *testing.T, workingDirectory string) {
	t.Helper()

	newSpec := waveSixBuildableSpec(t)
	for nodeIndex := range newSpec.Nodes {
		if newSpec.Nodes[nodeIndex].ID == "draft" {
			newSpec.Nodes[nodeIndex].Retry.Max = 2
		}
		if newSpec.Nodes[nodeIndex].ID == "guard" {
			newSpec.Nodes[nodeIndex].Rules = append(newSpec.Nodes[nodeIndex].Rules, "no_empty_post")
		}
	}
	proposal := map[string]any{"schema_version": 1, "summary": "Also post to LinkedIn.", "spec": newSpec}
	entries := []map[string]any{waveFiveCoreEntry("architect", "You are updating a deployed Forge workflow", "proposal ready", "sess-update", proposal)}
	for _, node := range waveSixBodyNodes {
		entries = append(entries, waveEightBuilderEntry(node.id, node.kind, node.bodyTS, "sess-update-"+node.id, 0))
	}
	waveEightAppendCoreEntries(t, workingDirectory, entries...)
}

// frameworkMakeARunDue gives the deployment a schedule that fires every minute, so that a run is always due.
func frameworkMakeARunDue(t *testing.T, workingDirectory string) {
	t.Helper()

	var deployment map[string]any
	if err := json.Unmarshal(readForgeFile(t, workingDirectory, filepath.Join("deploy", "deployment.json")), &deployment); err != nil {
		t.Fatalf("deployment.json is not JSON: %v", err)
	}
	deployment["schedule"] = "* * * * *"
	content, err := json.Marshal(deployment)
	if err != nil {
		t.Fatal(err)
	}
	waveSixWriteForgeSubfolderFile(t, workingDirectory, filepath.Join("deploy", "deployment.json"), string(content))
}

// frameworkGiveContractATarget makes the signed contract name typescript as its target, and signs it again with the
// same hash rule, like a project signed by this Forge. The deployed spec and deployment record stay as they were.
func frameworkGiveContractATarget(t *testing.T, workingDirectory string) {
	t.Helper()

	intentRepository := intakerepositories.NewIntentRepository(storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge")))
	intent, err := intentRepository.FindIntent()
	if err != nil {
		t.Fatalf("could not load the contract: %v", err)
	}
	intent.Target = &sharedmodels.ProductTarget{Framework: "typescript", Hosting: sharedmodels.HostingThisComputer}
	signature := intent.Signature
	intent.Signature = nil
	signature.ContentHash, err = intake.NewIntentService(intentRepository, testutil.DiscardLogger()).IntentHash(intent)
	if err != nil {
		t.Fatalf("could not hash the contract: %v", err)
	}
	intent.Signature = signature
	if err := intentRepository.SaveIntent(intent); err != nil {
		t.Fatalf("could not save the contract: %v", err)
	}
}

// F02, D62: a deployed project whose contract has no target (made before the target existed) goes on running after a
// later login of an old Forge changed the framework in config.json. The run does not write config.json.
func TestAnOldContractWithoutATargetKeepsRunningAfterAConfigChangeWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveTwelveDeployedProject(t, workingDirectory)
	environment = waveTwelveWithFakeNode(environment, waveTwelveNodeScript(t, workingDirectory, waveTwelveOtherFailureCode))
	frameworkWriteConfig(t, workingDirectory, "python")
	configBefore := readForgeFile(t, workingDirectory, "config.json")

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "runs", "start")

	if exitCode == 6 {
		t.Errorf("runs start: exit = 6, stderr = %q; want the run to go on", errorOutput)
	}
	if !bytes.Equal(configBefore, readForgeFile(t, workingDirectory, "config.json")) {
		t.Error("the run changed config.json")
	}
}

// F1 (a), D89: the contract is a draft for typescript, config.json now says crewai, and resume runs with an answers
// file that says yes to the sign question. An answers file is not a person, so nothing is signed: exit 6.
func TestResumeWithAnAnswersFileDoesNotSignAnotherFrameworkWithTheRealBinary(t *testing.T) {
	workingDirectory, environment := waveFourIntakeDraft(t)
	frameworkWriteConfig(t, workingDirectory, "crewai")
	answersPath := waveFourWriteAnswers(t, workingDirectory, `{"schema_version":1,"answers":{"pipeline.sign_intent":"yes"}}`)
	intentBefore := readForgeFile(t, workingDirectory, "intent.yaml")

	_, errorOutput, exitCode := runForgeWithEnvironment(t, workingDirectory, environment, "resume", "--answers", answersPath)

	if exitCode != 6 || !strings.Contains(errorOutput, "typescript") || !strings.Contains(errorOutput, "crewai") {
		t.Errorf("exit = %d, stderr = %q; want 6 naming typescript and crewai", exitCode, errorOutput)
	}
	if !bytes.Equal(intentBefore, readForgeFile(t, workingDirectory, "intent.yaml")) {
		t.Error("the refused signing changed intent.yaml")
	}
}
