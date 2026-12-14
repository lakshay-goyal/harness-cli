package research_test

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	research "harness_cli/internal/services/research"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/testutil"
)

// ablationGapTestBrief is the fixed brief.md of the no-research ablation (S75 §4.4).
const ablationGapTestBrief = "# Research brief\n\nResearch was skipped by the ablation no-research. There are no claims, no reference steps and no gaps.\n"

// ablationGapTestAuditDetail is the audit detail of the ablated gap decision (S75 R14).
const ablationGapTestAuditDetail = "research skipped by ablation no-research: 0 claims, 0 gaps; gaps_acknowledged decided by forge, not acknowledged by the user"

// ablationGapTestNote is the note of the ablated gaps_acknowledged gate (S75 R14).
const ablationGapTestNote = "ablated (no-research): research skipped, zero gaps"

// ablationGapHarness is the S37 gap test harness plus the ablated gap service built on the same dependencies.
// Its phase service records every call into log and passes it on to the real S03 service.
type ablationGapHarness struct {
	*gapTestHarness
	ablated      types.GapService
	log          *ablationCallLog
	phaseService *ablationRecordingPhaseService
}

// newAblationGapHarness builds the S37 harness (intake passed unless options say otherwise) and the no-research
// gap service over the same store, fakes and a recording phase service.
func newAblationGapHarness(t *testing.T, options gapTestOptions) *ablationGapHarness {
	t.Helper()
	base := newGapTestHarness(t, options)
	log := &ablationCallLog{}
	phaseService := newAblationRecordingPhaseService(log, base.phaseService)
	ablated, err := research.NewAblatedGapService(types.GapDependencies{
		PhaseService:       phaseService,
		IntentService:      base.intents,
		ResearchRepository: base.researchRepository,
		ProfileService:     base.profiles,
		CoreAdapter:        base.core,
		EventSink:          base.sink,
	}, benchmodels.AblationNoResearch, testutil.DiscardLogger(), testutil.FixedClock())
	requireNoError(t, err, "building the ablated gap service")
	return &ablationGapHarness{gapTestHarness: base, ablated: ablated, log: log, phaseService: phaseService}
}

// startResearch starts the research phase on the real phase service, as the pipeline does before the gap step.
func (harness *ablationGapHarness) startResearch(t *testing.T) {
	t.Helper()
	requireNoError(t, harness.gapTestHarness.phaseService.StartPhase(sharedmodels.PhaseResearch), "starting research")
	harness.log.calls = nil
}

// requireEmptyResearchFiles checks the three files hold exactly the empty no-research artifacts.
func (harness *ablationGapHarness) requireEmptyResearchFiles(t *testing.T) {
	t.Helper()
	reference, err := harness.researchRepository.FindReference()
	requireNoError(t, err, "reading reference.json")
	if reference.SchemaVersion != researchmodels.CurrentReferenceWorkflowSchemaVersion || len(reference.Steps) != 0 {
		t.Errorf("expected reference.json with zero steps, got %+v", reference)
	}
	gapList := harness.savedGaps(t)
	if gapList.SchemaVersion != researchmodels.CurrentGapListSchemaVersion || len(gapList.Gaps) != 0 {
		t.Errorf("expected gaps.json with zero gaps, got %+v", gapList)
	}
	brief, err := harness.store.MemoryFileStore.ReadFile(researchrepositories.ResearchBriefFile)
	requireNoError(t, err, "reading brief.md")
	if string(brief) != ablationGapTestBrief {
		t.Errorf("expected brief.md %q, got %q", ablationGapTestBrief, brief)
	}
	rawReference, err := harness.store.MemoryFileStore.ReadFile(researchrepositories.ResearchReferenceFile)
	requireNoError(t, err, "reading raw reference.json")
	rawGaps, err := harness.store.MemoryFileStore.ReadFile(researchrepositories.ResearchGapsFile)
	requireNoError(t, err, "reading raw gaps.json")
	if !strings.Contains(string(rawReference), `"steps": []`) || !strings.Contains(string(rawGaps), `"gaps": []`) {
		t.Errorf("expected empty JSON lists, not null, got %s and %s", rawReference, rawGaps)
	}
}

// T16 (S75 R13, E09; finder E26): with no gaps.json, or with refresh, the ablated service calls no agent and saves
// reference.json, brief.md and gaps.json in that order with the empty contents; with a saved gaps.json and no
// refresh it loads the saved files; a failed save is ErrSavingResearch naming the file, and later files are not
// written.
func TestAblatedGapServiceWritesEmptyResearchWithoutAgent(t *testing.T) {
	expectedOrder := []string{researchrepositories.ResearchReferenceFile, researchrepositories.ResearchBriefFile, researchrepositories.ResearchGapsFile}

	t.Run("LoadOrAnalyzeGaps without gaps.json", func(t *testing.T) {
		harness := newAblationGapHarness(t, gapTestOptions{})
		harness.startResearch(t)

		analysis, err := harness.ablated.LoadOrAnalyzeGaps(context.Background(), false)

		requireNoError(t, err, "analysing without research")
		if !reflect.DeepEqual(harness.store.researchWritePaths(), expectedOrder) {
			t.Errorf("expected writes %v, got %v", expectedOrder, harness.store.researchWritePaths())
		}
		harness.requireEmptyResearchFiles(t)
		harness.requireCoreNotCalled(t)
		if analysis.Analyzed || analysis.Claims == nil || len(analysis.Claims) != 0 {
			t.Errorf("expected Analyzed false and an empty claim list, got %+v", analysis)
		}
		if analysis.Reference == nil || len(analysis.Reference.Steps) != 0 || analysis.Gaps == nil || len(analysis.Gaps.Gaps) != 0 {
			t.Errorf("expected the empty reference and gaps returned, got %+v", analysis)
		}
	})

	t.Run("AnalyzeGaps", func(t *testing.T) {
		harness := newAblationGapHarness(t, gapTestOptions{})
		harness.startResearch(t)

		gapList, err := harness.ablated.AnalyzeGaps(context.Background())

		requireNoError(t, err, "analysing without research")
		if gapList == nil || len(gapList.Gaps) != 0 {
			t.Errorf("expected zero gaps, got %+v", gapList)
		}
		if !reflect.DeepEqual(harness.store.researchWritePaths(), expectedOrder) {
			t.Errorf("expected writes %v, got %v", expectedOrder, harness.store.researchWritePaths())
		}
		harness.requireEmptyResearchFiles(t)
		harness.requireCoreNotCalled(t)
	})

	t.Run("refresh writes the empty files again (finder E26)", func(t *testing.T) {
		harness := newAblationGapHarness(t, gapTestOptions{})
		harness.seedSavedAnalysis(t, []researchmodels.Gap{gapTestPendingGap("G1", researchmodels.GapSeverityMust)})
		harness.startResearch(t)

		_, err := harness.ablated.LoadOrAnalyzeGaps(context.Background(), true)

		requireNoError(t, err, "refreshing without research")
		if !reflect.DeepEqual(harness.store.researchWritePaths(), expectedOrder) {
			t.Errorf("expected writes %v, got %v", expectedOrder, harness.store.researchWritePaths())
		}
		harness.requireEmptyResearchFiles(t)
		harness.requireCoreNotCalled(t)
	})

	t.Run("saved gaps.json without refresh is loaded", func(t *testing.T) {
		harness := newAblationGapHarness(t, gapTestOptions{})
		savedGaps := []researchmodels.Gap{gapTestPendingGap("G1", researchmodels.GapSeverityMust)}
		harness.seedSavedAnalysis(t, savedGaps)

		analysis, err := harness.ablated.LoadOrAnalyzeGaps(context.Background(), false)

		requireNoError(t, err, "loading the saved analysis")
		if len(harness.store.researchWritePaths()) != 0 {
			t.Errorf("expected no write, got %v", harness.store.researchWritePaths())
		}
		if analysis.Analyzed || analysis.Gaps == nil || len(analysis.Gaps.Gaps) != 1 || analysis.Gaps.Gaps[0].ID != "G1" {
			t.Errorf("expected the saved gap list, got %+v", analysis)
		}
		if analysis.Reference == nil || len(analysis.Reference.Steps) == 0 {
			t.Errorf("expected the saved reference, got %+v", analysis.Reference)
		}
		harness.requireCoreNotCalled(t)
	})

	for index, failingFile := range expectedOrder {
		t.Run("saving "+failingFile+" fails", func(t *testing.T) {
			harness := newAblationGapHarness(t, gapTestOptions{})
			harness.startResearch(t)
			harness.store.failWritePath = failingFile

			_, err := harness.ablated.LoadOrAnalyzeGaps(context.Background(), false)

			var savingError *researcherrors.ErrSavingResearch
			if !errors.As(err, &savingError) || savingError.FileName != failingFile {
				t.Fatalf("expected ErrSavingResearch for %s, got %v", failingFile, err)
			}
			requireExitCode(t, err, sharederrors.ExitCodeInternalError)
			if !reflect.DeepEqual(harness.store.researchWritePaths(), expectedOrder[:index]) {
				t.Errorf("expected only %v written, got %v", expectedOrder[:index], harness.store.researchWritePaths())
			}
			harness.requireCoreNotCalled(t)
		})
	}
}

// T43 (S75 R13; finder E27): a run that failed after reference.json or brief.md left no gaps.json, so the state
// looks "not analysed" and a second run writes all three files cleanly.
func TestAblatedGapServiceFinishesAfterAPartialWrite(t *testing.T) {
	for _, failingFile := range []string{researchrepositories.ResearchBriefFile, researchrepositories.ResearchGapsFile} {
		t.Run("after "+failingFile+" failed", func(t *testing.T) {
			harness := newAblationGapHarness(t, gapTestOptions{})
			harness.startResearch(t)
			harness.store.failWritePath = failingFile
			_, firstError := harness.ablated.LoadOrAnalyzeGaps(context.Background(), false)
			gapsFileAfterFirstRun := harness.fileExists(t, researchrepositories.ResearchGapsFile)
			harness.store.failWritePath = ""
			harness.store.operations = nil

			_, secondError := harness.ablated.LoadOrAnalyzeGaps(context.Background(), false)

			if firstError == nil || gapsFileAfterFirstRun {
				t.Fatalf("expected the first run to fail and leave no gaps.json, got %v (gaps.json %t)", firstError, gapsFileAfterFirstRun)
			}
			requireNoError(t, secondError, "re-running after a partial write")
			expectedOrder := []string{researchrepositories.ResearchReferenceFile, researchrepositories.ResearchBriefFile, researchrepositories.ResearchGapsFile}
			if !reflect.DeepEqual(harness.store.researchWritePaths(), expectedOrder) {
				t.Errorf("expected the re-run to write %v, got %v", expectedOrder, harness.store.researchWritePaths())
			}
			harness.requireEmptyResearchFiles(t)
		})
	}
}

// T44 (S75 R13, R15; finder E28): a corrupt or wrong-version gaps.json is S06's load failure (exit 1), never read
// as zero gaps: nothing is written, no gate is recorded and no agent is called.
func TestAblatedGapServiceWithCorruptGapsFileReturnsALoadingError(t *testing.T) {
	testCases := []struct {
		name     string
		contents string
	}{
		{name: "not JSON", contents: "not json"},
		{name: "missing schema version", contents: `{"schema_version":0,"gaps":[]}`},
		{name: "newer schema version", contents: `{"schema_version":2,"gaps":[]}`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newAblationGapHarness(t, gapTestOptions{})
			harness.seedSavedAnalysis(t, nil)
			requireNoError(t, harness.store.MemoryFileStore.WriteFile(researchrepositories.ResearchGapsFile, []byte(testCase.contents)), "corrupting gaps.json")
			harness.store.operations = nil

			_, loadError := harness.ablated.LoadOrAnalyzeGaps(context.Background(), false)
			decideError := harness.ablated.DecideGaps(newScriptedGapPrompter(map[string]string{}))

			for _, err := range []error{loadError, decideError} {
				var notFoundError *researcherrors.ErrResearchArtifactNotFound
				if err == nil || errors.As(err, &notFoundError) {
					t.Fatalf("expected a load failure, got %v", err)
				}
				requireExitCode(t, err, sharederrors.ExitCodeInternalError)
				if !strings.Contains(err.Error(), researchrepositories.ResearchGapsFile) {
					t.Errorf("expected the error to name %s, got %q", researchrepositories.ResearchGapsFile, err.Error())
				}
			}
			if len(harness.store.researchWritePaths()) != 0 || len(harness.gapGateRecords(t)) != 0 {
				t.Errorf("expected no write and no gate, got %v", harness.store.researchWritePaths())
			}
			harness.requireCoreNotCalled(t)
		})
	}
}

// T17 (S75 R14, D06, Q10): on zero gaps the ablated DecideGaps asks nothing, then appends the ablation audit entry,
// records gaps_acknowledged approved by the verifier with the ablated note, and completes research, in that order;
// when one of the three calls fails its error is returned unchanged and the later calls are not made.
func TestAblatedDecideGapsRecordsAblatedGateAndAudit(t *testing.T) {
	decisionCalls := []string{"AppendAudit", "RecordGate", "CompletePhase"}

	t.Run("zero gaps pass research", func(t *testing.T) {
		harness := newAblationGapHarness(t, gapTestOptions{})
		harness.startResearch(t)
		_, err := harness.ablated.LoadOrAnalyzeGaps(context.Background(), false)
		requireNoError(t, err, "writing the empty research")
		prompter := newScriptedGapPrompter(map[string]string{})

		decideError := harness.ablated.DecideGaps(prompter)

		requireNoError(t, decideError, "deciding zero gaps")
		if len(prompter.asked) != 0 {
			t.Errorf("expected no question, got %v", prompter.askedIDs())
		}
		expectedCalls := []string{"AppendAudit(ablation_applied)", "RecordGate(gaps_acknowledged)", "CompletePhase(research)"}
		if actual := harness.log.callsStartingWith(decisionCalls...); !reflect.DeepEqual(actual, expectedCalls) {
			t.Errorf("expected %v in order, got %v", expectedCalls, actual)
		}
		if len(harness.phaseService.audits) != 1 {
			t.Fatalf("expected one audit entry, got %+v", harness.phaseService.audits)
		}
		audit := harness.phaseService.audits[0]
		if audit.Kind != "ablation_applied" || audit.Subject != "research" || audit.Detail != ablationGapTestAuditDetail || audit.By != "forge" {
			t.Errorf("expected the ablation audit entry, got %+v", audit)
		}
		gates := harness.gapGateRecords(t)
		if len(gates) != 1 || gates[0].Decision != sharedmodels.GateDecisionApproved || gates[0].DecidedBy != sharedmodels.GateDeciderVerifier || gates[0].Note != ablationGapTestNote {
			t.Errorf("expected one ablated gate approved by the verifier, got %+v", gates)
		}
		if harness.phaseStatus(t, sharedmodels.PhaseResearch) != sharedmodels.PhaseStatusPassed {
			t.Errorf("expected research passed, got %s", harness.phaseStatus(t, sharedmodels.PhaseResearch))
		}
		harness.requireCoreNotCalled(t)
	})

	failureCases := []struct {
		failingMethod string
		expectedCalls []string
	}{
		{failingMethod: "AppendAudit", expectedCalls: []string{"AppendAudit(ablation_applied)"}},
		{failingMethod: "RecordGate", expectedCalls: []string{"AppendAudit(ablation_applied)", "RecordGate(gaps_acknowledged)"}},
		{failingMethod: "CompletePhase", expectedCalls: []string{"AppendAudit(ablation_applied)", "RecordGate(gaps_acknowledged)", "CompletePhase(research)"}},
	}
	for _, testCase := range failureCases {
		t.Run(testCase.failingMethod+" fails", func(t *testing.T) {
			harness := newAblationGapHarness(t, gapTestOptions{})
			harness.startResearch(t)
			_, err := harness.ablated.LoadOrAnalyzeGaps(context.Background(), false)
			requireNoError(t, err, "writing the empty research")
			harness.log.calls = nil
			harness.phaseService.failing[testCase.failingMethod] = testutil.ErrDiskFull

			decideError := harness.ablated.DecideGaps(newScriptedGapPrompter(map[string]string{}))

			if !errors.Is(decideError, testutil.ErrDiskFull) {
				t.Errorf("expected the %s error unchanged, got %v", testCase.failingMethod, decideError)
			}
			if actual := harness.log.callsStartingWith(decisionCalls...); !reflect.DeepEqual(actual, testCase.expectedCalls) {
				t.Errorf("expected calls %v, got %v", testCase.expectedCalls, actual)
			}
			if harness.phaseStatus(t, sharedmodels.PhaseResearch) == sharedmodels.PhaseStatusPassed {
				t.Error("expected research not passed")
			}
		})
	}
}

// T18 (S75 R15, E13; finder E30): the ablated DecideGaps refuses without gaps.json (exit 3), after research passed
// (exit 4) and when gaps were already analysed (exit 4, naming the count); it records no gate and changes no phase.
func TestAblatedDecideGapsRefusesWhenItCannotDecide(t *testing.T) {
	testCases := []struct {
		name             string
		arrange          func(t *testing.T, harness *ablationGapHarness)
		expectedExitCode int
		checkError       func(t *testing.T, err error)
	}{
		{
			name: "gaps.json missing",
			arrange: func(t *testing.T, harness *ablationGapHarness) {
				t.Helper()
				harness.startResearch(t)
			},
			expectedExitCode: sharederrors.ExitCodeNotFound,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var notFoundError *researcherrors.ErrResearchArtifactNotFound
				if !errors.As(err, &notFoundError) {
					t.Errorf("expected ErrResearchArtifactNotFound, got %v", err)
				}
			},
		},
		{
			name: "research already passed (finder E30)",
			arrange: func(t *testing.T, harness *ablationGapHarness) {
				t.Helper()

				harness.startResearch(t)
				_, err := harness.ablated.LoadOrAnalyzeGaps(context.Background(), false)
				requireNoError(t, err, "writing the empty research")
				requireNoError(t, harness.ablated.DecideGaps(newScriptedGapPrompter(map[string]string{})), "deciding once")
			},
			expectedExitCode: sharederrors.ExitCodeConflict,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var alreadyDecidedError *researcherrors.ErrGapsAlreadyDecided
				if !errors.As(err, &alreadyDecidedError) {
					t.Errorf("expected ErrGapsAlreadyDecided, got %v", err)
				}
			},
		},
		{
			name: "two gaps already analysed (E13)",
			arrange: func(t *testing.T, harness *ablationGapHarness) {
				t.Helper()

				harness.seedSavedAnalysis(t, []researchmodels.Gap{gapTestPendingGap("G1", researchmodels.GapSeverityMust), gapTestPendingGap("G2", researchmodels.GapSeverityShould)})
				harness.startResearch(t)
			},
			expectedExitCode: sharederrors.ExitCodeConflict,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var hasGapsError *bencherrors.ErrAblatedResearchHasGaps
				if !errors.As(err, &hasGapsError) || hasGapsError.GapCount != 2 {
					t.Errorf("expected ErrAblatedResearchHasGaps with 2 gaps, got %v", err)
				}
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newAblationGapHarness(t, gapTestOptions{})
			testCase.arrange(t, harness)
			gatesBefore := len(harness.gapGateRecords(t))
			statusBefore := harness.phaseStatus(t, sharedmodels.PhaseResearch)
			harness.log.calls = nil
			prompter := newScriptedGapPrompter(map[string]string{"G1": "adopt", "G2": "adopt"})

			err := harness.ablated.DecideGaps(prompter)

			testCase.checkError(t, err)
			requireExitCode(t, err, testCase.expectedExitCode)
			if len(harness.gapGateRecords(t)) != gatesBefore || harness.phaseStatus(t, sharedmodels.PhaseResearch) != statusBefore {
				t.Errorf("expected no new gate and research still %s, got %s", statusBefore, harness.phaseStatus(t, sharedmodels.PhaseResearch))
			}
			if moved := harness.log.callsStartingWith("RecordGate", "CompletePhase", "BlockPhase", "StartPhase"); len(moved) != 0 {
				t.Errorf("expected no phase call, got %v", moved)
			}
			if len(prompter.asked) != 0 {
				t.Errorf("expected no question, got %v", prompter.askedIDs())
			}
		})
	}
}

// T45 (S75 R14; finder E31): the ablated DecideGaps in the wrong phase (intake never passed, so research cannot
// run) returns the phase service's own error and records no gate; research does not pass.
func TestAblatedDecideGapsInTheWrongPhaseRecordsNoGate(t *testing.T) {
	harness := newAblationGapHarness(t, gapTestOptions{skipIntake: true})
	requireNoError(t, harness.researchRepository.SaveReference(&researchmodels.ReferenceWorkflow{}), "seeding reference.json")
	requireNoError(t, harness.researchRepository.SaveBrief([]byte(ablationGapTestBrief)), "seeding brief.md")
	requireNoError(t, harness.researchRepository.SaveGaps(&researchmodels.GapList{}), "seeding gaps.json")

	err := harness.ablated.DecideGaps(newScriptedGapPrompter(map[string]string{}))

	if err == nil {
		t.Fatal("expected the phase service to refuse")
	}
	if sharederrors.ExitCodeFor(err) == sharederrors.ExitCodeSuccess || sharederrors.ExitCodeFor(err) == sharederrors.ExitCodeInternalError {
		t.Errorf("expected the phase service's typed error, got exit %d (%v)", sharederrors.ExitCodeFor(err), err)
	}
	if len(harness.gapGateRecords(t)) != 0 {
		t.Errorf("expected no gate, got %+v", harness.gapGateRecords(t))
	}
	if harness.phaseStatus(t, sharedmodels.PhaseResearch) == sharedmodels.PhaseStatusPassed {
		t.Error("expected research not passed")
	}
}

// T19 (S75 R13, D15): NewAblatedGapService accepts only no-research; l1-only, blank and other names are exit 2.
func TestNewAblatedGapServiceAcceptsOnlyNoResearch(t *testing.T) {
	base := newGapTestHarness(t, gapTestOptions{})
	dependencies := types.GapDependencies{
		PhaseService:       base.phaseService,
		IntentService:      base.intents,
		ResearchRepository: base.researchRepository,
		ProfileService:     base.profiles,
		CoreAdapter:        base.core,
		EventSink:          base.sink,
	}

	for _, name := range []string{"l1-only", "", "No-Research", "bogus"} {
		t.Run("ablation ["+name+"]", func(t *testing.T) {
			service, err := research.NewAblatedGapService(dependencies, name, testutil.DiscardLogger(), testutil.FixedClock())

			if service != nil {
				t.Errorf("expected no service, got %v", service)
			}
			ablationRequireInvalidAblation(t, err)
		})
	}
	t.Run("no-research", func(t *testing.T) {
		service, err := research.NewAblatedGapService(dependencies, benchmodels.AblationNoResearch, testutil.DiscardLogger(), testutil.FixedClock())

		if err != nil || service == nil {
			t.Errorf("expected a service, got %v %v", service, err)
		}
	})
}

// Review F03: LoadSavedGaps returns the saved gaps.json, and is ErrResearchArtifactNotFound (exit 3) without one.
func TestAblatedLoadSavedGapsReturnsTheSavedListOrNotFound(t *testing.T) {
	t.Run("gaps.json saved", func(t *testing.T) {
		harness := newAblationGapHarness(t, gapTestOptions{})
		harness.seedSavedAnalysis(t, []researchmodels.Gap{gapTestPendingGap("G1", researchmodels.GapSeverityMust)})

		gapList, err := harness.ablated.LoadSavedGaps()

		requireNoError(t, err, "loading the saved gaps")
		if gapList == nil || len(gapList.Gaps) != 1 || gapList.Gaps[0].ID != "G1" {
			t.Errorf("expected the saved gap G1, got %+v", gapList)
		}
		harness.requireCoreNotCalled(t)
	})

	t.Run("gaps.json missing", func(t *testing.T) {
		harness := newAblationGapHarness(t, gapTestOptions{})

		gapList, err := harness.ablated.LoadSavedGaps()

		var notFoundError *researcherrors.ErrResearchArtifactNotFound
		if gapList != nil || !errors.As(err, &notFoundError) || notFoundError.FileName != researchrepositories.ResearchGapsFile {
			t.Fatalf("expected ErrResearchArtifactNotFound for gaps.json and no list, got %+v %v", gapList, err)
		}
		requireExitCode(t, err, sharederrors.ExitCodeNotFound)
	})
}

// Review F03: every error path of the no-research gap service returns its typed error, or the phase service's
// own error unchanged, and never records a gate.
func TestAblatedGapServiceReturnsTypedErrorsOnEveryFailure(t *testing.T) {
	testCases := []struct {
		name             string
		arrange          func(t *testing.T, harness *ablationGapHarness)
		act              func(harness *ablationGapHarness) error
		expectedExitCode int
		checkError       func(t *testing.T, err error)
	}{
		{
			name: "AnalyzeGaps with a failing store",
			arrange: func(t *testing.T, harness *ablationGapHarness) {
				t.Helper()

				harness.startResearch(t)
				harness.store.failWritePath = researchrepositories.ResearchGapsFile
			},
			act: func(harness *ablationGapHarness) error {
				_, err := harness.ablated.AnalyzeGaps(context.Background())
				return err
			},
			expectedExitCode: sharederrors.ExitCodeInternalError,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var savingError *researcherrors.ErrSavingResearch
				if !errors.As(err, &savingError) || savingError.FileName != researchrepositories.ResearchGapsFile {
					t.Errorf("expected ErrSavingResearch for gaps.json, got %v", err)
				}
			},
		},
		{
			name: "DecideGaps when the state cannot be read",
			arrange: func(t *testing.T, harness *ablationGapHarness) {
				t.Helper()

				harness.startResearch(t)
				_, err := harness.ablated.LoadOrAnalyzeGaps(context.Background(), false)
				requireNoError(t, err, "writing the empty research")
				harness.phaseService.failing["CurrentState"] = testutil.ErrDiskFull
			},
			act: func(harness *ablationGapHarness) error {
				return harness.ablated.DecideGaps(newScriptedGapPrompter(map[string]string{}))
			},
			expectedExitCode: sharederrors.ExitCodeFor(testutil.ErrDiskFull),
			checkError: func(t *testing.T, err error) {
				t.Helper()

				if !errors.Is(err, testutil.ErrDiskFull) {
					t.Errorf("expected the CurrentState error unchanged, got %v", err)
				}
			},
		},
		{
			name: "saved gaps.json without reference.json",
			arrange: func(t *testing.T, harness *ablationGapHarness) {
				t.Helper()

				requireNoError(t, harness.researchRepository.SaveGaps(testutil.NewTestGapList(nil)), "seeding gaps.json")
			},
			act: func(harness *ablationGapHarness) error {
				_, err := harness.ablated.LoadOrAnalyzeGaps(context.Background(), false)
				return err
			},
			expectedExitCode: sharederrors.ExitCodeNotFound,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var notFoundError *researcherrors.ErrResearchArtifactNotFound
				if !errors.As(err, &notFoundError) || notFoundError.FileName != researchrepositories.ResearchReferenceFile {
					t.Errorf("expected ErrResearchArtifactNotFound for reference.json, got %v", err)
				}
			},
		},
		{
			name: "saved analysis with unreadable claims",
			arrange: func(t *testing.T, harness *ablationGapHarness) {
				t.Helper()

				harness.seedSavedAnalysis(t, nil)
				requireNoError(t, harness.store.MemoryFileStore.WriteFile(researchrepositories.ResearchClaimsFile, []byte("not json\n")), "corrupting claims.jsonl")
			},
			act: func(harness *ablationGapHarness) error {
				_, err := harness.ablated.LoadOrAnalyzeGaps(context.Background(), false)
				return err
			},
			expectedExitCode: sharederrors.ExitCodeInternalError,
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var loadingError *researcherrors.ErrLoadingResearch
				if !errors.As(err, &loadingError) || loadingError.FileName != researchrepositories.ResearchClaimsFile {
					t.Errorf("expected ErrLoadingResearch for claims.jsonl, got %v", err)
				}
			},
		},
		{
			name: "saved analysis when the state cannot be read",
			arrange: func(t *testing.T, harness *ablationGapHarness) {
				t.Helper()

				harness.seedSavedAnalysis(t, nil)
				harness.phaseService.failing["CurrentState"] = testutil.ErrDiskFull
			},
			act: func(harness *ablationGapHarness) error {
				_, err := harness.ablated.LoadOrAnalyzeGaps(context.Background(), false)
				return err
			},
			expectedExitCode: sharederrors.ExitCodeFor(testutil.ErrDiskFull),
			checkError: func(t *testing.T, err error) {
				t.Helper()

				if !errors.Is(err, testutil.ErrDiskFull) {
					t.Errorf("expected the CurrentState error unchanged, got %v", err)
				}
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newAblationGapHarness(t, gapTestOptions{})
			testCase.arrange(t, harness)
			gatesBefore := len(harness.gapGateRecords(t))

			err := testCase.act(harness)

			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			testCase.checkError(t, err)
			requireExitCode(t, err, testCase.expectedExitCode)
			if len(harness.gapGateRecords(t)) != gatesBefore {
				t.Errorf("expected no new gate, got %+v", harness.gapGateRecords(t))
			}
			harness.requireCoreNotCalled(t)
		})
	}
}
