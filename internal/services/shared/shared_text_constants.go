package shared

// Names of dependencies that a guard reports when they are missing.
const (
	DependencyNamePhaseService     = "PhaseService"
	DependencyNameSpecService      = "SpecService"
	DependencyNameProjectFileStore = "ProjectFileStore"
	DependencyNameLogger           = "Logger"
)

// Log keys and words that several services share.
const (
	LogKeyRunID      = "run_id"
	LogKeyReason     = "reason"
	UnknownValueText = "unknown"
	TimeUnitHours    = "hours"
	TimeUnitMinutes  = "minutes"
)

// Keys of a holistic verdict that more than one list uses.
const (
	HolisticKeyEvidence  = "evidence"
	HolisticKeyReason    = "reason"
	HolisticKeyOutputIDs = "output_ids"
)

// UpdateGoldenEnvironment names the variable that tells golden-file tests to rewrite their golden files.
// Only tests read it; it lives here because tests in several phases use it.
const UpdateGoldenEnvironment = "FORGE_UPDATE_GOLDEN"
