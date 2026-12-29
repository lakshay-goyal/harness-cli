package intake_test

import (
	"context"
	"errors"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// TestIntakeInASecondWindowChangesNothing covers SE-3 (feature 013): while another Forge window works on a phase, every
// intake action that changes the contract is refused before it writes anything.
func TestIntakeInASecondWindowChangesNothing(t *testing.T) {
	changeRequest := requests.IntakeRequest{Goal: intakeTestGoal, ChangeAnswers: []requests.IntakeAnswerChange{{Slot: "inputs", Answer: reopenTestNewInput}}}
	forgetRequest := requests.IntakeRequest{Goal: intakeTestGoal, ForgetAnswers: []string{"accounts"}}
	testCases := []struct {
		name            string
		work            func(harness *intakeTestHarness) error
		signed          bool   // the contract was signed and research, design and build passed
		editedFramework string // the framework the user wrote into config.json by hand, or ""
	}{
		{name: "change an answer of the signed contract", signed: true, work: func(harness *intakeTestHarness) error {
			_, err := harness.runIntake(changeRequest)
			return err
		}},
		{name: "forget an answer of the signed contract", signed: true, work: func(harness *intakeTestHarness) error {
			_, err := harness.runIntake(forgetRequest)
			return err
		}},
		{name: "sign again for another framework", signed: true, editedFramework: "n8n", work: func(harness *intakeTestHarness) error {
			return newFrameworkChangeService(harness).CheckFrameworkBeforeStage(context.Background(), &frameworkChangePrompter{answer: sharedmodels.ConfirmAnswerYes})
		}},
		{name: "start the interview", work: func(harness *intakeTestHarness) error {
			_, err := harness.runIntake(intakeTestRequest())
			return err
		}},
		{name: "sign the draft", work: func(harness *intakeTestHarness) error {
			_, err := harness.signIntent()
			return err
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := projectForASecondWindow(t, testCase.signed)
			if testCase.editedFramework != "" {
				editFrameworkInConfig(t, harness, testCase.editedFramework)
			}
			giveBack, err := harness.memoryStore.TryLockFile("phase.lock")
			requireNoError(t, err, "taking the project as the first window")
			filesBefore, pinsBefore := storedFiles(t, harness.memoryStore), len(harness.recipes.pins)

			workError := testCase.work(harness)

			var inUse *sharederrors.ErrProjectInUse
			if !errors.As(workError, &inUse) {
				t.Errorf("err = %v, want ErrProjectInUse", workError)
			}
			requireSameFiles(t, filesBefore, storedFiles(t, harness.memoryStore))
			if len(harness.recipes.pins) != pinsBefore {
				t.Errorf("pins = %v, want no recipe pinned in forge.lock", harness.recipes.pins)
			}
			requireNoError(t, giveBack(), "ending the work of the first window")
			requireNoError(t, testCase.work(harness), "the same work when the first window is done")
		})
	}
}

// projectForASecondWindow returns a project whose phases need the project lock: with a signed contract and passed later
// phases, or with a draft that waits to be signed. Before the first signing config.json names no framework, so signing
// writes that file too.
func projectForASecondWindow(t *testing.T, signed bool) *intakeTestHarness {
	t.Helper()
	options := intakeTestOptions{withConfig: true, withRubrics: true}
	var harness *intakeTestHarness
	if signed {
		harness, _, _ = signedProjectWithLaterPhases(t, options, intakeCompleteAnswers())
	} else {
		harness = newTestIntakeService(t, options)
		requireNoError(t, harness.phaseService.StartPhase(sharedmodels.PhaseIntake), "starting intake")
		harness.saveIntent(t, intakeSignableIntent())
	}
	harness.recipes.recipe = intakeTestRecipe()
	harness.phaseService.PhaseService = shared.NewLockedPhaseService(harness.phaseService.PhaseService, harness.memoryStore, testutil.DiscardLogger())
	return harness
}

// storedFiles returns the content of every file of the project by its path.
func storedFiles(t *testing.T, store *storage.MemoryFileStore) map[string]string {
	t.Helper()
	contents := map[string]string{}
	folders := []string{"."}
	for len(folders) > 0 {
		folder := folders[0]
		subfolders, err := store.ListDirectories(folder)
		requireNoError(t, err, "listing the folders of "+folder)
		folders = append(folders[1:], subfolders...)
		files, err := store.ListFiles(folder)
		requireNoError(t, err, "listing the files of "+folder)
		for _, file := range files {
			data, err := store.ReadFile(file)
			requireNoError(t, err, "reading "+file)
			contents[file] = string(data)
		}
	}
	return contents
}

// requireSameFiles names every file that is new, changed or gone.
func requireSameFiles(t *testing.T, before map[string]string, after map[string]string) {
	t.Helper()
	if _, found := before["state.json"]; !found {
		t.Fatalf("the project has no state.json, so nothing was compared: %v", before)
	}
	for file, content := range after {
		if earlier, found := before[file]; !found || earlier != content {
			t.Errorf("the refused window wrote %s:\n%s", file, content)
		}
	}
	for file := range before {
		if _, found := after[file]; !found {
			t.Errorf("the refused window removed %s", file)
		}
	}
}
