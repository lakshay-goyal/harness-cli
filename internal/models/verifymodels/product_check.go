package verifymodels

import (
	"strconv"
	"strings"
)

// Product check level statuses (S02 step 7). A level that cannot run says not checked and never passes.
const (
	ProductCheckPassed     = "passed"
	ProductCheckFailed     = "failed"
	ProductCheckNotChecked = "not_checked"
)

// ProductCheckLevelResult is one level of the S02 product check attached to a proof sheet.
type ProductCheckLevelResult struct {
	Level  int    `json:"level"`
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// ProductCheckSummary is the product check result of levels 1 and 2 attached to a proof sheet. Level 3 is the
// proof sheet itself.
type ProductCheckSummary struct {
	Framework        string                    `json:"framework"`
	Levels           []ProductCheckLevelResult `json:"levels"`
	SharedBlockCases string                    `json:"shared_block_cases,omitempty"`
}

// Failed reports whether any checked level failed.
func (summary ProductCheckSummary) Failed() bool {
	for _, level := range summary.Levels {
		if level.Status == ProductCheckFailed {
			return true
		}
	}
	return false
}

// FirstFailure returns the first failing level's detail, or "".
func (summary ProductCheckSummary) FirstFailure() string {
	for _, level := range summary.Levels {
		if level.Status == ProductCheckFailed {
			detail := strings.TrimSpace(level.Detail)
			if detail == "" {
				detail = "failed"
			}
			return "product check level " + levelName(level.Level) + ": " + detail
		}
	}
	return ""
}

// NotCheckedDetail returns the reason of the first level that could not run, or "".
func (summary ProductCheckSummary) NotCheckedDetail() string {
	for _, level := range summary.Levels {
		if level.Status == ProductCheckNotChecked {
			detail := strings.TrimSpace(level.Detail)
			if detail == "" {
				detail = "not checked: level " + levelName(level.Level) + " did not run"
			}
			if !strings.HasPrefix(strings.ToLower(detail), "not checked") {
				detail = "not checked: " + detail
			}
			return detail
		}
	}
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(summary.SharedBlockCases)), "not checked") {
		return strings.TrimSpace(summary.SharedBlockCases)
	}
	return ""
}

// Passed reports whether every listed level passed and the shared block cases, when present, passed.
func (summary ProductCheckSummary) Passed() bool {
	if len(summary.Levels) == 0 || summary.Failed() || summary.NotCheckedDetail() != "" {
		return false
	}
	if summary.SharedBlockCases != "" && !strings.HasPrefix(summary.SharedBlockCases, "passed:") {
		return false
	}
	for _, level := range summary.Levels {
		if level.Status != ProductCheckPassed {
			return false
		}
	}
	return true
}

func levelName(level int) string {
	if level <= 0 {
		return "unknown"
	}
	return strconv.Itoa(level)
}
