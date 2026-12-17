package types

import (
	"context"
	"log/slog"
	"time"

	"harness_cli/internal/models/adoptmodels"
)

// AdoptRequest is the input of forge adopt.
type AdoptRequest struct {
	SourcePath string // relative to the project folder
	Kind       string // auto | n8n | script; "" = auto
	Name       string // spec id; "" = from the workflow name or the file name
}

// AdoptService turns an existing automation into a Forge spec and checks it.
type AdoptService interface {
	Adopt(ctx context.Context, request AdoptRequest) (adoptmodels.AdoptOutcome, error)
}

// AdoptDependencies are what adoption needs. None may be nil, except CurrentTime.
type AdoptDependencies struct {
	PhaseService     PhaseService     // S03
	SpecService      SpecService      // S05
	SpecRepository   SpecRepository   // S05
	IntentService    IntentService    // S04
	IntentRepository IntentRepository // S04
	// FrameworkChangeService names the framework that signing will fix, so the adopted contract and spec get that target now.
	FrameworkChangeService FrameworkChangeService
	VerifyService          VerifyService  // S54
	ProfileService         ProfileService // S08
	CoreAdapter            CoreAdapter    // S07
	EventSink              EventSink      // S07 EventLogService
	SecretScanner          SecretScanner  // S13
	ProjectFileStore       FileStore      // reads the source, writes prompts/
	ForgeFileStore         FileStore      // deletes intent.yaml and spec.yaml after a failed save
	N8nNodeTypesJSON       []byte         // assets.N8nNodeTypesJSON (S57)
	Logger                 *slog.Logger
	CurrentTime            func() time.Time // measures the model calls; nil means time.Now
}
