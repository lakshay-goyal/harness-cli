package designcommands_test

import (
	"encoding/json"
	"strings"
	"testing"

	designcommands "harness_cli/internal/cli/designcommands"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/dtos/designdtos"
	"harness_cli/internal/models/designmodels"
)

// diffCommandExpectedText is the exact §4.9 `forge diff a b` text for diffCommandTestDiff.
const diffCommandExpectedText = `diff a b
                   a simplest               b cheapest
score              0.81                     0.88
intent_coverage    0.33 ×30%                0.67 ×30%
reliability        0.75 ×20%                0.75 ×20%
best_practice      0.50 ×15%                1.00 ×15%
risk_compliance    0.75 ×15%                0.75 ×15%
run_cost           0.79 ×10%                0.62 ×10%
human_effort       0.65 ×10%                0.80 ×10%
cost               $1.20/mo                 $2.10/mo
approvals          ~15 approvals/wk         10 approvals then 0
lint               pass                     pass
review             pass                     fix (1 major)
nodes              6                        7
only in a: notify_owner
only in b: canary_gate, monitor_replies
changed: send (effects, human)
edges only in a: draft->notify_owner
edges only in b: (none)
`

// diffCommandCriteria builds the six S33 criteria with the given scores.
func diffCommandCriteria(scores []float64) []designmodels.DesignCriterionScore {
	names := []string{
		designmodels.DesignCriterionIntentCoverage, designmodels.DesignCriterionReliability, designmodels.DesignCriterionBestPractice,
		designmodels.DesignCriterionRiskCompliance, designmodels.DesignCriterionRunCost, designmodels.DesignCriterionHumanEffort,
	}
	weights := []int{30, 20, 15, 15, 10, 10}
	criteria := []designmodels.DesignCriterionScore{}
	for index, name := range names {
		criteria = append(criteria, designmodels.DesignCriterionScore{Criterion: name, Weight: weights[index], Score: scores[index], Notes: []string{}})
	}
	return criteria
}

// diffCommandTestDiff is the §4.9 diff example: a (6 nodes) against b (7 nodes).
func diffCommandTestDiff() designmodels.VariantDiff {
	outcome := designCommandTestOutcome()
	left := outcome.Variants[0]
	left.Score.Criteria = diffCommandCriteria([]float64{0.33, 0.75, 0.50, 0.75, 0.79, 0.65})
	right := outcome.Variants[1]
	right.Score.Criteria = diffCommandCriteria([]float64{0.67, 0.75, 1.00, 0.75, 0.62, 0.80})
	return designmodels.VariantDiff{
		Left:             left,
		Right:            right,
		NodesOnlyInLeft:  []string{"notify_owner"},
		NodesOnlyInRight: []string{"canary_gate", "monitor_replies"},
		ChangedNodes:     []designmodels.NodeFieldChange{{NodeID: "send", Fields: []string{"effects", "human"}}},
		EdgesOnlyInLeft:  []string{"draft->notify_owner"},
		EdgesOnlyInRight: []string{},
	}
}

// T45 (R22, R24, §4.9, edge case E-47): forge diff prints the exact comparison, JSON with --json, and passes exit 2 through.
func TestDiffCommandPrintsTheSideBySideComparison(t *testing.T) {
	t.Run("text", func(t *testing.T) {
		designService := &designCommandFakeService{diff: diffCommandTestDiff()}

		result := clitest.RunCommand(t, designcommands.NewDiffCommand(designService), "", "a", "b")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
		}
		if result.Stdout != diffCommandExpectedText {
			t.Errorf("unexpected output:\n%s\nwant:\n%s", result.Stdout, diffCommandExpectedText)
		}
		if len(designService.diffedLetters) != 1 || designService.diffedLetters[0] != [2]string{"a", "b"} || designService.callCount() != 1 {
			t.Errorf("expected one DiffVariants(a, b), got %v", designService.diffedLetters)
		}
	})

	t.Run("criterion missing on the right and empty lists", func(t *testing.T) {
		diff := diffCommandTestDiff()
		diff.Right.Score.Criteria = diff.Right.Score.Criteria[:5]
		diff.NodesOnlyInLeft = []string{}
		diff.ChangedNodes = []designmodels.NodeFieldChange{}
		designService := &designCommandFakeService{diff: diff}

		result := clitest.RunCommand(t, designcommands.NewDiffCommand(designService), "", "a", "b")

		if !strings.Contains(result.Stdout, "human_effort       0.65 ×10%                -\n") {
			t.Errorf("expected - for the missing criterion, got:\n%s", result.Stdout)
		}
		if !strings.Contains(result.Stdout, "only in a: (none)\n") || !strings.Contains(result.Stdout, "changed: (none)\n") {
			t.Errorf("expected (none) for empty lists, got:\n%s", result.Stdout)
		}
	})

	t.Run("json", func(t *testing.T) {
		designService := &designCommandFakeService{diff: diffCommandTestDiff()}

		result := clitest.RunCommand(t, designcommands.NewDiffCommand(designService), "", "a", "b", "--json")

		decoder := json.NewDecoder(strings.NewReader(result.Stdout))
		decoder.DisallowUnknownFields()
		var diffResult designdtos.VariantDiffDTO
		if err := decoder.Decode(&diffResult); err != nil {
			t.Fatalf("expected a VariantDiffDTO on stdout, got %q: %v", result.Stdout, err)
		}
		if diffResult.Left.Letter != "a" || diffResult.Right.Letter != "b" || len(diffResult.Criteria) != 6 || diffResult.EdgesOnlyInRight == nil {
			t.Errorf("unexpected JSON diff %+v", diffResult)
		}
	})

	t.Run("same letter", func(t *testing.T) {
		designService := &designCommandFakeService{diffError: sharederrors.NewErrInvalidInput("variants", "must be two different variants")}

		result := clitest.RunCommand(t, designcommands.NewDiffCommand(designService), "", "a", "a")

		if result.ExitCode != sharederrors.ExitCodeInvalidInput || result.Stdout != "" {
			t.Errorf("expected exit 2 and no stdout, got %d and %q", result.ExitCode, result.Stdout)
		}
	})
}
