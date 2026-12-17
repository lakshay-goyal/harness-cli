package sharedcommands_test

import (
	"context"
	"errors"

	"harness_cli/internal/types"
)

// fakeSetupCheckService returns scripted setup check items and records repairs.
type fakeSetupCheckService struct {
	items            []types.SetupCheckItem
	itemsAfterRepair []types.SetupCheckItem
	canRepair        bool
	repairErr        error
	checks           int
	repairCalls      int
}

func (service *fakeSetupCheckService) Check(context.Context) []types.SetupCheckItem {
	service.checks++
	if service.repairCalls > 0 && service.itemsAfterRepair != nil {
		return service.itemsAfterRepair
	}
	return service.items
}

func (service *fakeSetupCheckService) CanRepairHelper() bool { return service.canRepair }

func (service *fakeSetupCheckService) RepairHelper(context.Context) error {
	service.repairCalls++
	if service.repairErr != nil {
		return service.repairErr
	}
	return nil
}

func readySetupItems() []types.SetupCheckItem {
	return []types.SetupCheckItem{
		{Name: types.SetupItemOpenRouterKey, Status: types.SetupStatusOK, Found: "saved", Needed: "an OpenRouter key"},
		{Name: types.SetupItemHelperFolder, Status: types.SetupStatusOK, Found: "found", Needed: "Forge's AI helper folder"},
		{Name: types.SetupItemNode, Status: types.SetupStatusOK, Found: "v26.8.1", Needed: "v22.18.0 or newer"},
		{Name: types.SetupItemHelperSDK, Status: types.SetupStatusOK, Found: "0.3.332", Needed: "0.3.332"},
		{Name: types.SetupItemProductRuntime, Status: types.SetupStatusOK, Found: "v26.8.1", Needed: "v22.18.0 or newer"},
	}
}

func missingHelperSDKItems() []types.SetupCheckItem {
	items := readySetupItems()
	items[3] = types.SetupCheckItem{Name: types.SetupItemHelperSDK, Status: types.SetupStatusMissing,
		Found: "its package is not installed", Needed: "0.3.332", Fix: "cd /helper/typescript && npm ci"}
	return items
}

var errFakeSetupRepair = errors.New("npm ci exited with code 1")
