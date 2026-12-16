package shared

// FrameworkBecomesFixedLine is shown before the first login asks for the framework.
const FrameworkBecomesFixedLine = "This is fixed for this project after you press Enter."

// FrameworkLoginLine tells which framework Forge builds in and where the choice came from. The chat header, the sign
// question and every stage start show it.
func FrameworkLoginLine(framework string) string {
	return "Framework: " + framework + " (from your login)"
}
