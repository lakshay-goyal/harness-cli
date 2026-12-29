package verify_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	verify "harness_cli/internal/services/verify"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/services/simulate"
	"harness_cli/internal/testutil"
)

// T11 (R01, R03, R04; spec E04, E05, E06; finder E10): bad input, a missing spec or intent, and an unknown node
// stop the run before any layer, save no report and leave the phase alone.
func TestRunVerificationReturnsInputErrorsBeforeAnyLayer(t *testing.T) {
	testCases := []struct {
		name         string
		request      requests.VerifyRequest
		arrange      func(t *testing.T, fixture *verifyLadderServiceFixture)
		expectedExit int
		checkError   func(t *testing.T, err error)
	}{
		{
			name: "bad layer shape", request: requests.VerifyRequest{TopLayer: "L9"}, expectedExit: sharederrors.ExitCodeInvalidInput,
			checkError: func(t *testing.T, err error) {
				t.Helper()
				verifyLadderRequireInvalidField(t, err, "layer")
			},
		},
		{
			name: "E04 unknown node", request: requests.VerifyRequest{NodeID: "ghost"}, expectedExit: sharederrors.ExitCodeInvalidInput,
			checkError: func(t *testing.T, err error) {
				t.Helper()
				verifyLadderRequireInvalidField(t, err, "node")
			},
		},
		{
			name: "unknown scoped node", request: requests.VerifyRequest{ScopedNodeIDs: []string{"draft", "ghost"}}, expectedExit: sharederrors.ExitCodeInvalidInput,
			checkError: func(t *testing.T, err error) {
				t.Helper()
				verifyLadderRequireInvalidField(t, err, "scoped_node_ids")
			},
		},
		{
			name: "E05 no spec.yaml", expectedExit: sharederrors.ExitCodeNotFound,
			arrange: func(t *testing.T, fixture *verifyLadderServiceFixture) {
				t.Helper()
				fixture.spec = nil
			},
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var notFoundError *designerrors.ErrSpecNotFound
				if !errors.As(err, &notFoundError) {
					t.Errorf("expected ErrSpecNotFound unchanged, got %v", err)
				}
			},
		},
		{
			name: "E06 no intent.yaml", expectedExit: sharederrors.ExitCodeNotFound,
			arrange: func(t *testing.T, fixture *verifyLadderServiceFixture) {
				t.Helper()
				fixture.intent = nil
			},
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var missingError *verifyerrors.ErrVerifyInputMissing
				if !errors.As(err, &missingError) {
					t.Errorf("expected ErrVerifyInputMissing, got %v", err)
				}
			},
		},
		{
			name: "spec hash fails", expectedExit: sharederrors.ExitCodeInvalidInput,
			arrange: func(t *testing.T, fixture *verifyLadderServiceFixture) {
				t.Helper()

				fixture.specHashError = designerrors.NewErrSpecUnhashable(errors.New("cannot encode the spec"))
			},
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var unhashableError *designerrors.ErrSpecUnhashable
				if !errors.As(err, &unhashableError) {
					t.Errorf("expected ErrSpecUnhashable unchanged, got %v", err)
				}
			},
		},
		{
			name: "corrupt intent.yaml", expectedExit: sharederrors.ExitCodeInternalError,
			arrange: func(t *testing.T, fixture *verifyLadderServiceFixture) {
				t.Helper()

				fixture.intent = nil
				if err := fixture.forgeStore.WriteFile("intent.yaml", []byte("goal: [unclosed\n")); err != nil {
					t.Fatalf("could not write intent.yaml: %v", err)
				}
			},
			checkError: func(t *testing.T, err error) {
				t.Helper()

				var decodeError *intakerepositories.IntentDecodeError
				if !errors.As(err, &decodeError) {
					t.Errorf("expected the IntentDecodeError unchanged, got %v", err)
				}
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newVerifyLadderServiceFixture(t)
			if testCase.arrange != nil {
				testCase.arrange(t, fixture)
			}

			_, err := fixture.run(t, testCase.request)

			if err == nil {
				t.Fatal("expected an error")
			}
			testCase.checkError(t, err)
			if sharederrors.ExitCodeFor(err) != testCase.expectedExit {
				t.Errorf("expected exit %d, got %d", testCase.expectedExit, sharederrors.ExitCodeFor(err))
			}
			if len(fixture.log.entries) != 0 {
				t.Errorf("expected no layer or phase call, got %v", fixture.log.entries)
			}
			if files := fixture.reportFiles(t); len(files) != 0 {
				t.Errorf("expected no report, got %v", files)
			}
		})
	}
}

// T12 (R05, D04; spec E07, E32; finder E06): only a full run starts the phase, before any layer; a partial run makes no phase call.
func TestRunVerificationStartsThePhaseOnlyOnFullRuns(t *testing.T) {
	t.Run("full runs start verify first", func(t *testing.T) {
		for _, request := range []requests.VerifyRequest{{}, {TopLayer: "L4"}, {ScopedNodeIDs: []string{"draft"}}} {
			fixture := newVerifyLadderServiceFixture(t)

			_, err := fixture.run(t, request)

			if err != nil {
				t.Fatalf("expected a passing run for %+v, got %v", request, err)
			}
			if len(fixture.log.entries) == 0 || fixture.log.entries[0] != "StartPhase verify" {
				t.Errorf("expected StartPhase verify first for %+v, got %v", request, fixture.log.entries)
			}
		}
	})

	t.Run("E07 build not passed", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		startError := sharederrors.NewErrPhaseOutOfOrder("verify", "build", "passed")
		fixture.phaseService.startError = startError

		_, err := fixture.run(t, requests.VerifyRequest{})

		if !errors.Is(err, startError) {
			t.Fatalf("expected the StartPhase error unchanged, got %v", err)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeGateNotPassed {
			t.Errorf("expected exit 5, got %d", sharederrors.ExitCodeFor(err))
		}
		if fixture.log.count("LintSpec") != 0 || len(fixture.reportFiles(t)) != 0 {
			t.Errorf("expected no layer and no report, got %v", fixture.log.entries)
		}
	})

	partialRequests := []requests.VerifyRequest{
		{TopLayer: "L1"},
		{TopLayer: "L3"},
		{NodeID: "fetch"},
		{ScopedNodeIDs: []string{"draft"}, TopLayer: "L1"},
	}
	for _, request := range partialRequests {
		t.Run(fmt.Sprintf("partial %+v", request), func(t *testing.T) {
			fixture := newVerifyLadderServiceFixture(t)

			_, err := fixture.run(t, request)

			if err != nil {
				t.Fatalf("expected a passing partial run, got %v", err)
			}
			if fixture.phaseService.phaseCalls != 0 {
				t.Errorf("expected no PhaseService call, got %v", fixture.log.entries)
			}
		})
	}
}

// T13 (R06, R07; spec E08, E09, E13, E20, E37): the ladder stops at the first mandatory layer that does not pass or warn.
func TestRunVerificationStopsTheLadderAtTheFirstLayerThatDoesNotPass(t *testing.T) {
	testCases := []struct {
		name            string
		arrange         func(fixture *verifyLadderServiceFixture)
		expectedLayers  []string
		stoppingLayer   string
		expectedNote    string
		expectedVerdict string
		expectedExit    int
		notCalled       string
	}{
		{
			name: "E08 L0 fail",
			arrange: func(fixture *verifyLadderServiceFixture) {
				fixture.lintService.report = verifyLadderLintReport(3, 0)
				fixture.lintService.err = designerrors.NewErrLintFailed("spec.yaml", 3)
			},
			expectedLayers: []string{"L0"}, stoppingLayer: "L0", expectedNote: "not run: L0 is fail",
			expectedVerdict: verifymodels.VerdictFail, expectedExit: sharederrors.ExitCodeCheckFailed, notCalled: "RunNodeTests",
		},
		{
			name: "E13 L1 unknown",
			arrange: func(fixture *verifyLadderServiceFixture) {
				fixture.spec.Nodes = append(fixture.spec.Nodes, designmodels.SpecNode{ID: "triage", Kind: designmodels.NodeKindAgent, Effects: designmodels.NodeEffectNone})
			},
			expectedLayers: []string{"L0", "L1"}, stoppingLayer: "L1", expectedNote: "not run: L1 is unknown",
			expectedVerdict: verifymodels.VerdictBlocked, expectedExit: sharederrors.ExitCodeBlocked, notCalled: "RunEdgeTests",
		},
		{
			name: "L2 fail",
			arrange: func(fixture *verifyLadderServiceFixture) {
				fixture.edgeTestService.layer = verifymodels.LayerResult{Status: sharedmodels.CheckStatusFail, Edges: []verifymodels.EdgeResult{
					{From: "fetch", To: "draft", Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{{Assertion: "schema", Message: "title missing"}}},
				}}
			},
			expectedLayers: []string{"L0", "L1", "L2"}, stoppingLayer: "L2", expectedNote: "not run: L2 is fail",
			expectedVerdict: verifymodels.VerdictFail, expectedExit: sharederrors.ExitCodeCheckFailed, notCalled: "Simulate",
		},
		{
			name: "E20 L3 error_infra",
			arrange: func(fixture *verifyLadderServiceFixture) {
				fixture.simulationService.err = verifyLadderNewExitCodeError(9, "node is missing")
			},
			expectedLayers: []string{"L0", "L1", "L2", "L3"}, stoppingLayer: "L3", expectedNote: "not run: L3 is error_infra",
			expectedVerdict: verifymodels.VerdictError, expectedExit: sharederrors.ExitCodeDependencyUnavailable, notCalled: "JudgeSimulation",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newVerifyLadderServiceFixture(t)
			testCase.arrange(fixture)

			outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

			if sharederrors.ExitCodeFor(err) != testCase.expectedExit {
				t.Fatalf("expected exit %d, got %d (%v)", testCase.expectedExit, sharederrors.ExitCodeFor(err), err)
			}
			if outcome.Report == nil {
				t.Fatal("expected the report with the error")
			}
			if !reflect.DeepEqual(verifyLadderLayerNames(outcome.Report), testCase.expectedLayers) {
				t.Errorf("expected layers %v, got %v", testCase.expectedLayers, verifyLadderLayerNames(outcome.Report))
			}
			if !verifyLadderHasNote(outcome.Report.Layers[testCase.stoppingLayer].Notes, testCase.expectedNote) {
				t.Errorf("expected note %q on %s, got %v", testCase.expectedNote, testCase.stoppingLayer, outcome.Report.Layers[testCase.stoppingLayer].Notes)
			}
			if outcome.Report.Verdict != testCase.expectedVerdict {
				t.Errorf("expected verdict %s, got %s", testCase.expectedVerdict, outcome.Report.Verdict)
			}
			if fixture.log.count(testCase.notCalled) != 0 {
				t.Errorf("expected %s not called, got %v", testCase.notCalled, fixture.log.entries)
			}
		})
	}
}

// T13 (R07; spec E08, E37): lint error findings become L0 failures, at most 20, with a note naming the total.
func TestRunVerificationTurnsLintErrorsIntoL0Failures(t *testing.T) {
	t.Run("E08 three errors", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.lintService.report = verifyLadderLintReport(3, 1)
		fixture.lintService.err = designerrors.NewErrLintFailed("spec.yaml", 3)

		outcome, _ := fixture.runWithReport(t, requests.VerifyRequest{})

		lintLayer := outcome.Report.Layers[verifymodels.LayerL0]
		if lintLayer.Status != sharedmodels.CheckStatusFail || lintLayer.Rules != 14 {
			t.Errorf("expected L0 fail with 14 rules, got %q %d", lintLayer.Status, lintLayer.Rules)
		}
		expectedFailures := []sharedmodels.CheckFailure{
			{Assertion: "L0-01", Message: "problem 1", NodeID: "fetch"},
			{Assertion: "L0-02", Message: "problem 2", NodeID: "fetch"},
			{Assertion: "L0-03", Message: "problem 3", NodeID: "fetch"},
		}
		if !reflect.DeepEqual(lintLayer.Failures, expectedFailures) {
			t.Errorf("expected %+v, got %+v", expectedFailures, lintLayer.Failures)
		}
		if len(fixture.phaseService.blockReasons) == 0 || !strings.HasPrefix(fixture.phaseService.blockReasons[0], "fail: see ") {
			t.Errorf("expected the phase blocked with a fail reason, got %v", fixture.phaseService.blockReasons)
		}
	})

	t.Run("E37 27 errors", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.lintService.report = verifyLadderLintReport(27, 0)
		fixture.lintService.err = designerrors.NewErrLintFailed("spec.yaml", 27)

		outcome, _ := fixture.runWithReport(t, requests.VerifyRequest{})

		lintLayer := outcome.Report.Layers[verifymodels.LayerL0]
		if len(lintLayer.Failures) != 20 {
			t.Errorf("expected 20 failures, got %d", len(lintLayer.Failures))
		}
		if !verifyLadderHasNote(lintLayer.Notes, "20 of 27 lint errors shown") {
			t.Errorf("expected the cap note, got %v", lintLayer.Notes)
		}
	})

	t.Run("E09 warnings only", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.lintService.report = verifyLadderLintReport(0, 2)

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if outcome.Report.Layers[verifymodels.LayerL0].Status != sharedmodels.CheckStatusWarn {
			t.Errorf("expected L0 warn, got %q", outcome.Report.Layers[verifymodels.LayerL0].Status)
		}
		if outcome.Report.Verdict != verifymodels.VerdictPassWithWarnings || fixture.log.count("ScoreMatrix") != 1 {
			t.Errorf("expected the ladder to go on to L4 and pass with warnings, got %s and %v", outcome.Report.Verdict, fixture.log.entries)
		}
	})
}

// 012 slice 8 review 2, R02: the text of every lint warning is a note of the L0 layer, so the verify report shows it.
func TestRunVerificationShowsTheTextOfEveryLintWarning(t *testing.T) {
	fixture := newVerifyLadderServiceFixture(t)
	fixture.lintService.report = verifyLadderLintReport(0, 0)
	fixture.lintService.report.Findings = []designmodels.LintFinding{
		{RuleID: "L0-17", Severity: designmodels.LintSeverityWarning, Path: "nodes[1].on_fail", Message: "the generated project ignores this text"},
		{RuleID: "L0-09", Severity: designmodels.LintSeverityWarning, Message: "second warning"},
	}

	outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	lintNotes := outcome.Report.Layers[verifymodels.LayerL0].Notes
	for _, expectedNote := range []string{"lint warning L0-17 nodes[1].on_fail: the generated project ignores this text", "lint warning L0-09: second warning"} {
		if !verifyLadderHasNote(lintNotes, expectedNote) {
			t.Errorf("expected the note %q, got %v", expectedNote, lintNotes)
		}
	}
}

// T14 (R08, R09, D07; spec E10, E11, E12): a read-only, low-blast spec takes the L0-only fast path on a full run.
func TestRunVerificationTakesTheFastPathForReadOnlyLowBlastSpecs(t *testing.T) {
	t.Run("E10 fast path", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.spec = verifyLadderReadOnlySpec()

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		for _, layerName := range []string{"L1", "L2", "L3", "L4"} {
			layer := outcome.Report.Layers[layerName]
			if layer.Status != sharedmodels.CheckStatusSkipped || !verifyLadderHasNote(layer.Notes, verify.VerifyNoteFastPath+verifyLadderEligibleReason) {
				t.Errorf("expected %s skipped with the fast-path note, got %+v", layerName, layer)
			}
		}
		if !reflect.DeepEqual(outcome.Report.MandatoryLayers, []string{"L0"}) || outcome.Report.Verdict != verifymodels.VerdictPass {
			t.Errorf("expected mandatory [L0] and pass, got %v %s", outcome.Report.MandatoryLayers, outcome.Report.Verdict)
		}
		for _, layerCall := range []string{"RunNodeTests", "EvaluateNode", "RunEdgeTests", "Simulate", "JudgeSimulation", "ScoreMatrix"} {
			if fixture.log.count(layerCall) != 0 {
				t.Errorf("expected %s not called on the fast path", layerCall)
			}
		}
		if !outcome.GateRecorded || fixture.log.count("RecordGate verify_thresholds") != 1 || fixture.log.count("CompletePhase verify") != 1 {
			t.Errorf("expected the gate approved and the phase completed, got %v", fixture.log.entries)
		}
	})

	t.Run("E11 --full runs the whole ladder", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.spec = verifyLadderReadOnlySpec()

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{Full: true})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if !reflect.DeepEqual(outcome.Report.MandatoryLayers, []string{"L0", "L1", "L2", "L3", "L4"}) {
			t.Errorf("expected every layer mandatory, got %v", outcome.Report.MandatoryLayers)
		}
		if fixture.log.count("RunNodeTests") != 1 || fixture.log.count("Simulate") != 1 || fixture.log.count("ScoreMatrix") != 1 {
			t.Errorf("expected the whole ladder, got %v", fixture.log.entries)
		}
	})

	t.Run("E12 an llm node is not eligible", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.spec = verifyLadderReadOnlySpec()
		fixture.spec.Nodes = append(fixture.spec.Nodes, designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, Effects: designmodels.NodeEffectNone})

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if outcome.Report.Layers[verifymodels.LayerL1].Status == sharedmodels.CheckStatusSkipped || fixture.log.count("Simulate") != 1 {
			t.Errorf("expected the whole ladder, got %v", fixture.log.entries)
		}
	})
}

// T31 (R05, R08, D03, D04; finder E07, E08): the fast path is only for full runs; a partial run runs exactly what it asked for.
func TestRunVerificationTakesTheFastPathOnlyOnFullRuns(t *testing.T) {
	t.Run("layer L1", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.spec = verifyLadderReadOnlySpec()

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{TopLayer: "L1"})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if fixture.log.count("RunNodeTests load,shape") != 1 {
			t.Errorf("expected L1 to run its nodes, got %v", fixture.log.entries)
		}
		if outcome.Report.Layers[verifymodels.LayerL1].Status == sharedmodels.CheckStatusSkipped {
			t.Errorf("expected L1 not skipped on a partial run")
		}
		if !reflect.DeepEqual(verifyLadderLayerNames(outcome.Report), []string{"L0", "L1"}) ||
			!reflect.DeepEqual(outcome.Report.MandatoryLayers, []string{"L0", "L1"}) {
			t.Errorf("expected layers and mandatory [L0 L1], got %v and %v", verifyLadderLayerNames(outcome.Report), outcome.Report.MandatoryLayers)
		}
	})

	t.Run("node shape", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.spec = verifyLadderReadOnlySpec()

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{NodeID: "shape"})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if !reflect.DeepEqual(fixture.nodeTestService.calls, [][]string{{"shape"}}) {
			t.Errorf("expected the runner to test shape only, got %v", fixture.nodeTestService.calls)
		}
		if node, found := verifyLadderFindNode(outcome.Report, "shape"); !found || node.Status != sharedmodels.CheckStatusPass {
			t.Errorf("expected shape tested and passing, got %+v", outcome.Report.Layers[verifymodels.LayerL1])
		}
	})

	t.Run("layer L0", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.spec = verifyLadderReadOnlySpec()

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{TopLayer: "L0"})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if !reflect.DeepEqual(verifyLadderLayerNames(outcome.Report), []string{"L0"}) {
			t.Errorf("expected only L0 in the report, got %v", verifyLadderLayerNames(outcome.Report))
		}
	})
}

// T15 (R10, R11, R12): L1 asks the runner for tested kinds, the llm and agent evals for their nodes, in spec order.
func TestRunVerificationBuildsL1FromRunnerAndEvalsInSpecOrder(t *testing.T) {
	t.Run("full run", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.spec.Nodes = append(fixture.spec.Nodes, designmodels.SpecNode{ID: "triage", Kind: designmodels.NodeKindAgent, Effects: designmodels.NodeEffectNone})
		fixture.trajectoryEvalService.resultsByID["triage"] = verifyLadderPassingNode("triage", designmodels.NodeKindAgent)

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{K: 3})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if !reflect.DeepEqual(fixture.nodeTestService.calls, [][]string{{"fetch", "publish"}}) {
			t.Errorf("expected one runner call with [fetch publish], got %v", fixture.nodeTestService.calls)
		}
		if !reflect.DeepEqual(fixture.llmEvalService.calls, []verifyLadderLLMEvalCall{{nodeID: "draft", k: 3}}) {
			t.Errorf("expected EvaluateNode(draft, 3), got %+v", fixture.llmEvalService.calls)
		}
		if !reflect.DeepEqual(fixture.trajectoryEvalService.calls, []string{"triage"}) {
			t.Errorf("expected EvaluateAgentNode(triage), got %v", fixture.trajectoryEvalService.calls)
		}
		nodeIDs := []string{}
		for _, node := range outcome.Report.Layers[verifymodels.LayerL1].Nodes {
			nodeIDs = append(nodeIDs, node.ID)
		}
		if !reflect.DeepEqual(nodeIDs, []string{"fetch", "draft", "publish", "triage"}) {
			t.Errorf("expected nodes in spec order, got %v", nodeIDs)
		}
	})

	t.Run("node fetch", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{NodeID: "fetch"})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if !reflect.DeepEqual(fixture.nodeTestService.calls, [][]string{{"fetch"}}) || len(fixture.llmEvalService.calls) != 0 {
			t.Errorf("expected only the runner with [fetch], got %v and %+v", fixture.nodeTestService.calls, fixture.llmEvalService.calls)
		}
		if len(outcome.Report.Layers[verifymodels.LayerL1].Nodes) != 1 {
			t.Errorf("expected one node result, got %+v", outcome.Report.Layers[verifymodels.LayerL1].Nodes)
		}
	})

	t.Run("node draft", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)

		_, err := fixture.run(t, requests.VerifyRequest{NodeID: "draft"})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if len(fixture.nodeTestService.calls) != 0 || len(fixture.llmEvalService.calls) != 1 {
			t.Errorf("expected only EvaluateNode(draft), got %v and %+v", fixture.nodeTestService.calls, fixture.llmEvalService.calls)
		}
	})

	t.Run("missing runner result", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		delete(fixture.nodeTestService.resultsByID, "publish")

		outcome, _ := fixture.runWithReport(t, requests.VerifyRequest{})

		node, found := verifyLadderFindNode(outcome.Report, "publish")
		if !found || node.Status != sharedmodels.CheckStatusUnknown {
			t.Fatalf("expected publish unknown, got %+v", node)
		}
		if _, hasFailure := verifyLadderFindFailure(node.Failures, verify.VerifyAssertionNoResult); !hasFailure {
			t.Errorf("expected a no_result failure, got %+v", node.Failures)
		}
	})

	t.Run("thresholds applied", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.spec.Nodes[1].Verify.Thresholds = map[string]float64{"rubric_pass": 0.95}

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		node, _ := verifyLadderFindNode(outcome.Report, "draft")
		if node.Status != sharedmodels.CheckStatusFail {
			t.Errorf("expected draft fail below its threshold, got %+v", node)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCheckFailed {
			t.Errorf("expected exit 6, got %d", sharederrors.ExitCodeFor(err))
		}
	})
}

// T16 (R13, D05; spec E18): without data edges L2 is skipped, optional and S43 is not called.
func TestRunVerificationSkipsL2WithoutDataEdges(t *testing.T) {
	t.Run("E18 no data edges", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.spec.Nodes[1].In = map[string]string{"tone": "friendly"}
		fixture.spec.Nodes[2].In = nil

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		edgeLayer := outcome.Report.Layers[verifymodels.LayerL2]
		if edgeLayer.Status != sharedmodels.CheckStatusSkipped || !verifyLadderHasNote(edgeLayer.Notes, verify.VerifyNoteNoDataEdge) {
			t.Errorf("expected L2 skipped with %q, got %+v", verify.VerifyNoteNoDataEdge, edgeLayer)
		}
		if fixture.log.count("RunEdgeTests") != 0 {
			t.Errorf("expected S43 not called")
		}
		if !reflect.DeepEqual(outcome.Report.MandatoryLayers, []string{"L0", "L1", "L3", "L4"}) {
			t.Errorf("expected L2 optional, got %v", outcome.Report.MandatoryLayers)
		}
	})

	t.Run("with data edges", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if fixture.log.count("RunEdgeTests") != 1 || outcome.Report.Layers[verifymodels.LayerL2].Status != sharedmodels.CheckStatusPass {
			t.Errorf("expected L2 run and passing, got %+v", outcome.Report.Layers[verifymodels.LayerL2])
		}
		if !reflect.DeepEqual(outcome.Report.MandatoryLayers, []string{"L0", "L1", "L2", "L3", "L4"}) {
			t.Errorf("expected L2 mandatory, got %v", outcome.Report.MandatoryLayers)
		}
	})
}

// T17 (R14, D12, D13; finder E19): L3 runs the default simulation; L4 asks the judge first, then scores the matrix.
func TestRunVerificationRunsSimulationThenJudgeThenTraceability(t *testing.T) {
	t.Run("order and evidence", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.traceabilityService.outcome.Layer.Status = sharedmodels.CheckStatusWarn

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		if err != nil {
			t.Fatalf("expected a pass with warnings, got %v", err)
		}
		expectedRequest := requests.SimulateRequest{Window: requests.DefaultSimulationWindow, Faults: true, Seed: simulate.DefaultSimulationSeed}
		if !reflect.DeepEqual(fixture.simulationService.requests, []requests.SimulateRequest{expectedRequest}) {
			t.Errorf("expected %+v, got %+v", expectedRequest, fixture.simulationService.requests)
		}
		if !reflect.DeepEqual(fixture.holisticJudgeService.runIDs, []string{verifyLadderTestRunID}) {
			t.Errorf("expected the judge to get the run id, got %v", fixture.holisticJudgeService.runIDs)
		}
		simulateAt, judgeAt, scoreAt := fixture.log.indexOf("Simulate"), fixture.log.indexOf("JudgeSimulation"), fixture.log.indexOf("ScoreMatrix")
		if simulateAt < 0 || simulateAt > judgeAt || judgeAt > scoreAt {
			t.Errorf("expected Simulate, JudgeSimulation, ScoreMatrix in order, got %v", fixture.log.entries)
		}
		if len(fixture.traceabilityService.evidences) != 1 {
			t.Fatalf("expected one ScoreMatrix call")
		}
		evidence := fixture.traceabilityService.evidences[0]
		if evidence.NodeTests == nil || !reflect.DeepEqual(evidence.NodeTests.Nodes, outcome.Report.Layers[verifymodels.LayerL1].Nodes) {
			t.Errorf("expected the L1 layer as node evidence, got %+v", evidence.NodeTests)
		}
		if evidence.Simulation == nil || evidence.Simulation.Simulation == nil || evidence.Simulation.Simulation.RunID != verifyLadderTestRunID {
			t.Errorf("expected the L3 layer as simulation evidence, got %+v", evidence.Simulation)
		}
		if evidence.Judge == nil || !reflect.DeepEqual(evidence.Judge.Criteria, fixture.holisticJudgeService.outcome.Layer.Criteria) {
			t.Errorf("expected the judge layer as judge evidence, got %+v", evidence.Judge)
		}
		intentLayer := outcome.Report.Layers[verifymodels.LayerL4]
		if intentLayer.Status != sharedmodels.CheckStatusWarn || !reflect.DeepEqual(intentLayer.Criteria, fixture.traceabilityService.outcome.Layer.Criteria) {
			t.Errorf("expected L4 to be the traceability layer, got %+v", intentLayer)
		}
		if intentLayer.JudgeHumanAgreement == nil || *intentLayer.JudgeHumanAgreement != 0.88 {
			t.Errorf("expected agreement 0.88 copied from the judge, got %v", intentLayer.JudgeHumanAgreement)
		}
		if outcome.Report.JudgeFellBack {
			t.Errorf("expected JudgeFellBack false")
		}
	})

	t.Run("judge fell back", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.holisticJudgeService.outcome.FellBack = true

		outcome, _ := fixture.runWithReport(t, requests.VerifyRequest{})

		if outcome.Report == nil || !outcome.Report.JudgeFellBack {
			t.Errorf("expected JudgeFellBack true from the holistic judge")
		}
	})

	metricCases := []struct {
		value    string
		expected bool
	}{
		{value: "true", expected: true},
		{value: "True", expected: false},
		{value: "1", expected: false},
		{value: "false", expected: false},
	}
	for _, metricCase := range metricCases {
		t.Run("node metric judge_fell_back "+metricCase.value, func(t *testing.T) {
			fixture := newVerifyLadderServiceFixture(t)
			draftResult := fixture.llmEvalService.resultsByID["draft"]
			draftResult.Metrics = map[string]string{"rubric_pass": "0.92", "judge_fell_back": metricCase.value}
			fixture.llmEvalService.resultsByID["draft"] = draftResult

			outcome, _ := fixture.runWithReport(t, requests.VerifyRequest{})

			if outcome.Report == nil || outcome.Report.JudgeFellBack != metricCase.expected {
				t.Errorf("expected JudgeFellBack %v for %q", metricCase.expected, metricCase.value)
			}
		})
	}
}

// T18 (R16, D10; spec E19, E20, E21, E22, E23; finder E15): layer service errors become statuses; cancellation stops the run.
func TestRunVerificationTurnsLayerErrorsIntoLayerStatuses(t *testing.T) {
	testCases := []struct {
		name            string
		arrange         func(fixture *verifyLadderServiceFixture)
		layer           string
		expectedStatus  sharedmodels.CheckStatus
		expectedVerdict string
		expectedExit    int
	}{
		{
			name: "E19 simulation not built",
			arrange: func(fixture *verifyLadderServiceFixture) {
				fixture.simulationService.err = simulateerrors.NewErrSimulationNotBuilt("src/main.ts")
			},
			layer: "L3", expectedStatus: sharedmodels.CheckStatusErrorInfra, expectedVerdict: verifymodels.VerdictError, expectedExit: sharederrors.ExitCodeDependencyUnavailable,
		},
		{
			name: "E20 simulation exit 9",
			arrange: func(fixture *verifyLadderServiceFixture) {
				fixture.simulationService.err = verifyLadderNewExitCodeError(9, "node is missing")
			},
			layer: "L3", expectedStatus: sharedmodels.CheckStatusErrorInfra, expectedVerdict: verifymodels.VerdictError, expectedExit: sharederrors.ExitCodeDependencyUnavailable,
		},
		{
			name: "E23 traceability plain error",
			arrange: func(fixture *verifyLadderServiceFixture) {
				fixture.traceabilityService.err = errors.New("matrix broke")
			},
			layer: "L4", expectedStatus: sharedmodels.CheckStatusUnknown, expectedVerdict: verifymodels.VerdictBlocked, expectedExit: sharederrors.ExitCodeBlocked,
		},
		{
			name: "E23 traceability exit 9",
			arrange: func(fixture *verifyLadderServiceFixture) {
				fixture.traceabilityService.err = verifyLadderNewExitCodeError(9, "disk")
			},
			layer: "L4", expectedStatus: sharedmodels.CheckStatusErrorInfra, expectedVerdict: verifymodels.VerdictError, expectedExit: sharederrors.ExitCodeDependencyUnavailable,
		},
		{
			name: "edge tests exit 9",
			arrange: func(fixture *verifyLadderServiceFixture) {
				fixture.edgeTestService.err = verifyLadderNewExitCodeError(9, "node is missing")
			},
			layer: "L2", expectedStatus: sharedmodels.CheckStatusErrorInfra, expectedVerdict: verifymodels.VerdictError, expectedExit: sharederrors.ExitCodeDependencyUnavailable,
		},
		{
			name: "lint exit 9",
			arrange: func(fixture *verifyLadderServiceFixture) {
				fixture.lintService.err = verifyLadderNewExitCodeError(9, "lint tool broken")
			},
			layer: "L0", expectedStatus: sharedmodels.CheckStatusErrorInfra, expectedVerdict: verifymodels.VerdictError, expectedExit: sharederrors.ExitCodeDependencyUnavailable,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newVerifyLadderServiceFixture(t)
			testCase.arrange(fixture)

			outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

			if sharederrors.ExitCodeFor(err) != testCase.expectedExit {
				t.Fatalf("expected exit %d, got %d (%v)", testCase.expectedExit, sharederrors.ExitCodeFor(err), err)
			}
			layer := outcome.Report.Layers[testCase.layer]
			if layer.Status != testCase.expectedStatus {
				t.Errorf("expected %s %q, got %q", testCase.layer, testCase.expectedStatus, layer.Status)
			}
			if _, found := verifyLadderFindFailure(layer.Failures, testCase.layer+"_not_run"); !found {
				t.Errorf("expected a %s_not_run failure, got %+v", testCase.layer, layer.Failures)
			}
			if outcome.Report.Verdict != testCase.expectedVerdict {
				t.Errorf("expected verdict %s, got %s", testCase.expectedVerdict, outcome.Report.Verdict)
			}
			if len(fixture.phaseService.blockReasons) != 1 {
				t.Errorf("expected the phase blocked once, got %v", fixture.phaseService.blockReasons)
			}
		})
	}

	t.Run("E19 L4 not run after an L3 infra error", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.simulationService.err = simulateerrors.NewErrSimulationNotBuilt("src/main.ts")

		outcome, _ := fixture.runWithReport(t, requests.VerifyRequest{})

		if _, found := outcome.Report.Layers[verifymodels.LayerL4]; found || fixture.log.count("JudgeSimulation") != 0 {
			t.Errorf("expected no L4, got %v", fixture.log.entries)
		}
	})

	t.Run("E22 judge error still scores the matrix", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.holisticJudgeService.err = verifyLadderNewExitCodeError(5, "simulation not completed")
		fixture.traceabilityService.outcome.Layer = verifymodels.LayerResult{Status: sharedmodels.CheckStatusUnknown,
			Criteria: []verifymodels.CriterionResult{{ID: "SC3", Status: sharedmodels.CheckStatusUnknown, Note: "no judge cover"}}}

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		if len(fixture.traceabilityService.evidences) != 1 {
			t.Fatalf("expected ScoreMatrix called once, got %v", fixture.log.entries)
		}
		judgeEvidence := fixture.traceabilityService.evidences[0].Judge
		if judgeEvidence == nil || judgeEvidence.Status != sharedmodels.CheckStatusUnknown {
			t.Errorf("expected an unknown judge layer as evidence, got %+v", judgeEvidence)
		}
		if !reflect.DeepEqual(outcome.Report.Layers[verifymodels.LayerL4].Criteria, fixture.traceabilityService.outcome.Layer.Criteria) {
			t.Errorf("expected L4 from S47, got %+v", outcome.Report.Layers[verifymodels.LayerL4])
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeBlocked {
			t.Errorf("expected exit 7, got %d", sharederrors.ExitCodeFor(err))
		}
	})

	cancellations := []struct {
		name    string
		arrange func(fixture *verifyLadderServiceFixture)
	}{
		{name: "cancelled during L0", arrange: func(fixture *verifyLadderServiceFixture) { fixture.lintService.err = context.Canceled }},
		{name: "E21 cancelled during L1", arrange: func(fixture *verifyLadderServiceFixture) { fixture.nodeTestService.err = context.Canceled }},
		{name: "cancelled during L2", arrange: func(fixture *verifyLadderServiceFixture) { fixture.edgeTestService.err = context.Canceled }},
		{name: "cancelled while scoring the matrix", arrange: func(fixture *verifyLadderServiceFixture) { fixture.traceabilityService.err = context.Canceled }},
		{name: "deadline during L3", arrange: func(fixture *verifyLadderServiceFixture) {
			fixture.simulationService.err = fmt.Errorf("simulate: %w", context.DeadlineExceeded)
		}},
		{name: "exit 10 during L4", arrange: func(fixture *verifyLadderServiceFixture) {
			fixture.holisticJudgeService.err = verifyLadderNewExitCodeError(10, "aborted")
		}},
	}
	for _, cancellation := range cancellations {
		t.Run(cancellation.name, func(t *testing.T) {
			fixture := newVerifyLadderServiceFixture(t)
			cancellation.arrange(fixture)

			_, err := fixture.run(t, requests.VerifyRequest{})

			var cancelledError *verifyerrors.ErrVerificationCancelled
			if !errors.As(err, &cancelledError) {
				t.Fatalf("expected ErrVerificationCancelled, got %v", err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled {
				t.Errorf("expected exit 10, got %d", sharederrors.ExitCodeFor(err))
			}
			if files := fixture.reportFiles(t); len(files) != 0 {
				t.Errorf("expected no report, got %v", files)
			}
			if fixture.log.count("BlockPhase") != 0 || fixture.log.count("RecordGate") != 0 {
				t.Errorf("expected the phase not blocked, got %v", fixture.log.entries)
			}
		})
	}

	t.Run("E21 cancellation keeps the context error", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.nodeTestService.err = context.Canceled

		_, err := fixture.run(t, requests.VerifyRequest{})

		if !errors.Is(err, context.Canceled) {
			t.Errorf("expected errors.Is(err, context.Canceled), got %v", err)
		}
		if fixture.log.count("RunEdgeTests") != 0 {
			t.Errorf("expected no layer after the cancellation, got %v", fixture.log.entries)
		}
	})
}

// T18 (R16; spec E21): an llm or agent eval error becomes that node's status inside L1; a cancellation stops the run.
func TestRunVerificationTurnsEvalErrorsIntoNodeStatuses(t *testing.T) {
	testCases := []struct {
		name            string
		newFixture      func(t *testing.T) *verifyLadderServiceFixture
		nodeID          string
		evalError       error
		expectedStatus  sharedmodels.CheckStatus
		expectedVerdict string
		expectedExit    int
	}{
		{name: "llm eval exit 9", newFixture: newVerifyLadderServiceFixture, nodeID: "draft", evalError: verifyLadderNewExitCodeError(9, "judge is down"),
			expectedStatus: sharedmodels.CheckStatusErrorInfra, expectedVerdict: verifymodels.VerdictError, expectedExit: sharederrors.ExitCodeDependencyUnavailable},
		{name: "llm eval plain error", newFixture: newVerifyLadderServiceFixture, nodeID: "draft", evalError: errors.New("rubric broke"),
			expectedStatus: sharedmodels.CheckStatusUnknown, expectedVerdict: verifymodels.VerdictBlocked, expectedExit: sharederrors.ExitCodeBlocked},
		{name: "agent eval exit 9", newFixture: newVerifyLadderAgentFixture, nodeID: "triage", evalError: verifyLadderNewExitCodeError(9, "judge is down"),
			expectedStatus: sharedmodels.CheckStatusErrorInfra, expectedVerdict: verifymodels.VerdictError, expectedExit: sharederrors.ExitCodeDependencyUnavailable},
		{name: "agent eval plain error", newFixture: newVerifyLadderAgentFixture, nodeID: "triage", evalError: errors.New("trajectory broke"),
			expectedStatus: sharedmodels.CheckStatusUnknown, expectedVerdict: verifymodels.VerdictBlocked, expectedExit: sharederrors.ExitCodeBlocked},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := testCase.newFixture(t)
			// Only the eval of the node's kind is called, so the error is safe to put on both fakes.
			fixture.llmEvalService.errorsByID[testCase.nodeID] = testCase.evalError
			fixture.trajectoryEvalService.errorsByID[testCase.nodeID] = testCase.evalError

			outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

			if sharederrors.ExitCodeFor(err) != testCase.expectedExit {
				t.Fatalf("expected exit %d, got %d (%v)", testCase.expectedExit, sharederrors.ExitCodeFor(err), err)
			}
			node, _ := verifyLadderFindNode(outcome.Report, testCase.nodeID)
			failure, found := verifyLadderFindFailure(node.Failures, "L1_not_run")
			if node.Status != testCase.expectedStatus || !found || failure.NodeID != testCase.nodeID {
				t.Errorf("expected %s %q with an L1_not_run failure naming it, got %+v", testCase.nodeID, testCase.expectedStatus, node)
			}
			if outcome.Report.Layers[verifymodels.LayerL1].Status != testCase.expectedStatus {
				t.Errorf("expected L1 %q, got %q", testCase.expectedStatus, outcome.Report.Layers[verifymodels.LayerL1].Status)
			}
			if outcome.Report.Verdict != testCase.expectedVerdict {
				t.Errorf("expected verdict %s, got %s", testCase.expectedVerdict, outcome.Report.Verdict)
			}
		})
	}

	cancellations := []struct {
		name       string
		newFixture func(t *testing.T) *verifyLadderServiceFixture
		nodeID     string
		evalError  error
	}{
		{name: "llm eval cancelled", newFixture: newVerifyLadderServiceFixture, nodeID: "draft", evalError: context.Canceled},
		{name: "llm eval exit 10", newFixture: newVerifyLadderServiceFixture, nodeID: "draft", evalError: verifyLadderNewExitCodeError(10, "aborted")},
		{name: "agent eval cancelled", newFixture: newVerifyLadderAgentFixture, nodeID: "triage", evalError: context.Canceled},
		{name: "agent eval exit 10", newFixture: newVerifyLadderAgentFixture, nodeID: "triage", evalError: verifyLadderNewExitCodeError(10, "aborted")},
	}
	for _, cancellation := range cancellations {
		t.Run(cancellation.name, func(t *testing.T) {
			fixture := cancellation.newFixture(t)
			fixture.llmEvalService.errorsByID[cancellation.nodeID] = cancellation.evalError
			fixture.trajectoryEvalService.errorsByID[cancellation.nodeID] = cancellation.evalError

			_, err := fixture.run(t, requests.VerifyRequest{})

			var cancelledError *verifyerrors.ErrVerificationCancelled
			if !errors.As(err, &cancelledError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled {
				t.Fatalf("expected ErrVerificationCancelled with exit 10, got %v", err)
			}
			if files := fixture.reportFiles(t); len(files) != 0 {
				t.Errorf("expected no report, got %v", files)
			}
			if fixture.log.count("BlockPhase") != 0 || fixture.log.count("RecordGate") != 0 {
				t.Errorf("expected the phase not blocked, got %v", fixture.log.entries)
			}
		})
	}
}

// T19 (R15, D09; spec E27, E28, E29, E30; finder E28, E29): a scoped re-verify carries only reusable results.
func TestRunVerificationScopedReVerifyCarriesOnlyReusableResults(t *testing.T) {
	earlierTime := time.Date(2026, 11, 27, 9, 0, 0, 0, time.UTC)

	t.Run("E27 carry publish and fetch, re-run draft and guard", func(t *testing.T) {
		fixture := newVerifyLadderScopedFixture(t)
		verifyLadderSaveEarlierReport(t, fixture, earlierTime, map[string]sharedmodels.CheckStatus{"guard": sharedmodels.CheckStatusFail}, nil)

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{ScopedNodeIDs: []string{"draft"}})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if !reflect.DeepEqual(fixture.nodeTestService.calls, [][]string{{"guard"}}) {
			t.Errorf("expected the runner to re-run only guard, got %v", fixture.nodeTestService.calls)
		}
		if len(fixture.llmEvalService.calls) != 1 || fixture.llmEvalService.calls[0].nodeID != "draft" {
			t.Errorf("expected draft re-evaluated, got %+v", fixture.llmEvalService.calls)
		}
		notes := verifyLadderAllNotes(outcome.Report)
		carriedNote := verify.VerifyNoteCarried + "publish from the report of 2026-11-27T09:00:00Z"
		if !verifyLadderHasNote(notes, carriedNote) || !verifyLadderHasNote(notes, verify.VerifyNoteCarried+"fetch from the report of") {
			t.Errorf("expected carried notes for publish and fetch, got %v", notes)
		}
		if !verifyLadderHasNote(outcome.Report.Layers[verifymodels.LayerL0].Notes, verify.VerifyNoteScoped+"2 re-run, 2 carried") {
			t.Errorf("expected the scoped note on L0, got %v", outcome.Report.Layers[verifymodels.LayerL0].Notes)
		}
		publish, _ := verifyLadderFindNode(outcome.Report, "publish")
		if publish.Status != sharedmodels.CheckStatusPass || publish.Metrics["idempotent"] != "true" {
			t.Errorf("expected the earlier publish result carried, got %+v", publish)
		}
		for _, layerCall := range []string{"LintSpec", "RunEdgeTests", "Simulate", "JudgeSimulation", "ScoreMatrix", "StartPhase verify"} {
			if fixture.log.count(layerCall) != 1 {
				t.Errorf("expected %s called once on a scoped run, got %v", layerCall, fixture.log.entries)
			}
		}
	})

	t.Run("E28 no earlier report", func(t *testing.T) {
		fixture := newVerifyLadderScopedFixture(t)

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{ScopedNodeIDs: []string{"draft"}})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if !reflect.DeepEqual(fixture.nodeTestService.calls, [][]string{{"fetch", "guard", "publish"}}) {
			t.Errorf("expected every tested node re-run, got %v", fixture.nodeTestService.calls)
		}
		if !verifyLadderHasNote(outcome.Report.Layers[verifymodels.LayerL0].Notes, verify.VerifyNoteScoped+"4 re-run, 0 carried") {
			t.Errorf("expected the scoped note, got %v", outcome.Report.Layers[verifymodels.LayerL0].Notes)
		}
		if strings.Contains(fixture.logOutput.String(), "latest report unreadable") {
			t.Errorf("expected no warning when there is no earlier report, got %s", fixture.logOutput.String())
		}
	})

	t.Run("corrupt earlier report", func(t *testing.T) {
		fixture := newVerifyLadderScopedFixture(t)
		if err := fixture.forgeStore.WriteFile("reports/verify-2026-11-27T09-00.json", []byte("{")); err != nil {
			t.Fatalf("could not write the report: %v", err)
		}

		_, err := fixture.run(t, requests.VerifyRequest{ScopedNodeIDs: []string{"draft"}})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if !reflect.DeepEqual(fixture.nodeTestService.calls, [][]string{{"fetch", "guard", "publish"}}) {
			t.Errorf("expected every tested node re-run, got %v", fixture.nodeTestService.calls)
		}
		if !strings.Contains(fixture.logOutput.String(), "latest report unreadable; every node re-runs") {
			t.Errorf("expected a warning about the unreadable report, got %s", fixture.logOutput.String())
		}
	})

	t.Run("E29 scoped entry twice", func(t *testing.T) {
		fixture := newVerifyLadderScopedFixture(t)
		verifyLadderSaveEarlierReport(t, fixture, earlierTime, nil, nil)

		_, err := fixture.run(t, requests.VerifyRequest{ScopedNodeIDs: []string{"draft", "draft"}})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if len(fixture.llmEvalService.calls) != 1 {
			t.Errorf("expected draft evaluated once, got %+v", fixture.llmEvalService.calls)
		}
		if len(fixture.nodeTestService.calls) != 0 {
			t.Errorf("expected no runner call when every tested node is carried, got %v", fixture.nodeTestService.calls)
		}
	})

	t.Run("E30 kind changed", func(t *testing.T) {
		fixture := newVerifyLadderScopedFixture(t)
		verifyLadderSaveEarlierReport(t, fixture, earlierTime, nil, map[string]string{"draft": designmodels.NodeKindTransform})

		_, err := fixture.run(t, requests.VerifyRequest{ScopedNodeIDs: []string{"fetch"}})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if len(fixture.llmEvalService.calls) != 1 || fixture.llmEvalService.calls[0].nodeID != "draft" {
			t.Errorf("expected draft re-run because its kind changed, got %+v", fixture.llmEvalService.calls)
		}
		if !reflect.DeepEqual(fixture.nodeTestService.calls, [][]string{{"fetch"}}) {
			t.Errorf("expected only the scoped fetch re-run by the runner, got %v", fixture.nodeTestService.calls)
		}
	})
}

// T20 (R17, R18; spec E31; finder E26): the report holds the schema, spec, UTC time, mandatory layers, verdict and cost.
func TestRunVerificationBuildsTheReportWithVerdictAndCost(t *testing.T) {
	t.Run("full run", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		report := outcome.Report
		if report.SchemaVersion != verifymodels.CurrentVerifyReportSchemaVersion || report.Workflow != "x-scheduled-posts" || report.SpecHash != fixture.specHash(t) {
			t.Errorf("unexpected header %d %q %q", report.SchemaVersion, report.Workflow, report.SpecHash)
		}
		if !report.CreatedAt.Equal(testutil.FixedTime) || report.CreatedAt.Location() != time.UTC {
			t.Errorf("expected CreatedAt %v in UTC, got %v", testutil.FixedTime, report.CreatedAt)
		}
		if report.Verdict != shared.AggregateVerdict(report.Layers, report.MandatoryLayers) || report.Verdict != verifymodels.VerdictPass {
			t.Errorf("expected the aggregated verdict pass, got %s", report.Verdict)
		}
		if report.Cost != (verifymodels.ReportCost{BuildUSD: 1.42, ProjectedRunUSDMonth: 3.10}) {
			t.Errorf("unexpected cost %+v", report.Cost)
		}
	})

	t.Run("partial run has no build cost", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{TopLayer: "L1"})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if outcome.Report.Cost != (verifymodels.ReportCost{BuildUSD: 0, ProjectedRunUSDMonth: 3.10}) {
			t.Errorf("unexpected cost %+v", outcome.Report.Cost)
		}
	})

	t.Run("E31 cost projection fails", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.costService.err = errors.New("price table missing")

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		if err != nil {
			t.Fatalf("expected the verdict unchanged, got %v", err)
		}
		if outcome.Report.Cost.ProjectedRunUSDMonth != 0 || outcome.Report.Verdict != verifymodels.VerdictPass {
			t.Errorf("expected projected cost 0 and pass, got %+v %s", outcome.Report.Cost, outcome.Report.Verdict)
		}
		if !verifyLadderHasNote(outcome.Report.Layers[verifymodels.LayerL0].Notes, "cost projection unavailable: price table missing") {
			t.Errorf("expected the cost note on L0, got %v", outcome.Report.Layers[verifymodels.LayerL0].Notes)
		}
	})

	t.Run("build cost unreadable", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.phaseService.stateError = errors.New("state.json unreadable")

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		if err != nil {
			t.Fatalf("expected the verdict unchanged, got %v", err)
		}
		if outcome.Report.Cost != (verifymodels.ReportCost{BuildUSD: 0, ProjectedRunUSDMonth: 3.10}) || outcome.Report.Verdict != verifymodels.VerdictPass {
			t.Errorf("expected build cost 0 and pass, got %+v %s", outcome.Report.Cost, outcome.Report.Verdict)
		}
		if !verifyLadderHasNote(outcome.Report.Layers[verifymodels.LayerL0].Notes, "build cost unavailable: state.json unreadable") {
			t.Errorf("expected the build cost note on L0, got %v", outcome.Report.Layers[verifymodels.LayerL0].Notes)
		}
		if !strings.Contains(fixture.logOutput.String(), "build cost unavailable") {
			t.Errorf("expected a warning in the log, got %s", fixture.logOutput.String())
		}
	})

	t.Run("clock in another zone", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		berlin := time.FixedZone("CET", 3600)
		fixture.clock = func() time.Time { return testutil.FixedTime.In(berlin) }

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if outcome.Report.CreatedAt.Location() != time.UTC || !outcome.Report.CreatedAt.Equal(testutil.FixedTime) {
			t.Errorf("expected CreatedAt in UTC, got %v", outcome.Report.CreatedAt)
		}
		if outcome.ReportPath != verifyLadderTestReportPath {
			t.Errorf("expected %s, got %s", verifyLadderTestReportPath, outcome.ReportPath)
		}
	})
}

// T21 (R19, D15, D16; spec E24, E25): the report is saved, then the HTML page is written from the saved report.
func TestRunVerificationSavesReportThenHTML(t *testing.T) {
	t.Run("saved and rendered", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if outcome.ReportPath != verifyLadderTestReportPath || outcome.HTMLReportPath != verifyLadderTestHTMLPath {
			t.Errorf("unexpected paths %q %q", outcome.ReportPath, outcome.HTMLReportPath)
		}
		savedReport, err := verifyrepositories.NewReportRepository(fixture.forgeStore).FindReport(verifyLadderTestReportPath)
		if err != nil {
			t.Fatalf("expected a saved report, got %v", err)
		}
		verifyLadderRequireSameJSON(t, savedReport, outcome.Report)
		if len(fixture.htmlWriter.reports) != 1 || !fixture.htmlWriter.reportSavedAtWrite[0] {
			t.Fatalf("expected one HTML write after the save, got %v", fixture.htmlWriter.reportSavedAtWrite)
		}
		verifyLadderRequireSameJSON(t, fixture.htmlWriter.reports[0], outcome.Report)
	})

	t.Run("no HTML writer", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.htmlWriter = nil

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if outcome.HTMLReportPath != "" {
			t.Errorf("expected no HTML path, got %q", outcome.HTMLReportPath)
		}
		if !verifyLadderHasNote(outcome.Report.Layers[verifymodels.LayerL0].Notes, "html report not written: no renderer configured") {
			t.Errorf("expected the HTML note on L0, got %v", outcome.Report.Layers[verifymodels.LayerL0].Notes)
		}
	})

	t.Run("E24 saving fails", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.reportStore = testutil.FailingFileStore{}

		_, err := fixture.run(t, requests.VerifyRequest{})

		if !errors.Is(err, testutil.ErrDiskFull) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
			t.Fatalf("expected the save error with exit 1, got %v (exit %d)", err, sharederrors.ExitCodeFor(err))
		}
		for _, call := range []string{"WriteHTMLReport", "RecordGate", "CompletePhase", "BlockPhase"} {
			if fixture.log.count(call) != 0 {
				t.Errorf("expected no %s after a failed save, got %v", call, fixture.log.entries)
			}
		}
	})

	t.Run("E25 HTML write fails", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		writeError := errors.New("template broke")
		fixture.htmlWriter.err = writeError

		_, err := fixture.run(t, requests.VerifyRequest{})

		var htmlError *verifyerrors.ErrWritingVerifyHTML
		if !errors.As(err, &htmlError) || !errors.Is(err, writeError) {
			t.Fatalf("expected ErrWritingVerifyHTML wrapping the writer error, got %v", err)
		}
		if htmlError.ReportPath != verifyLadderTestReportPath || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
			t.Errorf("expected path %s and exit 1, got %s and %d", verifyLadderTestReportPath, htmlError.ReportPath, sharederrors.ExitCodeFor(err))
		}
		if files := fixture.reportFiles(t); len(files) != 1 {
			t.Errorf("expected the JSON report kept, got %v", files)
		}
		for _, call := range []string{"RecordGate", "CompletePhase", "BlockPhase"} {
			if fixture.log.count(call) != 0 {
				t.Errorf("expected no %s after a failed HTML write, got %v", call, fixture.log.entries)
			}
		}
	})
}

// T22 (R20, D04, D16; spec E26, E32): only a passing full run approves the gate; a failing full run blocks the phase.
func TestRunVerificationRecordsTheGateOnlyForPassingFullRuns(t *testing.T) {
	t.Run("pass", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		expectedGate := sharedmodels.GateRecord{Gate: sharedmodels.GateVerifyThresholds, Decision: sharedmodels.GateDecisionApproved,
			DecidedBy: sharedmodels.GateDeciderVerifier, DecidedAt: testutil.FixedTime, Note: verifyLadderTestReportPath}
		if !reflect.DeepEqual(fixture.phaseService.gates, []sharedmodels.GateRecord{expectedGate}) {
			t.Errorf("expected %+v, got %+v", expectedGate, fixture.phaseService.gates)
		}
		recordAt, completeAt, htmlAt := fixture.log.indexOf("RecordGate"), fixture.log.indexOf("CompletePhase verify"), fixture.log.indexOf("WriteHTMLReport")
		if htmlAt < 0 || htmlAt > recordAt || recordAt > completeAt {
			t.Errorf("expected WriteHTMLReport, RecordGate, CompletePhase in order, got %v", fixture.log.entries)
		}
		if !outcome.GateRecorded || fixture.log.count("BlockPhase") != 0 {
			t.Errorf("expected the gate recorded and no block, got %v", fixture.log.entries)
		}
	})

	t.Run("pass with warnings", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.traceabilityService.outcome.Layer.Status = sharedmodels.CheckStatusWarn

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		if err != nil || !outcome.GateRecorded || fixture.log.count("CompletePhase verify") != 1 {
			t.Errorf("expected the gate recorded, got %v and %v", err, fixture.log.entries)
		}
	})

	blockCases := []struct {
		name           string
		arrange        func(fixture *verifyLadderServiceFixture)
		expectedReason string
	}{
		{name: "fail", arrange: func(fixture *verifyLadderServiceFixture) {
			fixture.edgeTestService.layer = verifymodels.LayerResult{Status: sharedmodels.CheckStatusFail}
		}, expectedReason: "fail: see " + verifyLadderTestReportPath},
		{name: "blocked", arrange: func(fixture *verifyLadderServiceFixture) {
			delete(fixture.nodeTestService.resultsByID, "fetch")
		}, expectedReason: "blocked: see " + verifyLadderTestReportPath},
		{name: "error", arrange: func(fixture *verifyLadderServiceFixture) {
			fixture.simulationService.err = verifyLadderNewExitCodeError(9, "node is missing")
		}, expectedReason: "error: see " + verifyLadderTestReportPath},
	}
	for _, blockCase := range blockCases {
		t.Run(blockCase.name, func(t *testing.T) {
			fixture := newVerifyLadderServiceFixture(t)
			blockCase.arrange(fixture)

			outcome, _ := fixture.runWithReport(t, requests.VerifyRequest{})

			if !reflect.DeepEqual(fixture.phaseService.blockReasons, []string{blockCase.expectedReason}) {
				t.Errorf("expected block reason %q, got %v", blockCase.expectedReason, fixture.phaseService.blockReasons)
			}
			if outcome.GateRecorded || fixture.log.count("RecordGate") != 0 || fixture.log.count("CompletePhase") != 0 {
				t.Errorf("expected no gate and no completion, got %v", fixture.log.entries)
			}
			if fixture.log.indexOf("BlockPhase") < fixture.log.indexOf("WriteHTMLReport") {
				t.Errorf("expected the phase blocked after the report was written, got %v", fixture.log.entries)
			}
		})
	}

	partialCases := []struct {
		request      requests.VerifyRequest
		expectedNote string
	}{
		{request: requests.VerifyRequest{TopLayer: "L1"}, expectedNote: verify.VerifyNotePartial + "up to L1"},
		{request: requests.VerifyRequest{NodeID: "fetch"}, expectedNote: verify.VerifyNotePartial + "node fetch"},
	}
	for _, partialCase := range partialCases {
		t.Run(fmt.Sprintf("E32 partial %+v", partialCase.request), func(t *testing.T) {
			fixture := newVerifyLadderServiceFixture(t)

			outcome, err := fixture.runWithReport(t, partialCase.request)

			if err != nil {
				t.Fatalf("expected a pass, got %v", err)
			}
			if outcome.GateRecorded || fixture.phaseService.phaseCalls != 0 {
				t.Errorf("expected no gate and no phase call, got %v", fixture.log.entries)
			}
			if outcome.Report.Verdict != verifymodels.VerdictPass {
				t.Errorf("expected pass over the layers run, got %s", outcome.Report.Verdict)
			}
			if !verifyLadderHasNote(outcome.Report.Layers[verifymodels.LayerL0].Notes, partialCase.expectedNote) {
				t.Errorf("expected note %q on L0, got %v", partialCase.expectedNote, outcome.Report.Layers[verifymodels.LayerL0].Notes)
			}
		})
	}

	t.Run("E26 RecordGate fails", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		recordError := sharederrors.NewErrPhaseNotRunning("verify", "pending")
		fixture.phaseService.recordError = recordError

		_, err := fixture.run(t, requests.VerifyRequest{})

		if !errors.Is(err, recordError) {
			t.Fatalf("expected the RecordGate error unchanged, got %v", err)
		}
		if len(fixture.reportFiles(t)) != 1 || fixture.log.count("CompletePhase") != 0 {
			t.Errorf("expected the report kept and no completion, got %v", fixture.log.entries)
		}
	})
}

// T32 (R20; finder E22): a CompletePhase or BlockPhase error is returned unchanged after the report is saved.
func TestRunVerificationReturnsPhaseErrorsAfterTheReportIsSaved(t *testing.T) {
	t.Run("CompletePhase fails", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		completeError := sharederrors.NewErrPhaseNotRunning("verify", "passed")
		fixture.phaseService.completeError = completeError

		_, err := fixture.run(t, requests.VerifyRequest{})

		if !errors.Is(err, completeError) {
			t.Fatalf("expected the CompletePhase error unchanged, got %v", err)
		}
		if len(fixture.reportFiles(t)) != 1 {
			t.Errorf("expected the report kept")
		}
	})

	t.Run("BlockPhase fails", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		blockError := sharederrors.NewErrPhaseNotRunning("verify", "blocked")
		fixture.phaseService.blockError = blockError
		fixture.edgeTestService.layer = verifymodels.LayerResult{Status: sharedmodels.CheckStatusFail}

		_, err := fixture.run(t, requests.VerifyRequest{})

		if !errors.Is(err, blockError) {
			t.Fatalf("expected the BlockPhase error unchanged, got %v", err)
		}
		if len(fixture.reportFiles(t)) != 1 {
			t.Errorf("expected the report kept")
		}
	})
}

// T33 (R19, R20, D18; finder E25): two full runs in one minute in one process save two reports, and the gate note
// of the second run names the second file.
func TestRunVerificationTwiceInOneMinuteUsesTheSecondReportPath(t *testing.T) {
	fixture := newVerifyLadderServiceFixture(t)
	service := fixture.build(t)
	_, firstErr := service.RunVerification(context.Background(), requests.VerifyRequest{})

	secondOutcome, secondErr := service.RunVerification(context.Background(), requests.VerifyRequest{})

	if firstErr != nil || secondErr != nil {
		t.Fatalf("expected two passes, got %v and %v", firstErr, secondErr)
	}
	secondPath := "reports/verify-2026-11-28T09-00-2.json"
	if secondOutcome.ReportPath != secondPath {
		t.Errorf("expected %s, got %s", secondPath, secondOutcome.ReportPath)
	}
	if len(fixture.phaseService.gates) != 2 || fixture.phaseService.gates[1].Note != secondPath {
		t.Errorf("expected the second gate note %s, got %+v", secondPath, fixture.phaseService.gates)
	}
}

// T23 (R21, R28; spec E38; finder E47): Verify returns the report and error of RunVerification; NewVerifyService names the first nil dependency.
func TestVerifyReturnsTheReportAndTheVerdictError(t *testing.T) {
	t.Run("same report and error", func(t *testing.T) {
		runFixture := newVerifyLadderServiceFixture(t)
		delete(runFixture.nodeTestService.resultsByID, "fetch")
		verifyFixture := newVerifyLadderServiceFixture(t)
		delete(verifyFixture.nodeTestService.resultsByID, "fetch")
		outcome, runErr := runFixture.runWithReport(t, requests.VerifyRequest{})

		report, verifyErr := verifyFixture.build(t).Verify(context.Background(), requests.VerifyRequest{})

		var blockedError *verifyerrors.ErrVerificationBlocked
		if !errors.As(verifyErr, &blockedError) || sharederrors.ExitCodeFor(verifyErr) != sharederrors.ExitCodeBlocked {
			t.Fatalf("expected ErrVerificationBlocked (exit 7), got %v", verifyErr)
		}
		if runErr == nil || runErr.Error() != verifyErr.Error() {
			t.Errorf("expected the same error, got %v and %v", runErr, verifyErr)
		}
		if report == nil {
			t.Fatal("expected the report with the error")
		}
		verifyLadderRequireSameJSON(t, report, outcome.Report)
	})

	nilCases := []struct {
		dependency string
		clear      func(dependencies *types.VerifyDependencies)
	}{
		{dependency: "PhaseService", clear: func(dependencies *types.VerifyDependencies) { *dependencies = types.VerifyDependencies{} }},
		{dependency: "SimulationService", clear: func(dependencies *types.VerifyDependencies) { dependencies.SimulationService = nil }},
		{dependency: "Clock", clear: func(dependencies *types.VerifyDependencies) { dependencies.Clock = nil }},
		{dependency: "Logger", clear: func(dependencies *types.VerifyDependencies) { dependencies.Logger = nil }},
	}
	for _, nilCase := range nilCases {
		t.Run("nil "+nilCase.dependency, func(t *testing.T) {
			dependencies := newVerifyLadderServiceFixture(t).dependencies()
			nilCase.clear(&dependencies)

			service, err := verify.NewVerifyService(dependencies)

			var misconfiguredError *verifyerrors.ErrVerifyMisconfigured
			if !errors.As(err, &misconfiguredError) || misconfiguredError.Dependency != nilCase.dependency {
				t.Fatalf("expected ErrVerifyMisconfigured for %s, got %v", nilCase.dependency, err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError || service != nil {
				t.Errorf("expected exit 1 and no service, got %d and %v", sharederrors.ExitCodeFor(err), service)
			}
		})
	}

	t.Run("nil HTML writer and nil runner are allowed", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.htmlWriter = nil
		fixture.agentEvalRunner = nil

		service, err := verify.NewVerifyService(fixture.dependencies())

		if err != nil || service == nil {
			t.Errorf("expected a service, got %v", err)
		}
	})
}

// T23b (R10, R11, R25, D19; spec E39, E40, E41; finder E41): only tested kinds go to the runner; llm and agent nodes
// come from their evals; branch nodes come from the L2 edges around them.
func TestRunVerificationSendsOnlyTestedKindsToTheRunnerAndFillsBranchesFromL2(t *testing.T) {
	t.Run("E39 runner ids and eval-only nodes", func(t *testing.T) {
		fixture := newVerifyLadderBranchFixture(t, []verifymodels.EdgeResult{
			{From: "draft", To: "triage", Status: sharedmodels.CheckStatusPass},
			{From: "triage", To: "route", Status: sharedmodels.CheckStatusPass},
		})

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if !reflect.DeepEqual(fixture.nodeTestService.calls, [][]string{{"clean"}}) {
			t.Errorf("expected the runner to get only [clean], got %v", fixture.nodeTestService.calls)
		}
		for _, nodeID := range []string{"draft", "triage", "route"} {
			node, _ := verifyLadderFindNode(outcome.Report, nodeID)
			if node.Status != sharedmodels.CheckStatusPass {
				t.Errorf("expected %s pass, got %+v", nodeID, node)
			}
			if _, found := verifyLadderFindFailure(node.Failures, verify.VerifyAssertionNoResult); found {
				t.Errorf("expected no no_result failure on %s", nodeID)
			}
		}
	})

	t.Run("branch with a failing edge", func(t *testing.T) {
		fixture := newVerifyLadderBranchFixture(t, []verifymodels.EdgeResult{
			{From: "draft", To: "triage", Status: sharedmodels.CheckStatusPass},
			{From: "triage", To: "route", Status: sharedmodels.CheckStatusFail, Failures: []sharedmodels.CheckFailure{{Assertion: "schema", Message: "label missing"}}},
		})
		fixture.edgeTestService.layer.Status = sharedmodels.CheckStatusPass

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		route, _ := verifyLadderFindNode(outcome.Report, "route")
		if route.Status != sharedmodels.CheckStatusFail {
			t.Errorf("expected route fail, got %+v", route)
		}
		if _, found := verifyLadderFindFailure(route.Failures, "schema"); !found {
			t.Errorf("expected the edge failure copied to route, got %+v", route.Failures)
		}
		if fixture.log.count("Simulate") != 0 || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCheckFailed {
			t.Errorf("expected the ladder to stop before L3 with exit 6, got %v and %v", fixture.log.entries, err)
		}
	})

	noEvidenceCases := []struct {
		name  string
		edges []verifymodels.EdgeResult
	}{
		{name: "no edge names the branch", edges: []verifymodels.EdgeResult{{From: "draft", To: "triage", Status: sharedmodels.CheckStatusPass}}},
		{name: "every branch edge skipped", edges: []verifymodels.EdgeResult{
			{From: "draft", To: "triage", Status: sharedmodels.CheckStatusPass},
			{From: "triage", To: "route", Status: sharedmodels.CheckStatusSkipped},
		}},
	}
	for _, noEvidenceCase := range noEvidenceCases {
		t.Run(noEvidenceCase.name, func(t *testing.T) {
			fixture := newVerifyLadderBranchFixture(t, noEvidenceCase.edges)

			outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

			route, _ := verifyLadderFindNode(outcome.Report, "route")
			if route.Status != sharedmodels.CheckStatusUnknown {
				t.Errorf("expected route unknown, got %+v", route)
			}
			if !verifyLadderHasNote(outcome.Report.Layers[verifymodels.LayerL1].Notes, "not run: L1 is unknown") {
				t.Errorf("expected the stop note on L1, got %v", outcome.Report.Layers[verifymodels.LayerL1].Notes)
			}
			if fixture.log.count("Simulate") != 0 || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeBlocked {
				t.Errorf("expected the ladder blocked before L3, got %v and %v", fixture.log.entries, err)
			}
		})
	}

	t.Run("E40 branch without a data edge", func(t *testing.T) {
		fixture := newVerifyLadderServiceFixture(t)
		fixture.spec = verifyLadderSpecWithNodes(
			designmodels.SpecNode{ID: "clean", Kind: designmodels.NodeKindTransform, Effects: designmodels.NodeEffectNone},
			designmodels.SpecNode{ID: "route", Kind: designmodels.NodeKindBranch, Effects: designmodels.NodeEffectNone},
		)
		fixture.spec.Edges = [][2]string{{"clean", "route"}}

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{Full: true})

		route, _ := verifyLadderFindNode(outcome.Report, "route")
		if route.Status != sharedmodels.CheckStatusUnknown {
			t.Errorf("expected route unknown, got %+v", route)
		}
		if _, found := verifyLadderFindFailure(route.Failures, verify.VerifyAssertionNoResult); !found {
			t.Errorf("expected a no_result failure, got %+v", route.Failures)
		}
		if outcome.Report.Layers[verifymodels.LayerL2].Status != sharedmodels.CheckStatusSkipped || fixture.log.count("Simulate") != 0 {
			t.Errorf("expected L2 skipped and no L3, got %v", fixture.log.entries)
		}
		if outcome.Report.Verdict != verifymodels.VerdictBlocked || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeBlocked {
			t.Errorf("expected blocked, got %s and %v", outcome.Report.Verdict, err)
		}
	})

	t.Run("E41 --node on a branch", func(t *testing.T) {
		fixture := newVerifyLadderBranchFixture(t, nil)

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{NodeID: "route"})

		if len(fixture.nodeTestService.calls) != 0 || fixture.log.count("RunEdgeTests") != 0 {
			t.Errorf("expected neither the runner nor L2, got %v", fixture.log.entries)
		}
		route, _ := verifyLadderFindNode(outcome.Report, "route")
		if route.Status != sharedmodels.CheckStatusUnknown {
			t.Errorf("expected route unknown, got %+v", route)
		}
		if !verifyLadderHasNote(verifyLadderAllNotes(outcome.Report), "branch node needs L2; run the full ladder") {
			t.Errorf("expected the branch note, got %v", verifyLadderAllNotes(outcome.Report))
		}
		if outcome.Report.Verdict != verifymodels.VerdictBlocked || outcome.GateRecorded || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeBlocked {
			t.Errorf("expected blocked and no gate, got %s %v %v", outcome.Report.Verdict, outcome.GateRecorded, err)
		}
	})
}

// T29 (R26, R28, D20; spec E13, E42, E43, E47): missing agent eval runs are recorded, one case at a time, before scoring.
func TestRunVerificationRecordsMissingAgentEvalRunsBeforeScoring(t *testing.T) {
	t.Run("E42 every case run in file order without judge text", func(t *testing.T) {
		fixture := newVerifyLadderAgentFixture(t)
		fixture.saveEvalCases(t, "evals/triage/cases.jsonl", "c1", "c2", "c3")
		specHash := fixture.specHash(t)

		_, err := fixture.run(t, requests.VerifyRequest{})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		expectedCalls := []verifyLadderAgentEvalCall{}
		for _, caseID := range []string{"c1", "c2", "c3"} {
			expectedCalls = append(expectedCalls, verifyLadderAgentEvalCall{nodeID: "triage", runID: verify.AgentEvalRunID(specHash, "triage", caseID),
				caseID: caseID, caseInput: `{"inbox":"` + caseID + `"}`, specID: "x-scheduled-posts"})
		}
		if !reflect.DeepEqual(fixture.agentEvalRunner.calls, expectedCalls) {
			t.Errorf("expected %+v, got %+v", expectedCalls, fixture.agentEvalRunner.calls)
		}
		for _, call := range fixture.agentEvalRunner.calls {
			if strings.Contains(call.caseInput, "JUDGE-ONLY") || strings.Contains(call.caseInput, "CANARY") {
				t.Errorf("expected no judge text in the runner input, got %q", call.caseInput)
			}
		}
		if fixture.log.lastIndexOf("RunAgentEval") > fixture.log.indexOf("EvaluateAgentNode triage") {
			t.Errorf("expected every run before EvaluateAgentNode, got %v", fixture.log.entries)
		}
	})

	t.Run("E43 a recorded case is not run again", func(t *testing.T) {
		fixture := newVerifyLadderAgentFixture(t)
		fixture.saveEvalCases(t, "evals/triage/cases.jsonl", "c1", "c2", "c3")
		fixture.appendEvent(t, verify.AgentEvalRunID(fixture.specHash(t), "triage", "c1"))

		_, err := fixture.run(t, requests.VerifyRequest{})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if !reflect.DeepEqual(verifyLadderAgentCaseIDs(fixture.agentEvalRunner), []string{"c2", "c3"}) {
			t.Errorf("expected only c2 and c3 run, got %v", verifyLadderAgentCaseIDs(fixture.agentEvalRunner))
		}
	})

	t.Run("E47 only the first 50 cases", func(t *testing.T) {
		fixture := newVerifyLadderAgentFixture(t)
		caseIDs := []string{}
		for caseNumber := 1; caseNumber <= 60; caseNumber++ {
			caseIDs = append(caseIDs, fmt.Sprintf("c%02d", caseNumber))
		}
		fixture.saveEvalCases(t, "evals/triage/cases.jsonl", caseIDs...)

		_, err := fixture.run(t, requests.VerifyRequest{})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		ranCaseIDs := verifyLadderAgentCaseIDs(fixture.agentEvalRunner)
		if !reflect.DeepEqual(ranCaseIDs, caseIDs[:50]) {
			t.Errorf("expected c01 … c50, got %d cases %v", len(ranCaseIDs), ranCaseIDs)
		}
	})

	t.Run("custom eval set path", func(t *testing.T) {
		fixture := newVerifyLadderAgentFixture(t)
		fixture.spec.Nodes[1].Verify.Evals = "evals/custom/triage.jsonl"
		fixture.saveEvalCases(t, "evals/custom/triage.jsonl", "k1")

		_, err := fixture.run(t, requests.VerifyRequest{})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if !reflect.DeepEqual(verifyLadderAgentCaseIDs(fixture.agentEvalRunner), []string{"k1"}) {
			t.Errorf("expected the case of the eval_set file, got %v", verifyLadderAgentCaseIDs(fixture.agentEvalRunner))
		}
	})

	t.Run("missing case file", func(t *testing.T) {
		fixture := newVerifyLadderAgentFixture(t)

		_, err := fixture.run(t, requests.VerifyRequest{})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if len(fixture.agentEvalRunner.calls) != 0 || fixture.log.count("EvaluateAgentNode triage") != 1 {
			t.Errorf("expected no run and one EvaluateAgentNode, got %v", fixture.log.entries)
		}
	})

	t.Run("two agent nodes list the event log once", func(t *testing.T) {
		fixture := newVerifyLadderAgentFixture(t)
		fixture.spec.Nodes = append(fixture.spec.Nodes,
			designmodels.SpecNode{ID: "reply", Kind: designmodels.NodeKindAgent, Effects: designmodels.NodeEffectNone, In: map[string]string{"label": "triage.out"}})
		fixture.spec.Edges = append(fixture.spec.Edges, [2]string{"triage", "reply"})
		fixture.edgeTestService.layer.Edges = append(fixture.edgeTestService.layer.Edges, verifymodels.EdgeResult{From: "triage", To: "reply", Status: sharedmodels.CheckStatusPass})
		fixture.trajectoryEvalService.resultsByID["reply"] = verifyLadderPassingNode("reply", designmodels.NodeKindAgent)
		fixture.saveEvalCases(t, "evals/triage/cases.jsonl", "c1")
		fixture.saveEvalCases(t, "evals/reply/cases.jsonl", "r1")
		fixture.appendEvent(t, verify.AgentEvalRunID(fixture.specHash(t), "reply", "r1"))
		fixture.countingEventRepository = &verifyLadderCountingEventRepository{EventRepository: sharedrepositories.NewEventRepository(fixture.forgeStore)}

		_, err := fixture.run(t, requests.VerifyRequest{})

		if err != nil {
			t.Fatalf("expected a pass, got %v", err)
		}
		if fixture.countingEventRepository.listCount != 1 {
			t.Errorf("expected the event log listed once, got %d", fixture.countingEventRepository.listCount)
		}
		if !reflect.DeepEqual(verifyLadderAgentCaseIDs(fixture.agentEvalRunner), []string{"c1"}) {
			t.Errorf("expected only c1 run (r1 is recorded), got %v", verifyLadderAgentCaseIDs(fixture.agentEvalRunner))
		}
	})

	t.Run("E13 nil runner scores recorded runs only", func(t *testing.T) {
		fixture := newVerifyLadderAgentFixture(t)
		fixture.agentEvalRunner = nil
		delete(fixture.trajectoryEvalService.resultsByID, "triage")
		if err := fixture.projectStore.WriteFile("evals/triage/cases.jsonl", []byte("not a case\n")); err != nil {
			t.Fatalf("could not write the case file: %v", err)
		}

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		if fixture.log.count("EvaluateAgentNode triage") != 1 {
			t.Errorf("expected the node scored from the event log without loading cases, got %v", fixture.log.entries)
		}
		triage, _ := verifyLadderFindNode(outcome.Report, "triage")
		if triage.Status != sharedmodels.CheckStatusUnknown || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeBlocked {
			t.Errorf("expected triage unknown and exit 7, got %+v and %v", triage, err)
		}
	})
}

// T30 (R27, R16; spec E44, E45, E46, E48): runner and case-loading errors never pass an agent node.
func TestRunVerificationTurnsAgentEvalRunnerErrorsIntoErrorInfra(t *testing.T) {
	t.Run("E44 runner fails on c2", func(t *testing.T) {
		fixture := newVerifyLadderAgentFixture(t)
		fixture.saveEvalCases(t, "evals/triage/cases.jsonl", "c1", "c2", "c3")
		fixture.agentEvalRunner.errorsByCase["c2"] = errors.New("sandbox crashed")

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		if !reflect.DeepEqual(verifyLadderAgentCaseIDs(fixture.agentEvalRunner), []string{"c1", "c2"}) {
			t.Errorf("expected c3 not run, got %v", verifyLadderAgentCaseIDs(fixture.agentEvalRunner))
		}
		if fixture.log.count("EvaluateAgentNode triage") != 0 {
			t.Errorf("expected no EvaluateAgentNode, got %v", fixture.log.entries)
		}
		triage, _ := verifyLadderFindNode(outcome.Report, "triage")
		expectedFailures := []sharedmodels.CheckFailure{{Assertion: "agent_eval_infra", Message: "sandbox crashed"}}
		if triage.Status != sharedmodels.CheckStatusErrorInfra || !verifyLadderSameAssertionsAndMessages(triage.Failures, expectedFailures) {
			t.Errorf("expected triage error_infra with %+v, got %+v", expectedFailures, triage)
		}
		if outcome.Report.Verdict != verifymodels.VerdictError || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
			t.Errorf("expected verdict error and exit 9, got %s and %v", outcome.Report.Verdict, err)
		}
	})

	for _, cancelError := range []error{context.Canceled, verifyLadderNewExitCodeError(10, "aborted")} {
		t.Run("E45 runner cancelled: "+cancelError.Error(), func(t *testing.T) {
			fixture := newVerifyLadderAgentFixture(t)
			fixture.saveEvalCases(t, "evals/triage/cases.jsonl", "c1", "c2")
			fixture.agentEvalRunner.errorsByCase["c1"] = cancelError

			_, err := fixture.run(t, requests.VerifyRequest{})

			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled {
				t.Fatalf("expected exit 10, got %v", err)
			}
			if len(fixture.reportFiles(t)) != 0 || fixture.log.count("BlockPhase") != 0 {
				t.Errorf("expected no report and no block, got %v", fixture.log.entries)
			}
		})
	}

	t.Run("E46 bad line in the case file", func(t *testing.T) {
		fixture := newVerifyLadderAgentFixture(t)
		if err := fixture.projectStore.WriteFile("evals/triage/cases.jsonl", []byte("not a case\n")); err != nil {
			t.Fatalf("could not write the case file: %v", err)
		}

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		if len(fixture.agentEvalRunner.calls) != 0 || fixture.log.count("EvaluateAgentNode") != 0 {
			t.Errorf("expected no run and no scoring, got %v", fixture.log.entries)
		}
		triage, _ := verifyLadderFindNode(outcome.Report, "triage")
		if _, found := verifyLadderFindFailure(triage.Failures, "agent_eval_cases"); triage.Status != sharedmodels.CheckStatusUnknown || !found {
			t.Errorf("expected triage unknown with agent_eval_cases, got %+v", triage)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeBlocked {
			t.Errorf("expected exit 7, got %v", err)
		}
	})

	t.Run("E48 event log unreadable", func(t *testing.T) {
		fixture := newVerifyLadderAgentFixture(t)
		fixture.saveEvalCases(t, "evals/triage/cases.jsonl", "c1")
		if err := fixture.forgeStore.WriteFile("events.jsonl", []byte("not json\n")); err != nil {
			t.Fatalf("could not write the log: %v", err)
		}

		outcome, err := fixture.runWithReport(t, requests.VerifyRequest{})

		if len(fixture.agentEvalRunner.calls) != 0 {
			t.Errorf("expected no run, got %+v", fixture.agentEvalRunner.calls)
		}
		triage, _ := verifyLadderFindNode(outcome.Report, "triage")
		if _, found := verifyLadderFindFailure(triage.Failures, "agent_eval_infra"); triage.Status != sharedmodels.CheckStatusErrorInfra || !found {
			t.Errorf("expected triage error_infra with agent_eval_infra, got %+v", triage)
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
			t.Errorf("expected exit 9, got %v", err)
		}
	})

	t.Run("case file unreadable", func(t *testing.T) {
		fixture := newVerifyLadderAgentFixture(t)
		fixture.evalProjectStore = &verifyLadderReadFailingStore{MemoryFileStore: fixture.projectStore}

		outcome, _ := fixture.runWithReport(t, requests.VerifyRequest{})

		triage, _ := verifyLadderFindNode(outcome.Report, "triage")
		if triage.Status != sharedmodels.CheckStatusErrorInfra || len(fixture.agentEvalRunner.calls) != 0 {
			t.Errorf("expected triage error_infra and no run, got %+v", triage)
		}
	})
}

// verifyLadderRequireInvalidField fails unless err is ErrInvalidInput for the field.
func verifyLadderRequireInvalidField(t *testing.T, err error, field string) {
	t.Helper()

	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) || invalidInputError.Field != field {
		t.Errorf("expected ErrInvalidInput for %q, got %v", field, err)
	}
}

// verifyLadderLintReport returns a failing or warning lint report with the given numbers of findings on node fetch.
func verifyLadderLintReport(errorCount int, warningCount int) designmodels.LintReport {
	report := designmodels.LintReport{SpecPath: "spec.yaml", Findings: []designmodels.LintFinding{}, RulesRun: 14, Passed: errorCount == 0}
	for number := 1; number <= errorCount; number++ {
		report.Findings = append(report.Findings, designmodels.LintFinding{RuleID: fmt.Sprintf("L0-%02d", number),
			Severity: designmodels.LintSeverityError, NodeID: "fetch", Message: fmt.Sprintf("problem %d", number)})
	}
	for number := 1; number <= warningCount; number++ {
		report.Findings = append(report.Findings, designmodels.LintFinding{RuleID: "L0-09",
			Severity: designmodels.LintSeverityWarning, NodeID: "draft", Message: fmt.Sprintf("warning %d", number)})
	}
	return report
}

// verifyLadderReadOnlySpec is load (transform) → shape (transform), read-only and with a data edge.
func verifyLadderReadOnlySpec() *designmodels.WorkflowSpec {
	spec := verifyLadderSpecWithNodes(
		designmodels.SpecNode{ID: "load", Kind: designmodels.NodeKindTransform, Effects: designmodels.NodeEffectNone},
		designmodels.SpecNode{ID: "shape", Kind: designmodels.NodeKindTransform, Effects: designmodels.NodeEffectNone, In: map[string]string{"rows": "load.out"}},
	)
	spec.Edges = [][2]string{{"load", "shape"}}
	return spec
}

// newVerifyLadderScopedFixture uses fetch (action) → draft (llm) → guard (check) → publish (action).
func newVerifyLadderScopedFixture(t *testing.T) *verifyLadderServiceFixture {
	t.Helper()

	fixture := newVerifyLadderServiceFixture(t)
	fixture.spec.Nodes = []designmodels.SpecNode{
		fixture.spec.Nodes[0],
		fixture.spec.Nodes[1],
		{ID: "guard", Kind: designmodels.NodeKindCheck, Effects: designmodels.NodeEffectNone, In: map[string]string{"text": "draft.out.text"}},
		fixture.spec.Nodes[2],
	}
	fixture.spec.Edges = [][2]string{{"fetch", "draft"}, {"draft", "guard"}, {"guard", "publish"}}
	return fixture
}

// verifyLadderSaveEarlierReport saves an earlier report whose four L1 nodes pass unless a status or kind is overridden.
func verifyLadderSaveEarlierReport(t *testing.T, fixture *verifyLadderServiceFixture, createdAt time.Time,
	statuses map[string]sharedmodels.CheckStatus, kinds map[string]string) {
	t.Helper()

	nodes := []verifymodels.NodeResult{}
	for _, specNode := range fixture.spec.Nodes {
		node := verifymodels.NodeResult{ID: specNode.ID, Kind: specNode.Kind, Status: sharedmodels.CheckStatusPass, Metrics: map[string]string{"idempotent": "true"}}
		if status, found := statuses[specNode.ID]; found {
			node.Status = status
		}
		if kind, found := kinds[specNode.ID]; found {
			node.Kind = kind
		}
		nodes = append(nodes, node)
	}
	report := testutil.NewTestVerifyReport()
	report.CreatedAt = createdAt
	report.Layers[verifymodels.LayerL1] = verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass, Nodes: nodes}
	if _, err := verifyrepositories.NewReportRepository(fixture.forgeStore).SaveReport(report); err != nil {
		t.Fatalf("could not save the earlier report: %v", err)
	}
}

// newVerifyLadderBranchFixture uses clean (transform) → draft (llm) → triage (agent) → route (branch), all bound by data,
// with the given L2 edge results.
func newVerifyLadderBranchFixture(t *testing.T, edges []verifymodels.EdgeResult) *verifyLadderServiceFixture {
	t.Helper()

	fixture := newVerifyLadderServiceFixture(t)
	fixture.spec = verifyLadderSpecWithNodes(
		designmodels.SpecNode{ID: "clean", Kind: designmodels.NodeKindTransform, Effects: designmodels.NodeEffectNone},
		designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, Effects: designmodels.NodeEffectNone, In: map[string]string{"text": "clean.out"}},
		designmodels.SpecNode{ID: "triage", Kind: designmodels.NodeKindAgent, Effects: designmodels.NodeEffectNone, In: map[string]string{"draft": "draft.out"}},
		designmodels.SpecNode{ID: "route", Kind: designmodels.NodeKindBranch, Effects: designmodels.NodeEffectNone, In: map[string]string{"label": "triage.out.label"}},
	)
	fixture.spec.Edges = [][2]string{{"clean", "draft"}, {"draft", "triage"}, {"triage", "route"}}
	fixture.trajectoryEvalService.resultsByID["triage"] = verifyLadderPassingNode("triage", designmodels.NodeKindAgent)
	fixture.edgeTestService.layer = verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass, Edges: edges}
	return fixture
}

// newVerifyLadderAgentFixture uses fetch (action) → triage (agent), a passing trajectory eval and a recording runner.
func newVerifyLadderAgentFixture(t *testing.T) *verifyLadderServiceFixture {
	t.Helper()

	fixture := newVerifyLadderServiceFixture(t)
	fixture.spec = verifyLadderSpecWithNodes(
		designmodels.SpecNode{ID: "fetch", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectRead},
		designmodels.SpecNode{ID: "triage", Kind: designmodels.NodeKindAgent, Effects: designmodels.NodeEffectNone, In: map[string]string{"inbox": "fetch.out"}},
	)
	fixture.spec.Edges = [][2]string{{"fetch", "triage"}}
	fixture.edgeTestService.layer = verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass, Edges: []verifymodels.EdgeResult{{From: "fetch", To: "triage", Status: sharedmodels.CheckStatusPass}}}
	fixture.trajectoryEvalService.resultsByID["triage"] = verifyLadderPassingNode("triage", designmodels.NodeKindAgent)
	fixture.agentEvalRunner = &verifyLadderFakeAgentEvalRunner{log: fixture.log, errorsByCase: map[string]error{}}
	return fixture
}

// verifyLadderAgentCaseIDs returns the case ids the runner got, in order.
func verifyLadderAgentCaseIDs(runner *verifyLadderFakeAgentEvalRunner) []string {
	caseIDs := []string{}
	for _, call := range runner.calls {
		caseIDs = append(caseIDs, call.caseID)
	}
	return caseIDs
}

// verifyLadderSameAssertionsAndMessages compares failures by assertion and message only.
func verifyLadderSameAssertionsAndMessages(actual []sharedmodels.CheckFailure, expected []sharedmodels.CheckFailure) bool {
	if len(actual) != len(expected) {
		return false
	}
	for index := range actual {
		if actual[index].Assertion != expected[index].Assertion || actual[index].Message != expected[index].Message {
			return false
		}
	}
	return true
}

// verifyLadderRequireSameJSON fails unless both reports encode to the same JSON.
func verifyLadderRequireSameJSON(t *testing.T, actual *verifymodels.VerifyReport, expected *verifymodels.VerifyReport) {
	t.Helper()

	actualJSON, actualErr := json.Marshal(actual)
	expectedJSON, expectedErr := json.Marshal(expected)
	if actualErr != nil || expectedErr != nil {
		t.Fatalf("could not encode the reports: %v %v", actualErr, expectedErr)
	}
	if !bytes.Equal(actualJSON, expectedJSON) {
		t.Errorf("expected the same report\nactual:   %s\nexpected: %s", actualJSON, expectedJSON)
	}
}

// The report carries the target of the signed contract.
func TestVerifyCopiesTheSignedTargetIntoTheReport(t *testing.T) {
	fixture := newVerifyLadderServiceFixture(t)
	fixture.intent.Target = &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer}

	outcome, _ := fixture.runWithReport(t, requests.VerifyRequest{})

	if outcome.Report.Target == nil || outcome.Report.Target.Framework != "crewai" {
		t.Errorf("target = %+v, want the signed crewai target", outcome.Report.Target)
	}
}

// Slice 17: verify reports which folder was tested: tested for direct TypeScript/Python, converted, not tested for the
// unfinished frameworks that still test today's TypeScript product.
func TestVerifyReportsTheTestedFolderAndTheConvertedStatus(t *testing.T) {
	testCases := []struct {
		framework  string
		wantFolder string
		wantStatus string
	}{
		{framework: "", wantFolder: "src", wantStatus: "tested"},
		{framework: "python", wantFolder: "exports/python", wantStatus: "tested"},
		{framework: "crewai", wantFolder: "exports/crewai", wantStatus: "tested"},
		{framework: "langgraph", wantFolder: "exports/langgraph", wantStatus: "tested"},
		{framework: "n8n", wantFolder: "exports/n8n", wantStatus: "tested"},
		{framework: "agent-sdk", wantFolder: "exports/agent-sdk", wantStatus: "tested"},
	}
	for _, testCase := range testCases {
		name := testCase.framework
		if name == "" {
			name = "typescript"
		}
		t.Run(name, func(t *testing.T) {
			fixture := newVerifyLadderServiceFixture(t)
			if testCase.framework != "" {
				fixture.intent.Target = &sharedmodels.ProductTarget{Framework: testCase.framework, Hosting: sharedmodels.HostingThisComputer}
			}
			if testCase.framework == "n8n" {
				fixture.simulationService.layer = verifymodels.LayerResult{
					Status:     sharedmodels.CheckStatusPass,
					Simulation: &verifymodels.SimulationResult{RunID: verifyLadderTestRunID, Window: "7d", Ledger: map[string]string{"n8n_check": simulate.N8nCheckPassed}},
				}
			}
			outcome, _ := fixture.runWithReport(t, requests.VerifyRequest{})
			if outcome.Report == nil {
				t.Fatal("expected a report")
			}
			if outcome.Report.TestedFolder != testCase.wantFolder || outcome.Report.TestStatus != testCase.wantStatus {
				t.Errorf("report tested folder/status = %q/%q, want %q/%q", outcome.Report.TestedFolder, outcome.Report.TestStatus, testCase.wantFolder, testCase.wantStatus)
			}
			note := "tested folder: " + testCase.wantFolder + " (" + testCase.wantStatus + ")"
			if !verifyLadderHasNote(outcome.Report.Layers[verifymodels.LayerL0].Notes, note) {
				t.Errorf("expected the note %q on L0, got %v", note, outcome.Report.Layers[verifymodels.LayerL0].Notes)
			}
			if testCase.wantStatus != "tested" && strings.Contains(outcome.Report.TestStatus, "done") {
				t.Errorf("an unfinished framework must never say done: %q", outcome.Report.TestStatus)
			}
		})
	}
}

// Slice 19 re-review M1: verify reports exports/n8n (tested) only when the L3 n8n container check actually passed;
// unknown (container unavailable) and failed checks leave the tested folder and status empty with no tested note.
func TestVerifyN8nTestedStatusComesFromTheL3CheckResult(t *testing.T) {
	testCases := []struct {
		name       string
		status     sharedmodels.CheckStatus
		ledger     string
		wantFolder string
		wantStatus string
	}{
		{name: "passed", status: sharedmodels.CheckStatusPass, ledger: simulate.N8nCheckPassed, wantFolder: "exports/n8n", wantStatus: shared.TestStatusTested},
		{name: "unavailable", status: sharedmodels.CheckStatusUnknown, ledger: "not checked", wantFolder: "", wantStatus: ""},
		{name: "failed", status: sharedmodels.CheckStatusFail, ledger: "failed", wantFolder: "", wantStatus: ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fixture := newVerifyLadderServiceFixture(t)
			fixture.intent.Target = &sharedmodels.ProductTarget{Framework: "n8n", Hosting: sharedmodels.HostingN8nSelfHosted}
			fixture.simulationService.layer = verifymodels.LayerResult{
				Status:     testCase.status,
				Simulation: &verifymodels.SimulationResult{RunID: verifyLadderTestRunID, Window: "7d", Ledger: map[string]string{"n8n_check": testCase.ledger}},
			}
			outcome, _ := fixture.runWithReport(t, requests.VerifyRequest{})
			if outcome.Report.TestedFolder != testCase.wantFolder || outcome.Report.TestStatus != testCase.wantStatus {
				t.Errorf("report tested folder/status = %q/%q, want %q/%q", outcome.Report.TestedFolder, outcome.Report.TestStatus, testCase.wantFolder, testCase.wantStatus)
			}
			notes := outcome.Report.Layers[verifymodels.LayerL0].Notes
			hasTestedNote := verifyLadderHasNote(notes, "tested folder: exports/n8n (tested)")
			if testCase.wantStatus == shared.TestStatusTested && !hasTestedNote {
				t.Errorf("expected the tested folder note for a passing check, got %v", notes)
			}
			if testCase.wantStatus == "" && (hasTestedNote || verifyLadderHasNote(notes, "(tested)")) {
				t.Errorf("a non-passing n8n check must not add a tested folder note, got %v", notes)
			}
		})
	}
}

// F3 (slice 19 review): an n8n product has no Node test files; verify skips the Node L1/L2 test-file runners,
// reports both layers as not checked (unknown) and still reaches the n8n simulation/proof layer.
func TestRunVerificationN8nSkipsNodeAndEdgeTestRunnersAndReportsNotChecked(t *testing.T) {
	fixture := newVerifyLadderServiceFixture(t)
	fixture.intent.Target = &sharedmodels.ProductTarget{Framework: "n8n", Hosting: sharedmodels.HostingN8nSelfHosted}

	outcome, _ := fixture.runWithReport(t, requests.VerifyRequest{})

	if len(fixture.nodeTestService.calls) != 0 || fixture.log.count("RunNodeTests") != 0 {
		t.Errorf("n8n verify must not call the Node L1 test-file runner, calls %v log %v", fixture.nodeTestService.calls, fixture.log.entries)
	}
	if fixture.log.count("RunEdgeTests") != 0 {
		t.Errorf("n8n verify must not call the Node L2 edge test runner, log %v", fixture.log.entries)
	}
	if len(fixture.llmEvalService.calls) != 0 {
		t.Errorf("n8n verify must not run Node LLM evals, calls %v", fixture.llmEvalService.calls)
	}
	for _, layerName := range []string{verifymodels.LayerL1, verifymodels.LayerL2} {
		layer := outcome.Report.Layers[layerName]
		if layer.Status == sharedmodels.CheckStatusPass {
			t.Errorf("n8n %s must never pass when Node test files are not checked: %+v", layerName, layer)
		}
		if !verifyLadderHasNote(layer.Notes, "not checked") {
			t.Errorf("n8n %s must say not checked with a reason, got notes %v", layerName, layer.Notes)
		}
		if !verifyLadderHasNote(layer.Notes, "n8n") {
			t.Errorf("n8n %s not-checked reason should name n8n, got %v", layerName, layer.Notes)
		}
	}
	if fixture.log.count("Simulate") != 1 {
		t.Errorf("expected n8n verify to reach the n8n simulation/proof check, log %v", fixture.log.entries)
	}
}

// The L1 layer says which step skipped a test and why, so the report does not hide it behind a pass.
func TestRunVerificationNotesWhyAStepSkippedATest(t *testing.T) {
	fixture := newVerifyLadderServiceFixture(t)
	result := fixture.nodeTestService.resultsByID["fetch"]
	result.SkipReason = "no output was checked"
	fixture.nodeTestService.resultsByID["fetch"] = result

	outcome, err := fixture.runWithReport(t, requests.VerifyRequest{NodeID: "fetch"})

	if err != nil {
		t.Fatalf("expected a pass, got %v", err)
	}
	notes := outcome.Report.Layers[verifymodels.LayerL1].Notes
	if !slices.Contains(notes, "step fetch: no output was checked") {
		t.Errorf("expected a note about the skipped test, got %q", notes)
	}
}
