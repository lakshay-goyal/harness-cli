package services

// Names of dependencies that a guard reports when they are missing.
const (
	dependencyNamePhaseService     = "PhaseService"
	dependencyNameSpecService      = "SpecService"
	dependencyNameProjectFileStore = "ProjectFileStore"
	dependencyNameLogger           = "Logger"
)

// Log keys and words that several services share.
const (
	logKeyRunID      = "run_id"
	logKeyReason     = "reason"
	unknownValueText = "unknown"
	timeUnitHours    = "hours"
	timeUnitMinutes  = "minutes"
)

// Keys of a holistic verdict that more than one list uses.
const (
	holisticKeyEvidence  = "evidence"
	holisticKeyReason    = "reason"
	holisticKeyOutputIDs = "output_ids"
)

// updateGoldenEnvironment names the variable that tells golden-file tests to rewrite their golden files.
// Only tests read it; it lives here because tests in several phases use it.
const updateGoldenEnvironment = "FORGE_UPDATE_GOLDEN"
