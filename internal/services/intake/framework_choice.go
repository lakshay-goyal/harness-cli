package intake

import (
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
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

// FrameworkOf returns the framework the contract is for, lower-cased and trimmed. The target decides. Only an intent
// from before the target existed may name it as a slot answer, or not at all; that means typescript, the framework
// Forge always built. A missing intent and a name Forge cannot build are errors.
func FrameworkOf(intent *intakemodels.IntentContract) (string, error) {
	if intent == nil {
		return "", sharederrors.NewErrUnknownFramework("", KnownFrameworks())
	}
	return knownFramework(rawFrameworkOf(intent))
}

// rawFrameworkOf is the name FrameworkOf checks: the target, else the slot answer, else typescript.
func rawFrameworkOf(intent *intakemodels.IntentContract) string {
	if intent.Target != nil {
		return intent.Target.Framework
	}
	assumption, found := FindAssumption(intent, intakemodels.FrameworkSlot)
	if !found || IsBlank(assumption.Value) {
		return intakemodels.FrameworkTypeScript
	}
	return assumption.Value
}

// knownFramework returns the name lower-cased and trimmed, or an error that lists the names Forge can build.
func knownFramework(name string) (string, error) {
	framework := strings.ToLower(strings.TrimSpace(name))
	if !IsKnownFramework(framework) {
		return "", sharederrors.NewErrUnknownFramework(framework, KnownFrameworks())
	}
	return framework, nil
}

// SetFramework writes the framework into the contract: the target, and the slot answer the interview shows.
func SetFramework(intent *intakemodels.IntentContract, framework string) {
	hosting := sharedmodels.HostingThisComputer
	if framework == intakemodels.FrameworkN8n {
		hosting = sharedmodels.HostingN8nSelfHosted
	}
	intent.Target = &sharedmodels.ProductTarget{Framework: framework, Version: pinnedVersionOf(framework), Hosting: hosting}
	assumption, found := FindAssumption(intent, intakemodels.FrameworkSlot)
	if !found || assumption.Value != framework {
		upsertAssumption(intent, intakemodels.FrameworkSlot, framework, false)
	}
}

// pinnedVersionOf returns the version Forge builds the framework for. It is empty for TypeScript and plain Python, which
// have no framework package. It is also empty when the list inside Forge cannot be read: a contract without a version is
// valid, and the build, which needs the list, reports that error.
func pinnedVersionOf(framework string) string {
	frameworkVersion, err := shared.FrameworkVersionOf(framework)
	if err != nil {
		return ""
	}
	return frameworkVersion.Version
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
