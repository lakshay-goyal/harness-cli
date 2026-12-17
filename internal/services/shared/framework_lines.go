package shared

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
