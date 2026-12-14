package intake

import (
	"strings"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/shared"
)

// KnownFrameworks lists every framework the framework slot offers, in the order intake shows them.
func KnownFrameworks() []string {
	return intakemodels.FrameworkOptions()
}

// WithFrameworkDefault returns a copy of the slot catalog whose framework slot defaults to the framework `forge login`
// saved. When .forge/config.json has the framework, intake fills the slot before asking and skips the question
// completely; this default still covers runs without a config (for example --use-defaults with --answers).
// An unknown framework keeps the catalog's own default. The given catalog is never changed.
func WithFrameworkDefault(catalog intakemodels.IntentSlotCatalog, framework string) intakemodels.IntentSlotCatalog {
	if !IsKnownFramework(framework) {
		return catalog
	}
	copiedSlots := append([]intakemodels.IntentSlotDefinition{}, catalog.Slots...)
	for index := range copiedSlots {
		if copiedSlots[index].ID == intakemodels.FrameworkSlot {
			copiedSlots[index].Default = framework
		}
	}
	catalog.Slots = copiedSlots
	return catalog
}

// FrameworkOf returns the framework the user picked in intake, lower-cased and trimmed. An intent written before
// the framework question existed has no answer, and that means typescript, the framework Forge always built.
// The value is not checked here; IsKnownFramework says whether Forge can build it.
func FrameworkOf(intent *intakemodels.IntentContract) string {
	if intent == nil {
		return intakemodels.FrameworkTypeScript
	}
	assumption, found := FindAssumption(intent, intakemodels.FrameworkSlot)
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
