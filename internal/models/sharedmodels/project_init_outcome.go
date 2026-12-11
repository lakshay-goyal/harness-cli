package sharedmodels

// GitInitialized, GitAlreadyRepository and GitSkipped are the values of GitSetupResult.Status.
const (
	GitInitialized       = "initialized"
	GitAlreadyRepository = "already_repository"
	GitSkipped           = "skipped"
)

// GitSetupResult says what forge init did about git.
type GitSetupResult struct {
	Status    string // GitInitialized | GitAlreadyRepository | GitSkipped
	Directory string // the absolute project folder git was asked about (set for every status)
	Warning   string // the one-line reason; set only when Status is GitSkipped
}

// ProjectInitOutcome is everything forge init did: the saved state, the git step and the FORGE.md step.
type ProjectInitOutcome struct {
	State      *ProjectState
	Git        GitSetupResult
	ForgeIndex ForgeIndexWriteResult
}
