package build

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"unicode"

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

// fixBodyWithBuilder is the fix of a code cause.
const fixBodyWithBuilder = "repair the node body code with the builder"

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

// DiagnoseFailure returns the cause, node, first readable line and fix for one failure.
func DiagnoseFailure(ctx context.Context, input FailureInput, chooser CauseChooser) FailureDiagnosis {
	evidence := firstReadableLine(input)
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
	return textRuleCause(input, text)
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

// textRuleCause matches rules that depend on the failure text. Forge's own test kits come first: their inputs are
// known to be valid here, and the values they print may hold any word, "not installed" included.
func textRuleCause(input FailureInput, text string) (string, string, bool) {
	if isWrongAnswerText(text) {
		return CauseCode, fixBodyWithBuilder, true
	}
	// Explicit missing package or wrong version text is environment even when Python prints a traceback;
	// mixed code+package text still returns false from the environment rule and falls through to code below.
	if isEnvironmentPackageOrVersionText(text) {
		return CauseEnvironment, "stop and install what is missing (see the setup check); never change the code", true
	}
	if isCodeText(text) || isUnloadablePythonBodyText(text) || isFailedKitCase(input) {
		return CauseCode, fixBodyWithBuilder, true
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
	cause, err := chooser.ChooseCause(ctx, CauseChoiceRequest{NodeID: input.NodeID,
		Evidence: cutFailureMessage(originalFailureText(input)),
		Causes:   append([]string{}, FailureCauses...), RecordUsage: input.RecordUsage})
	if err != nil || !isKnownFailureCause(cause) {
		return diagnosis
	}
	diagnosis.Cause = cause
	switch cause {
	case CauseCode:
		diagnosis.Fix = fixBodyWithBuilder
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

// firstReadableLine is the first line of the failure that holds a letter: the messages first, then the text, then the
// names of the failed checks. A lone bracket of a value difference is never shown to the user.
func firstReadableLine(input FailureInput) string {
	texts := []string{}
	for _, failure := range input.Failures {
		texts = append(texts, failure.Message)
	}
	texts = append(texts, input.Text)
	for _, failure := range input.Failures {
		texts = append(texts, failure.Assertion)
	}
	for _, line := range strings.Split(strings.Join(texts, "\n"), "\n") {
		if strings.IndexFunc(line, unicode.IsLetter) >= 0 {
			return strings.TrimSpace(line)
		}
	}
	return ""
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
	if strings.Contains(text, "inputs: null") || strings.Contains(text, "inputs must be a json object") {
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

// pythonWrongValuePattern is the line forge_runtime/node_cases.py prints for a wrong value of one shared case.
var pythonWrongValuePattern = regexp.MustCompile(`(?m)^node [a-z0-9_]+ case .+: expected .+, got `)

// pythonFailedCasePattern starts every line forge_runtime/node_cases.py prints for a failed shared case.
var pythonFailedCasePattern = regexp.MustCompile(`(?m)^node [a-z0-9_]+ (case|mutant) .+: `)

// isWrongAnswerText reports the fixed texts of Forge's own test kits (tests/nodes/support/*.ts and
// forge_runtime/node_cases.py) for a step that ran on valid inputs and gave the wrong answer, and the runner's text
// for a body that stopped its test file.
func isWrongAnswerText(text string) bool {
	fixedTexts := []string{`must equal its "expected"`, "asserts failed on the output of ", "the check rejected known-good input ",
		": known-good input was rejected", "was not caught: the check passed it", ": known-bad input was not caught",
		ownBodyCrashText}
	for _, fixedText := range fixedTexts {
		if strings.Contains(text, fixedText) {
			return true
		}
	}
	return pythonWrongValuePattern.MatchString(text)
}

// isUnloadablePythonBodyText reports a Python body that does not load: a syntax error or a missing function. A
// missing package has its own rule before this one.
func isUnloadablePythonBodyText(text string) bool {
	return strings.Contains(text, "_body.py cannot be loaded: ") || strings.Contains(text, "_body.py must define ")
}

// kitCaseNames start the names of the test-kit cases that run a step's own code.
var kitCaseNames = []string{"case: ", "known good: ", "mutant: ", "property: "}

// isFailedKitCase reports a failed case of Forge's own test kits: the step's code threw an error of its own.
func isFailedKitCase(input FailureInput) bool {
	for _, failure := range input.Failures {
		message := strings.ToLower(failure.Message)
		if strings.HasPrefix(message, NodeTestInfraMarker) || strings.HasPrefix(message, "test timed out") {
			continue
		}
		if pythonFailedCasePattern.MatchString(message) || isKitCaseName(failure.Assertion) {
			return true
		}
	}
	return false
}

// isKitCaseName reports whether a test name, without its suite names, is one of the kit's cases.
func isKitCaseName(assertion string) bool {
	nameParts := strings.Split(assertion, NodeTestNameSeparator)
	caseName := nameParts[len(nameParts)-1]
	for _, kitCaseName := range kitCaseNames {
		if strings.HasPrefix(caseName, kitCaseName) {
			return true
		}
	}
	return false
}
