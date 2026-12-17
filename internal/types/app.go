package types

import (
	"time"

	"harness_cli/internal/models/monitormodels"
)

// AgentAdapters are the adapters a candidate App shares with the live App, so one sidecar serves the whole command.
type AgentAdapters struct {
	ProcessRunner ProcessRunner
	CoreAdapter   ClosableCoreAdapter
	JudgeAdapter  JudgeAdapter
	// LoginService and CredentialsDirectory are the live project's, so an update candidate uses the user's key
	// from the live forge folder (ADR 0008).
	LoginService         LoginService
	CredentialsDirectory string
	// ForgeIndexService is the live project's, so candidate prompts read the live FORGE.md (D91).
	ForgeIndexService ForgeIndexService
	// InstallNoticeSink shows the progress of a long install; a candidate uses the live one, so the person sees it. nil
	// means the application's own event log.
	InstallNoticeSink EventSink
}

// CandidateServicesFactory builds CandidateServices for a workspace. Wiring implements it (S68): a candidate App over
// <absolute FORGE_DIR>/<workspace.ForgeDirectory> and <absolute FORGE_DIR>/<workspace.ProjectDirectory>, built with the
// same constructors as the live App, sharing only the agent adapters, with currentTime as the clock of every service.
type CandidateServicesFactory interface {
	OpenWorkspace(workspace monitormodels.UpdateWorkspace, currentTime func() time.Time) (CandidateServices, error)
}
