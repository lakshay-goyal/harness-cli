package verify_test

import (
	"context"
	"errors"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"

	verify "harness_cli/internal/services/verify"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/simulateerrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/testutil"
)

// verifyLadderEligibleReason is the fixed fast-path reason of an eligible spec (§4.3).
const verifyLadderEligibleReason = "read-only, no llm or agent node, no irreversible action"

// verifyLadderTestReportPath is the path the first report of FixedTime is saved under.
const verifyLadderTestReportPath = "reports/verify-2026-11-28T09-00.json"

// verifyLadderExitCodeError is an error with a chosen exit code, like any typed apperrors error.
type verifyLadderExitCodeError struct {
	code int
	text string
}

// Error returns the text.
func (err *verifyLadderExitCodeError) Error() string { return err.text }

// ExitCode returns the chosen exit code.
func (err *verifyLadderExitCodeError) ExitCode() int { return err.code }

// verifyLadderNewExitCodeError returns an error with the exit code and the text "<text> (exit <code>)".
func verifyLadderNewExitCodeError(code int, text string) error {
	return &verifyLadderExitCodeError{code: code, text: text + " (exit " + strconv.Itoa(code) + ")"}
}

// verifyLadderSpecWithNodes returns a spec holding only the given nodes.
func verifyLadderSpecWithNodes(nodes ...designmodels.SpecNode) *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{Version: 1, ID: "x-scheduled-posts", Nodes: nodes}
}

// T02 (R09, D07): DecideFastPath checks F1..F4 and gives one reason per broken rule, in rule order.
func TestDecideFastPathAppliesEveryRule(t *testing.T) {
	transformNode := designmodels.SpecNode{ID: "shape", Kind: designmodels.NodeKindTransform, Effects: designmodels.NodeEffectNone}
	readNode := designmodels.SpecNode{ID: "fetch", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectRead}
	writeNode := designmodels.SpecNode{ID: "save", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectWrite}
	externalWriteNode := designmodels.SpecNode{ID: "publish", Kind: designmodels.NodeKindAction, Effects: designmodels.NodeEffectExternalWrite}
	llmNode := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, Effects: designmodels.NodeEffectNone}
	agentNode := designmodels.SpecNode{ID: "triage", Kind: designmodels.NodeKindAgent, Effects: designmodels.NodeEffectNone}
	irreversibleIntent := testutil.NewJobSearchIntent()
	irreversibleIntent.IrreversibleActions = []intakemodels.IrreversibleAction{{Action: "submit an application"}}
	regulatedIntent := testutil.NewJobSearchIntent()
	regulatedIntent.RegulatedDomain = "health"
	everythingIntent := testutil.NewJobSearchIntent()
	everythingIntent.IrreversibleActions = []intakemodels.IrreversibleAction{{Action: "submit an application"}}
	everythingIntent.RegulatedDomain = "finance"

	testCases := []struct {
		name             string
		spec             *designmodels.WorkflowSpec
		intent           *intakemodels.IntentContract
		expectedEligible bool
		expectedReasons  []string
	}{
		{
			name: "read-only transform and read nodes", spec: verifyLadderSpecWithNodes(readNode, transformNode),
			intent: testutil.NewJobSearchIntent(), expectedEligible: true, expectedReasons: []string{verifyLadderEligibleReason},
		},
		{
			name: "F1 write", spec: verifyLadderSpecWithNodes(readNode, writeNode),
			intent: testutil.NewJobSearchIntent(), expectedReasons: []string{"node save has effects write"},
		},
		{
			name: "F1 external_write", spec: verifyLadderSpecWithNodes(transformNode, externalWriteNode),
			intent: testutil.NewJobSearchIntent(), expectedReasons: []string{"node publish has effects external_write"},
		},
		{
			name: "F2 llm", spec: verifyLadderSpecWithNodes(readNode, llmNode),
			intent: testutil.NewJobSearchIntent(), expectedReasons: []string{"node draft is an llm node"},
		},
		{
			name: "F2 agent", spec: verifyLadderSpecWithNodes(agentNode),
			intent: testutil.NewJobSearchIntent(), expectedReasons: []string{"node triage is an agent node"},
		},
		{
			name: "F3 irreversible actions", spec: verifyLadderSpecWithNodes(readNode),
			intent: irreversibleIntent, expectedReasons: []string{"the intent lists irreversible actions"},
		},
		{
			name: "F4 regulated domain", spec: verifyLadderSpecWithNodes(readNode),
			intent: regulatedIntent, expectedReasons: []string{"the intent is in the regulated domain health"},
		},
		{
			name: "every rule broken", spec: verifyLadderSpecWithNodes(llmNode, externalWriteNode),
			intent: everythingIntent,
			expectedReasons: []string{
				"node publish has effects external_write",
				"node draft is an llm node",
				"the intent lists irreversible actions",
				"the intent is in the regulated domain finance",
			},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			decision := verify.DecideFastPath(testCase.spec, testCase.intent)

			if decision.Eligible != testCase.expectedEligible {
				t.Errorf("expected eligible %v, got %v", testCase.expectedEligible, decision.Eligible)
			}
			if !reflect.DeepEqual(decision.Reasons, testCase.expectedReasons) {
				t.Errorf("expected reasons %q, got %q", testCase.expectedReasons, decision.Reasons)
			}
		})
	}
}

// T03 (R13, R17, D05; finder E09): the mandatory layers follow the top layer, the fast path and the data edges.
func TestMandatoryVerifyLayersFollowsTopLayerFastPathAndDataEdges(t *testing.T) {
	testCases := []struct {
		name           string
		topLayer       string
		fastPath       bool
		dataEdges      bool
		expectedLayers []string
	}{
		{name: "full ladder with data edges", topLayer: verifymodels.LayerL4, dataEdges: true, expectedLayers: []string{"L0", "L1", "L2", "L3", "L4"}},
		{name: "full ladder without data edges", topLayer: verifymodels.LayerL4, expectedLayers: []string{"L0", "L1", "L3", "L4"}},
		{name: "fast path", topLayer: verifymodels.LayerL4, fastPath: true, dataEdges: true, expectedLayers: []string{"L0"}},
		{name: "top L1", topLayer: verifymodels.LayerL1, dataEdges: true, expectedLayers: []string{"L0", "L1"}},
		{name: "top L0", topLayer: verifymodels.LayerL0, dataEdges: true, expectedLayers: []string{"L0"}},
		{name: "top L2 with data edges", topLayer: verifymodels.LayerL2, dataEdges: true, expectedLayers: []string{"L0", "L1", "L2"}},
		{name: "top L2 without data edges", topLayer: verifymodels.LayerL2, expectedLayers: []string{"L0", "L1"}},
		{name: "top L3 without data edges", topLayer: verifymodels.LayerL3, expectedLayers: []string{"L0", "L1", "L3"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			layers := verify.MandatoryVerifyLayers(testCase.topLayer, testCase.fastPath, testCase.dataEdges)

			if !reflect.DeepEqual(layers, testCase.expectedLayers) {
				t.Errorf("expected %v, got %v", testCase.expectedLayers, layers)
			}
		})
	}
}

// T03 (R13): HasDataEdges is true only when a node input is bound to another node's output.
func TestHasDataEdgesNeedsAnInputBoundToAnotherNodesOutput(t *testing.T) {
	fetchNode := designmodels.SpecNode{ID: "fetch", Kind: designmodels.NodeKindAction}
	boundNode := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, In: map[string]string{"item": "fetch.out"}}
	fieldBoundNode := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, In: map[string]string{"title": "fetch.out.title"}}
	literalNode := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, In: map[string]string{"tone": "friendly"}}
	controlOnlySpec := verifyLadderSpecWithNodes(fetchNode, literalNode)
	controlOnlySpec.Edges = [][2]string{{"fetch", "draft"}}

	testCases := []struct {
		name     string
		spec     *designmodels.WorkflowSpec
		expected bool
	}{
		{name: "whole output bound", spec: verifyLadderSpecWithNodes(fetchNode, boundNode), expected: true},
		{name: "one field bound", spec: verifyLadderSpecWithNodes(fetchNode, fieldBoundNode), expected: true},
		{name: "literal input and a control edge", spec: controlOnlySpec, expected: false},
		{name: "no inputs", spec: verifyLadderSpecWithNodes(fetchNode), expected: false},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			hasDataEdges := verify.HasDataEdges(testCase.spec)

			if hasDataEdges != testCase.expected {
				t.Errorf("expected %v, got %v", testCase.expected, hasDataEdges)
			}
		})
	}
}

// T04 (R12; spec E16, E17; finder E16): metric text is read as a number, a fraction or a boolean, and fails closed.
func TestParseVerifyMetricValueReadsDecimalsFractionsAndBooleans(t *testing.T) {
	testCases := []struct {
		text          string
		expectedValue float64
		expectedOK    bool
	}{
		{text: "0.92", expectedValue: 0.92, expectedOK: true},
		{text: "0.90", expectedValue: 0.9, expectedOK: true},
		{text: "1", expectedValue: 1, expectedOK: true},
		{text: "9/9", expectedValue: 1, expectedOK: true},
		{text: "3/4", expectedValue: 0.75, expectedOK: true},
		{text: "true", expectedValue: 1, expectedOK: true},
		{text: "false", expectedValue: 0, expectedOK: true},
		{text: "n/a"},
		{text: "0/0"},
		{text: "9/0"},
		{text: "-1/2"},
		{text: "1/-2"},
		{text: "1/2/3"},
		{text: "NaN"},
		{text: "Inf"},
		{text: "+Inf"},
		{text: "abc"},
		{text: ""},
		{text: " 0.9 "},
		{text: "TRUE"},
	}

	for _, testCase := range testCases {
		t.Run(strconv.Quote(testCase.text), func(t *testing.T) {
			value, ok := verify.ParseVerifyMetricValue(testCase.text)

			if ok != testCase.expectedOK {
				t.Fatalf("expected ok %v, got %v (value %v)", testCase.expectedOK, ok, value)
			}
			if ok && math.Abs(value-testCase.expectedValue) > 1e-9 {
				t.Errorf("expected %v, got %v", testCase.expectedValue, value)
			}
		})
	}
}

// T05 (R12, D08; spec E14, E15, E16, E17; finder E17): a threshold without a measured value is unknown and a
// value below it fails, even when the evaluator said pass.
func TestCheckNodeThresholdsFailsClosed(t *testing.T) {
	testCases := []struct {
		name              string
		thresholds        map[string]float64
		result            verifymodels.NodeResult
		expectedStatus    sharedmodels.CheckStatus
		expectedAssertion string // "" means the result must come back unchanged
		expectedMessage   string // checked only when not blank
	}{
		{
			name:           "E14 metric missing",
			thresholds:     map[string]float64{"error_paths": 1.0},
			result:         verifymodels.NodeResult{ID: "publish", Kind: designmodels.NodeKindAction, Status: sharedmodels.CheckStatusPass},
			expectedStatus: sharedmodels.CheckStatusUnknown, expectedAssertion: verify.VerifyAssertionUnmeasured,
		},
		{
			name:       "E15 below threshold although the evaluator said pass",
			thresholds: map[string]float64{"rubric_pass": 0.9},
			result: verifymodels.NodeResult{ID: "draft", Kind: designmodels.NodeKindLLM, Status: sharedmodels.CheckStatusPass,
				Metrics: map[string]string{"rubric_pass": "0.85"}},
			expectedStatus: sharedmodels.CheckStatusFail, expectedAssertion: verify.VerifyAssertionThreshold,
			expectedMessage: "rubric_pass 0.85 is below 0.9",
		},
		{
			name:       "rounding just below the threshold",
			thresholds: map[string]float64{"rubric_pass": 0.9},
			result: verifymodels.NodeResult{ID: "draft", Kind: designmodels.NodeKindLLM, Status: sharedmodels.CheckStatusPass,
				Metrics: map[string]string{"rubric_pass": "0.8999999"}},
			expectedStatus: sharedmodels.CheckStatusFail, expectedAssertion: verify.VerifyAssertionThreshold,
		},
		{
			name:       "E17 n/a",
			thresholds: map[string]float64{"rubric_pass": 0.9},
			result: verifymodels.NodeResult{ID: "draft", Kind: designmodels.NodeKindLLM, Status: sharedmodels.CheckStatusPass,
				Metrics: map[string]string{"rubric_pass": "n/a"}},
			expectedStatus: sharedmodels.CheckStatusUnknown, expectedAssertion: verify.VerifyAssertionUnmeasured,
		},
		{
			name:       "E17 0/0",
			thresholds: map[string]float64{"error_paths": 1.0},
			result: verifymodels.NodeResult{ID: "publish", Kind: designmodels.NodeKindAction, Status: sharedmodels.CheckStatusPass,
				Metrics: map[string]string{"error_paths": "0/0"}},
			expectedStatus: sharedmodels.CheckStatusUnknown, expectedAssertion: verify.VerifyAssertionUnmeasured,
		},
		{
			name:       "E17 NaN",
			thresholds: map[string]float64{"rubric_pass": 0.9},
			result: verifymodels.NodeResult{ID: "draft", Kind: designmodels.NodeKindLLM, Status: sharedmodels.CheckStatusPass,
				Metrics: map[string]string{"rubric_pass": "NaN"}},
			expectedStatus: sharedmodels.CheckStatusUnknown, expectedAssertion: verify.VerifyAssertionUnmeasured,
		},
		{
			name:       "E17 abc",
			thresholds: map[string]float64{"rubric_pass": 0.9},
			result: verifymodels.NodeResult{ID: "draft", Kind: designmodels.NodeKindLLM, Status: sharedmodels.CheckStatusPass,
				Metrics: map[string]string{"rubric_pass": "abc"}},
			expectedStatus: sharedmodels.CheckStatusUnknown, expectedAssertion: verify.VerifyAssertionUnmeasured,
		},
		{
			name:           "unmeasured never hides an earlier fail",
			thresholds:     map[string]float64{"rubric_pass": 0.9},
			result:         verifymodels.NodeResult{ID: "draft", Kind: designmodels.NodeKindLLM, Status: sharedmodels.CheckStatusFail},
			expectedStatus: sharedmodels.CheckStatusFail, expectedAssertion: verify.VerifyAssertionUnmeasured,
		},
		{
			name:       "E16 9/9 meets 1.0",
			thresholds: map[string]float64{"mutants_killed": 1.0},
			result: verifymodels.NodeResult{ID: "guard", Kind: designmodels.NodeKindCheck, Status: sharedmodels.CheckStatusPass,
				Metrics: map[string]string{"mutants_killed": "9/9"}},
			expectedStatus: sharedmodels.CheckStatusPass,
		},
		{
			name:       "0.90 meets 0.9",
			thresholds: map[string]float64{"rubric_pass": 0.9},
			result: verifymodels.NodeResult{ID: "draft", Kind: designmodels.NodeKindLLM, Status: sharedmodels.CheckStatusPass,
				Metrics: map[string]string{"rubric_pass": "0.90"}},
			expectedStatus: sharedmodels.CheckStatusPass,
		},
		{
			name:       "true meets 1.0",
			thresholds: map[string]float64{"idempotent": 1.0},
			result: verifymodels.NodeResult{ID: "publish", Kind: designmodels.NodeKindAction, Status: sharedmodels.CheckStatusWarn,
				Metrics: map[string]string{"idempotent": "true"}},
			expectedStatus: sharedmodels.CheckStatusWarn,
		},
		{
			name: "no thresholds",
			result: verifymodels.NodeResult{ID: "draft", Kind: designmodels.NodeKindLLM, Status: sharedmodels.CheckStatusPass,
				Metrics: map[string]string{"rubric_pass": "0.1"}},
			expectedStatus: sharedmodels.CheckStatusPass,
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			node := designmodels.SpecNode{ID: testCase.result.ID, Kind: testCase.result.Kind, Verify: designmodels.NodeVerify{Thresholds: testCase.thresholds}}

			checked := verify.CheckNodeThresholds(node, testCase.result)

			if checked.Status != testCase.expectedStatus {
				t.Errorf("expected status %q, got %q", testCase.expectedStatus, checked.Status)
			}
			if testCase.expectedAssertion == "" {
				if !reflect.DeepEqual(checked, testCase.result) {
					t.Errorf("expected the result unchanged, got %+v", checked)
				}
				return
			}
			failure, found := verifyLadderFindFailure(checked.Failures, testCase.expectedAssertion)
			if !found {
				t.Fatalf("expected a %q failure, got %+v", testCase.expectedAssertion, checked.Failures)
			}
			if testCase.expectedMessage != "" && failure.Message != testCase.expectedMessage {
				t.Errorf("expected message %q, got %q", testCase.expectedMessage, failure.Message)
			}
		})
	}
}

// T05 (R12): the failures of one node are capped at 20.
func TestCheckNodeThresholdsCapsFailuresAtTwenty(t *testing.T) {
	thresholds := map[string]float64{}
	for metricNumber := 1; metricNumber <= 25; metricNumber++ {
		thresholds[fmt.Sprintf("metric_%02d", metricNumber)] = 0.5
	}
	node := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM, Verify: designmodels.NodeVerify{Thresholds: thresholds}}
	result := verifymodels.NodeResult{ID: "draft", Kind: designmodels.NodeKindLLM, Status: sharedmodels.CheckStatusPass}

	checked := verify.CheckNodeThresholds(node, result)

	if len(checked.Failures) != verify.MaxVerifyLayerFailures {
		t.Errorf("expected %d failures, got %d", verify.MaxVerifyLayerFailures, len(checked.Failures))
	}
	if checked.Status != sharedmodels.CheckStatusUnknown {
		t.Errorf("expected unknown, got %q", checked.Status)
	}
}

// T06 (R11; finder E18): the runner's and the eval's results are joined; the eval metric wins and runner failures come first.
func TestMergeNodeResultsCombinesStatusesMetricsAndFailures(t *testing.T) {
	actionNode := designmodels.SpecNode{ID: "fetch", Kind: designmodels.NodeKindAction}
	llmNode := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM}
	runnerFailure := sharedmodels.CheckFailure{Assertion: "error_paths", Message: "429 not retried", NodeID: "fetch"}
	evalFailure := sharedmodels.CheckFailure{Assertion: "rubric", Message: "off topic", NodeID: "fetch"}

	t.Run("runner pass and eval fail", func(t *testing.T) {
		runnerResult := &verifymodels.NodeResult{ID: "fetch", Kind: designmodels.NodeKindAction, Status: sharedmodels.CheckStatusPass,
			Metrics: map[string]string{"error_paths": "5/6", "shared": "0.5"}, Failures: []sharedmodels.CheckFailure{runnerFailure}}
		evalResult := &verifymodels.NodeResult{ID: "fetch", Kind: designmodels.NodeKindAction, Status: sharedmodels.CheckStatusFail,
			Metrics: map[string]string{"shared": "0.9", "rubric_pass": "0.4"}, Failures: []sharedmodels.CheckFailure{evalFailure}}

		merged := verify.MergeNodeResults(actionNode, runnerResult, evalResult)

		if merged.ID != "fetch" || merged.Kind != designmodels.NodeKindAction {
			t.Errorf("expected id fetch and kind action, got %q %q", merged.ID, merged.Kind)
		}
		if merged.Status != sharedmodels.CheckStatusFail {
			t.Errorf("expected fail, got %q", merged.Status)
		}
		expectedMetrics := map[string]string{"error_paths": "5/6", "shared": "0.9", "rubric_pass": "0.4"}
		if !reflect.DeepEqual(merged.Metrics, expectedMetrics) {
			t.Errorf("expected metrics %v, got %v", expectedMetrics, merged.Metrics)
		}
		if !reflect.DeepEqual(merged.Failures, []sharedmodels.CheckFailure{runnerFailure, evalFailure}) {
			t.Errorf("expected runner failure then eval failure, got %+v", merged.Failures)
		}
	})

	t.Run("runner only", func(t *testing.T) {
		runnerResult := &verifymodels.NodeResult{ID: "fetch", Kind: designmodels.NodeKindAction, Status: sharedmodels.CheckStatusWarn,
			Metrics: map[string]string{"error_paths": "6/6"}}

		merged := verify.MergeNodeResults(actionNode, runnerResult, nil)

		if merged.Status != sharedmodels.CheckStatusWarn {
			t.Errorf("expected warn, got %q", merged.Status)
		}
		if merged.Metrics["error_paths"] != "6/6" {
			t.Errorf("expected the runner metric kept, got %v", merged.Metrics)
		}
	})

	t.Run("llm node judged on its eval alone", func(t *testing.T) {
		evalResult := &verifymodels.NodeResult{ID: "draft", Kind: designmodels.NodeKindLLM, Status: sharedmodels.CheckStatusPass,
			Metrics: map[string]string{"rubric_pass": "0.92"}}

		merged := verify.MergeNodeResults(llmNode, nil, evalResult)

		if merged.Status != sharedmodels.CheckStatusPass {
			t.Errorf("expected pass, got %q", merged.Status)
		}
		if _, found := verifyLadderFindFailure(merged.Failures, verify.VerifyAssertionNoResult); found {
			t.Errorf("expected no %q failure for an llm node with an eval result, got %+v", verify.VerifyAssertionNoResult, merged.Failures)
		}
	})

	for _, node := range []designmodels.SpecNode{actionNode, llmNode} {
		t.Run("no result at all for "+node.Kind, func(t *testing.T) {
			merged := verify.MergeNodeResults(node, nil, nil)

			if merged.Status != sharedmodels.CheckStatusUnknown {
				t.Errorf("expected unknown, got %q", merged.Status)
			}
			if _, found := verifyLadderFindFailure(merged.Failures, verify.VerifyAssertionNoResult); !found {
				t.Errorf("expected a %q failure, got %+v", verify.VerifyAssertionNoResult, merged.Failures)
			}
			if merged.ID != node.ID || merged.Kind != node.Kind {
				t.Errorf("expected id %q kind %q, got %q %q", node.ID, node.Kind, merged.ID, merged.Kind)
			}
		})
	}
}

// T07 (R16, D10): a layer service error becomes a layer status by its exit code; cancellation is not a layer result.
func TestLayerResultFromErrorMapsExitCodes(t *testing.T) {
	simulationNotBuilt := simulateerrors.NewErrSimulationNotBuilt("src/main.ts")

	testCases := []struct {
		name           string
		layer          string
		err            error
		expectedOK     bool
		expectedStatus sharedmodels.CheckStatus
	}{
		{name: "exit 9 on L1", layer: verifymodels.LayerL1, err: verifyLadderNewExitCodeError(9, "node missing"), expectedOK: true, expectedStatus: sharedmodels.CheckStatusErrorInfra},
		{name: "exit 9 on L3", layer: verifymodels.LayerL3, err: verifyLadderNewExitCodeError(9, "node missing"), expectedOK: true, expectedStatus: sharedmodels.CheckStatusErrorInfra},
		{name: "L3 simulation not built", layer: verifymodels.LayerL3, err: simulationNotBuilt, expectedOK: true, expectedStatus: sharedmodels.CheckStatusErrorInfra},
		{name: "L3 simulation not built wrapped", layer: verifymodels.LayerL3, err: fmt.Errorf("simulate: %w", simulationNotBuilt), expectedOK: true, expectedStatus: sharedmodels.CheckStatusErrorInfra},
		{name: "exit 5 on L1", layer: verifymodels.LayerL1, err: verifyLadderNewExitCodeError(5, "not completed"), expectedOK: true, expectedStatus: sharedmodels.CheckStatusUnknown},
		{name: "exit 5 on L4", layer: verifymodels.LayerL4, err: verifyLadderNewExitCodeError(5, "simulation not completed"), expectedOK: true, expectedStatus: sharedmodels.CheckStatusUnknown},
		{name: "exit 3 on L2", layer: verifymodels.LayerL2, err: verifyLadderNewExitCodeError(3, "spec not found"), expectedOK: true, expectedStatus: sharedmodels.CheckStatusUnknown},
		{name: "exit 1 on L0", layer: verifymodels.LayerL0, err: verifyLadderNewExitCodeError(1, "internal"), expectedOK: true, expectedStatus: sharedmodels.CheckStatusUnknown},
		{name: "plain error", layer: verifymodels.LayerL4, err: errors.New("something broke"), expectedOK: true, expectedStatus: sharedmodels.CheckStatusUnknown},
		{name: "context cancelled", layer: verifymodels.LayerL1, err: context.Canceled},
		{name: "context cancelled wrapped", layer: verifymodels.LayerL1, err: fmt.Errorf("run tests: %w", context.Canceled)},
		{name: "deadline exceeded", layer: verifymodels.LayerL3, err: context.DeadlineExceeded},
		{name: "exit 10", layer: verifymodels.LayerL2, err: verifyLadderNewExitCodeError(10, "aborted")},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result, ok := verify.LayerResultFromError(testCase.layer, testCase.err)

			if ok != testCase.expectedOK {
				t.Fatalf("expected ok %v, got %v", testCase.expectedOK, ok)
			}
			if !ok {
				return
			}
			if result.Status != testCase.expectedStatus {
				t.Errorf("expected status %q, got %q", testCase.expectedStatus, result.Status)
			}
			expectedFailures := []sharedmodels.CheckFailure{{Assertion: testCase.layer + "_not_run", Message: testCase.err.Error()}}
			if !reflect.DeepEqual(result.Failures, expectedFailures) {
				t.Errorf("expected failures %+v, got %+v", expectedFailures, result.Failures)
			}
		})
	}
}

// T08 (R21, D11): a verdict becomes its typed error naming the report and the layers that caused it.
func TestVerdictErrorReturnsTypedErrorPerVerdict(t *testing.T) {
	mandatoryLayers := []string{"L0", "L1", "L3", "L4"}

	t.Run("pass and pass_with_warnings", func(t *testing.T) {
		for _, verdict := range []string{verifymodels.VerdictPass, verifymodels.VerdictPassWithWarnings} {
			report := &verifymodels.VerifyReport{Verdict: verdict, MandatoryLayers: mandatoryLayers,
				Layers: testutil.NewTestLayers(map[string]sharedmodels.CheckStatus{"L0": "pass", "L1": "pass", "L3": "pass", "L4": "warn"})}

			err := verify.VerdictError(report, verifyLadderTestReportPath)

			if err != nil {
				t.Errorf("expected no error for %s, got %v", verdict, err)
			}
		}
	})

	t.Run("fail names every failing layer", func(t *testing.T) {
		layers := testutil.NewTestLayers(map[string]sharedmodels.CheckStatus{"L0": "pass", "L2": "fail", "L3": "pass", "L4": "pass"})
		layers["L1"] = verifymodels.LayerResult{Status: sharedmodels.CheckStatusPass, Nodes: []verifymodels.NodeResult{{ID: "draft", Status: sharedmodels.CheckStatusFail}}}
		report := &verifymodels.VerifyReport{Verdict: verifymodels.VerdictFail, MandatoryLayers: mandatoryLayers, Layers: layers}

		err := verify.VerdictError(report, verifyLadderTestReportPath)

		var failedError *verifyerrors.ErrVerificationFailed
		if !errors.As(err, &failedError) {
			t.Fatalf("expected ErrVerificationFailed, got %v", err)
		}
		if failedError.ReportPath != verifyLadderTestReportPath || !reflect.DeepEqual(failedError.Layers, []string{"L1", "L2"}) {
			t.Errorf("expected path %s and layers [L1 L2], got %s %v", verifyLadderTestReportPath, failedError.ReportPath, failedError.Layers)
		}
		if err.Error() != "verification failed in L1, L2 (report: "+verifyLadderTestReportPath+")" {
			t.Errorf("unexpected message %q", err.Error())
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCheckFailed {
			t.Errorf("expected exit 6, got %d", sharederrors.ExitCodeFor(err))
		}
	})

	t.Run("blocked names mandatory layers without evidence", func(t *testing.T) {
		layers := testutil.NewTestLayers(map[string]sharedmodels.CheckStatus{"L0": "pass", "L1": "unknown", "L2": "unknown", "L3": "pass"})
		report := &verifymodels.VerifyReport{Verdict: verifymodels.VerdictBlocked, MandatoryLayers: mandatoryLayers, Layers: layers}

		err := verify.VerdictError(report, verifyLadderTestReportPath)

		var blockedError *verifyerrors.ErrVerificationBlocked
		if !errors.As(err, &blockedError) {
			t.Fatalf("expected ErrVerificationBlocked, got %v", err)
		}
		if !reflect.DeepEqual(blockedError.Layers, []string{"L1", "L4"}) {
			t.Errorf("expected layers [L1 L4] (optional L2 left out, missing L4 counted), got %v", blockedError.Layers)
		}
		if !strings.Contains(err.Error(), verifyLadderTestReportPath) {
			t.Errorf("expected the report path in %q", err.Error())
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeBlocked {
			t.Errorf("expected exit 7, got %d", sharederrors.ExitCodeFor(err))
		}
	})

	t.Run("error names mandatory layers with an infra error", func(t *testing.T) {
		layers := testutil.NewTestLayers(map[string]sharedmodels.CheckStatus{"L0": "pass", "L1": "pass", "L2": "error_infra", "L3": "error_infra", "L4": "pass"})
		report := &verifymodels.VerifyReport{Verdict: verifymodels.VerdictError, MandatoryLayers: mandatoryLayers, Layers: layers}

		err := verify.VerdictError(report, verifyLadderTestReportPath)

		var infraError *verifyerrors.ErrVerificationInfrastructure
		if !errors.As(err, &infraError) {
			t.Fatalf("expected ErrVerificationInfrastructure, got %v", err)
		}
		if !reflect.DeepEqual(infraError.Layers, []string{"L3"}) {
			t.Errorf("expected layers [L3], got %v", infraError.Layers)
		}
		if !strings.Contains(err.Error(), verifyLadderTestReportPath) {
			t.Errorf("expected the report path in %q", err.Error())
		}
		if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeDependencyUnavailable {
			t.Errorf("expected exit 9, got %d", sharederrors.ExitCodeFor(err))
		}
	})
}

// verifyLadderFindFailure returns the first failure with the assertion.
func verifyLadderFindFailure(failures []sharedmodels.CheckFailure, assertion string) (sharedmodels.CheckFailure, bool) {
	for _, failure := range failures {
		if failure.Assertion == assertion {
			return failure, true
		}
	}
	return sharedmodels.CheckFailure{}, false
}
