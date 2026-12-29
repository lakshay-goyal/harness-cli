package intake_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	intake "harness_cli/internal/services/intake"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// reopenTestNewInput is the corrected source of the evidence session: the goal said Hacker News, the saved input did not.
const reopenTestNewInput = "Hacker News front page (top 5 stories)"

// reopenTestLaterPhases are the phases that ran after signing and must run again after a reopen.
var reopenTestLaterPhases = []sharedmodels.ProjectPhase{sharedmodels.PhaseResearch, sharedmodels.PhaseDesign, sharedmodels.PhaseBuild}

// signedProjectWithLaterPhases runs the intake, signs it and passes research, design and build. It returns the harness
// with a fresh prompter, the signed content hash and the bytes of the signed intent.yaml.
func signedProjectWithLaterPhases(t *testing.T, options intakeTestOptions, secondAnswers map[string][]string) (*intakeTestHarness, string, []byte) {
	t.Helper()
	harness := newTestIntakeService(t, options)
	_, runError := harness.runIntake(intakeTestRequest())
	requireNoError(t, runError, "first RunIntake")
	signed, signError := harness.signIntent()
	requireNoError(t, signError, "SignIntent")
	for _, phaseGate := range sharedmodels.PipelinePhases() {
		if !isOneOfPhases(phaseGate.Phase, reopenTestLaterPhases) {
			continue
		}
		requireNoError(t, harness.phaseService.StartPhase(phaseGate.Phase), "starting "+string(phaseGate.Phase))
		gate := sharedmodels.GateRecord{Gate: phaseGate.Gate, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser}
		requireNoError(t, harness.phaseService.RecordGate(gate), "approving "+string(phaseGate.Gate))
		requireNoError(t, harness.phaseService.CompletePhase(phaseGate.Phase), "completing "+string(phaseGate.Phase))
	}
	harness.prompter = newIntakeScriptedPrompter(secondAnswers)
	harness.policy.prompter = harness.prompter
	signedBytes := harness.fileBytes(t, intakeTestIntentFileName)
	return harness, signed.Signature.ContentHash, signedBytes
}

// isOneOfPhases reports whether the phase is in the list.
func isOneOfPhases(phase sharedmodels.ProjectPhase, phases []sharedmodels.ProjectPhase) bool {
	for _, listed := range phases {
		if listed == phase {
			return true
		}
	}
	return false
}

// requireReopenedProject checks what every reopen leaves behind: the draft is no longer signed, the signed bytes are
// kept under intent/previous/<hash>.yaml, research, design and build are stale and the audit log says why.
func requireReopenedProject(t *testing.T, harness *intakeTestHarness, signedHash string, signedBytes []byte, changedSlot string) {
	t.Helper()
	if saved := harness.savedIntent(t); saved.Signature != nil {
		t.Errorf("saved signature = %+v, want none: the reopened contract must be signed again", saved.Signature)
	}
	if kept := harness.fileBytes(t, intakemodels.PreviousSignedIntentFolder+"/"+signedHash+".yaml"); !bytes.Equal(kept, signedBytes) {
		t.Errorf("kept copy differs from the signed intent.yaml:\n%s\nwant:\n%s", kept, signedBytes)
	}
	state := loadStoredState(t, harness.memoryStore)
	for _, phase := range reopenTestLaterPhases {
		if status := state.Phases[phase].Status; status != sharedmodels.PhaseStatusStale {
			t.Errorf("%s is %q, want stale", phase, status)
		}
	}
	if status := state.Phases[sharedmodels.PhaseIntake].Status; status == sharedmodels.PhaseStatusPassed {
		t.Errorf("intake is %q, want it open until the contract is signed again", status)
	}
	entries, err := harness.phaseService.ListAudit()
	requireNoError(t, err, "reading the audit log")
	if !hasAuditEntry(entries, "intent_reopened", signedHash, changedSlot) || !hasAuditEntry(entries, sharedmodels.AuditKindPhasesMarkedStale, "research", "") {
		t.Errorf("audit = %+v, want intent_reopened naming %s and %s, and phases_marked_stale", entries, signedHash, changedSlot)
	}
	for _, entry := range entries {
		if entry.Kind == "intent_reopened" && entry.By != sharedmodels.GateDeciderUser {
			t.Errorf("intent_reopened by %q, want %q: the person asked for the change", entry.By, sharedmodels.GateDeciderUser)
		}
	}
}

// hasAuditEntry reports whether an entry of the kind has a detail holding both texts.
func hasAuditEntry(entries []sharedmodels.AuditEntry, kind string, firstText string, secondText string) bool {
	for _, entry := range entries {
		if entry.Kind == kind && strings.Contains(entry.Detail, firstText) && strings.Contains(entry.Detail, secondText) {
			return true
		}
	}
	return false
}

func TestRunIntakeWithAChangedAnswerReopensTheSignedContract(t *testing.T) {
	harness, signedHash, signedBytes := signedProjectWithLaterPhases(t, intakeTestOptions{}, map[string][]string{})
	request := requests.IntakeRequest{Goal: intakeTestGoal, ChangeAnswers: []requests.IntakeAnswerChange{{Slot: "inputs", Answer: reopenTestNewInput}}}

	intent, err := harness.runIntake(request)

	requireNoError(t, err, "RunIntake with a changed answer on a signed contract")
	if intent.Signature != nil {
		t.Errorf("returned signature = %+v, want none", intent.Signature)
	}
	if input, found := intake.FindAssumption(harness.savedIntent(t), "inputs"); !found || input.Value != reopenTestNewInput || input.Assumed {
		t.Errorf("inputs = %+v (found %v), want the changed answer %q", input, found, reopenTestNewInput)
	}
	requireReopenedProject(t, harness, signedHash, signedBytes, "inputs")
	signedAgain, signError := harness.signIntent()
	requireNoError(t, signError, "signing the reopened contract")
	if signedAgain.Signature == nil || signedAgain.Signature.ContentHash == signedHash {
		t.Errorf("signature after signing again = %+v, want a new content hash", signedAgain.Signature)
	}
}

func TestRunIntakeWithAForgottenAnswerReopensTheSignedContractAndAsksAgain(t *testing.T) {
	harness, signedHash, signedBytes := signedProjectWithLaterPhases(t, intakeTestOptions{}, map[string][]string{"accounts": {"my work X account"}})
	request := requests.IntakeRequest{Goal: intakeTestGoal, ForgetAnswers: []string{"accounts"}}

	_, err := harness.runIntake(request)

	requireNoError(t, err, "RunIntake with a forgotten answer on a signed contract")
	if harness.prompter.askCount("accounts") != 1 {
		t.Errorf("asked %v, want the forgotten question asked again once", harness.prompter.askedSlots())
	}
	if account, found := intake.FindAssumption(harness.savedIntent(t), "accounts"); !found || account.Value != "my work X account" {
		t.Errorf("accounts = %+v (found %v), want the new answer", account, found)
	}
	requireReopenedProject(t, harness, signedHash, signedBytes, "accounts")
}

func TestRunIntakeReopenedDraftThatCannotBeSignedSaysItWasReopened(t *testing.T) {
	harness, signedHash, _ := signedProjectWithLaterPhases(t, intakeTestOptions{}, map[string][]string{})
	harness.core.script(intakeTestTaskDraft, intakeReply(`{"unknown":"no check"}`))
	request := requests.IntakeRequest{Goal: intakeTestGoal, ChangeAnswers: []requests.IntakeAnswerChange{{Slot: "inputs", Answer: reopenTestNewInput}}}

	_, err := harness.runIntake(request)

	var incomplete *intakeerrors.ErrIntakeDraftIncomplete
	if !errors.As(err, &incomplete) {
		t.Fatalf("err = %v, want ErrIntakeDraftIncomplete", err)
	}
	if !strings.HasSuffix(incomplete.SignedCopy, intakemodels.PreviousSignedIntentFolder+"/"+signedHash+".yaml") {
		t.Errorf("signed copy = %q, want the kept copy's location", incomplete.SignedCopy)
	}
	if !strings.Contains(err.Error(), "reopened") || !strings.Contains(err.Error(), "sign_intent") {
		t.Errorf("message = %q, want it to say the contract was reopened and must be signed with sign_intent", err.Error())
	}
}

func TestRunIntakeRefusesToReopenASignedContractOfADeployedWorkflow(t *testing.T) {
	testCases := []struct {
		name             string
		deployPhase      sharedmodels.PhaseStatus // "" leaves the deploy phase pending
		deploymentStatus string                   // "" writes no deployment.json
	}{
		{name: "deploy phase running (canary)", deployPhase: sharedmodels.PhaseStatusRunning},
		{name: "deploy phase passed", deployPhase: sharedmodels.PhaseStatusPassed},
		{name: "live deployment file", deploymentStatus: deploymodels.DeploymentStatusLive},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness, signedHash, signedBytes := signedProjectWithLaterPhases(t, intakeTestOptions{}, map[string][]string{})
			if testCase.deployPhase != "" {
				setDeployPhaseStatus(t, harness, testCase.deployPhase)
			}
			if testCase.deploymentStatus != "" {
				saveDeploymentWithStatus(t, harness, testCase.deploymentStatus)
			}
			policyCalls := len(harness.policy.classifiedGoals)
			request := requests.IntakeRequest{Goal: intakeTestGoal, ChangeAnswers: []requests.IntakeAnswerChange{{Slot: "inputs", Answer: reopenTestNewInput}}}

			_, err := harness.runIntake(request)

			var blocked *intakeerrors.ErrIntentReopenBlockedByDeploy
			if !errors.As(err, &blocked) {
				t.Fatalf("err = %v, want ErrIntentReopenBlockedByDeploy", err)
			}
			requireExitCode(t, err, sharederrors.ExitCodeConflict)
			if strings.Contains(err.Error(), "forge ") || strings.Contains(err.Error(), "delete") {
				t.Errorf("message = %q, want no command the person cannot run and no file to delete", err.Error())
			}
			if !bytes.Equal(harness.fileBytes(t, intakeTestIntentFileName), signedBytes) {
				t.Error("intent.yaml changed, want the signed contract untouched")
			}
			if exists, _ := harness.memoryStore.FileExists(intakemodels.PreviousSignedIntentFolder + "/" + signedHash + ".yaml"); exists {
				t.Error("a previous copy was written, want nothing written")
			}
			if status := loadStoredState(t, harness.memoryStore).Phases[sharedmodels.PhaseResearch].Status; status != sharedmodels.PhaseStatusPassed {
				t.Errorf("research is %q, want passed (nothing changed)", status)
			}
			if len(harness.policy.classifiedGoals) != policyCalls || len(harness.prompter.asked) != 0 {
				t.Errorf("want no policy call and no question after the refusal")
			}
		})
	}
}

func TestRunIntakeReopensASignedContractAfterTheWorkflowWasUndeployed(t *testing.T) {
	harness, signedHash, signedBytes := signedProjectWithLaterPhases(t, intakeTestOptions{}, map[string][]string{})
	saveDeploymentWithStatus(t, harness, deploymodels.DeploymentStatusUndeployed)
	request := requests.IntakeRequest{Goal: intakeTestGoal, ChangeAnswers: []requests.IntakeAnswerChange{{Slot: "inputs", Answer: reopenTestNewInput}}}

	_, err := harness.runIntake(request)

	requireNoError(t, err, "RunIntake after an undeploy")
	requireReopenedProject(t, harness, signedHash, signedBytes, "inputs")
}

// previousCopyFailingStore is a memory store that cannot write under intent/previous/.
type previousCopyFailingStore struct {
	*storage.MemoryFileStore
}

func (store previousCopyFailingStore) WriteFile(relativePath string, data []byte) error {
	if strings.HasPrefix(relativePath, intakemodels.PreviousSignedIntentFolder+"/") {
		return testutil.ErrDiskFull
	}
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

func TestRunIntakeKeepsTheContractSignedWhenItsCopyCannotBeSaved(t *testing.T) {
	options := intakeTestOptions{wrapStore: func(memoryStore *storage.MemoryFileStore) types.FileStore {
		return previousCopyFailingStore{MemoryFileStore: memoryStore}
	}}
	harness, _, signedBytes := signedProjectWithLaterPhases(t, options, map[string][]string{})
	request := requests.IntakeRequest{Goal: intakeTestGoal, ChangeAnswers: []requests.IntakeAnswerChange{{Slot: "inputs", Answer: reopenTestNewInput}}}

	_, err := harness.runIntake(request)

	var savingError *intakeerrors.ErrSavingIntent
	if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) {
		t.Fatalf("err = %v, want ErrSavingIntent wrapping the disk error", err)
	}
	if !bytes.Equal(harness.fileBytes(t, intakeTestIntentFileName), signedBytes) {
		t.Error("intent.yaml changed, want the signed contract kept when its copy failed")
	}
	// The intake phase opens before the first write, because only that takes the project lock (SE-3). So intake is open
	// and research is stale now, and signing the unchanged contract closes intake again.
	state := loadStoredState(t, harness.memoryStore)
	if intakeStatus, researchStatus := state.Phases[sharedmodels.PhaseIntake].Status, state.Phases[sharedmodels.PhaseResearch].Status; intakeStatus != sharedmodels.PhaseStatusRunning || researchStatus != sharedmodels.PhaseStatusStale {
		t.Errorf("intake is %q and research is %q, want running and stale", intakeStatus, researchStatus)
	}
	_, signError := harness.signIntent()
	requireNoError(t, signError, "signing the unchanged contract")
	if status := harness.intakeStatus(t); status != sharedmodels.PhaseStatusPassed {
		t.Errorf("intake is %q after signing, want passed", status)
	}
	if !bytes.Equal(harness.fileBytes(t, intakeTestIntentFileName), signedBytes) {
		t.Error("signing the unchanged contract rewrote intent.yaml")
	}
}

// setDeployPhaseStatus writes the deploy phase status into state.json, the way forge deploy leaves it.
func setDeployPhaseStatus(t *testing.T, harness *intakeTestHarness, status sharedmodels.PhaseStatus) {
	t.Helper()
	state := loadStoredState(t, harness.memoryStore)
	state.Phases[sharedmodels.PhaseDeploy] = sharedmodels.PhaseRecord{Status: status}
	requireNoError(t, sharedrepositories.NewProjectRepository(harness.memoryStore).SaveProjectState(state), "saving the deploy phase")
}

// saveDeploymentWithStatus writes deployment.json with the status.
func saveDeploymentWithStatus(t *testing.T, harness *intakeTestHarness, status string) {
	t.Helper()
	deployment := &deploymodels.Deployment{SchemaVersion: 1, Target: "local-cron", Scheduler: "fake", EntryID: "forge-0123456789ab", Status: status}
	requireNoError(t, deployrepositories.NewDeploymentRepository(harness.memoryStore).SaveDeployment(deployment), "saving deployment.json")
}

// requireSignedContractUntouched checks that a refused request changed nothing: the signed bytes, the passed phases,
// no kept copy and no intent_reopened audit entry.
func requireSignedContractUntouched(t *testing.T, harness *intakeTestHarness, signedHash string, signedBytes []byte) {
	t.Helper()
	if !bytes.Equal(harness.fileBytes(t, intakeTestIntentFileName), signedBytes) {
		t.Error("intent.yaml changed, want the signed contract untouched")
	}
	if exists, _ := harness.memoryStore.FileExists(intakemodels.PreviousSignedIntentFolder + "/" + signedHash + ".yaml"); exists {
		t.Error("a previous copy was written, want nothing written")
	}
	state := loadStoredState(t, harness.memoryStore)
	if status := state.Phases[sharedmodels.PhaseIntake].Status; status != sharedmodels.PhaseStatusPassed {
		t.Errorf("intake is %q, want passed (nothing changed)", status)
	}
	for _, phase := range reopenTestLaterPhases {
		if status := state.Phases[phase].Status; status != sharedmodels.PhaseStatusPassed {
			t.Errorf("%s is %q, want passed (nothing changed)", phase, status)
		}
	}
	entries, err := harness.phaseService.ListAudit()
	requireNoError(t, err, "reading the audit log")
	if hasAuditEntry(entries, "intent_reopened", "", "") {
		t.Errorf("audit = %+v, want no intent_reopened entry", entries)
	}
}

func TestRunIntakeLeavesTheSignedContractUntouchedWhenTheChangeIsRefused(t *testing.T) {
	testCases := []struct {
		name              string
		request           requests.IntakeRequest
		refusedByPolicy   bool
		pinConflict       bool
		expectedErrorCode string
	}{
		{
			name:              "forge.lock pins another version of the recipe",
			request:           requests.IntakeRequest{Goal: intakeTestGoal, ChangeAnswers: []requests.IntakeAnswerChange{{Slot: "inputs", Answer: reopenTestNewInput}}},
			pinConflict:       true,
			expectedErrorCode: "recipe_lock_conflict",
		},
		{
			name:              "unreadable schedule",
			request:           requests.IntakeRequest{Goal: intakeTestGoal, ChangeAnswers: []requests.IntakeAnswerChange{{Slot: "schedule", Answer: "whenever it feels right"}}},
			expectedErrorCode: "invalid_input",
		},
		{
			name:              "unknown slot",
			request:           requests.IntakeRequest{Goal: intakeTestGoal, ChangeAnswers: []requests.IntakeAnswerChange{{Slot: "colour", Answer: "blue"}}},
			expectedErrorCode: "invalid_input",
		},
		{
			name:              "use policy refuses the goal",
			request:           requests.IntakeRequest{Goal: intakeTestGoal, ChangeAnswers: []requests.IntakeAnswerChange{{Slot: "inputs", Answer: reopenTestNewInput}}},
			refusedByPolicy:   true,
			expectedErrorCode: "request_refused",
		},
		{
			name:              "changed value equals the signed one",
			request:           requests.IntakeRequest{Goal: intakeTestGoal, ChangeAnswers: []requests.IntakeAnswerChange{{Slot: "accounts", Answer: "  My X Account "}}},
			expectedErrorCode: "intent_already_signed",
		},
		{
			name:              "forgotten slot has no saved answer",
			request:           requests.IntakeRequest{Goal: intakeTestGoal, ForgetAnswers: []string{"canary_runs"}},
			expectedErrorCode: "intent_already_signed",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness, signedHash, signedBytes := signedProjectWithLaterPhases(t, intakeTestOptions{}, map[string][]string{})
			if testCase.refusedByPolicy {
				harness.policy.verdict, harness.policy.classifyError = intakeSpamRefusal()
			}
			if testCase.pinConflict {
				harness.recipes.recipe = intakeTestRecipe()
				harness.recipes.pinError = intakeerrors.NewErrRecipeLockConflict(intakeTestRecipeID, "v1.0.0", strings.Repeat("a", 64), intakeTestRecipeVersion)
			}

			_, err := harness.runIntake(testCase.request)

			if errorCodeOf(err) != testCase.expectedErrorCode {
				t.Fatalf("err = %v (code %q), want %s", err, errorCodeOf(err), testCase.expectedErrorCode)
			}
			requireSignedContractUntouched(t, harness, signedHash, signedBytes)
		})
	}
}
