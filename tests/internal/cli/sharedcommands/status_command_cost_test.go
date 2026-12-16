package sharedcommands_test

import (
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/repositories/sharedrepositories"
)

// T2, T6: forge status shows tokens without a price, and the cost of an older Forge on a line of its own.
func TestStatusShowsUnknownAndLegacyBuildCostApart(t *testing.T) {
	fileStore := newStatusTestStore(t)
	projectRepository := sharedrepositories.NewProjectRepository(fileStore)
	state, err := projectRepository.FindProjectState()
	if err != nil {
		t.Fatalf("find state: %v", err)
	}
	state.LegacyBuildCostUSD = 0.42
	state.UnknownCostTokens = 2000
	if err := projectRepository.SaveProjectState(state); err != nil {
		t.Fatalf("save state: %v", err)
	}

	result := runStatus(t, fileStore)

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d (%s)", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(result.Stdout, "\nBuild cost: unknown (2000 tokens)\nLegacy build cost: $0.42 ") {
		t.Errorf("expected the unknown cost, then the legacy cost, got\n%s", result.Stdout)
	}
	if strings.Contains(result.Stdout, "$0.00") {
		t.Errorf("an unknown cost must not be shown as $0.00, got\n%s", result.Stdout)
	}
}
