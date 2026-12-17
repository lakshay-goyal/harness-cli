package shared

// FrameworkBecomesFixedLine is shown before the first login asks for the framework.
const FrameworkBecomesFixedLine = "This is fixed for this project after you press Enter."

// FrameworkLoginLine tells which framework Forge builds in and where the choice came from. The chat header, the sign
// question and every stage start show it.
func FrameworkLoginLine(framework string) string {
	return "Framework: " + framework + " (from your login)"
}

// FrameworkSettledAtSigningLine is shown at login when a contract exists: the framework is not asked then.
const FrameworkSettledAtSigningLine = "The framework is settled when you sign the contract."
