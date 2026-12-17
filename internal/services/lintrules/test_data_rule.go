package lintrules

import (
	"fmt"
	"path"
	"regexp"
	"strings"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// TestDataRuleID is the id of the rule that checks a check step has good and bad examples.
const TestDataRuleID = "L0-14"

// testDataRuleTitle is the short name of L0-14.
const testDataRuleTitle = "test-data"

// fixtureEntryNamePattern matches a bare fixture name that Forge creates under tests/fixtures/<node>/.
var fixtureEntryNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// testDataRule is L0-14: a check step has good and bad examples and its fixture paths are ones Forge creates.
type testDataRule struct{}

// NewTestDataRule builds the L0-14 rule.
func NewTestDataRule() types.Rule {
	return testDataRule{}
}

// ID returns "L0-14".
func (rule testDataRule) ID() string { return TestDataRuleID }

// Title returns "test-data".
func (rule testDataRule) Title() string { return testDataRuleTitle }

// Check reports checks without good or bad examples, and fixture entries that are paths nobody creates.
func (rule testDataRule) Check(input types.LintInput) []designmodels.LintFinding {
	spec := input.Spec
	if spec == nil {
		return nil
	}
	var findings []designmodels.LintFinding
	for index, node := range spec.Nodes {
		if node.Kind != designmodels.NodeKindCheck {
			continue
		}
		prefix := nodePath(index) + ".verify"
		if len(node.Verify.Fixtures) == 0 {
			message := fmt.Sprintf("check %s has no good example; add a name such as good_example or a safe path under tests/fixtures/ to verify.fixtures", DisplayName(node.ID))
			findings = append(findings, newS05Finding(TestDataRuleID, spec, node.ID, prefix+".fixtures", message))
		}
		if len(node.Verify.Mutants) == 0 {
			message := fmt.Sprintf("check %s has no bad example; add a name such as bad_example or a safe path under tests/fixtures/ to verify.mutants", DisplayName(node.ID))
			findings = append(findings, newS05Finding(TestDataRuleID, spec, node.ID, prefix+".mutants", message))
		}
		for entryIndex, entry := range node.Verify.Fixtures {
			if fixtureEntryValid(entry) {
				continue
			}
			message := fmt.Sprintf("verify.fixtures entry %s of %s is a path nobody creates; use a name such as good_example or a safe path under tests/fixtures/ ending in .json", DisplayName(entry), DisplayName(node.ID))
			findings = append(findings, newS05Finding(TestDataRuleID, spec, node.ID, fmt.Sprintf("%s.fixtures[%d]", prefix, entryIndex), message))
		}
		for entryIndex, entry := range node.Verify.Mutants {
			if fixtureEntryValid(entry) {
				continue
			}
			message := fmt.Sprintf("verify.mutants entry %s of %s is a path nobody creates; use a name such as bad_example or a safe path under tests/fixtures/ ending in .json", DisplayName(entry), DisplayName(node.ID))
			findings = append(findings, newS05Finding(TestDataRuleID, spec, node.ID, fmt.Sprintf("%s.mutants[%d]", prefix, entryIndex), message))
		}
	}
	return findings
}

// fixtureEntryValid reports whether entry is a bare name or a safe path under tests/fixtures/.
func fixtureEntryValid(entry string) bool {
	if fixtureEntryNamePattern.MatchString(entry) {
		return true
	}
	if !strings.HasPrefix(entry, "tests/fixtures/") || !strings.HasSuffix(entry, ".json") || strings.Contains(entry, `\`) {
		return false
	}
	if path.Clean(entry) != entry {
		return false
	}
	for _, segment := range strings.Split(entry, "/") {
		if segment == ".." {
			return false
		}
	}
	return true
}
