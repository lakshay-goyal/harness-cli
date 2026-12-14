package verify_test

import (
	"reflect"
	"testing"

	verify "harness_cli/internal/services/verify"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/lintrules"
)

// lintIndexEditingRule is a rule that deletes and adds keys in the index it is given.
type lintIndexEditingRule struct {
	fakeLintRule
}

// Check edits the input's map, then remembers the input.
func (rule *lintIndexEditingRule) Check(input lintrules.LintInput) []designmodels.LintFinding {
	if input.TestIndex != nil {
		delete(input.TestIndex, "SC1")
		input.TestIndex["EDITED"] = []string{"x"}
	}
	return rule.fakeLintRule.Check(input)
}

// T06 (R10; E21): wrapped rules keep ID and Title, see a copy of the index only when the input has none,
// and an empty index returns the rules unchanged.
func TestWithTestIndexWrapsRulesAndFillsOnlyAnEmptyIndex(t *testing.T) {
	index := map[string][]string{"SC1": {"L1:guard"}}
	innerRule := &fakeLintRule{identifier: "L0-07"}

	wrappedRules := verify.WithTestIndex([]lintrules.Rule{innerRule}, index)

	if len(wrappedRules) != 1 || wrappedRules[0].ID() != "L0-07" || wrappedRules[0].Title() != "fake-L0-07" {
		t.Fatalf("expected one wrapped rule that keeps ID and Title, got %+v", wrappedRules)
	}
	wrappedRules[0].Check(lintrules.LintInput{})
	wrappedRules[0].Check(lintrules.LintInput{TestIndex: map[string][]string{}})
	ownIndex := map[string][]string{"SC9": {"L1:other"}}
	wrappedRules[0].Check(lintrules.LintInput{TestIndex: ownIndex})
	if len(innerRule.seenInputs) != 3 {
		t.Fatalf("expected 3 calls, got %d", len(innerRule.seenInputs))
	}
	if !reflect.DeepEqual(innerRule.seenInputs[0].TestIndex, index) || !reflect.DeepEqual(innerRule.seenInputs[1].TestIndex, index) {
		t.Errorf("expected the stored index for empty inputs, got %v and %v", innerRule.seenInputs[0].TestIndex, innerRule.seenInputs[1].TestIndex)
	}
	if !reflect.DeepEqual(innerRule.seenInputs[2].TestIndex, ownIndex) {
		t.Errorf("expected the input's own index to be kept, got %v", innerRule.seenInputs[2].TestIndex)
	}

	unchangedRules := verify.WithTestIndex([]lintrules.Rule{innerRule}, map[string][]string{})
	if len(unchangedRules) != 1 || unchangedRules[0] != lintrules.Rule(innerRule) {
		t.Errorf("expected an empty index to return the rules unchanged, got %+v", unchangedRules)
	}
}

// T07 (R10): a rule that edits its input does not change the stored index.
func TestWithTestIndexDoesNotShareTheMapWithTheRule(t *testing.T) {
	index := map[string][]string{"SC1": {"L1:guard"}}
	editingRule := &lintIndexEditingRule{fakeLintRule: fakeLintRule{identifier: "L0-07"}}
	wrappedRules := verify.WithTestIndex([]lintrules.Rule{editingRule}, index)

	wrappedRules[0].Check(lintrules.LintInput{})
	wrappedRules[0].Check(lintrules.LintInput{})

	expected := map[string][]string{"SC1": {"L1:guard"}}
	if !reflect.DeepEqual(index, expected) {
		t.Errorf("expected the stored index %v to stay as it was, got %v", expected, index)
	}
}
