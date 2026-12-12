package intake

import (
	"strings"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/shared"
)

// KnownFrameworks lists every framework the framework slot offers, in the order intake shows them.
func KnownFrameworks() []string {
	return []string{
		intakemodels.FrameworkTypeScript, intakemodels.FrameworkPython, intakemodels.FrameworkN8n,
		intakemodels.FrameworkCrewAI, intakemodels.FrameworkLangGraph, intakemodels.FrameworkAgentSDK,
	}
}

// FrameworkOf returns the framework the user picked in intake, lower-cased and trimmed. An intent written before
// the framework question existed has no answer, and that means typescript, the framework Forge always built.
// The value is not checked here; IsKnownFramework says whether Forge can build it.
func FrameworkOf(intent *intakemodels.IntentContract) string {
	if intent == nil {
		return intakemodels.FrameworkTypeScript
	}
	assumption, found := findAssumption(intent, intakemodels.FrameworkSlot)
	if !found || IsBlank(assumption.Value) {
		return intakemodels.FrameworkTypeScript
	}
	return strings.ToLower(strings.TrimSpace(assumption.Value))
}

// IsKnownFramework says whether the framework is one the framework slot offers.
func IsKnownFramework(framework string) bool {
	return shared.IsOneOf(framework, KnownFrameworks())
}

// IsPythonFamilyFramework says whether the framework's export is a Python project: python, crewai or langgraph.
func IsPythonFamilyFramework(framework string) bool {
	return framework == intakemodels.FrameworkPython || framework == intakemodels.FrameworkCrewAI ||
		framework == intakemodels.FrameworkLangGraph
}
