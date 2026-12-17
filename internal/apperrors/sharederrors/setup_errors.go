package sharederrors

import (
	"fmt"
	"strings"
)

// SetupMissingItem is one missing setup item in the setup_incomplete error.
type SetupMissingItem struct {
	Name   string
	Status string
	Found  string
	Fix    string
}

// ErrSetupIncomplete means something needed before the first request is missing. Every missing item and its fix
// are listed.
type ErrSetupIncomplete struct {
	Missing []SetupMissingItem
}

// NewErrSetupIncomplete creates an ErrSetupIncomplete from the missing items.
func NewErrSetupIncomplete(missing []SetupMissingItem) error {
	return &ErrSetupIncomplete{Missing: append([]SetupMissingItem{}, missing...)}
}

func (e *ErrSetupIncomplete) Error() string {
	lines := []string{"setup is incomplete: fix every missing item before starting:"}
	for _, item := range e.Missing {
		line := fmt.Sprintf("  %s: %s", item.Name, item.Found)
		if item.Fix != "" {
			line += " — " + item.Fix
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

func (e *ErrSetupIncomplete) ExitCode() int     { return ExitCodeDependencyUnavailable }
func (e *ErrSetupIncomplete) ErrorCode() string { return "setup_incomplete" }

// ErrHelperRepairFailed means npm ci in the helper folder could not run or failed.
type ErrHelperRepairFailed struct {
	Detail string
}

// NewErrHelperRepairFailed creates an ErrHelperRepairFailed with a short safe detail (no raw program output).
func NewErrHelperRepairFailed(detail string) error {
	return &ErrHelperRepairFailed{Detail: detail}
}

func (e *ErrHelperRepairFailed) Error() string {
	return "could not install Forge's AI helper: " + e.Detail
}

func (e *ErrHelperRepairFailed) ExitCode() int     { return ExitCodeDependencyUnavailable }
func (e *ErrHelperRepairFailed) ErrorCode() string { return "helper_repair_failed" }
