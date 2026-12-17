package sharedcommands_test

import (
	"strings"
	"testing"

	sharedcommands "harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/types"
)

// Validator S11-055: the list shows Needed for ok, missing and unknown items, and not_needed keeps its reason.
func TestFormatSetupCheckShowsNeededAndNotNeededReason(t *testing.T) {
	items := []types.SetupCheckItem{
		{Name: types.SetupItemNode, Status: types.SetupStatusOK, Found: "v26.8.1", Needed: "Node v22.18.0 or newer"},
		{Name: types.SetupItemHelperSDK, Status: types.SetupStatusMissing, Found: "its package is not installed", Needed: "the helper SDK 0.3.332", Fix: "cd '/h' && npm ci"},
		{Name: types.SetupItemHelperFolder, Status: types.SetupStatusUnknown, Found: "could not read", Needed: "Forge's AI helper folder", Fix: "check permissions"},
		{Name: types.SetupItemProductRuntime, Status: types.SetupStatusNotNeeded, Found: "the Node item above shows the problem", Needed: "Node v22.18.0 or newer"},
	}

	output := sharedcommands.FormatSetupCheck(items)

	for _, want := range []string{
		"v26.8.1", "Node v22.18.0 or newer is needed",
		"its package is not installed", "the helper SDK 0.3.332 is needed",
		"could not read", "Forge's AI helper folder is needed",
		"not needed", "the Node item above shows the problem",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("output = %q, want %q", output, want)
		}
	}
}

// F7: only a missing helper_sdk offers the npm ci repair; wrong_version and unknown do not.
func TestFormatSetupCheckOffersRepairOnlyForMissingHelperSDK(t *testing.T) {
	testCases := []struct {
		status    string
		wantOffer bool
	}{
		{status: types.SetupStatusMissing, wantOffer: true},
		{status: types.SetupStatusWrongVersion, wantOffer: false},
		{status: types.SetupStatusUnknown, wantOffer: false},
	}
	for _, testCase := range testCases {
		items := []types.SetupCheckItem{{Name: types.SetupItemHelperSDK, Status: testCase.status, Found: "x", Needed: "0.3.332"}}
		if got := sharedcommands.SetupCheckNeedsHelperRepair(items); got != testCase.wantOffer {
			t.Errorf("status %s: offer = %v, want %v", testCase.status, got, testCase.wantOffer)
		}
	}
}
