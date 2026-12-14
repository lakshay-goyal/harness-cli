package bench_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	bench "harness_cli/internal/services/bench"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/pipeline"
	"harness_cli/internal/services/research"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/services/verify"
	"harness_cli/internal/testutil"
)

// ablationTestReason is the reason of every unknown-ablation error (S75 R02, R03, R05, R23).
const ablationTestReason = "must be one of no-research, l1-only"

// ablationTestBlockSuffix ends every verify block reason the l1-only wrapper writes (R21).
const ablationTestBlockSuffix = " (ablation l1-only): see the latest verify report"

// ablationTestVerifyAuditDetail is the audit detail of an l1-only verify decision (R20).
const ablationTestVerifyAuditDetail = "L2, L3, L4 skipped: ablation l1-only; verify_thresholds decided on mandatory layers L0, L1"

// ablationRequireInvalidAblation fails unless err is ErrInvalidInput for the field "ablation" (exit 2).
func ablationRequireInvalidAblation(t *testing.T, err error) {
	t.Helper()
	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
	if invalidInputError.Field != "ablation" || invalidInputError.Reason != ablationTestReason {
		t.Errorf("expected ablation: %s, got %s: %s", ablationTestReason, invalidInputError.Field, invalidInputError.Reason)
	}
	requireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
}

// ablationRequireNotAvailable fails unless err is ErrAblationNotAvailable naming the ablation and the missing part.
func ablationRequireNotAvailable(t *testing.T, err error, expectedAblation string, expectedMissing string) {
	t.Helper()
	var notAvailableError *bencherrors.ErrAblationNotAvailable
	if !errors.As(err, &notAvailableError) {
		t.Fatalf("expected ErrAblationNotAvailable, got %v", err)
	}
	if notAvailableError.Ablation != expectedAblation || notAvailableError.Missing != expectedMissing {
		t.Errorf("expected ablation %q missing %q, got %q missing %q", expectedAblation, expectedMissing, notAvailableError.Ablation, notAvailableError.Missing)
	}
	requireExitCode(t, err, sharederrors.ExitCodeInternalError)
}

// T01 (S75 R01, D01, D15, §4.1, §4.3): the closed list is exactly no-research then l1-only, with their
// descriptions; FindAblation, AblationNameList and CheckAblationName match names exactly.
func TestAblationsListIsClosedAndOrdered(t *testing.T) {
	expectedAblations := []benchmodels.Ablation{
		{Name: "no-research", Description: "no research facets or claims; research passes with zero gaps, recorded as ablated"},
		{Name: "l1-only", Description: "verify runs layers L0 and L1 only; the verify gate decides on L0 and L1, recorded as ablated"},
	}

	actualAblations := benchmodels.Ablations

	if !reflect.DeepEqual(actualAblations, expectedAblations) {
		t.Fatalf("expected ablations %+v, got %+v", expectedAblations, actualAblations)
	}
	if benchmodels.AblationNoResearch != "no-research" || benchmodels.AblationL1Only != "l1-only" || benchmodels.AblationMixed != "mixed" {
		t.Errorf("unexpected ablation name constants %q %q %q", benchmodels.AblationNoResearch, benchmodels.AblationL1Only, benchmodels.AblationMixed)
	}
	if benchmodels.ABCandidateLabelPrefix != "ab-candidate-" || benchmodels.AuditKindAblationApplied != "ablation_applied" || benchmodels.AblationNotePrefix != "ablated (" {
		t.Errorf("unexpected label, audit kind or note prefix: %q %q %q", benchmodels.ABCandidateLabelPrefix, benchmodels.AuditKindAblationApplied, benchmodels.AblationNotePrefix)
	}
	if benchmodels.VerifiedBasisFullLadder != "full_ladder" || benchmodels.VerifiedBasisAblatedMandatory != "ablated_mandatory_layers" {
		t.Errorf("unexpected verified basis constants %q %q", benchmodels.VerifiedBasisFullLadder, benchmodels.VerifiedBasisAblatedMandatory)
	}
	if shared.AblationNameList() != "no-research, l1-only" {
		t.Errorf("expected the name list %q, got %q", "no-research, l1-only", shared.AblationNameList())
	}
	for _, known := range expectedAblations {
		found, ok := shared.FindAblation(known.Name)
		if !ok || found != known {
			t.Errorf("expected FindAblation(%q) to find %+v, got %+v %t", known.Name, known, found, ok)
		}
		if err := shared.CheckAblationName(known.Name); err != nil {
			t.Errorf("expected %q to be a known ablation, got %v", known.Name, err)
		}
	}
	if err := shared.CheckAblationName(""); err != nil {
		t.Errorf("expected a blank ablation to mean none, got %v", err)
	}
	for _, unknown := range []string{"", "No-Research", " no-research", "l1-only ", "no‑research", "no-tests", "mixed"} {
		if _, ok := shared.FindAblation(unknown); ok {
			t.Errorf("expected FindAblation(%q) to find nothing", unknown)
		}
	}
	for _, unknown := range []string{"No-Research", " no-research", "no‑research", "   ", "mixed"} {
		ablationRequireInvalidAblation(t, shared.CheckAblationName(unknown))
	}
}

// T05 (S75 R11, §4.2; row 16b): ablation_applied is the 13th and last S07 event type, listed once, and its data
// encodes with the keys "ablation" and "description".
func TestAblationAppliedIsAValidEventType(t *testing.T) {
	data := eventadapters.AblationAppliedData{Ablation: "no-research", Description: "no research facets or claims; research passes with zero gaps, recorded as ablated"}

	encoded, err := json.Marshal(data)

	if err != nil {
		t.Fatalf("expected the data to encode, got %v", err)
	}
	expectedJSON := `{"ablation":"no-research","description":"no research facets or claims; research passes with zero gaps, recorded as ablated"}`
	if string(encoded) != expectedJSON {
		t.Errorf("expected %s, got %s", expectedJSON, encoded)
	}
	if eventadapters.EventTypeAblationApplied != "ablation_applied" {
		t.Errorf("expected the type ablation_applied, got %q", eventadapters.EventTypeAblationApplied)
	}
	if len(eventadapters.EventTypes) != 13 || eventadapters.EventTypes[12] != eventadapters.EventTypeAblationApplied {
		t.Fatalf("expected 13 event types ending in ablation_applied, got %v", eventadapters.EventTypes)
	}
	seen := map[string]bool{}
	for _, eventType := range eventadapters.EventTypes {
		if seen[eventType] {
			t.Errorf("event type %q is listed twice", eventType)
		}
		seen[eventType] = true
	}
}

// T06 (S75 R06, D14; finder E06, E07, E14): WithAblationArgument puts "--ablation <name>" right after "exec",
// returns an equal copy for a blank name, never changes its input (even one with spare capacity), never panics
// on a short argv, and leaves goal text after "--" alone.
func TestWithAblationArgumentInsertsAfterExec(t *testing.T) {
	childArgv := []string{"/usr/local/bin/forge", "exec", "--json", "--persona", "/work/p/persona.yaml", "--stop-after", "simulate", "--", "Find remote Go jobs every morning"}
	testCases := []struct {
		name     string
		argv     []string
		ablation string
		expected []string
	}{
		{
			name:     "l1-only after exec",
			argv:     childArgv,
			ablation: "l1-only",
			expected: []string{"/usr/local/bin/forge", "exec", "--ablation", "l1-only", "--json", "--persona", "/work/p/persona.yaml", "--stop-after", "simulate", "--", "Find remote Go jobs every morning"},
		},
		{
			name:     "no-research after exec",
			argv:     []string{"forge", "exec", "--json", "--", "goal"},
			ablation: "no-research",
			expected: []string{"forge", "exec", "--ablation", "no-research", "--json", "--", "goal"},
		},
		{
			name:     "blank gives an equal copy",
			argv:     childArgv,
			ablation: "",
			expected: childArgv,
		},
		{
			name:     "a goal that starts with --ablation stays one goal element (finder E06)",
			argv:     []string{"forge", "exec", "--json", "--", "--ablation no-research please"},
			ablation: "l1-only",
			expected: []string{"forge", "exec", "--ablation", "l1-only", "--json", "--", "--ablation no-research please"},
		},
		{
			name:     "a persona path with spaces stays one element (finder E21)",
			argv:     []string{"forge", "exec", "--persona", "/work/my project/persona.yaml"},
			ablation: "l1-only",
			expected: []string{"forge", "exec", "--ablation", "l1-only", "--persona", "/work/my project/persona.yaml"},
		},
		{
			name:     "argv of exactly forge exec",
			argv:     []string{"forge", "exec"},
			ablation: "l1-only",
			expected: []string{"forge", "exec", "--ablation", "l1-only"},
		},
		{
			name:     "argv of one element gets the flag at its end (finder E07)",
			argv:     []string{"forge"},
			ablation: "l1-only",
			expected: []string{"forge", "--ablation", "l1-only"},
		},
		{
			name:     "nil argv gets only the flag (finder E07)",
			argv:     nil,
			ablation: "l1-only",
			expected: []string{"--ablation", "l1-only"},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			original := append([]string(nil), testCase.argv...)

			actual := bench.WithAblationArgument(testCase.argv, testCase.ablation)

			if !reflect.DeepEqual(actual, testCase.expected) {
				t.Errorf("expected %q, got %q", testCase.expected, actual)
			}
			if !reflect.DeepEqual(testCase.argv, original) && (len(original) != 0 || len(testCase.argv) != 0) {
				t.Errorf("expected the input to stay %q, got %q", original, testCase.argv)
			}
			if len(actual) > 0 && len(testCase.argv) > 0 {
				actual[0] = "changed"
				if testCase.argv[0] == "changed" {
					t.Error("expected a new slice, but the result shares the input's array")
				}
			}
		})
	}
	t.Run("an input with spare capacity is never written into (finder E14)", func(t *testing.T) {
		roomyArgv := make([]string, 4, 16)
		copy(roomyArgv, []string{"forge", "exec", "--json", "goal"})
		spare := roomyArgv[:6]

		first := bench.WithAblationArgument(roomyArgv, "l1-only")
		second := bench.WithAblationArgument(roomyArgv, "no-research")

		if !reflect.DeepEqual(roomyArgv, []string{"forge", "exec", "--json", "goal"}) || spare[4] != "" || spare[5] != "" {
			t.Errorf("expected the input and its spare room untouched, got %q / %q", roomyArgv, spare)
		}
		if first[3] != "l1-only" || second[3] != "no-research" {
			t.Errorf("expected two independent results, got %q and %q", first, second)
		}
	})
}

// T07 (S75 R04, §4.3): the candidate label is "ab-candidate" without an ablation and "ab-candidate-<name>" with
// one, and every label passes S67's run label rule.
func TestABCandidateLabelNamesTheAblation(t *testing.T) {
	testCases := []struct {
		ablation string
		expected string
	}{
		{ablation: "", expected: "ab-candidate"},
		{ablation: "no-research", expected: "ab-candidate-no-research"},
		{ablation: "l1-only", expected: "ab-candidate-l1-only"},
	}

	for _, testCase := range testCases {
		t.Run("ablation ["+testCase.ablation+"]", func(t *testing.T) {
			label := bench.ABCandidateLabel(testCase.ablation)

			if label != testCase.expected {
				t.Errorf("expected label %q, got %q", testCase.expected, label)
			}
			if !bench.BenchRunnerLabelPattern.MatchString(label) {
				t.Errorf("expected %q to pass the S67 label rule", label)
			}
		})
	}
}

// T08 (S75 R19, R22, E17; finder E35): CapVerifyTopLayer turns "", L2, L3 and L4 into L1, keeps L0 and L1, keeps
// values it does not know (L9, lower case) for the S54 request rule to refuse, and never changes another field.
func TestCapVerifyTopLayerCapsAtL1(t *testing.T) {
	testCases := []struct {
		topLayer string
		expected string
	}{
		{topLayer: "", expected: "L1"},
		{topLayer: "L4", expected: "L1"},
		{topLayer: "L3", expected: "L1"},
		{topLayer: "L2", expected: "L1"},
		{topLayer: "L1", expected: "L1"},
		{topLayer: "L0", expected: "L0"},
		{topLayer: "L9", expected: "L9"},
		{topLayer: "l2", expected: "l2"},
	}

	for _, testCase := range testCases {
		t.Run("top layer ["+testCase.topLayer+"]", func(t *testing.T) {
			request := requests.VerifyRequest{TopLayer: testCase.topLayer, NodeID: "draft_post", K: 3, Full: true, ScopedNodeIDs: []string{"draft_post", "publish"}}

			capped := bench.CapVerifyTopLayer(request)

			expected := request
			expected.TopLayer = testCase.expected
			if !reflect.DeepEqual(capped, expected) {
				t.Errorf("expected %+v, got %+v", expected, capped)
			}
			if request.TopLayer != testCase.topLayer {
				t.Errorf("expected the input to keep top layer %q, got %q", testCase.topLayer, request.TopLayer)
			}
		})
	}
}

// T09 (S75 R12): the no-research facet wrapper runs no facet and calls no agent, logs "ablation applied" and returns
// an empty, non-nil claim list; ResetFacets passes through to the wrapped service with its error.
func TestNoResearchFacetServiceRunsNoFacet(t *testing.T) {
	log := &ablationCallLog{}
	inner := &ablationFakeResearchFacetService{log: log, resetError: testutil.ErrDiskFull}
	logger, logOutput := ablationTestLogger()
	var facetService research.ResearchFacetService = &bench.ResearchSkippingFacetService{Inner: inner, Logger: logger}

	claims, runError := facetService.RunFacets(context.Background(), pipelineSignedIntent())
	resetError := facetService.ResetFacets()

	if runError != nil {
		t.Fatalf("expected no error, got %v", runError)
	}
	if claims == nil || len(claims) != 0 {
		t.Errorf("expected an empty, non-nil claim list, got %#v", claims)
	}
	if log.has("RunFacets") {
		t.Error("expected the wrapped RunFacets never to be called")
	}
	if !log.has("ResetFacets") || !errors.Is(resetError, testutil.ErrDiskFull) {
		t.Errorf("expected ResetFacets to pass through with its error, got calls %v and %v", log.calls, resetError)
	}
	ablationRequireLogLine(t, logOutput, "level=INFO", `msg="ablation applied"`, "ablation=no-research", "skipped=research_facets")
}

// T10 (S75 R19, R20, E14, E17): a passing l1-only verify starts verify, runs the wrapped loop capped at L1, then
// writes the audit entry, the ablated gate and completes verify, in that order, with the exact texts; when one of
// the three calls fails its error is returned and the later calls are not made.
func TestL1OnlyFixLoopPassDecidesTheGateOnMandatoryLayers(t *testing.T) {
	t.Run("pass on L0 and L1", func(t *testing.T) {
		log := &ablationCallLog{}
		phaseService := newAblationRecordingPhaseService(log, nil)
		report := ablationPassedReport(verifymodels.VerdictPass, "L0", "L1")
		inner := &ablationFakeFixLoopService{log: log, report: report}
		logger, logOutput := ablationTestLogger()
		var fixLoop verify.FixLoopService = &bench.L1OnlyFixLoopService{Inner: inner, PhaseService: phaseService, Logger: logger}
		request := requests.VerifyRequest{TopLayer: "", K: 3, Full: true}

		actualReport, blocked, err := fixLoop.VerifyUntilGreen(context.Background(), request)

		if err != nil || blocked != nil || actualReport != report {
			t.Fatalf("expected the wrapped report and no error, got %v %v %v", actualReport, blocked, err)
		}
		expectedCalls := []string{"StartPhase(verify)", "VerifyUntilGreen", "AppendAudit(ablation_applied)", "RecordGate(verify_thresholds)", "CompletePhase(verify)"}
		if !reflect.DeepEqual(log.calls, expectedCalls) {
			t.Errorf("expected calls %v, got %v", expectedCalls, log.calls)
		}
		expectedRequest := requests.VerifyRequest{TopLayer: "L1", K: 3, Full: true}
		if len(inner.verifyRequests) != 1 || !reflect.DeepEqual(inner.verifyRequests[0], expectedRequest) {
			t.Errorf("expected the wrapped request %+v, got %+v", expectedRequest, inner.verifyRequests)
		}
		expectedAudit := sharedmodels.AuditEntry{Kind: "ablation_applied", Subject: "verify", Detail: ablationTestVerifyAuditDetail, By: "forge"}
		if len(phaseService.audits) != 1 || phaseService.audits[0].Kind != expectedAudit.Kind || phaseService.audits[0].Subject != expectedAudit.Subject ||
			phaseService.audits[0].Detail != expectedAudit.Detail || phaseService.audits[0].By != expectedAudit.By {
			t.Errorf("expected audit %+v, got %+v", expectedAudit, phaseService.audits)
		}
		expectedGate := sharedmodels.GateRecord{Gate: sharedmodels.GateVerifyThresholds, Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderVerifier,
			Note: "ablated (l1-only): verdict pass on mandatory layers L0, L1; L2, L3, L4 skipped (ablation)"}
		if len(phaseService.gates) != 1 || phaseService.gates[0].Gate != expectedGate.Gate || phaseService.gates[0].Decision != expectedGate.Decision ||
			phaseService.gates[0].DecidedBy != expectedGate.DecidedBy || phaseService.gates[0].Note != expectedGate.Note {
			t.Errorf("expected gate %+v, got %+v", expectedGate, phaseService.gates)
		}
		ablationRequireLogLine(t, logOutput, "level=INFO", `msg="ablation applied"`, "ablation=l1-only", "top_layer=L1")
	})

	t.Run("pass_with_warnings on the fast path names only L0 (E17)", func(t *testing.T) {
		log := &ablationCallLog{}
		phaseService := newAblationRecordingPhaseService(log, nil)
		inner := &ablationFakeFixLoopService{log: log, report: ablationPassedReport(verifymodels.VerdictPassWithWarnings, "L0")}
		var fixLoop verify.FixLoopService = &bench.L1OnlyFixLoopService{Inner: inner, PhaseService: phaseService, Logger: testutil.DiscardLogger()}

		_, _, err := fixLoop.VerifyUntilGreen(context.Background(), requests.VerifyRequest{TopLayer: "L4"})

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		expectedNote := "ablated (l1-only): verdict pass_with_warnings on mandatory layers L0; L2, L3, L4 skipped (ablation)"
		if len(phaseService.gates) != 1 || phaseService.gates[0].Note != expectedNote {
			t.Errorf("expected the note %q, got %+v", expectedNote, phaseService.gates)
		}
		if !log.has("CompletePhase(verify)") {
			t.Errorf("expected verify completed, got %v", log.calls)
		}
	})

	failureCases := []struct {
		name          string
		failingMethod string
		expectedCalls []string
	}{
		{name: "AppendAudit fails", failingMethod: "AppendAudit",
			expectedCalls: []string{"StartPhase(verify)", "VerifyUntilGreen", "AppendAudit(ablation_applied)"}},
		{name: "RecordGate fails", failingMethod: "RecordGate",
			expectedCalls: []string{"StartPhase(verify)", "VerifyUntilGreen", "AppendAudit(ablation_applied)", "RecordGate(verify_thresholds)"}},
		{name: "CompletePhase fails", failingMethod: "CompletePhase",
			expectedCalls: []string{"StartPhase(verify)", "VerifyUntilGreen", "AppendAudit(ablation_applied)", "RecordGate(verify_thresholds)", "CompletePhase(verify)"}},
	}
	for _, testCase := range failureCases {
		t.Run(testCase.name, func(t *testing.T) {
			log := &ablationCallLog{}
			phaseService := newAblationRecordingPhaseService(log, nil)
			phaseService.failing[testCase.failingMethod] = testutil.ErrDiskFull
			report := ablationPassedReport(verifymodels.VerdictPass, "L0", "L1")
			inner := &ablationFakeFixLoopService{log: log, report: report}
			logger, logOutput := ablationTestLogger()
			var fixLoop verify.FixLoopService = &bench.L1OnlyFixLoopService{Inner: inner, PhaseService: phaseService, Logger: logger}

			actualReport, _, err := fixLoop.VerifyUntilGreen(context.Background(), requests.VerifyRequest{})

			if !errors.Is(err, testutil.ErrDiskFull) {
				t.Errorf("expected the %s error, got %v", testCase.failingMethod, err)
			}
			ablationRequireLogLine(t, logOutput, "level=ERROR", "ablation=l1-only", testutil.ErrDiskFull.Error())
			if actualReport != report {
				t.Errorf("expected the wrapped report back, got %v", actualReport)
			}
			if !reflect.DeepEqual(log.calls, testCase.expectedCalls) {
				t.Errorf("expected calls %v, got %v", testCase.expectedCalls, log.calls)
			}
		})
	}
}

// T11 (S75 R21, E15, E16, E26; finder E36): a failing, blocked or erroring l1-only verify appends the audit entry
// when a report came back and blocks verify with "<verdict or error code> (ablation l1-only): …"; it never records
// a gate, returns the wrapped results unchanged, only logs a BlockPhase failure, and a cancellation changes no phase.
func TestL1OnlyFixLoopFailureBlocksVerify(t *testing.T) {
	exhaustedError := verifyerrors.NewErrFixBudgetExhausted(".forge/reports/blocked.json", "tries_exhausted", "publish", "L1", "status 200", 3)
	notFoundError := verifyerrors.NewErrVerifyInputMissing("intent.yaml")
	saveError := sharederrors.NewErrSavingProject(testutil.ErrDiskFull)
	blockedReport := &verifymodels.BlockedReport{SchemaVersion: 1, StopReason: "tries_exhausted", Layer: "L1"}
	testCases := []struct {
		name                string
		report              *verifymodels.VerifyReport
		blocked             *verifymodels.BlockedReport
		innerError          error
		blockPhaseError     error
		expectedBlockReason string // "" = BlockPhase not called; "*" = called with any reason ending in the suffix
		expectedAudit       bool
	}{
		{name: "fail after the fix loop (E15)", report: ablationPassedReport(verifymodels.VerdictFail, "L0", "L1"), blocked: blockedReport, innerError: exhaustedError,
			expectedBlockReason: "fail" + ablationTestBlockSuffix, expectedAudit: true},
		{name: "blocked verdict without an error", report: ablationPassedReport(verifymodels.VerdictBlocked, "L0", "L1"),
			expectedBlockReason: "blocked" + ablationTestBlockSuffix, expectedAudit: true},
		{name: "error verdict without an error", report: ablationPassedReport(verifymodels.VerdictError, "L0", "L1"),
			expectedBlockReason: "error" + ablationTestBlockSuffix, expectedAudit: true},
		{name: "no report and exit 3 (E26)", innerError: notFoundError,
			expectedBlockReason: "verify_input_missing" + ablationTestBlockSuffix, expectedAudit: false},
		{name: "pass report but the save failed (E26)", report: ablationPassedReport(verifymodels.VerdictPass, "L0", "L1"), innerError: saveError,
			expectedBlockReason: "pass" + ablationTestBlockSuffix, expectedAudit: true},
		{name: "BlockPhase fails and is only logged", report: ablationPassedReport(verifymodels.VerdictFail, "L0", "L1"), blocked: blockedReport, innerError: exhaustedError,
			blockPhaseError: testutil.ErrDiskFull, expectedBlockReason: "fail" + ablationTestBlockSuffix, expectedAudit: true},
		{name: "no report and no error never panics (finder E36)",
			expectedBlockReason: "*", expectedAudit: false},
		{name: "context cancelled (E16)", innerError: context.Canceled},
		{name: "deadline exceeded", innerError: context.DeadlineExceeded},
		{name: "exit 10 error", report: ablationPassedReport(verifymodels.VerdictFail, "L0"), innerError: verifyerrors.NewErrVerificationCancelled(errors.New("stopped"))},
		{name: "wrapped cancellation (finder E36)", innerError: fmt.Errorf("verify stopped: %w", context.Canceled)},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			log := &ablationCallLog{}
			phaseService := newAblationRecordingPhaseService(log, nil)
			if testCase.blockPhaseError != nil {
				phaseService.failing["BlockPhase"] = testCase.blockPhaseError
			}
			inner := &ablationFakeFixLoopService{log: log, report: testCase.report, blocked: testCase.blocked, err: testCase.innerError}
			logger, logOutput := ablationTestLogger()
			var fixLoop verify.FixLoopService = &bench.L1OnlyFixLoopService{Inner: inner, PhaseService: phaseService, Logger: logger}

			actualReport, actualBlocked, err := fixLoop.VerifyUntilGreen(context.Background(), requests.VerifyRequest{})

			if actualReport != testCase.report || actualBlocked != testCase.blocked || !errors.Is(err, testCase.innerError) {
				t.Errorf("expected the wrapped results unchanged, got %v %v %v", actualReport, actualBlocked, err)
			}
			if len(phaseService.gates) != 0 || log.has("CompletePhase(verify)") {
				t.Errorf("expected no gate and verify not completed, got %v", log.calls)
			}
			if testCase.expectedAudit != log.has("AppendAudit(ablation_applied)") {
				t.Errorf("expected audit written = %t, got calls %v", testCase.expectedAudit, log.calls)
			}
			switch testCase.expectedBlockReason {
			case "":
				if !reflect.DeepEqual(log.calls, []string{"StartPhase(verify)", "VerifyUntilGreen"}) {
					t.Errorf("expected no phase call after the wrapped loop, got %v", log.calls)
				}
			case "*":
				if len(phaseService.blockReasons) != 1 || !strings.HasSuffix(phaseService.blockReasons[0], ablationTestBlockSuffix) {
					t.Errorf("expected verify blocked once with the ablation reason, got %q", phaseService.blockReasons)
				}
			default:
				if len(phaseService.blockReasons) != 1 || phaseService.blockReasons[0] != testCase.expectedBlockReason {
					t.Errorf("expected block reason %q, got %q", testCase.expectedBlockReason, phaseService.blockReasons)
				}
			}
			if testCase.blockPhaseError != nil {
				ablationRequireLogLine(t, logOutput, "level=WARN")
			}
		})
	}
}

// T12 (S75 R19, E18): when StartPhase(verify) fails (build not passed, exit 5) its error is returned unchanged
// and the wrapped loop is never called.
func TestL1OnlyFixLoopReturnsStartPhaseErrorsUnchanged(t *testing.T) {
	log := &ablationCallLog{}
	phaseService := newAblationRecordingPhaseService(log, nil)
	startError := sharederrors.NewErrPhaseOutOfOrder("verify", "build", "pending")
	phaseService.failing["StartPhase"] = startError
	inner := &ablationFakeFixLoopService{log: log, report: ablationPassedReport(verifymodels.VerdictPass, "L0", "L1")}
	logger, logOutput := ablationTestLogger()
	var fixLoop verify.FixLoopService = &bench.L1OnlyFixLoopService{Inner: inner, PhaseService: phaseService, Logger: logger}

	report, blocked, err := fixLoop.VerifyUntilGreen(context.Background(), requests.VerifyRequest{})

	if !errors.Is(err, startError) {
		t.Errorf("expected the StartPhase error unchanged, got %v", err)
	}
	ablationRequireLogLine(t, logOutput, "level=ERROR", "ablation=l1-only")
	requireExitCode(t, err, sharederrors.ExitCodeGateNotPassed)
	if report != nil || blocked != nil {
		t.Errorf("expected no report, got %v %v", report, blocked)
	}
	if !reflect.DeepEqual(log.calls, []string{"StartPhase(verify)"}) {
		t.Errorf("expected only StartPhase, got %v", log.calls)
	}
}

// T13 (S75 R22): RunFixLoop passes a copy whose Verify is capped at L1 (other fields kept) and returns the wrapped
// outcome and error unchanged, with no phase call.
func TestL1OnlyRunFixLoopCapsTheVerifyRequestOnly(t *testing.T) {
	log := &ablationCallLog{}
	phaseService := newAblationRecordingPhaseService(log, nil)
	expectedOutcome := verify.FixLoopOutcome{TriesUsed: 2, MaxTries: 4, TokensUsed: 900}
	inner := &ablationFakeFixLoopService{log: log, outcome: expectedOutcome, fixLoopError: testutil.ErrDiskFull}
	var fixLoop verify.FixLoopService = &bench.L1OnlyFixLoopService{Inner: inner, PhaseService: phaseService, Logger: testutil.DiscardLogger()}
	request := verify.FixLoopRequest{Verify: requests.VerifyRequest{TopLayer: "L3", NodeID: "publish", K: 2}, MaxTries: 4}

	outcome, err := fixLoop.RunFixLoop(context.Background(), request)

	if !reflect.DeepEqual(outcome, expectedOutcome) || !errors.Is(err, testutil.ErrDiskFull) {
		t.Errorf("expected the wrapped outcome and error, got %+v %v", outcome, err)
	}
	expectedRequest := verify.FixLoopRequest{Verify: requests.VerifyRequest{TopLayer: "L1", NodeID: "publish", K: 2}, MaxTries: 4}
	if len(inner.fixLoopRequests) != 1 || !reflect.DeepEqual(inner.fixLoopRequests[0], expectedRequest) {
		t.Errorf("expected the wrapped request %+v, got %+v", expectedRequest, inner.fixLoopRequests)
	}
	if request.Verify.TopLayer != "L3" {
		t.Errorf("expected the caller's request unchanged, got %q", request.Verify.TopLayer)
	}
	if !reflect.DeepEqual(log.calls, []string{"RunFixLoop"}) {
		t.Errorf("expected no phase call, got %v", log.calls)
	}
}

// ablationRequireSameService fails when two interface values are not the same instance.
func ablationRequireSameService(t *testing.T, field string, actual any, expected any) {
	t.Helper()
	if actual != expected {
		t.Errorf("expected %s to stay the same instance, got %v", field, actual)
	}
}

// ablationRequireUnchangedFields checks every PipelineDependencies field S75 never replaces (R23, R35).
func ablationRequireUnchangedFields(t *testing.T, actual pipeline.PipelineDependencies, expected pipeline.PipelineDependencies) {
	t.Helper()
	ablationRequireSameService(t, "ProjectService", actual.ProjectService, expected.ProjectService)
	ablationRequireSameService(t, "PhaseService", actual.PhaseService, expected.PhaseService)
	ablationRequireSameService(t, "IntentService", actual.IntentService, expected.IntentService)
	ablationRequireSameService(t, "IntakeService", actual.IntakeService, expected.IntakeService)
	ablationRequireSameService(t, "ResearchRepository", actual.ResearchRepository, expected.ResearchRepository)
	ablationRequireSameService(t, "QuoteVerifierService", actual.QuoteVerifierService, expected.QuoteVerifierService)
	ablationRequireSameService(t, "BuildService", actual.BuildService, expected.BuildService)
	ablationRequireSameService(t, "SimulationService", actual.SimulationService, expected.SimulationService)
	ablationRequireSameService(t, "AcceptanceService", actual.AcceptanceService, expected.AcceptanceService)
	ablationRequireSameService(t, "EventLog", actual.EventLog, expected.EventLog)
	ablationRequireSameService(t, "RandomSource", actual.RandomSource, expected.RandomSource)
	if actual.Logger != expected.Logger {
		t.Error("expected the same logger")
	}
	if actual.Clock == nil || !actual.Clock().Equal(expected.Clock()) {
		t.Error("expected the same clock")
	}
}

// T14 (S75 R23, R35, E25): no-research replaces exactly the facet, gap, design and fix-loop services; l1-only
// replaces only the fix loop with the L1 wrapper; every other field is the same value; a blank or unknown name is
// exit 2 and a missing no-research service is ErrAblationNotAvailable (exit 1).
func TestAblatedPipelineDependenciesReplacesOnlyNamedServices(t *testing.T) {
	fixture := newPipelineTestFixture(t)
	log := &ablationCallLog{}
	normalFixLoop := &ablationFakeFixLoopService{log: log}
	dependencies := fixture.dependencies()
	dependencies.FixLoopService = normalFixLoop
	noResearch := bench.NoResearchServices{
		GapService:     &pipelineFakeGapService{fixture: fixture},
		DesignService:  &pipelineFakeDesignService{fixture: fixture},
		FixLoopService: &ablationFakeFixLoopService{log: &ablationCallLog{}},
	}

	t.Run("no-research", func(t *testing.T) {
		ablated, err := bench.AblatedPipelineDependencies(dependencies, benchmodels.AblationNoResearch, noResearch)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		ablationRequireUnchangedFields(t, ablated, dependencies)
		ablationRequireSameService(t, "GapService", ablated.GapService, noResearch.GapService)
		ablationRequireSameService(t, "DesignService", ablated.DesignService, noResearch.DesignService)
		ablationRequireSameService(t, "FixLoopService", ablated.FixLoopService, noResearch.FixLoopService)
		if ablated.ResearchFacetService == nil || ablated.ResearchFacetService == dependencies.ResearchFacetService {
			t.Fatal("expected the facet service replaced by the research-skipping wrapper")
		}
		claims, runError := ablated.ResearchFacetService.RunFacets(context.Background(), pipelineSignedIntent())
		resetError := ablated.ResearchFacetService.ResetFacets()
		if runError != nil || len(claims) != 0 || len(fixture.researchFacetService.intentsGiven) != 0 {
			t.Errorf("expected no facet run, got %v %v (inner calls %d)", claims, runError, len(fixture.researchFacetService.intentsGiven))
		}
		if resetError != nil || fixture.researchFacetService.resetCallCount != 1 {
			t.Errorf("expected ResetFacets to reach the wrapped service once, got %v (count %d)", resetError, fixture.researchFacetService.resetCallCount)
		}
		if dependencies.FixLoopService != normalFixLoop || dependencies.GapService != fixture.gapService {
			t.Error("expected the caller's dependencies unchanged")
		}
	})

	t.Run("l1-only", func(t *testing.T) {
		ablated, err := bench.AblatedPipelineDependencies(dependencies, benchmodels.AblationL1Only, bench.NoResearchServices{})

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		ablationRequireUnchangedFields(t, ablated, dependencies)
		ablationRequireSameService(t, "ResearchFacetService", ablated.ResearchFacetService, dependencies.ResearchFacetService)
		ablationRequireSameService(t, "GapService", ablated.GapService, dependencies.GapService)
		ablationRequireSameService(t, "DesignService", ablated.DesignService, dependencies.DesignService)
		if ablated.FixLoopService == nil || ablated.FixLoopService == dependencies.FixLoopService {
			t.Fatal("expected the fix loop replaced by the l1-only wrapper")
		}
		_, runError := ablated.FixLoopService.RunFixLoop(context.Background(), verify.FixLoopRequest{Verify: requests.VerifyRequest{TopLayer: "L4"}, MaxTries: 3})
		if runError != nil || len(normalFixLoop.fixLoopRequests) != 1 || normalFixLoop.fixLoopRequests[0].Verify.TopLayer != "L1" {
			t.Errorf("expected the wrapper to send TopLayer L1 to the normal fix loop, got %+v %v", normalFixLoop.fixLoopRequests, runError)
		}
	})

	invalidNames := []string{"", "bogus", "No-Research", " l1-only"}
	for _, name := range invalidNames {
		t.Run("invalid name ["+name+"] (E25)", func(t *testing.T) {
			_, err := bench.AblatedPipelineDependencies(dependencies, name, noResearch)

			ablationRequireInvalidAblation(t, err)
		})
	}

	missingCases := []struct {
		name            string
		change          func(services *bench.NoResearchServices)
		expectedMissing string
	}{
		{name: "nil gap service", change: func(services *bench.NoResearchServices) { services.GapService = nil }, expectedMissing: "gap service"},
		{name: "nil design service (E25)", change: func(services *bench.NoResearchServices) { services.DesignService = nil }, expectedMissing: "design service"},
		{name: "nil fix loop service", change: func(services *bench.NoResearchServices) { services.FixLoopService = nil }, expectedMissing: "fix loop service"},
	}
	for _, testCase := range missingCases {
		t.Run(testCase.name, func(t *testing.T) {
			incomplete := noResearch
			testCase.change(&incomplete)

			_, err := bench.AblatedPipelineDependencies(dependencies, benchmodels.AblationNoResearch, incomplete)

			ablationRequireNotAvailable(t, err, benchmodels.AblationNoResearch, testCase.expectedMissing)
		})
	}
}

// T15 (S75 R24): NewAblatedPipelineServices builds one pipeline per ablation; run through RunPipeline, the
// no-research pipeline never calls the facet service and the l1-only pipeline sends TopLayer L1 after starting
// verify; a missing no-research service gives a nil map and ErrAblationNotAvailable.
func TestNewAblatedPipelineServicesBuildsOnePipelinePerAblation(t *testing.T) {
	settings := pipeline.PipelineSettings{ProjectDirectory: pipelineTestProjectDirectory}

	t.Run("two keys and the no-research pipeline runs no facet", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		noResearch := bench.NoResearchServices{GapService: fixture.gapService, DesignService: fixture.designService, FixLoopService: fixture.fixLoopService}

		pipelines, err := bench.NewAblatedPipelineServices(fixture.dependencies(), settings, noResearch)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if len(pipelines) != 2 || pipelines[benchmodels.AblationNoResearch] == nil || pipelines[benchmodels.AblationL1Only] == nil {
			t.Fatalf("expected one pipeline per ablation, got %v", pipelines)
		}
		_, runError := pipelines[benchmodels.AblationNoResearch].RunPipeline(context.Background(), pipelineNewRequest(sharedmodels.PhaseResearch), fixture.prompter, fixture.sink)
		if runError != nil {
			t.Fatalf("expected the no-research run to pass research, got %v", runError)
		}
		for _, call := range fixture.calls {
			if call == "RunFacets" {
				t.Errorf("expected no facet run, got calls %v", fixture.calls)
			}
		}
		if !reflect.DeepEqual(fixture.calls[len(fixture.calls)-2:], []string{"LoadOrAnalyzeGaps(false)", "DecideGaps"}) {
			t.Errorf("expected research to end with the gap service, got %v", fixture.calls)
		}
	})

	t.Run("the l1-only pipeline caps verify at L1", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		noResearch := bench.NoResearchServices{GapService: fixture.gapService, DesignService: fixture.designService, FixLoopService: fixture.fixLoopService}
		pipelines, err := bench.NewAblatedPipelineServices(fixture.dependencies(), settings, noResearch)
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		_, _ = pipelines[benchmodels.AblationL1Only].RunPipeline(context.Background(), pipelineNewRequest(""), fixture.prompter, fixture.sink)

		if len(fixture.fixLoopService.requests) != 1 || fixture.fixLoopService.requests[0].TopLayer != "L1" {
			t.Fatalf("expected one verify request capped at L1, got %+v", fixture.fixLoopService.requests)
		}
		verifyIndex := -1
		for index, call := range fixture.calls {
			if call == "VerifyUntilGreen" {
				verifyIndex = index
			}
		}
		if verifyIndex < 1 || fixture.calls[verifyIndex-1] != "StartPhase(verify)" {
			t.Errorf("expected StartPhase(verify) right before VerifyUntilGreen, got %v", fixture.calls)
		}
		if len(fixture.researchFacetService.intentsGiven) != 1 {
			t.Errorf("expected the l1-only pipeline to run research normally, got %d facet runs", len(fixture.researchFacetService.intentsGiven))
		}
	})

	t.Run("a nil design service gives no map", func(t *testing.T) {
		fixture := newPipelineTestFixture(t)
		noResearch := bench.NoResearchServices{GapService: fixture.gapService, FixLoopService: fixture.fixLoopService}

		pipelines, err := bench.NewAblatedPipelineServices(fixture.dependencies(), settings, noResearch)

		if pipelines != nil {
			t.Errorf("expected a nil map, got %v", pipelines)
		}
		ablationRequireNotAvailable(t, err, benchmodels.AblationNoResearch, "design service")
	})
}

// ablationPassPhase starts a phase, approves its gate as the user and completes it on a real phase service.
func ablationPassPhase(t *testing.T, phaseService shared.PhaseService, phase sharedmodels.ProjectPhase) {
	t.Helper()
	requireNoError(t, phaseService.StartPhase(phase), "starting "+string(phase))
	gate := sharedmodels.GateRecord{Gate: pipelineGateOf(phase), Decision: sharedmodels.GateDecisionApproved, DecidedBy: sharedmodels.GateDeciderUser}
	requireNoError(t, phaseService.RecordGate(gate), "approving the gate of "+string(phase))
	requireNoError(t, phaseService.CompletePhase(phase), "completing "+string(phase))
}

// ablationLatestGate returns the latest saved record of a gate.
func ablationLatestGate(t *testing.T, state *sharedmodels.ProjectState, gate sharedmodels.GateName) sharedmodels.GateRecord {
	t.Helper()
	for index := len(state.Gates) - 1; index >= 0; index-- {
		if state.Gates[index].Gate == gate {
			return state.Gates[index]
		}
	}
	t.Fatalf("no %s gate recorded", gate)
	return sharedmodels.GateRecord{}
}

// T16a (S75 R14, R20, D06, D08; finder E32): with the real S03 phase service on a memory store, the ablated
// DecideGaps passes research and the l1-only wrapper passes verify; the ablated gate notes are stored and the gate
// and audit times come from the injected clock in UTC.
func TestAblatedGatesPassWithTheRealPhaseService(t *testing.T) {
	store := newInitializedStore(t)
	phaseService := newTestPhaseService(store, testutil.FixedClock())
	ablationPassPhase(t, phaseService, sharedmodels.PhaseIntake)
	gapService, err := research.NewAblatedGapService(research.GapDependencies{
		PhaseService:       phaseService,
		IntentService:      &fakeGapIntentService{intent: gapTestIntent()},
		ResearchRepository: researchrepositories.NewResearchRepository(store),
		ProfileService:     newFakeGapProfileService(),
		CoreAdapter:        &fakeGapCoreAdapter{},
		EventSink:          &testutil.RecordingEventSink{},
	}, benchmodels.AblationNoResearch, testutil.DiscardLogger(), testutil.FixedClock())
	requireNoError(t, err, "building the ablated gap service")
	requireNoError(t, phaseService.StartPhase(sharedmodels.PhaseResearch), "starting research")
	_, err = gapService.LoadOrAnalyzeGaps(context.Background(), false)
	requireNoError(t, err, "writing the empty research")

	decideError := gapService.DecideGaps(newScriptedGapPrompter(map[string]string{}))
	ablationPassPhase(t, phaseService, sharedmodels.PhaseDesign)
	ablationPassPhase(t, phaseService, sharedmodels.PhaseBuild)
	inner := &ablationFakeFixLoopService{log: &ablationCallLog{}, report: ablationPassedReport(verifymodels.VerdictPass, "L0", "L1")}
	var fixLoop verify.FixLoopService = &bench.L1OnlyFixLoopService{Inner: inner, PhaseService: phaseService, Logger: testutil.DiscardLogger()}
	_, _, verifyError := fixLoop.VerifyUntilGreen(context.Background(), requests.VerifyRequest{})

	requireNoError(t, decideError, "deciding the ablated gaps")
	requireNoError(t, verifyError, "running the l1-only verify")
	state := loadStoredState(t, store)
	if state.Phases[sharedmodels.PhaseResearch].Status != sharedmodels.PhaseStatusPassed || state.Phases[sharedmodels.PhaseVerify].Status != sharedmodels.PhaseStatusPassed {
		t.Errorf("expected research and verify passed, got %s and %s", state.Phases[sharedmodels.PhaseResearch].Status, state.Phases[sharedmodels.PhaseVerify].Status)
	}
	researchGate := ablationLatestGate(t, state, sharedmodels.GateGapsAcknowledged)
	if researchGate.Note != "ablated (no-research): research skipped, zero gaps" || researchGate.DecidedBy != sharedmodels.GateDeciderVerifier {
		t.Errorf("expected the ablated research gate decided by the verifier, got %+v", researchGate)
	}
	verifyGate := ablationLatestGate(t, state, sharedmodels.GateVerifyThresholds)
	if verifyGate.Note != "ablated (l1-only): verdict pass on mandatory layers L0, L1; L2, L3, L4 skipped (ablation)" || verifyGate.DecidedBy != sharedmodels.GateDeciderVerifier {
		t.Errorf("expected the ablated verify gate decided by the verifier, got %+v", verifyGate)
	}
	if !researchGate.DecidedAt.Equal(testutil.FixedTime) || researchGate.DecidedAt.Location().String() != "UTC" {
		t.Errorf("expected the gate time %s in UTC, got %s", testutil.FixedTime, researchGate.DecidedAt)
	}
	ablationAudits := 0
	for _, entry := range listStoredAudit(t, store) {
		if entry.Kind != "ablation_applied" {
			continue
		}
		ablationAudits++
		if entry.By != "forge" || !entry.At.Equal(testutil.FixedTime) || entry.At.Location().String() != "UTC" {
			t.Errorf("expected an audit entry by forge at %s UTC, got %+v", testutil.FixedTime, entry)
		}
	}
	if ablationAudits != 2 {
		t.Errorf("expected two ablation_applied audit entries (research and verify), got %d", ablationAudits)
	}
}
