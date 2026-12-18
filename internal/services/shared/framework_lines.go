package shared

import "fmt"

// FrameworkSignLine is the framework line of a sign question: the login line when config.json names the framework,
// else a plain line, because then the contract's own answer is the source and no login chose it.
func FrameworkSignLine(framework string, isFromLogin bool) string {
	if isFromLogin {
		return FrameworkLoginLine(framework)
	}
	return "Framework: " + framework + " (from the contract's own answer)"
}

// FrameworkBecomesFixedLine is shown before the first login asks for the framework.
const FrameworkBecomesFixedLine = "This is fixed for this project after you press Enter."

// FrameworkLoginLine tells which framework Forge builds in and where the choice came from. The chat header, the sign
// question and every stage start show it.
func FrameworkLoginLine(framework string) string {
	return "Framework: " + framework + " (from your login)"
}

// FrameworkSettledAtSigningLine is shown at login when a contract exists: the framework is not asked then.
const FrameworkSettledAtSigningLine = "The framework is settled when you sign the contract."

// ProductLine tells every research, design, review and build prompt which framework the product is for, in one
// exact line. It only helps the model: the validator and the build check never trust it.
func ProductLine(framework string) string {
	versionText, environment := frameworkVersionLines(framework)
	if versionText == "" {
		versionText = framework
	}
	if environment == "" {
		environment = "Python"
	}
	return fmt.Sprintf("Framework: %s %s (%s). Build only for this framework. Do not propose another one.", framework, versionText, environment)
}

// frameworkVersionLines returns the known version text and runtime environment, or blanks when the framework is unknown.
func frameworkVersionLines(framework string) (string, string) {
	version, err := FrameworkVersionOf(framework)
	if err != nil {
		return "", ""
	}
	if version.PythonMin != "" {
		return firstNonBlank(version.Version, version.PythonMin), "Python " + version.PythonMin
	}
	if version.NodeMin != "" {
		return firstNonBlank(version.Version, version.NodeMin), "Node " + version.NodeMin
	}
	return version.Version, ""
}

// firstNonBlank returns primary when it is not blank, else fallback.
func firstNonBlank(primary string, fallback string) string {
	if primary != "" {
		return primary
	}
	return fallback
}
