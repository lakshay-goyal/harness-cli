package intake_test

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// intakeRequireNotSignable fails unless err is ErrIntentNotSignable (exit 5) with exactly the problems.
func intakeRequireNotSignable(t *testing.T, err error, expectedProblems []string) {
	t.Helper()
	var notSignableError *intakeerrors.ErrIntentNotSignable
	if !errors.As(err, &notSignableError) {
		t.Fatalf("expected ErrIntentNotSignable, got %v", err)
	}
	if !reflect.DeepEqual(notSignableError.Problems, expectedProblems) {
		t.Errorf("expected problems %q, got %q", expectedProblems, notSignableError.Problems)
	}
	requireExitCode(t, err, sharederrors.ExitCodeGateNotPassed)
}

// intakeApprovedIntentGates lists the approved intent_signed gates in the stored state.
func intakeApprovedIntentGates(t *testing.T, memoryStore *storage.MemoryFileStore) []sharedmodels.GateRecord {
	t.Helper()
	gates := []sharedmodels.GateRecord{}
	for _, gate := range loadStoredState(t, memoryStore).Gates {
		if gate.Gate == sharedmodels.GateIntentSigned && gate.Decision == sharedmodels.GateDecisionApproved {
			gates = append(gates, gate)
		}
	}
	return gates
}

// T31 (R29, E27): no intent.yaml returns ErrIntentNotFound; a malformed file returns ErrIntentMalformed.
func TestSignIntentWithoutIntentReturnsNotFound(t *testing.T) {
	t.Run("no intent", func(t *testing.T) {
		harness := newTestIntakeService(t, intakeTestOptions{})

		_, err := harness.signIntent()

		var notFoundError *intakeerrors.ErrIntentNotFound
		if !errors.As(err, &notFoundError) {
			t.Fatalf("expected ErrIntentNotFound, got %v", err)
		}
		requireExitCode(t, err, sharederrors.ExitCodeNotFound)
	})

	t.Run("malformed intent", func(t *testing.T) {
		harness := newTestIntakeService(t, intakeTestOptions{})
		requireNoError(t, harness.memoryStore.WriteFile(intakeTestIntentFileName, []byte("goal: [not closed\n")), "writing a malformed intent.yaml")

		_, err := harness.signIntent()

		var malformedError *intakeerrors.ErrIntentMalformed
		if !errors.As(err, &malformedError) {
			t.Fatalf("expected ErrIntentMalformed, got %v", err)
		}
		requireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
	})
}

// T32 (R31, §4.4, E28): an intent with signing problems is not signed and the file is unchanged.
func TestSignIntentWithProblemsReturnsNotSignable(t *testing.T) {
	testCases := []struct {
		name             string
		edit             func(intent *intakemodels.IntentContract)
		expectedProblems []string
	}{
		{
			name: "open accounts slot",
			edit: func(intent *intakemodels.IntentContract) {
				kept := []intakemodels.Assumption{}
				for _, assumption := range intent.Assumptions {
					if assumption.Slot != "accounts" {
						kept = append(kept, assumption)
					}
				}
				intent.Assumptions = kept
			},
			expectedProblems: []string{"slot accounts: required and still open"},
		},
		{
			name:             "vague criterion",
			edit:             func(intent *intakemodels.IntentContract) { intent.SuccessCriteria[0].Text = "posts are engaging" },
			expectedProblems: []string{"success_criteria SC1: " + slotEngineVagueReason("engaging")},
		},
		{
			name:             "missing notify",
			edit:             func(intent *intakemodels.IntentContract) { intent.FailurePolicy.Notify = "" },
			expectedProblems: []string{"failure_policy.notify: failure_policy needs a notify channel"},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newTestIntakeService(t, intakeTestOptions{})
			intent := intakeSignableIntent()
			testCase.edit(intent)
			harness.saveIntent(t, intent)
			fileBefore := harness.fileBytes(t, intakeTestIntentFileName)

			_, err := harness.signIntent()

			intakeRequireNotSignable(t, err, testCase.expectedProblems)
			if !bytes.Equal(harness.fileBytes(t, intakeTestIntentFileName), fileBefore) {
				t.Errorf("expected intent.yaml unchanged")
			}
			if len(harness.policy.classifiedGoals) != 0 {
				t.Errorf("expected no policy call before the problems are fixed")
			}
		})
	}
}

// T33 (R32, D11, E33, E-26, E-44): sign re-runs the use policy and fails closed.
func TestSignIntentRerunsUsePolicy(t *testing.T) {
	refusedVerdict, refusal := intakeSpamRefusal()
	classifierFailed := sharederrors.NewErrPolicyClassifierFailed("core_error", errors.New("upstream down"))
	checkCancelled := sharederrors.NewErrPolicyCheckCancelled(context.Canceled)
	testCases := []struct {
		name             string
		verdict          sharedmodels.PolicyVerdict
		classifyError    error
		edit             func(intent *intakemodels.IntentContract)
		expectedExitCode int
		check            func(t *testing.T, err error)
	}{
		{name: "refused", verdict: refusedVerdict, classifyError: refusal, expectedExitCode: sharederrors.ExitCodePolicyRefused, check: func(t *testing.T, err error) {
			t.Helper()

			if !errors.Is(err, refusal) {
				t.Errorf("expected the refusal unchanged, got %v", err)
			}
		}},
		{name: "classifier failed", classifyError: classifierFailed, expectedExitCode: sharederrors.ExitCodeDependencyUnavailable, check: func(t *testing.T, err error) {
			t.Helper()

			if !errors.Is(err, classifierFailed) {
				t.Errorf("expected the classifier error unchanged, got %v", err)
			}
		}},
		{name: "cancelled", classifyError: checkCancelled, expectedExitCode: sharederrors.ExitCodeCancelled, check: func(t *testing.T, err error) {
			t.Helper()

			if !errors.Is(err, checkCancelled) {
				t.Errorf("expected the cancellation unchanged, got %v", err)
			}
		}},
		{name: "regulated domain mismatch", verdict: intakeRegulatedVerdict(sharedmodels.RegulatedDomainFinance), expectedExitCode: sharederrors.ExitCodeGateNotPassed, check: func(t *testing.T, err error) {
			t.Helper()

			intakeRequireNotSignable(t, err, []string{`regulated_domain: the use policy marks this goal as "finance"; run "forge intake" again`})
		}},
		{name: "regulated L3 hand-edited", verdict: intakeRegulatedVerdict(sharedmodels.RegulatedDomainFinance), edit: func(intent *intakemodels.IntentContract) {
			intent.RegulatedDomain = sharedmodels.RegulatedDomainFinance
			intent.Autonomy = intakemodels.AutonomyAutomatic
			intent.Assumptions[0].Value = "L3"
		}, expectedExitCode: sharederrors.ExitCodePolicyRefused, check: func(t *testing.T, err error) {
			t.Helper()

			if !errors.As(err, new(*sharederrors.ErrRegulatedAutonomyTooHigh)) {
				t.Errorf("expected ErrRegulatedAutonomyTooHigh, got %v", err)
			}
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newTestIntakeService(t, intakeTestOptions{})
			intent := intakeSignableIntent()
			if testCase.edit != nil {
				testCase.edit(intent)
			}
			harness.saveIntent(t, intent)
			harness.policy.verdict = testCase.verdict
			harness.policy.classifyError = testCase.classifyError

			_, err := harness.signIntent()

			testCase.check(t, err)
			requireExitCode(t, err, testCase.expectedExitCode)
			if len(harness.policy.classifiedGoals) != 1 || harness.policy.classifiedGoals[0] != intakeTestGoal {
				t.Errorf("expected one ClassifyRequest with the goal in the file, got %q", harness.policy.classifiedGoals)
			}
			if harness.savedIntent(t).Signature != nil {
				t.Errorf("expected no signature written")
			}
			if gates := intakeApprovedIntentGates(t, harness.memoryStore); len(gates) != 0 {
				t.Errorf("expected no gate recorded, got %+v", gates)
			}
		})
	}
}

// T34 (R33, E35, E-41): signing records the signer, a UTC time and the content hash, approves the gate, passes intake.
func TestSignIntentRecordsHashAndPassesTheGate(t *testing.T) {
	berlinClock := func() time.Time { return testutil.FixedTime.In(time.FixedZone("CET", 3600)) }
	harness := newTestIntakeService(t, intakeTestOptions{clock: berlinClock})
	harness.saveIntent(t, intakeSignableIntent())

	signed, err := harness.service.SignIntent(context.Background(), requests.SignIntentRequest{SignedBy: "alice"})

	requireNoError(t, err, "SignIntent")
	if signed == nil || signed.Signature == nil {
		t.Fatalf("expected a signed intent, got %+v", signed)
	}
	if signed.Signature.SignedBy != "alice" || !signed.Signature.SignedAt.Equal(testutil.FixedTime) || signed.Signature.SignedAt.Location() != time.UTC {
		t.Errorf("unexpected signature %+v", signed.Signature)
	}
	unsigned := *signed
	unsigned.Signature = nil
	expectedHash, hashError := harness.intentService.IntentHash(&unsigned)
	requireNoError(t, hashError, "IntentHash")
	if signed.Signature.ContentHash != expectedHash {
		t.Errorf("expected content hash %q, got %q", expectedHash, signed.Signature.ContentHash)
	}
	saved := harness.savedIntent(t)
	if saved.Signature == nil || saved.Signature.ContentHash != expectedHash || !saved.Signature.SignedAt.Equal(testutil.FixedTime) {
		t.Errorf("expected the signature saved, got %+v", saved.Signature)
	}
	gates := intakeApprovedIntentGates(t, harness.memoryStore)
	if len(gates) != 1 || gates[0].DecidedBy != sharedmodels.GateDeciderUser || gates[0].Note != "content_hash "+expectedHash {
		t.Errorf("expected one approved gate by the user with the hash note, got %+v", gates)
	}
	if status := harness.intakeStatus(t); status != sharedmodels.PhaseStatusPassed {
		t.Errorf("expected intake passed, got %q", status)
	}
	if !strings.Contains(harness.logOutput.String(), "intent signed") {
		t.Errorf("expected the Info log \"intent signed\", got %q", harness.logOutput.String())
	}
}

// T35 (R30, E29): signing twice writes nothing the second time.
func TestSignIntentTwiceChangesNothing(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.saveIntent(t, intakeSignableIntent())
	_, firstError := harness.signIntent()
	requireNoError(t, firstError, "first SignIntent")
	intentBefore := harness.fileBytes(t, intakeTestIntentFileName)
	stateBefore := harness.fileBytes(t, testStateFileName)

	signed, err := harness.signIntent()

	requireNoError(t, err, "second SignIntent")
	if signed == nil || signed.Signature == nil {
		t.Fatalf("expected the signed intent returned, got %+v", signed)
	}
	if !bytes.Equal(harness.fileBytes(t, intakeTestIntentFileName), intentBefore) {
		t.Errorf("expected intent.yaml unchanged")
	}
	if !bytes.Equal(harness.fileBytes(t, testStateFileName), stateBefore) {
		t.Errorf("expected state.json unchanged")
	}
}

// T36 (R30, R34, E31): a signed file with intake still running gets its gate recorded and intake passed; the file is not rewritten.
func TestSignIntentRepairsGateAfterCrash(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	contentHash := harness.saveSignedIntent(t, intakeSignableIntent())
	requireNoError(t, harness.phaseService.StartPhase(sharedmodels.PhaseIntake), "starting intake")
	intentBefore := harness.fileBytes(t, intakeTestIntentFileName)

	_, err := harness.signIntent()

	requireNoError(t, err, "SignIntent")
	gates := intakeApprovedIntentGates(t, harness.memoryStore)
	if len(gates) != 1 || gates[0].Note != "content_hash "+contentHash {
		t.Errorf("expected the gate recorded with the hash, got %+v", gates)
	}
	if status := harness.intakeStatus(t); status != sharedmodels.PhaseStatusPassed {
		t.Errorf("expected intake passed, got %q", status)
	}
	if !bytes.Equal(harness.fileBytes(t, intakeTestIntentFileName), intentBefore) {
		t.Errorf("expected intent.yaml unchanged")
	}
}

// T37 (R34): a failing signed save returns ErrSavingIntent and records no gate.
func TestSignIntentSaveFailureRecordsNoGate(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{wrapStore: func(memoryStore *storage.MemoryFileStore) types.FileStore {
		return intakeIntentWriteFailingStore{MemoryFileStore: memoryStore}
	}})
	harness.saveIntent(t, intakeSignableIntent())

	_, err := harness.signIntent()

	if !errors.As(err, new(*intakeerrors.ErrSavingIntent)) {
		t.Fatalf("expected ErrSavingIntent, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeInternalError)
	if gates := intakeApprovedIntentGates(t, harness.memoryStore); len(gates) != 0 {
		t.Errorf("expected no gate, got %+v", gates)
	}
	if status := harness.intakeStatus(t); status == sharedmodels.PhaseStatusPassed {
		t.Errorf("expected intake not passed")
	}
}

// T38 (R33, E30): editing the goal after signing re-signs and starts intake again, which makes research stale.
func TestSignIntentAfterEditStartsIntakeAgain(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.saveIntent(t, intakeSignableIntent())
	_, firstError := harness.signIntent()
	requireNoError(t, firstError, "first SignIntent")
	requireNoError(t, harness.phaseService.StartPhase(sharedmodels.PhaseResearch), "starting research")
	requireNoError(t, harness.phaseService.RecordGate(sharedmodels.GateRecord{Gate: sharedmodels.GateGapsAcknowledged, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser}), "approving research")
	requireNoError(t, harness.phaseService.CompletePhase(sharedmodels.PhaseResearch), "completing research")
	edited := harness.savedIntent(t)
	firstHash := edited.Signature.ContentHash
	edited.Goal = "Post my content calendar to X twice a day at 9am"
	harness.saveIntent(t, edited)

	signed, err := harness.signIntent()

	requireNoError(t, err, "SignIntent after the edit")
	if signed == nil || signed.Signature == nil {
		t.Fatalf("expected a signed intent, got %+v", signed)
	}
	if signed.Signature.ContentHash == firstHash {
		t.Errorf("expected a new content hash after the edit")
	}
	if len(harness.policy.classifiedGoals) != 2 || harness.policy.classifiedGoals[1] != edited.Goal {
		t.Errorf("expected the policy re-run on the edited goal, got %q", harness.policy.classifiedGoals)
	}
	state := loadStoredState(t, harness.memoryStore)
	if state.Phases[sharedmodels.PhaseIntake].Status != sharedmodels.PhaseStatusPassed || state.Phases[sharedmodels.PhaseResearch].Status != sharedmodels.PhaseStatusStale {
		t.Errorf("expected intake passed and research stale, got %q %q", state.Phases[sharedmodels.PhaseIntake].Status, state.Phases[sharedmodels.PhaseResearch].Status)
	}
}

// T54 (R29, E-14): signing with no project and no intent writes nothing and never calls the policy.
func TestSignIntentWithoutProjectWritesNothing(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{skipInit: true})

	_, err := harness.signIntent()

	requireExitCode(t, err, sharederrors.ExitCodeNotFound)
	files, listError := harness.memoryStore.ListFiles("")
	requireNoError(t, listError, "listing the store")
	if len(files) != 0 {
		t.Errorf("expected an empty store, got %v", files)
	}
	if len(harness.policy.classifiedGoals) != 0 {
		t.Errorf("expected no policy call")
	}
}

// T66 (§4.4, E-42): a recipe that cannot be loaded at sign time is returned unchanged and nothing is written.
func TestSignIntentReturnsRecipeErrorsUnchanged(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	intent := intakeSignableIntent()
	intent.RecipeID = intakeTestRecipeID
	harness.saveIntent(t, intent)
	recipeError := intakeerrors.NewErrRecipeNotFound(intakeTestRecipeID)
	harness.recipes.getError = recipeError
	fileBefore := harness.fileBytes(t, intakeTestIntentFileName)

	_, err := harness.signIntent()

	if !errors.Is(err, recipeError) {
		t.Fatalf("expected the recipe error unchanged, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeNotFound)
	if !bytes.Equal(harness.fileBytes(t, intakeTestIntentFileName), fileBefore) {
		t.Errorf("expected intent.yaml unchanged")
	}
	if gates := intakeApprovedIntentGates(t, harness.memoryStore); len(gates) != 0 {
		t.Errorf("expected no gate, got %+v", gates)
	}
}

// T67 (R30, E-43): a correctly signed file is repaired when intake is pending or blocked, not only running.
func TestSignIntentRepairsGateWhenPhaseIsPendingOrBlocked(t *testing.T) {
	testCases := []struct {
		name    string
		prepare func(t *testing.T, phaseService types.PhaseService)
	}{
		{name: "pending", prepare: func(t *testing.T, phaseService types.PhaseService) {
			t.Helper()
		}},
		{name: "blocked", prepare: func(t *testing.T, phaseService types.PhaseService) {
			t.Helper()

			requireNoError(t, phaseService.StartPhase(sharedmodels.PhaseIntake), "starting intake")
			requireNoError(t, phaseService.BlockPhase(sharedmodels.PhaseIntake, "waiting for the user"), "blocking intake")
		}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newTestIntakeService(t, intakeTestOptions{})
			harness.saveSignedIntent(t, intakeSignableIntent())
			testCase.prepare(t, harness.phaseService)
			intentBefore := harness.fileBytes(t, intakeTestIntentFileName)

			_, err := harness.signIntent()

			requireNoError(t, err, "SignIntent")
			if status := harness.intakeStatus(t); status != sharedmodels.PhaseStatusPassed {
				t.Errorf("expected intake passed, got %q", status)
			}
			if len(intakeApprovedIntentGates(t, harness.memoryStore)) != 1 {
				t.Errorf("expected one approved gate")
			}
			if !bytes.Equal(harness.fileBytes(t, intakeTestIntentFileName), intentBefore) {
				t.Errorf("expected intent.yaml unchanged")
			}
		})
	}
}

// T68 (R34, D12, E-43): a phase failure after the signed save is returned; the next sign repairs the gate.
func TestSignIntentPhaseFailureAfterSaveIsRepairedLater(t *testing.T) {
	failingStore := &intakeAuditAppendFailingStore{}
	harness := newTestIntakeService(t, intakeTestOptions{wrapStore: func(memoryStore *storage.MemoryFileStore) types.FileStore {
		failingStore.MemoryFileStore = memoryStore
		return failingStore
	}})
	harness.saveIntent(t, intakeSignableIntent())
	failingStore.failAppends = true

	_, firstError := harness.signIntent()
	signatureAfterFailure := harness.savedIntent(t).Signature
	gatesAfterFailure := intakeApprovedIntentGates(t, harness.memoryStore)
	failingStore.failAppends = false
	_, secondError := harness.signIntent()

	if firstError == nil {
		t.Fatalf("expected the phase failure returned")
	}
	if !errors.Is(firstError, testutil.ErrDiskFull) {
		t.Errorf("expected the phase error unchanged (wrapping the disk failure), got %v", firstError)
	}
	if signatureAfterFailure == nil {
		t.Errorf("expected the signature saved before the gate")
	}
	if len(gatesAfterFailure) != 0 {
		t.Errorf("expected no gate after the failure, got %+v", gatesAfterFailure)
	}
	requireNoError(t, secondError, "repairing SignIntent")
	if status := harness.intakeStatus(t); status != sharedmodels.PhaseStatusPassed {
		t.Errorf("expected intake passed after the repair, got %q", status)
	}
}

// T69 (R30, R33, E-46): a signature whose hash does not match is not trusted; the intent is checked and signed again.
func TestSignIntentWithAWrongHashSignsAgain(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	intent := intakeSignableIntent()
	intent.Signature = &intakemodels.IntentSignature{SignedBy: "mallory", SignedAt: testutil.FixedTime, ContentHash: strings.Repeat("0", 64)}
	harness.saveIntent(t, intent)

	signed, err := harness.signIntent()

	requireNoError(t, err, "SignIntent")
	if signed == nil || signed.Signature == nil {
		t.Fatalf("expected a signed intent, got %+v", signed)
	}
	unsigned := *signed
	unsigned.Signature = nil
	expectedHash, hashError := harness.intentService.IntentHash(&unsigned)
	requireNoError(t, hashError, "IntentHash")
	if signed.Signature.SignedBy != requests.DefaultSignerName || signed.Signature.ContentHash != expectedHash {
		t.Errorf("expected a fresh signature by %q with hash %q, got %+v", requests.DefaultSignerName, expectedHash, signed.Signature)
	}
	if len(harness.policy.classifiedGoals) != 1 {
		t.Errorf("expected the policy checked again, got %d calls", len(harness.policy.classifiedGoals))
	}
	if status := harness.intakeStatus(t); status != sharedmodels.PhaseStatusPassed {
		t.Errorf("expected intake passed, got %q", status)
	}
}

// D102 point 2: signing in a later process goes on with the intake that still runs, so the events get their
// phase_started again when the last command was cancelled.
func TestSignIntentContinuesTheRunningIntake(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{})
	harness.saveIntent(t, intakeSignableIntent())
	requireNoError(t, harness.phaseService.StartPhase(sharedmodels.PhaseIntake), "starting intake")

	_, err := harness.signIntent()

	requireNoError(t, err, "SignIntent")
	if continued := harness.phaseService.Continued; len(continued) != 1 || continued[0] != sharedmodels.PhaseIntake {
		t.Errorf("expected intake to be continued once, got %v", continued)
	}
}
