package requests_test

import (
	"errors"
	"strings"
	"testing"

	requests "harness_cli/internal/requests"

	"harness_cli/internal/apperrors/sharederrors"
)

// verifyRequestLongNodeID is a node id of exactly 64 characters, the longest one allowed.
var verifyRequestLongNodeID = "a" + strings.Repeat("b", 63)

// T01 (R01, R02; spec E01, E02, E03; finder E01, E03, E04, E05, E06, E42): Validate accepts only the shapes of §4.1
// and names the broken field; EffectiveTopLayer and IsFullRun follow the request.
func TestVerifyRequestValidateRejectsBadShapes(t *testing.T) {
	testCases := []struct {
		name           string
		request        requests.VerifyRequest
		expectedField  string // "" means the request is valid
		expectedReason string // checked only when not blank
	}{
		{name: "empty request", request: requests.VerifyRequest{}},
		{name: "layer L0", request: requests.VerifyRequest{TopLayer: "L0"}},
		{name: "layer L1", request: requests.VerifyRequest{TopLayer: "L1"}},
		{name: "layer L2", request: requests.VerifyRequest{TopLayer: "L2"}},
		{name: "layer L3", request: requests.VerifyRequest{TopLayer: "L3"}},
		{name: "layer L4", request: requests.VerifyRequest{TopLayer: "L4"}},
		{name: "node alone", request: requests.VerifyRequest{NodeID: "draft_post"}},
		{name: "node with layer L1", request: requests.VerifyRequest{NodeID: "draft", TopLayer: "L1"}},
		{name: "node of 64 characters", request: requests.VerifyRequest{NodeID: verifyRequestLongNodeID}},
		{name: "k 0", request: requests.VerifyRequest{K: 0}},
		{name: "k 20", request: requests.VerifyRequest{K: requests.MaxVerifySamples}},
		{name: "scoped nodes", request: requests.VerifyRequest{ScopedNodeIDs: []string{"draft", "publish"}}},
		{name: "full and scoped", request: requests.VerifyRequest{Full: true, ScopedNodeIDs: []string{"draft"}}},
		{name: "lower case layer", request: requests.VerifyRequest{TopLayer: "l1"}, expectedField: "layer", expectedReason: "must be one of L0, L1, L2, L3, L4"},
		{name: "layer L5", request: requests.VerifyRequest{TopLayer: "L5"}, expectedField: "layer"},
		{name: "layer with a space", request: requests.VerifyRequest{TopLayer: " L1"}, expectedField: "layer"},
		{name: "k 21", request: requests.VerifyRequest{K: 21}, expectedField: "k", expectedReason: "must be between 0 and 20"},
		{name: "k -1", request: requests.VerifyRequest{K: -1}, expectedField: "k"},
		{name: "upper case node", request: requests.VerifyRequest{NodeID: "Draft"}, expectedField: "node", expectedReason: "must be a node id like draft_post"},
		{name: "node with a dash", request: requests.VerifyRequest{NodeID: "draft-post"}, expectedField: "node"},
		{name: "node starting with a digit", request: requests.VerifyRequest{NodeID: "1draft"}, expectedField: "node"},
		{name: "node of spaces only", request: requests.VerifyRequest{NodeID: "   "}, expectedField: "node"},
		{name: "node of 65 characters", request: requests.VerifyRequest{NodeID: verifyRequestLongNodeID + "c"}, expectedField: "node"},
		{name: "unicode node", request: requests.VerifyRequest{NodeID: "dräft"}, expectedField: "node"},
		{name: "node with layer L0", request: requests.VerifyRequest{NodeID: "draft", TopLayer: "L0"}, expectedField: "node", expectedReason: "--node runs layers L0 and L1 only"},
		{name: "node with layer L2", request: requests.VerifyRequest{NodeID: "draft", TopLayer: "L2"}, expectedField: "node", expectedReason: "--node runs layers L0 and L1 only"},
		{name: "node with layer L3", request: requests.VerifyRequest{NodeID: "draft", TopLayer: "L3"}, expectedField: "node", expectedReason: "--node runs layers L0 and L1 only"},
		{name: "node with layer L4", request: requests.VerifyRequest{NodeID: "draft", TopLayer: "L4"}, expectedField: "node", expectedReason: "--node runs layers L0 and L1 only"},
		{name: "node with scoped nodes", request: requests.VerifyRequest{NodeID: "draft", ScopedNodeIDs: []string{"publish"}}, expectedField: "node", expectedReason: "cannot be combined with a scoped re-verify"},
		{name: "bad scoped id", request: requests.VerifyRequest{ScopedNodeIDs: []string{"draft", "Bad-Id"}}, expectedField: "scoped_node_ids", expectedReason: "must be node ids like draft_post"},
		{name: "blank scoped id", request: requests.VerifyRequest{ScopedNodeIDs: []string{""}}, expectedField: "scoped_node_ids"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := testCase.request.Validate()

			if testCase.expectedField == "" {
				if err != nil {
					t.Fatalf("expected the request to be valid, got %v", err)
				}
				return
			}
			verifyRequestRequireField(t, err, testCase.expectedField, testCase.expectedReason)
		})
	}
}

// T01 (R02, §4.1; finder E06): the effective top layer and whether a run is full.
func TestVerifyRequestEffectiveTopLayerAndIsFullRun(t *testing.T) {
	testCases := []struct {
		name             string
		request          requests.VerifyRequest
		expectedTopLayer string
		expectedFullRun  bool
	}{
		{name: "empty request", request: requests.VerifyRequest{}, expectedTopLayer: "L4", expectedFullRun: true},
		{name: "layer L4", request: requests.VerifyRequest{TopLayer: "L4"}, expectedTopLayer: "L4", expectedFullRun: true},
		{name: "layer L3", request: requests.VerifyRequest{TopLayer: "L3"}, expectedTopLayer: "L3", expectedFullRun: false},
		{name: "layer L0", request: requests.VerifyRequest{TopLayer: "L0"}, expectedTopLayer: "L0", expectedFullRun: false},
		{name: "node alone", request: requests.VerifyRequest{NodeID: "draft"}, expectedTopLayer: "L1", expectedFullRun: false},
		{name: "node with layer L1", request: requests.VerifyRequest{NodeID: "draft", TopLayer: "L1"}, expectedTopLayer: "L1", expectedFullRun: false},
		{name: "scoped", request: requests.VerifyRequest{ScopedNodeIDs: []string{"draft"}}, expectedTopLayer: "L4", expectedFullRun: true},
		{name: "scoped with layer L1", request: requests.VerifyRequest{ScopedNodeIDs: []string{"draft"}, TopLayer: "L1"}, expectedTopLayer: "L1", expectedFullRun: false},
		{name: "full flag", request: requests.VerifyRequest{Full: true}, expectedTopLayer: "L4", expectedFullRun: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			topLayer := testCase.request.EffectiveTopLayer()
			fullRun := testCase.request.IsFullRun()

			if topLayer != testCase.expectedTopLayer {
				t.Errorf("expected top layer %q, got %q", testCase.expectedTopLayer, topLayer)
			}
			if fullRun != testCase.expectedFullRun {
				t.Errorf("expected IsFullRun %v, got %v", testCase.expectedFullRun, fullRun)
			}
		})
	}
}

// verifyRequestRequireField fails unless err is ErrInvalidInput for the field (exit 2) with the expected reason.
func verifyRequestRequireField(t *testing.T, err error, field string, reason string) {
	t.Helper()

	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput for %q, got %v", field, err)
	}
	if invalidInputError.Field != field {
		t.Errorf("expected field %q, got %q", field, invalidInputError.Field)
	}
	if reason != "" && invalidInputError.Reason != reason {
		t.Errorf("expected reason %q, got %q", reason, invalidInputError.Reason)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code 2, got %d", sharederrors.ExitCodeFor(err))
	}
}
