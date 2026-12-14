package design

import (
	"log/slog"
	"path/filepath"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

const (
	diagramFileExtension = ".mmd"
	// DiagramHashDisplayLength is how many characters of the spec hash a diagram shows.
	DiagramHashDisplayLength = 12
	triggerConnectionName    = "(trigger)"
)

type specDiagramService struct {
	specService       types.SpecService
	variantRepository types.VariantRepository
	projectFileStore  types.FileStore
	secretScanner     types.SecretScanner
	logger            *slog.Logger
}

// NewSpecDiagramService creates a SpecDiagramService. A nil secretScanner means the built-in scanner.
func NewSpecDiagramService(
	specService types.SpecService,
	variantRepository types.VariantRepository,
	projectFileStore types.FileStore,
	secretScanner types.SecretScanner,
	logger *slog.Logger,
) types.SpecDiagramService {
	return &specDiagramService{
		specService:       specService,
		variantRepository: variantRepository,
		projectFileStore:  projectFileStore,
		secretScanner:     secretScanner,
		logger:            logger,
	}
}

// RenderDiagram is the feature function of `forge diagram`: load the spec, draw it, optionally save it.
func (service *specDiagramService) RenderDiagram(options types.SpecDiagramOptions) (types.SpecDiagramResult, error) {
	// 1. Check the flags before anything is read.
	if err := guardDiagramFlags(options); err != nil {
		return types.SpecDiagramResult{}, err
	}
	// 2. Load the picked spec, or the variant the user named. Load errors come back unchanged.
	specPath := service.specPathFor(options)
	spec, err := service.specService.GetSpec(specPath)
	if err != nil {
		return types.SpecDiagramResult{}, err
	}
	// 3. Hash the spec so the person can tell which spec was drawn.
	specHash, err := service.specService.SpecHash(spec)
	if err != nil {
		return types.SpecDiagramResult{}, err
	}
	// 4. Draw it.
	result, err := service.DrawSpec(spec)
	if err != nil {
		return types.SpecDiagramResult{}, err
	}
	result.SpecPath = specPath
	result.SpecHash = specHash
	// 5. Write the file when --out was given.
	if options.OutputFileGiven {
		if err := service.saveDiagram(&result, options.OutputFile); err != nil {
			return types.SpecDiagramResult{}, err
		}
	}
	// 6. Log one line and hand back the result.
	service.logger.Info("diagram drawn", "spec_path", result.SpecPath, "spec_hash", result.SpecHash, "variant", options.Variant, "output", result.OutputPath)
	return result, nil
}

// DrawSpec draws a spec that is already loaded. It reads and writes no file and logs nothing.
func (service *specDiagramService) DrawSpec(spec *designmodels.WorkflowSpec) (types.SpecDiagramResult, error) {
	return drawFlowchart(spec, service.secretScanner)
}

// specPathFor is the spec file to read: the variant's spec, or the picked spec.
func (service *specDiagramService) specPathFor(options types.SpecDiagramOptions) string {
	if options.VariantGiven {
		return service.variantRepository.VariantSpecPath(options.Variant)
	}
	return designmodels.DefaultSpecPath
}

// saveDiagram writes the source in one atomic write and fills the output paths of the result.
func (service *specDiagramService) saveDiagram(result *types.SpecDiagramResult, outputFile string) error {
	if err := service.projectFileStore.WriteFile(outputFile, []byte(result.Source)); err != nil {
		service.logger.Error("saving the diagram failed", "path", outputFile, "error", err)
		return designerrors.NewErrSavingDiagram(outputFile, err)
	}
	result.OutputPath = outputFile
	result.DisplayPath = filepath.Join(service.projectFileStore.RootDirectory(), outputFile)
	return nil
}
