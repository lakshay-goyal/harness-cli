package types

import (
	"context"
	"io"
	"log/slog"
	"time"

	"harness_cli/internal/models/pipelinemodels"
)

// PipelineService runs the phases of a Forge project in order, pausing at user gates.
type PipelineService interface {
	// RunNew creates the project if needed and runs every phase from intake (06-contracts.md §5).
	RunNew(ctx context.Context, goal string, prompter Prompter, sink EventSink) error
	// Resume continues from the first phase that has not passed (06-contracts.md §5).
	Resume(ctx context.Context, prompter Prompter, sink EventSink) error
	// RunResearch re-runs the research phase from scratch.
	RunResearch(ctx context.Context, prompter Prompter, sink EventSink) error
	// RunPipeline is the full form used by the three above and by S72.
	RunPipeline(ctx context.Context, request pipelinemodels.PipelineRequest, prompter Prompter, sink EventSink) (pipelinemodels.PipelineResult, error)
}

// PipelineDependencies are the services the pipeline calls. It holds no repository except the claims reader.
// There is no deploy service here on purpose: the pipeline never deploys (D06).
type PipelineDependencies struct {
	ProjectService ProjectService
	PhaseService   PhaseService
	IntentService  IntentService
	IntakeService  IntakeService
	// FrameworkChangeService asks before a run when the framework in config.json was edited; required: nil makes every use an error.
	FrameworkChangeService   FrameworkChangeService
	ResearchFacetService     ResearchFacetService
	FocusedResearcherService FocusedResearcherService // S10 sequential researcher; nil keeps the old facet-only tests
	ResearchRepository       ResearchRepository
	QuoteVerifierService     QuoteVerifierService
	GapService               GapService
	DesignService            DesignService
	BuildService             BuildService
	// ProductPythonGuard checks the picked framework's Python before research forgets anything; nil skips the check.
	ProductPythonGuard ProductPythonGuard
	// ProductEnvironmentService asks before the build whether the product's Python packages may be installed; nil skips.
	ProductEnvironmentService ProductEnvironmentService
	FixLoopService            FixLoopService
	SimulationService         SimulationService
	AcceptanceService         AcceptanceService
	SecretEnvFileService      SecretEnvFileService // feature 006; verify and simulate wait for a filled .env; nil skips
	EventLog                  EventSink            // S07 EventLogService; nil skips the log
	Logger                    *slog.Logger
	Clock                     func() time.Time
	RandomSource              io.Reader
}

// PipelineSettings are fixed for the process.
type PipelineSettings struct {
	ProjectDirectory string // absolute FORGE_PROJECT_DIR; its base name becomes the project name
}
