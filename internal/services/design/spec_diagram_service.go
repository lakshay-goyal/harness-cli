package design

import (
	"log/slog"
	"path/filepath"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
)

// SpecDiagramService draws a workflow spec as a Mermaid flowchart for review.
type SpecDiagramService interface {
	// RenderDiagram loads the picked spec or one variant, draws it and, when asked, writes the file.
	RenderDiagram(options SpecDiagramOptions) (SpecDiagramResult, error)
	// DrawSpec draws a spec that is already loaded. It reads and writes no file.
	DrawSpec(spec *designmodels.WorkflowSpec) (SpecDiagramResult, error)
}

// SpecDiagramOptions are the optional flags of `forge diagram`.
type SpecDiagramOptions struct {
	Variant         string // "" or a, b, c
	VariantGiven    bool   // --variant was on the command line (even empty)
	OutputFile      string // project-store path, must end in .mmd
	OutputFileGiven bool   // --out was on the command line (even empty)
}

// SpecDiagramResult is the diagram and the facts a person needs to review it.
type SpecDiagramResult struct {
	SpecID      string
	SpecPath    string // store path that was read; "" for DrawSpec
	SpecHash    string // "" for DrawSpec
	Source      string // the Mermaid text
	Nodes       []SpecDiagramNode
	Connections []SpecDiagramConnection
	OutputPath  string // store-relative; "" when nothing was written
	DisplayPath string // filepath.Join(projectFileStore.RootDirectory(), OutputPath)
}

// SpecDiagramNode is one drawn spec node, in spec order.
type SpecDiagramNode struct {
	SpecID    string // the real node id, redacted and cleaned (no Mermaid entities)
	Kind      string // redacted and cleaned the same way
	Effects   string // "none" when empty; redacted and cleaned the same way
	HumanGate bool
}

// SpecDiagramConnection is one drawn edge. From is "(trigger)" for the synthetic first edges.
type SpecDiagramConnection struct{ From, To string }

const (
	diagramFileExtension = ".mmd"
	// DiagramHashDisplayLength is how many characters of the spec hash a diagram shows.
	DiagramHashDisplayLength = 12
	triggerConnectionName    = "(trigger)"
)

type specDiagramService struct {
	specService       SpecService
	variantRepository designrepositories.VariantRepository
	projectFileStore  storage.FileStore
	secretScanner     shared.SecretScanner
	logger            *slog.Logger
}

// NewSpecDiagramService creates a SpecDiagramService. A nil secretScanner means the built-in scanner.
func NewSpecDiagramService(
	specService SpecService,
	variantRepository designrepositories.VariantRepository,
	projectFileStore storage.FileStore,
	secretScanner shared.SecretScanner,
	logger *slog.Logger,
) SpecDiagramService {
	return &specDiagramService{
		specService:       specService,
		variantRepository: variantRepository,
		projectFileStore:  projectFileStore,
		secretScanner:     secretScanner,
		logger:            logger,
	}
}

// RenderDiagram is the feature function of `forge diagram`: load the spec, draw it, optionally save it.
func (service *specDiagramService) RenderDiagram(options SpecDiagramOptions) (SpecDiagramResult, error) {
	// 1. Check the flags before anything is read.
	if err := guardDiagramFlags(options); err != nil {
		return SpecDiagramResult{}, err
	}
	// 2. Load the picked spec, or the variant the user named. Load errors come back unchanged.
	specPath := service.specPathFor(options)
	spec, err := service.specService.GetSpec(specPath)
	if err != nil {
		return SpecDiagramResult{}, err
	}
	// 3. Hash the spec so the person can tell which spec was drawn.
	specHash, err := service.specService.SpecHash(spec)
	if err != nil {
		return SpecDiagramResult{}, err
	}
	// 4. Draw it.
	result, err := service.DrawSpec(spec)
	if err != nil {
		return SpecDiagramResult{}, err
	}
	result.SpecPath = specPath
	result.SpecHash = specHash
	// 5. Write the file when --out was given.
	if options.OutputFileGiven {
		if err := service.saveDiagram(&result, options.OutputFile); err != nil {
			return SpecDiagramResult{}, err
		}
	}
	// 6. Log one line and hand back the result.
	service.logger.Info("diagram drawn", "spec_path", result.SpecPath, "spec_hash", result.SpecHash, "variant", options.Variant, "output", result.OutputPath)
	return result, nil
}

// DrawSpec draws a spec that is already loaded. It reads and writes no file and logs nothing.
func (service *specDiagramService) DrawSpec(spec *designmodels.WorkflowSpec) (SpecDiagramResult, error) {
	return drawFlowchart(spec, service.secretScanner)
}

// specPathFor is the spec file to read: the variant's spec, or the picked spec.
func (service *specDiagramService) specPathFor(options SpecDiagramOptions) string {
	if options.VariantGiven {
		return service.variantRepository.VariantSpecPath(options.Variant)
	}
	return designmodels.DefaultSpecPath
}

// saveDiagram writes the source in one atomic write and fills the output paths of the result.
func (service *specDiagramService) saveDiagram(result *SpecDiagramResult, outputFile string) error {
	if err := service.projectFileStore.WriteFile(outputFile, []byte(result.Source)); err != nil {
		service.logger.Error("saving the diagram failed", "path", outputFile, "error", err)
		return designerrors.NewErrSavingDiagram(outputFile, err)
	}
	result.OutputPath = outputFile
	result.DisplayPath = filepath.Join(service.projectFileStore.RootDirectory(), outputFile)
	return nil
}
