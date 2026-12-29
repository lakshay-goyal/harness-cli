package verifymodels

import (
	"fmt"
	"strings"

	"harness_cli/internal/models/sharedmodels"
)

// Proof sheet statuses (S06 part 5). "not_done" is never shown as passed.
const (
	ProofStatusPassed  = "passed"
	ProofStatusFailed  = "failed"
	ProofStatusNotDone = "not_done"
)

// Proof row ids of the fixed proof sheet.
const (
	ProofRowFullRun          = "full_run"
	ProofRowRepeatRun        = "repeat_run"
	ProofRowEmptyInput       = "empty_input"
	ProofRowSourceFails      = "source_fails"
	ProofRowOutputRefused    = "output_refused"
	ProofRowApproval         = "approval_rejected"
	ProofRowHours24          = "hours_24"
	ProofRowRealEmail        = "real_email"
	ProofRowAgentSDKTools    = "agent_sdk_tools"
	ProofRealEmailDetail     = `not done yet. Say "send one test" (needs your explicit yes; only to you; never headless)`
	ProofSpeedNote           = "Forge does not test speed or heavy use."
	ProofN8n24HourNote       = "the 24-hour case checks the schedule with internal/cron and runs the workflow twice, not 24 times"
	ProofRealEmailLabel      = "One real email to you"
	ProofAgentSDKToolsLabel  = "The agent used only its allowed tools and stopped at its limit"
	ProofNotDonePrefix       = "not done"
	CurrentProofSheetVersion = 1
)

// Proof24HourNote returns a note for the 24-hour row when a framework runs the case differently (n8n).
func Proof24HourNote(framework string) string {
	if framework == "n8n" {
		return ProofN8n24HourNote
	}
	return ""
}

// ProofRow is one row of the proof sheet: what was proven, its status and the reason.
type ProofRow struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status string `json:"status"` // passed, failed or not_done
	Detail string `json:"detail,omitempty"`
}

// ProofSheet is the S06 proof sheet of one product: the product and framework tested, every scenario row,
// the real-email row that is never run here, and the notes.
type ProofSheet struct {
	SchemaVersion  int        `json:"schema_version"`
	Product        string     `json:"product"`
	Framework      string     `json:"framework"`
	FrameworkSteps int        `json:"framework_steps"`
	Rows           []ProofRow `json:"rows"`
	Notes          []string   `json:"notes,omitempty"`
	// UntestedSteps gave a sample output, because they stop on the web answers Forge makes up.
	UntestedSteps []string `json:"untested_steps,omitempty"`
	// ProductCheck carries the S02 product check levels 1 and 2 for a block product; level 3 is this proof sheet.
	ProductCheck *ProductCheckSummary `json:"product_check,omitempty"`
}

// Header names the product tested and the framework steps that ran.
func (sheet ProofSheet) Header() string {
	return fmt.Sprintf("Product tested: %s (framework: %s, framework_steps: %d)", sheet.Product, sheet.Framework, sheet.FrameworkSteps)
}

// Counts returns the passed, failed and not-done row counts.
func (sheet ProofSheet) Counts() (int, int, int) {
	passed, failed, notDone := 0, 0, 0
	for _, row := range sheet.Rows {
		switch row.Status {
		case ProofStatusPassed:
			passed++
		case ProofStatusFailed:
			failed++
		default:
			notDone++
		}
	}
	return passed, failed, notDone
}

// Failed reports whether any proof row or product check level failed.
func (sheet ProofSheet) Failed() bool {
	_, failed, _ := sheet.Counts()
	if failed > 0 {
		return true
	}
	return sheet.ProductCheck != nil && sheet.ProductCheck.Failed()
}

// HasUnrun reports whether a scenario row or a product check level did not run. The one real-email row is a known
// user action, not a missing check, so it does not count.
func (sheet ProofSheet) HasUnrun() bool {
	if sheet.ProductCheck != nil && sheet.ProductCheck.NotCheckedDetail() != "" {
		return true
	}
	for _, row := range sheet.Rows {
		if row.ID != ProofRowRealEmail && row.Status != ProofStatusPassed && row.Status != ProofStatusFailed {
			return true
		}
	}
	return false
}

// Status turns the sheet into the check status: fail when a row failed, unknown when a scenario did not run
// (a missing framework package is never passed), pass when every scenario passed; the real-email row stays not done.
func (sheet ProofSheet) Status() sharedmodels.CheckStatus {
	if sheet.Failed() {
		return sharedmodels.CheckStatusFail
	}
	if sheet.HasUnrun() {
		return sharedmodels.CheckStatusUnknown
	}
	return sharedmodels.CheckStatusPass
}

// FirstFailure returns "label: detail" of the first failed row or product check level, or "".
func (sheet ProofSheet) FirstFailure() string {
	if sheet.ProductCheck != nil && sheet.ProductCheck.Failed() {
		return sheet.ProductCheck.FirstFailure()
	}
	for _, row := range sheet.Rows {
		if row.Status == ProofStatusFailed {
			if row.Detail != "" {
				return row.Label + ": " + row.Detail
			}
			return row.Label
		}
	}
	return ""
}

// ProofProductName is the display name of a framework in the proof header.
func ProofProductName(framework string) string {
	switch framework {
	case "typescript":
		return "TypeScript"
	case "python":
		return "Python"
	case "crewai":
		return "CrewAI"
	case "langgraph":
		return "LangGraph"
	case "agent-sdk":
		return "Agent SDK"
	case "n8n":
		return "n8n"
	}
	return framework
}

// NotInstalledDetail is the proof row text when a framework package is missing.
func NotInstalledDetail(framework string) string {
	return strings.TrimSpace(ProofNotDonePrefix + ": " + ProofProductName(framework) + " is not installed")
}
