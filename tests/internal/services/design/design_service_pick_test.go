package design_test

import (
	"context"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/testutil"
)

// designPickOptionDescription is the §4.8 variant line without letter and style for a default test variant.
func designPickOptionDescription(total string) string {
	return "score " + total + "  $2.10/mo  ~15 approvals/wk  lint pass  review pass"
}

// designSaveThreeVariants saves a (0.81), b (0.88) and c (0.74, failed lint with 2 errors) as a design run would.
func designSaveThreeVariants(t *testing.T, harness *designTestHarness) {
	t.Helper()

	harness.saveVariant(t, designmodels.VariantLetterA, 0.81, 0)
	harness.saveVariant(t, designmodels.VariantLetterB, 0.88, 0)
	harness.saveVariant(t, designmodels.VariantLetterC, 0.74, 2)
}

// designRequireNothingPicked checks that a pick wrote nothing and recorded no gate.
func designRequireNothingPicked(t *testing.T, harness *designTestHarness) {
	t.Helper()

	if harness.touches != 0 {
		t.Errorf("expected no file written, got %d writes", harness.touches)
	}
	if len(harness.phaseService.gates) != 0 || len(harness.phaseService.completedPhases) != 0 {
		t.Errorf("expected no gate and no completed phase, got %+v", harness.phaseService.gates)
	}
	if harness.fileExists(t, "spec.yaml") {
		t.Errorf("expected spec.yaml not to be written")
	}
}

// designHasLogMessage reports whether a log line with the message was written.
func designHasLogMessage(t *testing.T, harness *designTestHarness, message string) bool {
	t.Helper()

	for _, record := range designLogRecords(t, harness.logBuffer) {
		if record["msg"] == message {
			return true
		}
	}
	return false
}

// T28 (R18, §4.7): RunDesign asks one question with the pickable variants, picks the answer and returns the outcome.
func TestRunDesignAsksOnceWithPickableOptionsAndPicksTheAnswer(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.lintService.errorCountByPath["variants/c/spec.yaml"] = 2
	prompter := &designScriptedPrompter{answer: designmodels.VariantLetterB}

	outcome, err := harness.newService().RunDesign(context.Background(), 3, prompter)

	requireNoError(t, err, "RunDesign")
	if len(prompter.questions) != 1 {
		t.Fatalf("expected one question, got %d", len(prompter.questions))
	}
	question := prompter.questions[0]
	if question.ID != designTestPickQuestionID || question.Slot != "variant" || question.Kind != sharedmodels.QuestionKindSingleChoice {
		t.Errorf("unexpected question id, slot or kind %+v", question)
	}
	if question.Text != "Pick a design variant" || question.Recommended != designmodels.VariantLetterB || question.Default != "" || question.Why != designTestPickWhy {
		t.Errorf("unexpected question text, recommended, default or why %+v", question)
	}
	expectedOptions := []sharedmodels.QuestionOption{
		{Value: "a", Label: "a conservative", Description: designPickOptionDescription("0.81")},
		{Value: "b", Label: "b balanced", Description: designPickOptionDescription("0.88")},
	}
	if len(question.Options) != len(expectedOptions) {
		t.Fatalf("expected only the pickable options a and b, got %+v", question.Options)
	}
	for index, expected := range expectedOptions {
		if question.Options[index] != expected {
			t.Errorf("option %d: expected %+v, got %+v", index, expected, question.Options[index])
		}
	}
	if outcome.DesignRunID != designTestRunID || outcome.Recommended != designmodels.VariantLetterB || outcome.Picked != designmodels.VariantLetterB || len(outcome.Variants) != 3 {
		t.Errorf("unexpected outcome run %q recommended %q picked %q variants %d", outcome.DesignRunID, outcome.Recommended, outcome.Picked, len(outcome.Variants))
	}
	if len(harness.phaseService.gates) != 1 || harness.phaseService.gates[0].Gate != sharedmodels.GateVariantPicked {
		t.Errorf("expected the variant_picked gate, got %+v", harness.phaseService.gates)
	}
	if harness.specHashAt(t, "spec.yaml") != harness.specHashAt(t, "variants/b/spec.yaml") {
		t.Errorf("expected spec.yaml to be variant b's spec")
	}
}

// T29 (R18, E29, edge case E-53): with equal totals the earlier letter is recommended.
func TestRunDesignRecommendsTheEarlierLetterOnATie(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.scoringService.totalsBySpecID[designTestSpecID(designmodels.VariantLetterA)] = 0.88
	harness.scoringService.totalsBySpecID[designTestSpecID(designmodels.VariantLetterB)] = 0.88
	prompter := &designScriptedPrompter{answer: designmodels.VariantLetterB}

	outcome, err := harness.newService().RunDesign(context.Background(), 3, prompter)

	requireNoError(t, err, "RunDesign")
	if outcome.Recommended != designmodels.VariantLetterA || len(prompter.questions) != 1 || prompter.questions[0].Recommended != designmodels.VariantLetterA {
		t.Errorf("expected a to be recommended, got outcome %q", outcome.Recommended)
	}
}

// T30 (R18): without a prompter RunDesign only proposes: no question, no gate, Picked "".
func TestRunDesignWithoutPrompterOnlyProposes(t *testing.T) {
	harness := newDesignTestHarness(t)

	outcome, err := harness.newService().RunDesign(context.Background(), 3, nil)

	requireNoError(t, err, "RunDesign")
	if outcome.Picked != "" || outcome.Recommended != designmodels.VariantLetterB || len(outcome.Variants) != 3 {
		t.Errorf("expected 3 variants, b recommended and nothing picked, got %+v", outcome)
	}
	if len(harness.phaseService.gates) != 0 || len(harness.phaseService.completedPhases) != 0 || harness.fileExists(t, "spec.yaml") {
		t.Errorf("expected no gate, no completed phase and no spec.yaml")
	}
}

// T31 (R19, E27, edge case E-52): with no pickable variant there is no question, the outcome comes back with ErrNoPickableVariant.
func TestRunDesignWithNoPickableVariantReturnsNoPickableVariant(t *testing.T) {
	harness := newDesignTestHarness(t)
	for _, letter := range []string{"a", "b", "c"} {
		harness.lintService.errorCountByPath["variants/"+letter+"/spec.yaml"] = 1
	}
	prompter := &designScriptedPrompter{answer: designmodels.VariantLetterA}

	outcome, err := harness.newService().RunDesign(context.Background(), 3, prompter)

	var noPickableError *designerrors.ErrNoPickableVariant
	if !errors.As(err, &noPickableError) {
		t.Fatalf("expected ErrNoPickableVariant, got %v", err)
	}
	if strings.Join(noPickableError.Letters, ",") != "a,b,c" {
		t.Errorf("expected every letter, got %v", noPickableError.Letters)
	}
	assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeCheckFailed, "no_pickable_variant")
	if len(prompter.questions) != 0 {
		t.Errorf("expected no question")
	}
	if len(outcome.Variants) != 3 || outcome.Recommended != "" || outcome.Picked != "" {
		t.Errorf("expected the outcome with 3 variants and nothing recommended, got %+v", outcome)
	}
	designRequireNotBlocked(t, harness.phaseService)
	if len(harness.phaseService.gates) != 0 {
		t.Errorf("expected no gate")
	}
}

// T32 (R19, E28, edge case E-58): a prompter error comes back unchanged with the outcome; variants stay, phase stays running.
func TestRunDesignReturnsPrompterErrorsAndKeepsVariants(t *testing.T) {
	harness := newDesignTestHarness(t)
	promptError := sharederrors.NewErrPromptInputClosed(designTestPickQuestionID)
	prompter := &designScriptedPrompter{err: promptError}

	outcome, err := harness.newService().RunDesign(context.Background(), 3, prompter)

	if !errors.Is(err, promptError) {
		t.Fatalf("expected the prompter error unchanged, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeCancelled)
	if len(outcome.Variants) != 3 || outcome.Recommended != designmodels.VariantLetterB || outcome.Picked != "" {
		t.Errorf("expected the outcome without a pick, got %+v", outcome)
	}
	for _, letter := range []string{"a", "b", "c"} {
		if !harness.fileExists(t, "variants/"+letter+"/variant.json") {
			t.Errorf("expected variant %s to stay saved", letter)
		}
	}
	designRequireNotBlocked(t, harness.phaseService)
	if len(harness.phaseService.gates) != 0 || len(harness.phaseService.completedPhases) != 0 {
		t.Errorf("expected no gate and the phase still running")
	}
}

// T33 (R20, E30–E36, edge cases E-38, E-40, E-42): pick checks run in order, each with its exit code, and write nothing.
func TestPickVariantGuardsInOrder(t *testing.T) {
	testCases := []struct {
		name         string
		letter       string
		arrange      func(t *testing.T, harness *designTestHarness)
		exitCode     int
		errorCode    string
		expectedPath string
	}{
		{name: "letter d", letter: "d", exitCode: sharederrors.ExitCodeInvalidInput, errorCode: "invalid_input"},
		{name: "upper case B", letter: "B", exitCode: sharederrors.ExitCodeInvalidInput, errorCode: "invalid_input"},
		{name: "empty letter", letter: "", exitCode: sharederrors.ExitCodeInvalidInput, errorCode: "invalid_input"},
		{name: "letter with a trailing space", letter: "a ", exitCode: sharederrors.ExitCodeInvalidInput, errorCode: "invalid_input"},
		{name: "two letters", letter: "ab", exitCode: sharederrors.ExitCodeInvalidInput, errorCode: "invalid_input"},
		{name: "c after a 2-variant run", letter: "c", arrange: func(t *testing.T, harness *designTestHarness) {
			t.Helper()

			requireNoError(t, harness.memoryStore.DeleteFile("variants/c/variant.json"), "arrange")
			requireNoError(t, harness.memoryStore.DeleteFile("variants/c/spec.yaml"), "arrange")
		}, exitCode: sharederrors.ExitCodeNotFound, errorCode: "variant_not_found", expectedPath: "variants/c/variant.json"},
		{name: "review.json deleted", letter: "b", arrange: func(t *testing.T, harness *designTestHarness) {
			t.Helper()

			requireNoError(t, harness.memoryStore.DeleteFile("variants/b/review.json"), "arrange")
		}, exitCode: sharederrors.ExitCodeNotFound, errorCode: "variant_not_found", expectedPath: "variants/b/review.json"},
		{name: "lint.json and review.json deleted names lint.json first", letter: "b", arrange: func(t *testing.T, harness *designTestHarness) {
			t.Helper()

			requireNoError(t, harness.memoryStore.DeleteFile("variants/b/review.json"), "arrange")
			requireNoError(t, harness.memoryStore.DeleteFile("variants/b/lint.json"), "arrange")
		}, exitCode: sharederrors.ExitCodeNotFound, errorCode: "variant_not_found", expectedPath: "variants/b/lint.json"},
		{name: "score.json deleted", letter: "b", arrange: func(t *testing.T, harness *designTestHarness) {
			t.Helper()

			requireNoError(t, harness.memoryStore.DeleteFile("variants/b/score.json"), "arrange")
		}, exitCode: sharederrors.ExitCodeNotFound, errorCode: "variant_not_found", expectedPath: "variants/b/score.json"},
		{name: "variant.json and score.json deleted names variant.json first", letter: "b", arrange: func(t *testing.T, harness *designTestHarness) {
			t.Helper()

			requireNoError(t, harness.memoryStore.DeleteFile("variants/b/score.json"), "arrange")
			requireNoError(t, harness.memoryStore.DeleteFile("variants/b/variant.json"), "arrange")
		}, exitCode: sharederrors.ExitCodeNotFound, errorCode: "variant_not_found", expectedPath: "variants/b/variant.json"},
		{name: "score.json version 2", letter: "b", arrange: func(t *testing.T, harness *designTestHarness) {
			t.Helper()

			designReplaceInFile(t, harness, "variants/b/score.json", `"schema_version": 1`, `"schema_version": 2`)
		}, exitCode: sharederrors.ExitCodeInvalidInput, errorCode: "variant_file_corrupt", expectedPath: "variants/b/score.json"},
		{name: "score.json unknown field", letter: "b", arrange: func(t *testing.T, harness *designTestHarness) {
			t.Helper()

			designReplaceInFile(t, harness, "variants/b/score.json", "{", `{"bonus": 1,`)
		}, exitCode: sharederrors.ExitCodeInvalidInput, errorCode: "variant_file_corrupt", expectedPath: "variants/b/score.json"},
		{name: "spec edited after design", letter: "b", arrange: func(t *testing.T, harness *designTestHarness) {
			t.Helper()

			editedSpec := designTestSpec(t, designmodels.VariantLetterB)
			editedSpec.Nodes[1].Prompt = "prompts/draft.md@4"
			requireNoError(t, designrepositories.NewSpecRepository(harness.memoryStore).SaveSpec("variants/b/spec.yaml", editedSpec), "arrange")
		}, exitCode: sharederrors.ExitCodeConflict, errorCode: "variant_changed", expectedPath: "variants/b/spec.yaml"},
		{name: "review hash differs from the record", letter: "b", arrange: func(t *testing.T, harness *designTestHarness) {
			t.Helper()

			otherReview := designTestReview("variants/b/spec.yaml", strings.Repeat("f", 64))
			requireNoError(t, harness.variantRepository().SaveVariantReview(designmodels.VariantLetterB, &otherReview), "arrange")
		}, exitCode: sharederrors.ExitCodeConflict, errorCode: "variant_changed", expectedPath: "variants/b/spec.yaml"},
		{name: "lint failed", letter: "c", exitCode: sharederrors.ExitCodeCheckFailed, errorCode: "variant_not_pickable"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			designSaveThreeVariants(t, harness)
			if testCase.arrange != nil {
				testCase.arrange(t, harness)
			}

			err := harness.newService().PickVariant(testCase.letter)

			assertExitCodeAndErrorCode(t, err, testCase.exitCode, testCase.errorCode)
			designRequirePathInError(t, err, testCase.expectedPath)
			if testCase.errorCode == "invalid_input" {
				_ = requireInvalidInputField(t, err, "variant")
			}
			if testCase.errorCode == "variant_not_pickable" {
				var notPickableError *designerrors.ErrVariantNotPickable
				if !errors.As(err, &notPickableError) || notPickableError.LintErrors != 2 || notPickableError.Letter != "c" {
					t.Errorf("expected ErrVariantNotPickable for c with 2 lint errors, got %v", err)
				}
			}
			designRequireNothingPicked(t, harness)
			if len(harness.callOrder) != 0 {
				t.Errorf("expected no phase call, got %q", harness.callOrder)
			}
		})
	}
}

// designReplaceInFile replaces the first old text in a stored file.
func designReplaceInFile(t *testing.T, harness *designTestHarness, path string, oldText string, newText string) {
	t.Helper()

	data, err := harness.memoryStore.ReadFile(path)
	requireNoError(t, err, "arrange read "+path)
	requireNoError(t, harness.memoryStore.WriteFile(path, []byte(strings.Replace(string(data), oldText, newText, 1))), "arrange write "+path)
}

// designRequirePathInError checks the typed error's Path field (not found, corrupt or changed) when a path is expected.
func designRequirePathInError(t *testing.T, err error, expectedPath string) {
	t.Helper()

	if expectedPath == "" {
		return
	}
	var notFoundError *designerrors.ErrVariantNotFound
	var corruptError *designerrors.ErrVariantFileCorrupt
	var changedError *designerrors.ErrVariantChanged
	actualPath := ""
	switch {
	case errors.As(err, &notFoundError):
		actualPath = notFoundError.Path
	case errors.As(err, &corruptError):
		actualPath = corruptError.Path
	case errors.As(err, &changedError):
		actualPath = changedError.Path
	}
	if actualPath != expectedPath {
		t.Errorf("expected the error to name %s, got %q (%v)", expectedPath, actualPath, err)
	}
}

// T34 (R21): a pick records the gate, then saves spec.yaml, then completes the phase, and logs the letter and hash.
func TestPickVariantRecordsTheGateSavesTheSpecAndCompletesThePhase(t *testing.T) {
	harness := newDesignTestHarness(t)
	designSaveThreeVariants(t, harness)
	variantHash := harness.specHashAt(t, "variants/b/spec.yaml")

	err := harness.newService().PickVariant(designmodels.VariantLetterB)

	requireNoError(t, err, "PickVariant")
	expectedOrder := "RecordGate variant_picked|WriteFile spec.yaml|CompletePhase design"
	if strings.Join(harness.callOrder, "|") != expectedOrder {
		t.Errorf("expected %s, got %q", expectedOrder, harness.callOrder)
	}
	expectedGate := sharedmodels.GateRecord{
		Gate:      sharedmodels.GateVariantPicked,
		Decision:  sharedmodels.GateDecisionApproved,
		DecidedBy: sharedmodels.GateDeciderUser,
		DecidedAt: testutil.FixedTime,
		Note:      "variant b (balanced) spec " + variantHash[:12],
	}
	if len(harness.phaseService.gates) != 1 || harness.phaseService.gates[0] != expectedGate {
		t.Errorf("expected gate %+v, got %+v", expectedGate, harness.phaseService.gates)
	}
	if harness.specHashAt(t, "spec.yaml") != variantHash {
		t.Errorf("expected spec.yaml to equal variants/b/spec.yaml")
	}
	if len(harness.phaseService.completedPhases) != 1 || harness.phaseService.completedPhases[0] != sharedmodels.PhaseDesign {
		t.Errorf("expected the design phase completed, got %v", harness.phaseService.completedPhases)
	}
	if !designHasLogMessage(t, harness, "variant picked") || !strings.Contains(harness.logBuffer.String(), variantHash) {
		t.Errorf("expected the line \"variant picked\" with the hash, got %s", harness.logBuffer.String())
	}
}

// T35 (R21, E37, edge case E-04): when the design phase already passed, RecordGate's error comes back and nothing is written.
func TestPickVariantReturnsPhaseErrorsAndWritesNothing(t *testing.T) {
	harness := newDesignTestHarness(t)
	designSaveThreeVariants(t, harness)
	harness.phaseService.designPassed = true

	err := harness.newService().PickVariant(designmodels.VariantLetterB)

	assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeGateNotPassed, "phase_not_running")
	designRequireNothingPicked(t, harness)
}

// T36 (R21, D13, E38, edge case E-44): a failed save leaves the gate approved and the phase running; picking again succeeds.
func TestPickVariantSaveFailureLeavesThePhaseRunningAndCanBeRepeated(t *testing.T) {
	harness := newDesignTestHarness(t)
	designSaveThreeVariants(t, harness)
	harness.fileStore.writeFailures["spec.yaml"] = 1
	service := harness.newService()

	firstError := service.PickVariant(designmodels.VariantLetterB)

	var savingError *designerrors.ErrSavingVariant
	if !errors.As(firstError, &savingError) || savingError.Path != "spec.yaml" || savingError.Letter != designmodels.VariantLetterB {
		t.Fatalf("expected ErrSavingVariant for spec.yaml, got %v", firstError)
	}
	assertExitCodeAndErrorCode(t, firstError, sharederrors.ExitCodeInternalError, "variant_save_failed")
	if len(harness.phaseService.gates) != 1 || len(harness.phaseService.completedPhases) != 0 || harness.fileExists(t, "spec.yaml") {
		t.Errorf("expected the gate recorded, no spec.yaml and the phase not completed")
	}

	secondError := service.PickVariant(designmodels.VariantLetterB)

	requireNoError(t, secondError, "second PickVariant")
	if len(harness.phaseService.gates) != 2 || len(harness.phaseService.completedPhases) != 1 || !harness.fileExists(t, "spec.yaml") {
		t.Errorf("expected a second gate, spec.yaml saved and the phase completed, got %d gates and %d completions", len(harness.phaseService.gates), len(harness.phaseService.completedPhases))
	}
}

// T61 (R15, D16, edge case E-15): a half-written variant (no variant.json) is not found by pick and diff.
func TestPickAndDiffTreatAHalfWrittenVariantAsNotFound(t *testing.T) {
	harness := newDesignTestHarness(t)
	designSaveThreeVariants(t, harness)
	requireNoError(t, harness.memoryStore.DeleteFile("variants/b/variant.json"), "arrange")
	service := harness.newService()

	pickError := service.PickVariant(designmodels.VariantLetterB)
	_, diffError := service.DiffVariants(designmodels.VariantLetterA, designmodels.VariantLetterB)

	for _, err := range []error{pickError, diffError} {
		assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeNotFound, "variant_not_found")
		designRequirePathInError(t, err, "variants/b/variant.json")
	}
	designRequireNothingPicked(t, harness)
}

// T63 (R20, edge case E-41): a missing variant spec.yaml is not found (exit 3); an unreadable one is exit 2; no gate either way.
func TestPickVariantReportsAMissingOrCorruptVariantSpec(t *testing.T) {
	testCases := []struct {
		name     string
		arrange  func(t *testing.T, harness *designTestHarness)
		exitCode int
	}{
		{name: "missing", arrange: func(t *testing.T, harness *designTestHarness) {
			t.Helper()

			requireNoError(t, harness.memoryStore.DeleteFile("variants/b/spec.yaml"), "arrange")
		}, exitCode: sharederrors.ExitCodeNotFound},
		{name: "corrupt", arrange: func(t *testing.T, harness *designTestHarness) {
			t.Helper()

			requireNoError(t, harness.memoryStore.WriteFile("variants/b/spec.yaml", []byte("nodes: [unclosed\n")), "arrange")
		}, exitCode: sharederrors.ExitCodeInvalidInput},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			designSaveThreeVariants(t, harness)
			testCase.arrange(t, harness)

			err := harness.newService().PickVariant(designmodels.VariantLetterB)

			requireExitCode(t, err, testCase.exitCode)
			if testCase.exitCode == sharederrors.ExitCodeNotFound {
				designRequirePathInError(t, err, "variants/b/spec.yaml")
			}
			designRequireNothingPicked(t, harness)
		})
	}
}

// §4.8: any other failure while loading a variant file is ErrLoadingVariant (exit 1) naming the file, and nothing is picked.
func TestPickVariantReturnsLoadingVariantForAnUnreadableVariantFile(t *testing.T) {
	testCases := []struct {
		name         string
		arrange      func(harness *designTestHarness)
		expectedPath string
	}{
		{name: "lint.json unreadable", arrange: func(harness *designTestHarness) {
			harness.fileStore.readErrors["variants/b/lint.json"] = fs.ErrPermission
		}, expectedPath: "variants/b/lint.json"},
		{name: "spec.yaml existence check fails", arrange: func(harness *designTestHarness) {
			harness.fileStore.existsErrors["variants/b/spec.yaml"] = fs.ErrPermission
		}, expectedPath: "variants/b/spec.yaml"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			designSaveThreeVariants(t, harness)
			testCase.arrange(harness)

			err := harness.newService().PickVariant(designmodels.VariantLetterB)

			assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeInternalError, "variant_load_failed")
			var loadingError *designerrors.ErrLoadingVariant
			if !errors.As(err, &loadingError) || loadingError.Path != testCase.expectedPath || loadingError.Letter != designmodels.VariantLetterB {
				t.Errorf("expected ErrLoadingVariant for b naming %s, got %v", testCase.expectedPath, err)
			}
			if !errors.Is(err, fs.ErrPermission) {
				t.Errorf("expected the storage error to be wrapped, got %v", err)
			}
			designRequireNothingPicked(t, harness)
		})
	}
}

// T64 (R21, edge case E-43): picking the same variant twice fails the second time with ErrPhaseNotRunning.
func TestPickVariantTwiceReturnsPhaseNotRunning(t *testing.T) {
	harness := newDesignTestHarness(t)
	designSaveThreeVariants(t, harness)
	service := harness.newService()
	requireNoError(t, service.PickVariant(designmodels.VariantLetterB), "first PickVariant")

	err := service.PickVariant(designmodels.VariantLetterB)

	assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeGateNotPassed, "phase_not_running")
	if len(harness.phaseService.gates) != 1 || len(harness.phaseService.completedPhases) != 1 {
		t.Errorf("expected one gate and one completion, got %d and %d", len(harness.phaseService.gates), len(harness.phaseService.completedPhases))
	}
}

// T65 (R21, edge case E-45): a CompletePhase error comes back unchanged after the gate and spec.yaml are saved; no pick is logged.
func TestPickVariantReturnsCompletePhaseErrorsAfterSavingTheSpec(t *testing.T) {
	harness := newDesignTestHarness(t)
	designSaveThreeVariants(t, harness)
	completeError := sharederrors.NewErrGateNotApproved(string(sharedmodels.GateVariantPicked), string(sharedmodels.PhaseDesign), "")
	harness.phaseService.completeError = completeError

	err := harness.newService().PickVariant(designmodels.VariantLetterB)

	if !errors.Is(err, completeError) {
		t.Fatalf("expected the CompletePhase error unchanged, got %v", err)
	}
	if len(harness.phaseService.gates) != 1 || !harness.fileExists(t, "spec.yaml") {
		t.Errorf("expected the gate recorded and spec.yaml saved")
	}
	if designHasLogMessage(t, harness, "variant picked") {
		t.Errorf("expected no \"variant picked\" line when the phase did not complete")
	}
}

// T66 (D13, edge case E-46): after a failed save, picking a different variant saves that variant's spec.
func TestPickVariantAfterAFailedSaveCanPickAnotherVariant(t *testing.T) {
	harness := newDesignTestHarness(t)
	designSaveThreeVariants(t, harness)
	harness.fileStore.writeFailures["spec.yaml"] = 1
	service := harness.newService()
	if err := service.PickVariant(designmodels.VariantLetterB); err == nil {
		t.Fatalf("arrange: expected the first pick to fail")
	}

	err := service.PickVariant(designmodels.VariantLetterA)

	requireNoError(t, err, "PickVariant a")
	if harness.specHashAt(t, "spec.yaml") != harness.specHashAt(t, "variants/a/spec.yaml") {
		t.Errorf("expected spec.yaml to be variant a's spec")
	}
	gates := harness.phaseService.gates
	if len(gates) != 2 || !strings.HasPrefix(gates[0].Note, "variant b (balanced)") || !strings.HasPrefix(gates[1].Note, "variant a (conservative)") {
		t.Errorf("expected a gate for b then a gate for a, got %+v", gates)
	}
}

// T67 (R18, R20, edge case E-54): an answer outside the options (a variant that failed lint) is refused by the pick (exit 6).
func TestRunDesignReturnsThePickErrorForAnAnswerOutsideTheOptions(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.lintService.errorCountByPath["variants/c/spec.yaml"] = 2
	prompter := &designScriptedPrompter{answer: designmodels.VariantLetterC}

	outcome, err := harness.newService().RunDesign(context.Background(), 3, prompter)

	assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeCheckFailed, "variant_not_pickable")
	if outcome.Picked != "" || len(outcome.Variants) != 3 {
		t.Errorf("expected the outcome without a pick, got %+v", outcome)
	}
	if len(harness.phaseService.gates) != 0 || harness.fileExists(t, "spec.yaml") {
		t.Errorf("expected no gate and no spec.yaml")
	}
}
