package shared

import (
	"errors"
	"io/fs"
	"log/slog"
	"path"
	"path/filepath"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
)

// The log messages of this service.
const (
	logCheckingForgeIndexFailed = "checking whether FORGE.md exists failed"
	logSavingForgeIndexFailed   = "saving FORGE.md failed"
	logForgeIndexKept           = "FORGE.md already exists, kept as it is"
	logForgeIndexWritten        = "FORGE.md written"
	logForgeIndexGrown          = "FORGE.md index points added"
)

const (
	// defaultForgeFolderPath is the forge folder seen from the project root when none is given.
	defaultForgeFolderPath = ".forge"
	// markerAndHeadingLineCount is the start marker, the heading and the end marker of the Forge block.
	markerAndHeadingLineCount = 3
	// parentFolderPrefix starts every path that leaves the project root.
	parentFolderPrefix = "../"
)

// ForgeIndexService writes, grows and reads the project's FORGE.md.
type ForgeIndexService interface {
	// CreateForgeIndex writes the 15-line FORGE.md of a new project; an existing file is kept untouched (D03).
	CreateForgeIndex(projectName string, goal string) (sharedmodels.ForgeIndexWriteResult, error)
	// AddIndexPointsForPhase adds the phase's index points to the Forge block (R12).
	// No FORGE.md → nothing written (D19); no block → one is appended at the end of the file.
	AddIndexPointsForPhase(phase sharedmodels.ProjectPhase) error
	// ReadForgeIndexText returns FORGE.md's text, or "" when there is no FORGE.md (R09).
	ReadForgeIndexText() (string, error)
}

// ForgeIndexSettings holds what the service cannot find out itself.
type ForgeIndexSettings struct {
	ForgeFolderPath string // the forge folder as seen from the project root; ".forge" when blank (D20)
}

type forgeIndexService struct {
	forgeIndexRepository sharedrepositories.ForgeIndexRepository
	forgeFolderPath      string
	logger               *slog.Logger
}

// NewForgeIndexService is the factory. The constructor does no I/O.
func NewForgeIndexService(forgeIndexRepository sharedrepositories.ForgeIndexRepository,
	settings ForgeIndexSettings, logger *slog.Logger) ForgeIndexService {
	return &forgeIndexService{
		forgeIndexRepository: forgeIndexRepository,
		forgeFolderPath:      cleanForgeFolderPath(settings.ForgeFolderPath),
		logger:               logger,
	}
}

// CreateForgeIndex writes the init FORGE.md, unless the user already has one.
func (service *forgeIndexService) CreateForgeIndex(projectName string, goal string) (sharedmodels.ForgeIndexWriteResult, error) {
	filePath := service.forgeIndexRepository.StorageLocation()

	// 1. Keep an existing file untouched (D03).
	exists, err := service.forgeIndexRepository.ForgeIndexExists()
	if err != nil {
		service.logger.Error(logCheckingForgeIndexFailed, "path", filePath, "error", err)
		return sharedmodels.ForgeIndexWriteResult{}, sharederrors.NewErrWritingForgeIndex(filePath, err)
	}
	if exists {
		service.logger.Info(logForgeIndexKept, "path", filePath)
		return sharedmodels.ForgeIndexWriteResult{Status: sharedmodels.ForgeIndexKept, Path: filePath}, nil
	}

	// 2. Build the 15-line index.
	newIndex := sharedmappers.ToNewForgeIndex(projectName, goal, service.forgeFolderPath)

	// 3. Save it.
	if err := service.forgeIndexRepository.SaveForgeIndex(newIndex); err != nil {
		service.logger.Error(logSavingForgeIndexFailed, "path", filePath, "error", err)
		return sharedmodels.ForgeIndexWriteResult{}, sharederrors.NewErrWritingForgeIndex(filePath, err)
	}

	// 4. Log and report what was written.
	lineCount := countIndexLines(newIndex)
	service.logger.Info(logForgeIndexWritten, "path", filePath, "lines", lineCount)
	return sharedmodels.ForgeIndexWriteResult{Status: sharedmodels.ForgeIndexWritten, Path: filePath, LineCount: lineCount}, nil
}

// AddIndexPointsForPhase adds the points of a finished phase to the Forge block. The phase decorator logs
// the errors, so this method returns them without logging (D18).
func (service *forgeIndexService) AddIndexPointsForPhase(phase sharedmodels.ProjectPhase) error {
	filePath := service.forgeIndexRepository.StorageLocation()

	// 1. Find this phase's points; a phase without points does nothing.
	phasePoints := IndexPointsForPhase(phase, service.forgeFolderPath)
	if len(phasePoints) == 0 {
		return nil
	}

	// 2. Load the index; no FORGE.md means nothing to grow (D19).
	index, err := service.forgeIndexRepository.FindForgeIndex()
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return sharederrors.NewErrReadingForgeIndex(filePath, err)
	}

	// 3. Merge the points; nothing changed means nothing to write (R12.2).
	mergedPoints, changed := mergeIndexPoints(index.Points, phasePoints)
	if !changed {
		return nil
	}

	// 4. Save the index with the new points; the user's text stays as loaded.
	index.Points = mergedPoints
	if err := service.forgeIndexRepository.SaveForgeIndex(*index); err != nil {
		return sharederrors.NewErrWritingForgeIndex(filePath, err)
	}

	// 5. Log at info.
	service.logger.Info(logForgeIndexGrown, "phase", string(phase), "path", filePath)
	return nil
}

// ReadForgeIndexText returns FORGE.md's text, or "" for a project without one.
func (service *forgeIndexService) ReadForgeIndexText() (string, error) {
	// 1. Read the text.
	text, err := service.forgeIndexRepository.FindForgeIndexText()

	// 2. A missing file is not a problem: the project runs as before.
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}

	// 3. Any other failure is typed; the decorator logs it (D18).
	if err != nil {
		return "", sharederrors.NewErrReadingForgeIndex(service.forgeIndexRepository.StorageLocation(), err)
	}
	return text, nil
}

// ForgeFolderPathFromProjectRoot gives the forge folder as seen from the project root, with "/" separators.
// A folder outside the project root, or one that cannot be compared with it, is returned as an absolute path
// with "/" separators (D20).
func ForgeFolderPathFromProjectRoot(absoluteProjectDirectory string, absoluteForgeDirectory string) string {
	if strings.TrimSpace(absoluteForgeDirectory) == "" {
		return defaultForgeFolderPath
	}

	relativePath, err := filepath.Rel(absoluteProjectDirectory, absoluteForgeDirectory)
	if err != nil {
		return filepath.ToSlash(absoluteForgeDirectory)
	}

	relativeSlashPath := filepath.ToSlash(relativePath)
	if relativeSlashPath == ".." || strings.HasPrefix(relativeSlashPath, parentFolderPrefix) {
		return filepath.ToSlash(absoluteForgeDirectory)
	}
	return relativeSlashPath
}

// IndexPointsForPhase returns the fixed index points of a phase, in table order. A phase without a row gives
// an empty, non-nil slice. The folder path is cleaned first, so a blank value or a trailing slash is safe.
func IndexPointsForPhase(phase sharedmodels.ProjectPhase, forgeFolderPath string) []sharedmodels.ForgeIndexPoint {
	forgeFolder := cleanForgeFolderPath(forgeFolderPath)

	switch phase {
	case sharedmodels.PhaseIntake:
		return intakeIndexPoints(forgeFolder)
	case sharedmodels.PhaseResearch:
		return researchIndexPoints(forgeFolder)
	case sharedmodels.PhaseDesign:
		return designIndexPoints(forgeFolder)
	case sharedmodels.PhaseBuild:
		return buildIndexPoints()
	case sharedmodels.PhaseVerify:
		return verifyIndexPoints(forgeFolder)
	case sharedmodels.PhaseSimulate:
		return simulateIndexPoints(forgeFolder)
	case sharedmodels.PhaseDeploy:
		return deployIndexPoints(forgeFolder)
	default:
		// monitor and unknown phases have no points
		return []sharedmodels.ForgeIndexPoint{}
	}
}

// cleanForgeFolderPath turns a blank path into ".forge" and removes a trailing slash.
func cleanForgeFolderPath(forgeFolderPath string) string {
	trimmedPath := strings.TrimSpace(forgeFolderPath)
	if trimmedPath == "" {
		trimmedPath = defaultForgeFolderPath
	}
	return path.Clean(trimmedPath)
}

func intakeIndexPoints(forgeFolder string) []sharedmodels.ForgeIndexPoint {
	return []sharedmodels.ForgeIndexPoint{
		{Path: path.Join(forgeFolder, "intent.yaml"), Description: "the signed Intent Contract: goal, limits, success criteria."},
	}
}

func researchIndexPoints(forgeFolder string) []sharedmodels.ForgeIndexPoint {
	return []sharedmodels.ForgeIndexPoint{
		{Path: path.Join(forgeFolder, "research/brief.md"), Description: "research summary."},
		{Path: path.Join(forgeFolder, "research/claims.jsonl"), Description: "cited facts."},
		{Path: path.Join(forgeFolder, "research/gaps.json"), Description: "gaps between good practice and the request, with decisions."},
	}
}

func designIndexPoints(forgeFolder string) []sharedmodels.ForgeIndexPoint {
	return []sharedmodels.ForgeIndexPoint{
		{Path: path.Join(forgeFolder, "spec.yaml"), Description: "the Workflow Spec, source of truth for the build."},
		{Path: path.Join(forgeFolder, "traceability.json"), Description: "success criteria → nodes and tests."},
		{Path: path.Join(forgeFolder, "data_handling.json"), Description: "where the workflow sends data."},
	}
}

// buildIndexPoints names files of the project store, not of the forge folder.
func buildIndexPoints() []sharedmodels.ForgeIndexPoint {
	return []sharedmodels.ForgeIndexPoint{
		{Path: "src/nodes/<id>/body.ts", Description: "node code; node changes go here."},
		{Path: "prompts/", Description: "prompts of the LLM nodes."},
		{Path: "src/", Description: "the compiled workflow."},
	}
}

func verifyIndexPoints(forgeFolder string) []sharedmodels.ForgeIndexPoint {
	return []sharedmodels.ForgeIndexPoint{
		{Path: path.Join(forgeFolder, "reports") + "/", Description: "verify reports, one per run."},
	}
}

func simulateIndexPoints(forgeFolder string) []sharedmodels.ForgeIndexPoint {
	return []sharedmodels.ForgeIndexPoint{
		{Path: path.Join(forgeFolder, "sim") + "/", Description: "simulated runs and their ledgers."},
	}
}

func deployIndexPoints(forgeFolder string) []sharedmodels.ForgeIndexPoint {
	return []sharedmodels.ForgeIndexPoint{
		{Path: path.Join(forgeFolder, "deploy/deployment.json"), Description: "where and how the workflow runs."},
		{Path: path.Join(forgeFolder, "versions/live.json"), Description: "the live version."},
	}
}

// mergeIndexPoints adds each new point at the end, or replaces the line of a path already listed, in place.
// It reports whether anything changed.
func mergeIndexPoints(existingPoints []sharedmodels.ForgeIndexPoint, addedPoints []sharedmodels.ForgeIndexPoint) ([]sharedmodels.ForgeIndexPoint, bool) {
	mergedPoints := append([]sharedmodels.ForgeIndexPoint{}, existingPoints...)
	changed := false

	for _, addedPoint := range addedPoints {
		position := findPointPosition(mergedPoints, addedPoint.Path)
		if position < 0 {
			mergedPoints = append(mergedPoints, addedPoint)
			changed = true
			continue
		}
		if mergedPoints[position].Description != addedPoint.Description {
			mergedPoints[position] = addedPoint
			changed = true
		}
	}
	return mergedPoints, changed
}

// findPointPosition returns where a path is listed, or -1.
func findPointPosition(points []sharedmodels.ForgeIndexPoint, pointPath string) int {
	for position, point := range points {
		if point.Path == pointPath {
			return position
		}
	}
	return -1
}

// countIndexLines counts the lines of the written file: the text above the block, the markers and heading,
// one line per point, and the text below. Valid because every part ends in a line break.
func countIndexLines(index sharedmodels.ForgeIndex) int {
	return strings.Count(index.TextBeforeBlock, "\n") + markerAndHeadingLineCount + len(index.Points) + strings.Count(index.TextAfterBlock, "\n")
}
