package intake_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// intakeSchemaDraft07 is the $schema value both intake schemas declare.
const intakeSchemaDraft07 = "http://json-schema.org/draft-07/schema#"

// intakeRequireClosedObjects walks a decoded JSON Schema and fails for any object node without additionalProperties: false.
func intakeRequireClosedObjects(t *testing.T, node any, path string) {
	t.Helper()

	switch value := node.(type) {
	case map[string]any:
		if value["type"] == "object" && !isJSONFalse(value["additionalProperties"]) {
			t.Errorf("%s: object without additionalProperties: false", path)
		}
		for key, child := range value {
			intakeRequireClosedObjects(t, child, path+"."+key)
		}
	case []any:
		for _, child := range value {
			intakeRequireClosedObjects(t, child, path+"[]")
		}
	}
}

// T03 (R35): both embedded schemas decode, declare draft-07 and close every object.
func TestIntakeSchemaAssetsAreDraft07WithClosedObjects(t *testing.T) {
	schemas := map[string][]byte{
		"intake_questions":  assets.IntakeQuestionsSchemaJSON,
		"criterion_rewrite": assets.CriterionRewriteSchemaJSON,
		"criterion_quotes":  assets.CriterionQuotesSchemaJSON,
	}

	for name, schemaBytes := range schemas {
		t.Run(name, func(t *testing.T) {
			var document map[string]any
			err := json.Unmarshal(schemaBytes, &document)

			requireNoError(t, err, "decoding the "+name+" schema")
			if document["$schema"] != intakeSchemaDraft07 {
				t.Errorf("expected $schema %q, got %v", intakeSchemaDraft07, document["$schema"])
			}
			if document["type"] != "object" {
				t.Errorf("expected a top-level object schema, got %v", document["type"])
			}
			intakeRequireClosedObjects(t, document, name)
		})
	}
}

// T04 (R03, E09): with no project the intake returns ErrProjectNotFound and writes nothing.
func TestRunIntakeWithoutProjectReturnsProjectNotFound(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{skipInit: true})

	intent, err := harness.runIntake(intakeTestRequest())

	var notFoundError *sharederrors.ErrProjectNotFound
	if !errors.As(err, &notFoundError) {
		t.Fatalf("expected ErrProjectNotFound, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeNotFound)
	if intent != nil {
		t.Errorf("expected no intent, got %+v", intent)
	}
	files, listError := harness.memoryStore.ListFiles("")
	requireNoError(t, listError, "listing the store")
	if len(files) != 0 {
		t.Errorf("expected an empty store, got %v", files)
	}
	if len(harness.core.requests) != 0 || len(harness.policy.classifiedGoals) != 0 {
		t.Errorf("expected no core or policy call, got %d and %d", len(harness.core.requests), len(harness.policy.classifiedGoals))
	}
}

// T05 (R04, E11): a signed intent.yaml stops the intake before any phase change or agent call.
func TestRunIntakeWithSignedIntentReturnsAlreadySigned(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.saveSignedIntent(t, intakeSignableIntent())

	_, err := harness.runIntake(intakeTestRequest())

	var alreadySignedError *intakeerrors.ErrIntentAlreadySigned
	if !errors.As(err, &alreadySignedError) {
		t.Fatalf("expected ErrIntentAlreadySigned, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeConflict)
	if alreadySignedError.Location != harness.intentRepository.StorageLocation() {
		t.Errorf("expected location %q, got %q", harness.intentRepository.StorageLocation(), alreadySignedError.Location)
	}
	if status := harness.intakeStatus(t); status != sharedmodels.PhaseStatusPending {
		t.Errorf("expected intake still pending, got %q", status)
	}
	if len(harness.policy.classifiedGoals) != 0 || len(harness.core.requests) != 0 || len(harness.prompter.asked) != 0 {
		t.Errorf("expected no policy, core or prompter call")
	}
}

// T06 (R05, R06, E12, E17): a refused goal blocks intake with the exact reason, asks nothing and writes no intent;
// when BlockPhase fails the refusal is still returned and the failure is logged.
func TestRunIntakeRefusedGoalBlocksPhaseAndAsksNothing(t *testing.T) {
	t.Run("phase blocked", func(t *testing.T) {
		harness := newTestIntakeService(t, intakeTestOptions{})
		verdict, refusal := intakeSpamRefusal()
		harness.policy.verdict = verdict
		harness.policy.classifyError = refusal

		_, err := harness.runIntake(intakeTestRequest())

		if !errors.Is(err, refusal) {
			t.Fatalf("expected the refusal error unchanged, got %v", err)
		}
		var refusedError *sharederrors.ErrRequestRefused
		if !errors.As(err, &refusedError) {
			t.Fatalf("expected ErrRequestRefused, got %v", err)
		}
		requireExitCode(t, err, sharederrors.ExitCodePolicyRefused)
		intakeRecord := loadStoredState(t, harness.memoryStore).Phases[sharedmodels.PhaseIntake]
		if intakeRecord.Status != sharedmodels.PhaseStatusBlocked || intakeRecord.BlockedReason != intakeTestBlockedReason {
			t.Errorf("expected intake blocked with %q, got %q %q", intakeTestBlockedReason, intakeRecord.Status, intakeRecord.BlockedReason)
		}
		if len(harness.recipes.matchedGoals) != 0 || len(harness.recipes.pins) != 0 {
			t.Errorf("expected no recipe match or pin, got %v %v", harness.recipes.matchedGoals, harness.recipes.pins)
		}
		if len(harness.prompter.asked) != 0 || len(harness.core.requests) != 0 {
			t.Errorf("expected no question and no interviewer call")
		}
		harness.requireNoIntentFile(t)
	})

	t.Run("block fails", func(t *testing.T) {
		harness := newTestIntakeService(t, intakeTestOptions{wrapStore: func(memoryStore *storage.MemoryFileStore) types.FileStore {
			return &intakeAuditAppendFailingStore{MemoryFileStore: memoryStore, failAppends: true}
		}})
		verdict, refusal := intakeSpamRefusal()
		harness.policy.verdict = verdict
		harness.policy.classifyError = refusal

		_, err := harness.runIntake(intakeTestRequest())

		if !errors.Is(err, refusal) {
			t.Fatalf("expected the refusal error even when blocking fails, got %v", err)
		}
		logText := harness.logOutput.String()
		if !strings.Contains(logText, "level=ERROR") && !strings.Contains(logText, "level=WARN") {
			t.Errorf("expected the block failure to be logged, got %q", logText)
		}
		harness.requireNoIntentFile(t)
	})
}

// T07 (R07, E13, E18): a classifier failure or cancellation is returned unchanged, intake stays running, nothing is asked.
func TestRunIntakeClassifierFailureStopsBeforeAnyQuestion(t *testing.T) {
	testCases := []struct {
		name             string
		classifyError    error
		expectedExitCode int
	}{
		{name: "classifier failed", classifyError: sharederrors.NewErrPolicyClassifierFailed("core_error", errors.New("upstream down")), expectedExitCode: sharederrors.ExitCodeDependencyUnavailable},
		{name: "check cancelled", classifyError: sharederrors.NewErrPolicyCheckCancelled(context.Canceled), expectedExitCode: sharederrors.ExitCodeCancelled},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newTestIntakeService(t, intakeTestOptions{})
			harness.policy.verdict = sharedmodels.PolicyVerdict{}
			harness.policy.classifyError = testCase.classifyError

			_, err := harness.runIntake(intakeTestRequest())

			if !errors.Is(err, testCase.classifyError) {
				t.Fatalf("expected the policy error unchanged, got %v", err)
			}
			requireExitCode(t, err, testCase.expectedExitCode)
			if status := harness.intakeStatus(t); status != sharedmodels.PhaseStatusRunning {
				t.Errorf("expected intake running, got %q", status)
			}
			if len(harness.prompter.asked) != 0 || len(harness.core.requests) != 0 {
				t.Errorf("expected no question and no interviewer call")
			}
			harness.requireNoIntentFile(t)
		})
	}
}

// T08 (R08, R09): a matched recipe is loaded, pinned at its version, recorded and its slot is asked.
func TestRunIntakeMatchedRecipeIsPinnedAndRecorded(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.recipes.recipe = intakeTestRecipe(intakemodels.RecipeSlot{
		ID: "post_tone", Question: "Which tone should the posts have?", Leverage: 85, Required: true,
	})
	harness.prompter.answers["post_tone"] = []string{"friendly"}

	_, err := harness.runIntake(intakeTestRequest())

	requireNoError(t, err, "RunIntake")
	if len(harness.recipes.gotIDs) != 1 || harness.recipes.gotIDs[0] != intakeTestRecipeID {
		t.Errorf("expected GetRecipe(%q) once, got %v", intakeTestRecipeID, harness.recipes.gotIDs)
	}
	expectedPin := intakeTestRecipeID + "@" + intakeTestRecipeVersion
	if len(harness.recipes.pins) != 1 || harness.recipes.pins[0] != expectedPin {
		t.Errorf("expected one pin %q, got %v", expectedPin, harness.recipes.pins)
	}
	if saved := harness.savedIntent(t); saved.RecipeID != intakeTestRecipeID {
		t.Errorf("expected recipe_id %q, got %q", intakeTestRecipeID, saved.RecipeID)
	}
	if harness.prompter.askCount("post_tone") != 1 {
		t.Errorf("expected the recipe slot asked once, asked %v", harness.prompter.askedSlots())
	}
}

// T09 (R08, E14): a lock conflict is returned unchanged before any question.
func TestRunIntakeRecipeLockConflictReturnsConflict(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.recipes.recipe = intakeTestRecipe()
	lockConflict := intakeerrors.NewErrRecipeLockConflict(intakeTestRecipeID, "v1.0.0", strings.Repeat("a", 64), intakeTestRecipeVersion)
	harness.recipes.pinError = lockConflict

	_, err := harness.runIntake(intakeTestRequest())

	if !errors.Is(err, lockConflict) {
		t.Fatalf("expected the lock conflict unchanged, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeConflict)
	if len(harness.prompter.asked) != 0 {
		t.Errorf("expected no question, asked %v", harness.prompter.askedSlots())
	}
	harness.requireNoIntentFile(t)
}

// T27 (R25, E08): cancelling during the proposal call returns ErrIntakeCancelled, saves nothing, keeps intake running.
func TestRunIntakeCancelledContextSavesNothing(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	harness.core.cancelOnTask = intakeTestTaskPropose
	harness.core.cancelFunction = cancel

	_, err := harness.service.RunIntake(ctx, intakeTestRequest(), harness.prompter)

	var cancelledError *intakeerrors.ErrIntakeCancelled
	if !errors.As(err, &cancelledError) {
		t.Fatalf("expected ErrIntakeCancelled, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeCancelled)
	harness.requireNoIntentFile(t)
	if status := harness.intakeStatus(t); status != sharedmodels.PhaseStatusRunning {
		t.Errorf("expected intake running, got %q", status)
	}
}

// T28 (R26, E24): a failing intent.yaml write returns ErrSavingIntent, logs an error, keeps intake running.
func TestRunIntakeSaveFailureReturnsSavingIntent(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{wrapStore: func(memoryStore *storage.MemoryFileStore) types.FileStore {
		return intakeIntentWriteFailingStore{MemoryFileStore: memoryStore}
	}})

	_, err := harness.runIntake(intakeTestRequest())

	var savingError *intakeerrors.ErrSavingIntent
	if !errors.As(err, &savingError) {
		t.Fatalf("expected ErrSavingIntent, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeInternalError)
	if !strings.Contains(harness.logOutput.String(), "saving intent failed") || !strings.Contains(harness.logOutput.String(), "level=ERROR") {
		t.Errorf("expected an Error log \"saving intent failed\", got %q", harness.logOutput.String())
	}
	if status := harness.intakeStatus(t); status != sharedmodels.PhaseStatusRunning {
		t.Errorf("expected intake running, got %q", status)
	}
	harness.requireNoIntentFile(t)
}

// T29 (R27): a full scripted run returns the saved, unsigned intent and leaves intake running.
func TestRunIntakeCompleteDraftReturnsIntent(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})

	intent, err := harness.runIntake(intakeTestRequest())

	requireNoError(t, err, "RunIntake")
	if intent == nil || intent.Signature != nil {
		t.Fatalf("expected an unsigned intent, got %+v", intent)
	}
	saved := harness.savedIntent(t)
	returnedHash, hashError := harness.intentService.IntentHash(intent)
	requireNoError(t, hashError, "hashing the returned intent")
	savedHash, hashError := harness.intentService.IntentHash(saved)
	requireNoError(t, hashError, "hashing the saved intent")
	if returnedHash != savedHash {
		t.Errorf("expected the saved file to equal the returned intent")
	}
	if saved.SchemaVersion != intakemodels.CurrentIntentSchemaVersion || saved.Goal != intakeTestGoal {
		t.Errorf("unexpected schema version or goal: %d %q", saved.SchemaVersion, saved.Goal)
	}
	if status := harness.intakeStatus(t); status != sharedmodels.PhaseStatusRunning {
		t.Errorf("expected intake running, got %q", status)
	}
	if !strings.Contains(harness.logOutput.String(), "intake drafted") {
		t.Errorf("expected the Info log \"intake drafted\", got %q", harness.logOutput.String())
	}
}

// T30 (R36, E41): the run id has the contract format in UTC; ErrIntakeInternal reason run_id is exit 1.
func TestNewIntakeRunIDHasTheContractFormat(t *testing.T) {
	runIDPattern := regexp.MustCompile(intakeTestRunIDPattern)
	berlinTime := testutil.FixedTime.In(time.FixedZone("CET", 3600))

	utcRunID, utcError := intake.NewIntakeRunID(testutil.FixedTime)
	zonedRunID, zonedError := intake.NewIntakeRunID(berlinTime)
	internalError := intakeerrors.NewErrIntakeInternal("run_id", errors.New("no entropy"))

	requireNoError(t, utcError, "newIntakeRunID")
	requireNoError(t, zonedError, "newIntakeRunID in another zone")
	if !runIDPattern.MatchString(utcRunID) || !runIDPattern.MatchString(zonedRunID) {
		t.Errorf("expected run ids matching %s, got %q and %q", intakeTestRunIDPattern, utcRunID, zonedRunID)
	}
	var intakeInternal *intakeerrors.ErrIntakeInternal
	if !errors.As(internalError, &intakeInternal) || intakeInternal.Reason != "run_id" {
		t.Fatalf("expected ErrIntakeInternal reason run_id, got %v", internalError)
	}
	requireExitCode(t, internalError, sharederrors.ExitCodeInternalError)
	if internalError.Error() != "the intake failed (run_id): no entropy" {
		t.Errorf("unexpected message %q", internalError.Error())
	}
}

// T49 (R05, R09, E-03): the policy, the recipe match and the saved goal all use the trimmed goal.
func TestRunIntakeUsesTheTrimmedGoalEverywhere(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})

	_, err := harness.runIntake(requests.IntakeRequest{Goal: "  \t" + intakeTestGoal + "  \n"})

	requireNoError(t, err, "RunIntake")
	if len(harness.policy.classifiedGoals) != 1 || harness.policy.classifiedGoals[0] != intakeTestGoal {
		t.Errorf("expected ClassifyRequest with the trimmed goal, got %q", harness.policy.classifiedGoals)
	}
	if len(harness.recipes.matchedGoals) != 1 || harness.recipes.matchedGoals[0] != intakeTestGoal {
		t.Errorf("expected MatchRecipe with the trimmed goal, got %q", harness.recipes.matchedGoals)
	}
	if saved := harness.savedIntent(t); saved.Goal != intakeTestGoal {
		t.Errorf("expected the trimmed goal saved, got %q", saved.Goal)
	}
}

// T55 (R06, E-15, E-16): a refused goal run twice blocks again with the same reason and never pins;
// an allowed goal after a refusal restarts the blocked phase and saves a draft.
func TestRunIntakeAfterARefusalCanRunAgain(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	verdict, refusal := intakeSpamRefusal()
	harness.policy.verdict = verdict
	harness.policy.classifyError = refusal

	_, firstError := harness.runIntake(intakeTestRequest())
	_, secondError := harness.runIntake(intakeTestRequest())
	secondRecord := loadStoredState(t, harness.memoryStore).Phases[sharedmodels.PhaseIntake]
	harness.policy.verdict = intakeAllowVerdict()
	harness.policy.classifyError = nil
	_, allowedError := harness.runIntake(intakeTestRequest())

	if !errors.Is(firstError, refusal) || !errors.Is(secondError, refusal) {
		t.Fatalf("expected the refusal twice, got %v and %v", firstError, secondError)
	}
	if secondRecord.Status != sharedmodels.PhaseStatusBlocked || secondRecord.BlockedReason != intakeTestBlockedReason {
		t.Errorf("expected blocked with %q after the second run, got %q %q", intakeTestBlockedReason, secondRecord.Status, secondRecord.BlockedReason)
	}
	if len(harness.recipes.matchedGoals) != 1 || len(harness.recipes.pins) != 0 {
		t.Errorf("expected only the allowed run to match a recipe and nothing pinned, got %v %v", harness.recipes.matchedGoals, harness.recipes.pins)
	}
	requireNoError(t, allowedError, "RunIntake after a refusal")
	if status := harness.intakeStatus(t); status != sharedmodels.PhaseStatusRunning {
		t.Errorf("expected intake running after the allowed run, got %q", status)
	}
	harness.savedIntent(t)
}

// T56 (R04, §4.2 step 3, E-20): a malformed intent.yaml counts as unsigned and is replaced at the end.
func TestRunIntakeReplacesAMalformedIntentFile(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	requireNoError(t, harness.memoryStore.WriteFile(intakeTestIntentFileName, []byte("goal: [not closed\n")), "writing a malformed intent.yaml")

	_, err := harness.runIntake(intakeTestRequest())

	requireNoError(t, err, "RunIntake over a malformed file")
	if saved := harness.savedIntent(t); saved.Goal != intakeTestGoal || saved.Signature != nil {
		t.Errorf("expected a fresh unsigned draft, got %+v", saved)
	}
}

// T57 (R04, E-21, decision): an intent.yaml that cannot be read stops the intake with ErrLoadingIntent
// before any phase change, policy call or question; the file is left alone.
func TestRunIntakeWithUnreadableIntentStopsBeforeAnyChange(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{wrapStore: func(memoryStore *storage.MemoryFileStore) types.FileStore {
		return testutil.UnreadableIntentFileStore{FileStore: memoryStore}
	}})

	_, err := harness.runIntake(intakeTestRequest())

	var loadingError *intakeerrors.ErrLoadingIntent
	if !errors.As(err, &loadingError) {
		t.Fatalf("expected ErrLoadingIntent, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeInternalError)
	if status := harness.intakeStatus(t); status != sharedmodels.PhaseStatusPending {
		t.Errorf("expected intake still pending, got %q", status)
	}
	if len(harness.policy.classifiedGoals) != 0 || len(harness.prompter.asked) != 0 {
		t.Errorf("expected no policy call and no question")
	}
	harness.requireNoIntentFile(t)
}

// T58 (R04, R20, E10, E-22, E-47): running twice replaces the unsigned draft with one equal file (idempotent fields).
func TestRunIntakeTwiceReplacesTheUnsignedDraft(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	_, firstError := harness.runIntake(intakeTestRequest())
	requireNoError(t, firstError, "first RunIntake")
	firstBytes := harness.fileBytes(t, intakeTestIntentFileName)
	harness.prompter = newIntakeScriptedPrompter(intakeCompleteAnswers())
	harness.policy.prompter = harness.prompter

	_, secondError := harness.runIntake(intakeTestRequest())

	requireNoError(t, secondError, "second RunIntake")
	secondBytes := harness.fileBytes(t, intakeTestIntentFileName)
	if !bytes.Equal(firstBytes, secondBytes) {
		t.Errorf("expected the same draft after a rerun:\nfirst:\n%s\nsecond:\n%s", firstBytes, secondBytes)
	}
	files, listError := harness.memoryStore.ListFiles("")
	requireNoError(t, listError, "listing the store")
	intentFiles := 0
	for _, file := range files {
		if strings.HasPrefix(file, "intent") {
			intentFiles++
		}
	}
	if intentFiles != 1 {
		t.Errorf("expected one intent file, got %v", files)
	}
}

// T70 (§4.10, E-49): no goal, answer or criterion text reaches the logs.
func TestRunIntakeLogsNoGoalAnswerOrCriterionText(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	secretGoal := "Post my zebracorn diary to X every day at 9am, at most 3 posts per day"
	harness.prompter.answers["accounts"] = []string{"account-quokkaflux"}
	harness.core.script(intakeTestTaskDraft, intakeReply(intakeCriteriaJSON(intakeTestCriterion{ID: "SC1", Text: "At most 3 platypusmint posts per day", Check: "deterministic", Evidence: "at most 3 posts per day"})))

	_, err := harness.runIntake(requests.IntakeRequest{Goal: secretGoal})

	requireNoError(t, err, "RunIntake")
	logText := harness.logOutput.String()
	for _, privateText := range []string{"zebracorn", "quokkaflux", "platypusmint"} {
		if strings.Contains(logText, privateText) {
			t.Errorf("expected %q not to be logged, got %q", privateText, logText)
		}
	}
	if !strings.Contains(logText, "intake drafted") {
		t.Errorf("expected the Info log \"intake drafted\", got %q", logText)
	}
}
