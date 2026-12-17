package sharedcommands

import (
	"fmt"
	"strings"

	"harness_cli/internal/services/shared"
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

// SetupCheckHasMissingHelperSDK reports whether the helper_sdk item is not ready.
func SetupCheckHasMissingHelperSDK(items []types.SetupCheckItem) bool {
	for _, item := range items {
		if item.Name == types.SetupItemHelperSDK && item.Status != types.SetupStatusOK && item.Status != types.SetupStatusNotNeeded {
			return true
		}
	}
	return false
}

// SetupCheckIsReady reports whether every required item is ok.
func SetupCheckIsReady(items []types.SetupCheckItem) bool {
	return shared.SetupCheckIsReady(items)
}

// FormatSetupCheckMissing returns the error text for forge -p: all missing items, each with its fix.
func FormatSetupCheckMissing(items []types.SetupCheckItem) string {
	lines := []string{}
	for _, item := range shared.SetupCheckMissingItems(items) {
		line := fmt.Sprintf("%s: %s", item.Name, item.Found)
		if item.Fix != "" {
			line += " — " + item.Fix
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// setupStatusText describes one item's status, found value and needed value.
func setupStatusText(item types.SetupCheckItem) string {
	switch item.Status {
	case types.SetupStatusOK:
		text := "ok"
		if item.Found != "" {
			text += " (" + item.Found + ")"
		}
		return text
	case types.SetupStatusNotNeeded:
		return "not needed"
	case types.SetupStatusMissing:
		return "MISSING: " + defaultFound(item.Found, "missing")
	case types.SetupStatusWrongVersion:
		text := "WRONG VERSION: " + defaultFound(item.Found, "wrong version")
		if item.Needed != "" {
			text += " (" + item.Needed + " is needed)"
		}
		return text
	case types.SetupStatusUnknown:
		return "UNKNOWN: " + defaultFound(item.Found, "could not check")
	default:
		return item.Status + ": " + item.Found
	}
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
