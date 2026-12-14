package types

import (
	"context"
	"io"
	"log/slog"
	"time"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
)

// ExecService runs the Forge pipeline headless with JSON lines on stdout.
type ExecService interface {
	// Exec runs the pipeline for request.Goal and writes events and one result to standardOutput.
	// The request must already be validated. It returns the pipeline's error unchanged.
	Exec(ctx context.Context, request requests.ExecRequest, standardOutput io.Writer) (ExecResult, error)
}

// ExecInputOpener opens the files forge exec reads (tests swap it).
type ExecInputOpener interface {
	// OpenAnswerFile opens an S19 answer file; its errors come back unchanged.
	OpenAnswerFile(path string) (Prompter, error)
	// OpenPersona loads and checks a persona file: missing → ErrExecInputNotFound (3), bad → ErrExecPersonaInvalid (2).
	OpenPersona(path string) (*sharedmodels.Persona, error)
	// ReadOutputSchema reads an --output-schema file with adapters.ReadOutputSchemaFile.
	ReadOutputSchema(path string) (designmodels.JSONSchemaSubset, error)
	// BenchWorkspaceMarkerExists says whether <dir>/.forge-bench-workspace is a regular file (S75 R36).
	BenchWorkspaceMarkerExists(projectDirectory string) (bool, error)
}

// ExecDependencies are everything NewExecService needs.
type ExecDependencies struct {
	PipelineService PipelineService // S69
	PhaseService    PhaseService    // S03
	EventLog        EventSink       // S07 EventLogService
	InputOpener     ExecInputOpener
	Redactor        EventRedactor // S07 port; S13 in production, NewPassThroughEventRedactor until then
	RandomSource    io.Reader     // crypto/rand.Reader in production
	Logger          *slog.Logger
	CurrentTime     func() time.Time
	// S75: one pipeline per ablation, from NewAblatedPipelineServices; nil = none wired.
	AblatedPipelineServices map[string]PipelineService
	ProjectDirectory        string // absolute FORGE_PROJECT_DIR (S75 R36)
}
