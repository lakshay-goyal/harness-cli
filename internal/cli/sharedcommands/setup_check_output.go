package sharedcommands

import (
	"strings"

	"harness_cli/internal/types"
)

// SetupCheckHeading is the first line of the full setup check list.
const SetupCheckHeading = "Checking your setup"

// SetupCheckRepairPrompt asks the one repair question at the end of a login.
const SetupCheckRepairPrompt = "Or shall I do this now?   yes / no "

// FormatSetupCheck returns the full setup check list with each missing item and its fix.
func FormatSetupCheck(items []types.SetupCheckItem) string {
	lines := []string{SetupCheckHeading}
	for _, item := range items {
		line := "  " + setupItemLabel(item.Name) + ": " + setupStatusText(item)
		lines = append(lines, line)
		if item.Fix != "" && item.Status != types.SetupStatusOK && item.Status != types.SetupStatusNotNeeded {
			lines = append(lines, "    Fix it with: "+item.Fix)
		}
	}
	return strings.Join(lines, "\n")
}

// SetupCheckReadyLine returns one short line when every required item is ok.
func SetupCheckReadyLine(items []types.SetupCheckItem) string {
	parts := []string{}
	for _, item := range items {
		if item.Status != types.SetupStatusOK {
			continue
		}
		parts = append(parts, setupItemLabel(item.Name)+" "+item.Found)
	}
	if len(parts) == 0 {
		return "Setup is ready."
	}
	return "Setup is ready: " + strings.Join(parts, " · ") + "."
}

// SetupCheckNeedsHelperRepair reports whether the helper_sdk item is missing and can be repaired with npm ci.
func SetupCheckNeedsHelperRepair(items []types.SetupCheckItem) bool {
	for _, item := range items {
		if item.Name == types.SetupItemHelperSDK && item.Status == types.SetupStatusMissing {
			return true
		}
	}
	return false
}

// setupStatusText describes one item's status, found value and needed value.
func setupStatusText(item types.SetupCheckItem) string {
	needed := ""
	if item.Needed != "" && item.Needed != "none" {
		needed = item.Needed + " is needed"
	}
	switch item.Status {
	case types.SetupStatusOK:
		return withDetail("ok", item.Found, needed)
	case types.SetupStatusNotNeeded:
		if item.Found != "" && item.Found != "not needed" {
			return "not needed: " + item.Found
		}
		return "not needed"
	case types.SetupStatusMissing:
		return withDetail("MISSING: "+defaultFound(item.Found, "missing"), "", needed)
	case types.SetupStatusWrongVersion:
		return withDetail("WRONG VERSION: "+defaultFound(item.Found, "wrong version"), "", needed)
	case types.SetupStatusUnknown:
		return withDetail("UNKNOWN: "+defaultFound(item.Found, "could not check"), "", needed)
	default:
		return item.Status + ": " + item.Found
	}
}

// withDetail joins a status text, optional found text and optional needed text in parentheses.
func withDetail(status string, found string, needed string) string {
	details := []string{}
	if found != "" {
		details = append(details, found)
	}
	if needed != "" {
		details = append(details, needed)
	}
	if len(details) == 0 {
		return status
	}
	return status + " (" + strings.Join(details, "; ") + ")"
}

func defaultFound(found string, fallback string) string {
	if found == "" {
		return fallback
	}
	return found
}

// setupItemLabel returns the plain words shown for one item name.
func setupItemLabel(name string) string {
	switch name {
	case types.SetupItemOpenRouterKey:
		return "OpenRouter key"
	case types.SetupItemHelperFolder:
		return "Forge's AI helper folder"
	case types.SetupItemNode:
		return "Node"
	case types.SetupItemHelperSDK:
		return "Forge's AI helper"
	case types.SetupItemProductRuntime:
		return "Workflow runtime"
	default:
		return name
	}
}
