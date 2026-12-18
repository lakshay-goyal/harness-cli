package build

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"

	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// The failure causes of S07 step 3, the first matching rule wins.
const (
	CauseCode        = buildmodels.FailureCauseCode
	CauseTest        = buildmodels.FailureCauseTest
	CauseSpec        = buildmodels.FailureCauseSpec
	CauseTemplate    = buildmodels.FailureCauseTemplate
	CauseEnvironment = buildmodels.FailureCauseEnvironment
	CauseUnknown     = buildmodels.FailureCauseUnknown

	// MaxRepairsPerStep and MaxRepairsPerBuild are the hard repair limits (S07 step 3).
	MaxRepairsPerStep  = 2
	MaxRepairsPerBuild = 6
)

// FailureCauses is the closed list of causes a small model may choose from.
var FailureCauses = []string{CauseCode, CauseTest, CauseSpec, CauseTemplate, CauseEnvironment, CauseUnknown}

// FailureDiagnosis is the diagnosis of one failed step (S07 step 3).
type FailureDiagnosis = buildmodels.FailureDiagnosis

// FailureInput is the evidence Forge has about one failed step.
type FailureInput struct {
	NodeID                    string
	Failures                  []sharedmodels.CheckFailure
	Text                      string
	MissingFile               string
	ExampleMissing            bool
	ExampleRaw                []byte
	ExampleSchema             *designmodels.JSONSchemaSubset
	MissingInput              string
	SourceSchemaRequiresField *bool
	StubFailed                bool
	TestInputInvalid          bool
	// RecordUsage hands the cause chooser's usage to the caller so its cost joins the build result.
	RecordUsage func(types.Usage)
}

// CauseChoiceRequest is the closed-list question asked of one small model when no rule matched.
type CauseChoiceRequest = types.CauseChoiceRequest

// CauseChooser is the one small model call for an unknown failure cause. It must choose from request.Causes.
type CauseChooser = types.CauseChooser

// DiagnoseFailure returns the cause, node, shortest deciding line and fix for one failure.
func DiagnoseFailure(ctx context.Context, input FailureInput, chooser CauseChooser) FailureDiagnosis {
	evidence := shortestEvidenceLine(input)
	text := loweredFailureText(input)
	if !input.ExampleMissing && input.ExampleRaw != nil && input.ExampleSchema != nil && !exampleMatchesSchema(input.ExampleRaw, *input.ExampleSchema) {
		input.ExampleMissing = true
	}
	if cause, fix, matched := matchedRuleCause(input, text); matched {
		return FailureDiagnosis{NodeID: input.NodeID, Evidence: evidence, Cause: cause, Fix: fix}
	}
	return chooseUnknownCause(ctx, input, evidence, chooser)
}

// matchedRuleCause returns the first matching rule's cause and fix, or matched=false when no rule applies.
func matchedRuleCause(input FailureInput, text string) (string, string, bool) {
	if cause, fix, matched := inputRuleCause(input, text); matched {
		return cause, fix, true
	}
	return textRuleCause(text)
}

// inputRuleCause matches rules that depend on the collected input evidence.
func inputRuleCause(input FailureInput, text string) (string, string, bool) {
	if input.MissingFile != "" {
		return CauseCode, "create the missing file or fix the code path that names it", true
	}
	if input.ExampleMissing || isExampleText(text) {
		return CauseTest, "regenerate the missing or invalid test example; do not call the builder", true
	}
	if isSpecMissingInput(input, text) {
		return CauseSpec, "repair_spec: add the missing input or binding after the user's yes", true
	}
	if input.StubFailed {
		return CauseTemplate, "stop: this is a Forge bug in the template", true
	}
	if input.TestInputInvalid || isTestInputText(text) {
		return CauseTest, "fix the test input generator; the test input breaks the input schema", true
	}
	return "", "", false
}

// textRuleCause matches rules that depend only on the lowered failure text.
func textRuleCause(text string) (string, string, bool) {
	// Explicit missing package or wrong version text is environment even when Python prints a traceback;
	// mixed code+package text still returns false from the environment rule and falls through to code below.
	if isEnvironmentPackageOrVersionText(text) {
		return CauseEnvironment, "stop and install what is missing (see the setup check); never change the code", true
	}
	if isCodeText(text) {
		return CauseCode, "repair the node body code with the builder", true
	}
	if isEnvironmentTransientText(text) {
		return CauseEnvironment, "retry once, then stop; the process could not start, timed out or had a network error", true
	}
	return "", "", false
}

// chooseUnknownCause asks one small model only when a chooser is wired and keeps its answer inside the closed list.
func chooseUnknownCause(ctx context.Context, input FailureInput, evidence string, chooser CauseChooser) FailureDiagnosis {
	diagnosis := FailureDiagnosis{NodeID: input.NodeID, Evidence: evidence, Cause: CauseUnknown,
		Fix: "one small model chooses the cause from the closed list, or stop and investigate"}
	if chooser == nil {
		return diagnosis
	}
	cause, err := chooser.ChooseCause(ctx, CauseChoiceRequest{NodeID: input.NodeID, Evidence: evidence,
		Causes: append([]string{}, FailureCauses...), RecordUsage: input.RecordUsage})
	if err != nil || !isKnownFailureCause(cause) {
		return diagnosis
	}
	diagnosis.Cause = cause
	switch cause {
	case CauseCode:
		diagnosis.Fix = "repair the node body code with the builder"
	case CauseTest:
		diagnosis.Fix = "regenerate or fix the test data"
	case CauseSpec:
		diagnosis.Fix = "repair_spec: change the design after the user's yes"
	case CauseTemplate:
		diagnosis.Fix = "stop: this is a Forge bug in the template"
	case CauseEnvironment:
		diagnosis.Fix = "stop and install what is missing (see the setup check); never change the code"
	}
	return diagnosis
}

// isKnownFailureCause reports whether cause is in the closed cause list.
func isKnownFailureCause(cause string) bool {
	for _, known := range FailureCauses {
		if cause == known {
			return true
		}
	}
	return false
}

// DiagnosisAllowsEnvironmentRetry says whether an environment failure may retry once: only process start,
// timeout and network failures. A missing package or wrong version stops at once.
func DiagnosisAllowsEnvironmentRetry(diagnosis FailureDiagnosis) bool {
	if diagnosis.Cause != CauseEnvironment {
		return false
	}
	if strings.Contains(strings.ToLower(diagnosis.Fix), "retry once") {
		return true
	}
	loweredEvidence := strings.ToLower(diagnosis.Evidence)
	return strings.Contains(loweredEvidence, "could not start") || strings.Contains(loweredEvidence, "timed out") ||
		strings.Contains(loweredEvidence, "timeout") || strings.Contains(loweredEvidence, " econnrefused") ||
		strings.Contains(loweredEvidence, "getaddrinfo enotfound") || strings.Contains(loweredEvidence, "network")
}

// RepairAllowed applies the hard repair caps.
func RepairAllowed(nodeRepairs int, totalRepairs int) bool {
	return nodeRepairs < MaxRepairsPerStep && totalRepairs < MaxRepairsPerBuild
}

// shortestEvidenceLine picks the shortest non-blank line from the failure text, preferring failure messages.
func shortestEvidenceLine(input FailureInput) string {
	lines := []string{}
	for _, failure := range input.Failures {
		lines = append(lines, nonBlankLines(failure.Message)...)
	}
	lines = append(lines, nonBlankLines(input.Text)...)
	for _, failure := range input.Failures {
		lines = append(lines, nonBlankLines(failure.Assertion)...)
	}
	chosen := ""
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if chosen == "" || len(trimmed) < len(chosen) {
			chosen = trimmed
		}
	}
	return chosen
}

// nonBlankLines splits text into trimmed non-blank lines.
func nonBlankLines(text string) []string {
	lines := []string{}
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// loweredFailureText combines every failure message and text in lower case.
func loweredFailureText(input FailureInput) string {
	parts := []string{input.Text}
	for _, failure := range input.Failures {
		parts = append(parts, failure.Assertion, failure.Message)
	}
	return strings.ToLower(strings.Join(parts, "\n"))
}

// exampleMatchesSchema validates the example JSON against the node's input schema.
func exampleMatchesSchema(raw []byte, schema designmodels.JSONSchemaSubset) bool {
	var value any
	if err := json.Unmarshal(bytes.TrimSpace(raw), &value); err != nil {
		return false
	}
	return len(checkValueAgainstSchema(value, schema)) == 0
}

// isExampleText reports failure text that means the test example is missing or invalid.
func isExampleText(text string) bool {
	if strings.Contains(text, "example missing") || strings.Contains(text, "missing example") {
		return true
	}
	if strings.Contains(text, "inputs: null") {
		return true
	}
	if strings.Contains(text, "fixture ") && (strings.Contains(text, " is missing") || strings.Contains(text, " is not valid json")) {
		return true
	}
	return strings.Contains(text, "inputs") && strings.Contains(text, jsonNullText) && strings.Contains(text, "fill it in")
}

// isSpecMissingInput reports a missing_input cause where the source schema does not require the field.
func isSpecMissingInput(input FailureInput, text string) bool {
	hasMissingInput := strings.Contains(text, "missing_input") || strings.TrimSpace(input.MissingInput) != ""
	if !hasMissingInput {
		return false
	}
	return input.SourceSchemaRequiresField != nil && !*input.SourceSchemaRequiresField
}

// isTestInputText reports failure text from test data that breaks the step's own input schema.
func isTestInputText(text string) bool {
	return strings.Contains(text, "test input breaks") || strings.Contains(text, "test input does not match") ||
		strings.Contains(text, "fixture input breaks") || strings.Contains(text, "invalid test input")
}

// isEnvironmentPackageOrVersionText reports missing packages, frameworks and wrong versions.
func isEnvironmentPackageOrVersionText(text string) bool {
	if strings.Contains(text, "typeerror") || strings.Contains(text, "syntaxerror") || strings.Contains(text, "wrong value") {
		return false
	}
	needles := []string{"modulenotfounderror", "no module named", "cannot find module", "is not installed",
		"package not installed", "not installed", "requires python", "wrong python", "python version",
		"needs node", "node version", "is not supported; needs", "framework missing", "no matching distribution",
		"could not find a version", "missing package", "package is missing"}
	for _, needle := range needles {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}

// isEnvironmentTransientText reports process start, timeout and network failures.
func isEnvironmentTransientText(text string) bool {
	if strings.Contains(text, "typeerror") || strings.Contains(text, "syntaxerror") || strings.Contains(text, "wrong value") {
		return false
	}
	needles := []string{"could not start", "failed to start", "spawn", "enoent", "timeout", "timed out", "etimedout",
		"network", "econnrefused", "getaddrinfo enotfound", "eai_again", "socket hang up", "request failed"}
	for _, needle := range needles {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}

// isCodeText reports a type error, exception or wrong value in the new code.
func isCodeText(text string) bool {
	needles := []string{"typeerror", "referenceerror", "syntaxerror", "rangeerror", "nameerror", "valueerror",
		"keyerror", "attributeerror", "indexerror", "is not a function", "cannot read properties", "wrong value",
		"missing_input", "undefined is not", "traceback"}
	for _, needle := range needles {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}
