package design_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"regexp"
	"testing"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/storage"
)

// specHashPattern is what every content hash looks like: 64 lowercase hex characters, no prefix.
var specHashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// hashSpecForTest returns the content hash of a spec and fails the test on an error.
func hashSpecForTest(t *testing.T, spec *designmodels.WorkflowSpec) string {
	t.Helper()

	hash, err := newTestSpecService(storage.NewMemoryFileStore()).SpecHash(spec)
	if err != nil {
		t.Fatalf("expected a hash, got %v", err)
	}
	return hash
}

// retryOnSpecText is a one-node spec whose retry list is given by the caller.
const retryOnSpecText = `version: 1
id: demo
intent: .forge/intent.yaml
trigger: { type: manual }
nodes:
  - id: publish
    kind: action
    uses: mcp:x/create_post
    effects: external_write
    retry: { "on": %s, max: 3 }
`

// T06 (R16, E10, E22): the reordered example hashes the same as the valid one; a number and its text hash the same.
func TestSpecHashIsTheSameForTheReorderedExample(t *testing.T) {
	validSpec := loadTestdataSpec(t, "x_posting_valid.yaml")
	reorderedSpec := loadTestdataSpec(t, "x_posting_valid_reordered.yaml")
	numberRetrySpec := loadSpecFromYAML(t, replaceRetryList("[429]"))
	textRetrySpec := loadSpecFromYAML(t, replaceRetryList(`["429"]`))

	validHash := hashSpecForTest(t, validSpec)
	reorderedHash := hashSpecForTest(t, reorderedSpec)
	numberRetryHash := hashSpecForTest(t, numberRetrySpec)
	textRetryHash := hashSpecForTest(t, textRetrySpec)

	if !specHashPattern.MatchString(validHash) {
		t.Errorf("expected 64 lowercase hex characters, got %q", validHash)
	}
	if validHash != reorderedHash {
		t.Errorf("expected the same hash, got %s and %s", validHash, reorderedHash)
	}
	if numberRetrySpec.Nodes[0].Retry.On[0] != "429" {
		t.Errorf("expected retry on 429 to decode as the text \"429\", got %q", numberRetrySpec.Nodes[0].Retry.On[0])
	}
	if numberRetryHash != textRetryHash {
		t.Errorf("expected [429] and [\"429\"] to hash the same, got %s and %s", numberRetryHash, textRetryHash)
	}
}

// replaceRetryList fills the retry list of retryOnSpecText.
func replaceRetryList(retryList string) string {
	return fmt.Sprintf(retryOnSpecText, retryList)
}

// T07 (R16, E24): changing any value, or the order of nodes or edges, changes the hash.
func TestSpecHashChangesWhenAnyValueChanges(t *testing.T) {
	baseHash := hashSpecForTest(t, loadTestdataSpec(t, "x_posting_valid.yaml"))
	testCases := []struct {
		name   string
		change func(spec *designmodels.WorkflowSpec)
	}{
		{"a node id", func(spec *designmodels.WorkflowSpec) { spec.Nodes[5].ID = "record_row" }},
		{"an edge", func(spec *designmodels.WorkflowSpec) { spec.Edges[4] = [2]string{"approve", "record"} }},
		{"a threshold", func(spec *designmodels.WorkflowSpec) { spec.Nodes[1].Verify.Thresholds["rubric_pass"] = 0.95 }},
		{"a schema maxLength", changeDraftTextMaxLength},
		{"the node order", func(spec *designmodels.WorkflowSpec) { spec.Nodes[0], spec.Nodes[1] = spec.Nodes[1], spec.Nodes[0] }},
		{"the edge order", func(spec *designmodels.WorkflowSpec) { spec.Edges[0], spec.Edges[1] = spec.Edges[1], spec.Edges[0] }},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			changedSpec := loadTestdataSpec(t, "x_posting_valid.yaml")
			testCase.change(changedSpec)

			changedHash := hashSpecForTest(t, changedSpec)

			if changedHash == baseHash {
				t.Errorf("expected the hash to change when %s changes", testCase.name)
			}
		})
	}

	versionTwoHash := hashSpecForTest(t, loadTestdataSpec(t, "x_posting_v2_linkedin.yaml"))

	if versionTwoHash == baseHash {
		t.Error("expected the v2 LinkedIn file to hash differently")
	}
}

// changeDraftTextMaxLength sets DraftPost.text maxLength to 281.
func changeDraftTextMaxLength(spec *designmodels.WorkflowSpec) {
	newMaxLength := 281
	draftPost := spec.Schemas["DraftPost"]
	textProperty := draftPost.Properties["text"]
	textProperty.MaxLength = &newMaxLength
	draftPost.Properties["text"] = textProperty
	spec.Schemas["DraftPost"] = draftPost
}

// T08 (R17, E11): NaN or infinite thresholds cannot be hashed; SpecHash and DescribeSpec return ErrSpecUnhashable.
func TestSpecHashReturnsUnhashableForNaNThreshold(t *testing.T) {
	testCases := []struct {
		name  string
		value float64
	}{
		{"NaN", math.NaN()},
		{"plus infinity", math.Inf(1)},
		{"minus infinity", math.Inf(-1)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			spec := newMinimalValidSpec()
			spec.Nodes[1].Verify.Thresholds = map[string]float64{"schema_valid": testCase.value}

			hash, err := newTestSpecService(storage.NewMemoryFileStore()).SpecHash(spec)

			var unhashableError *designerrors.ErrSpecUnhashable
			if !errors.As(err, &unhashableError) || hash != "" {
				t.Fatalf("expected ErrSpecUnhashable and no hash, got %q and %v", hash, err)
			}
			if unhashableError.Unwrap() == nil {
				t.Error("expected the JSON error to be kept as the cause")
			}
			assertExitCodeAndErrorCode(t, err, sharederrors.ExitCodeInvalidInput, "spec_unhashable")
		})
	}

	nanSpecText := fmt.Sprintf(retryOnSpecText, `["429"]`) + "    verify: { thresholds: { schema_valid: .nan } }\n"
	describeService := newTestSpecService(newMemoryStoreWithText(t, testSpecPath, nanSpecText))

	_, describeError := describeService.DescribeSpec(testSpecPath)

	var describeUnhashableError *designerrors.ErrSpecUnhashable
	if !errors.As(describeError, &describeUnhashableError) {
		t.Errorf("expected DescribeSpec to return ErrSpecUnhashable, got %v", describeError)
	}
}

// T35 (R16, D05, E14): the hash is SHA-256 of Forge canonical JSON: sorted keys, no HTML escaping, U+2028 escaped.
func TestSpecHashUsesForgeCanonicalJSON(t *testing.T) {
	spec := &designmodels.WorkflowSpec{
		Version: 1,
		ID:      "demo",
		Intent:  "a<b&c\u2028d é",
		Trigger: designmodels.SpecTrigger{Type: "manual"},
		Nodes:   []designmodels.SpecNode{{ID: "fetch", Kind: "transform"}},
	}
	canonicalJSON := `{"id":"demo","intent":"a<b&c\u2028d é","nodes":[{"id":"fetch","kind":"transform","out":{},"verify":{}}],"trigger":{"type":"manual"},"version":1}`
	expectedDigest := sha256.Sum256([]byte(canonicalJSON))
	expectedHash := hex.EncodeToString(expectedDigest[:])

	hash := hashSpecForTest(t, spec)

	if hash != expectedHash {
		t.Errorf("expected the SHA-256 of %s (%s), got %s", canonicalJSON, expectedHash, hash)
	}
}
