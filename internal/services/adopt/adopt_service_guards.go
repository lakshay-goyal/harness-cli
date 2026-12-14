package adopt

import (
	"context"
	"errors"
	"path"
	"regexp"
	"strings"

	"harness_cli/internal/apperrors/adopterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/adoptmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// adoptSpecIDPattern is the shape of a spec id the user may choose with --name.
var adoptSpecIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// adoptScriptExtensions are the file extensions that --kind auto reads as a script.
var adoptScriptExtensions = []string{".ts", ".js", ".mjs", ".cjs", ".py", ".sh"}

// adoptSpecFileName is where the adopted spec is saved in the Forge folder.
const adoptSpecFileName = "spec.yaml"

// adoptIntakeName names a started intake in ErrAdoptWouldOverwrite.
const adoptIntakeName = "intake"

// ValidateAdoptRequest checks the shape of the request (R02).
func ValidateAdoptRequest(request types.AdoptRequest) error {
	if err := validateAdoptPath(request.SourcePath); err != nil {
		return err
	}
	switch request.Kind {
	case "", AdoptKindAuto, AdoptKindN8n, AdoptKindScript:
	default:
		return sharederrors.NewErrInvalidInput("kind", "must be auto, n8n or script")
	}
	if request.Name == "" {
		return nil
	}
	if len(request.Name) > maxAdoptSpecIDLength || !adoptSpecIDPattern.MatchString(request.Name) {
		return sharederrors.NewErrInvalidInput("name", "must be lowercase letters, digits and dashes, at most 60 characters")
	}
	return nil
}

// validateAdoptPath refuses a blank, absolute or NUL path and any ".." element (a backslash counts as a separator).
func validateAdoptPath(sourcePath string) error {
	if strings.TrimSpace(sourcePath) == "" {
		return sharederrors.NewErrInvalidInput("path", "must not be blank")
	}
	if strings.ContainsRune(sourcePath, 0) {
		return sharederrors.NewErrInvalidInput("path", "must not contain a NUL character")
	}
	if strings.HasPrefix(sourcePath, "/") || strings.HasPrefix(sourcePath, `\`) || (len(sourcePath) > 1 && sourcePath[1] == ':') {
		return sharederrors.NewErrInvalidInput("path", "must be relative to the project folder")
	}
	for _, element := range strings.Split(strings.ReplaceAll(sourcePath, `\`, "/"), "/") {
		if element == ".." {
			return sharederrors.NewErrInvalidInput("path", `must not contain ".."`)
		}
	}
	return nil
}

// guardAdoptCanStart checks the project exists, intake has not started, and no intent or spec is saved yet (R03).
func (service *AdoptServiceImpl) guardAdoptCanStart() error {
	state, err := service.phaseService.CurrentState()
	if err != nil {
		return err
	}
	if intakeRecord, hasRecord := state.Phases[sharedmodels.PhaseIntake]; hasRecord && intakeRecord.Status != sharedmodels.PhaseStatusPending {
		return adopterrors.NewErrAdoptWouldOverwrite(adoptIntakeName)
	}
	intentExists, intentError := service.intentRepository.IntentExists()
	if err := refuseWhenAdoptFileExists(intentExists, intentError, adoptIntentPath); err != nil {
		return err
	}
	specExists, specError := service.specRepository.SpecExists(adoptSpecFileName)
	return refuseWhenAdoptFileExists(specExists, specError, adoptSpecFileName)
}

// refuseWhenAdoptFileExists returns ErrAdoptWouldOverwrite when the file exists, or a check error.
func refuseWhenAdoptFileExists(exists bool, err error, fileName string) error {
	if err != nil {
		return adopterrors.NewErrCheckingAdoptTarget(fileName, err)
	}
	if exists {
		return adopterrors.NewErrAdoptWouldOverwrite(fileName)
	}
	return nil
}

// loadAdoptSource works out the kind of the file, then reads it.
func (service *AdoptServiceImpl) loadAdoptSource(request types.AdoptRequest) (string, []byte, error) {
	kind, err := resolveAdoptKind(request)
	if err != nil {
		return "", nil, err
	}
	sourceData, err := service.readAdoptSource(request.SourcePath, kind)
	if err != nil {
		return "", nil, err
	}
	return kind, sourceData, nil
}

// guardAdoptCanWrite checks the run is not cancelled and no prompt file is in the way.
func (service *AdoptServiceImpl) guardAdoptCanWrite(ctx context.Context, prompts []adoptmodels.AdoptPrompt) error {
	if err := guardAdoptNotCancelled(ctx); err != nil {
		return err
	}
	return service.guardAdoptPromptsAreNew(prompts)
}

// resolveAdoptKind turns --kind auto into n8n or script by the file extension (R05).
func resolveAdoptKind(request types.AdoptRequest) (string, error) {
	if request.Kind == AdoptKindN8n || request.Kind == AdoptKindScript {
		return request.Kind, nil
	}
	extension := strings.ToLower(path.Ext(request.SourcePath))
	if extension == ".json" {
		return AdoptKindN8n, nil
	}
	for _, scriptExtension := range adoptScriptExtensions {
		if extension == scriptExtension {
			return AdoptKindScript, nil
		}
	}
	return "", adopterrors.NewErrAdoptUnsupportedSource(request.SourcePath, extension)
}

// readAdoptSource reads the file from the project folder and checks its size against the limit of its kind (R04).
func (service *AdoptServiceImpl) readAdoptSource(sourcePath string, kind string) ([]byte, error) {
	exists, err := service.projectFileStore.FileExists(sourcePath)
	if err != nil {
		return nil, adopterrors.NewErrLoadingAdoptSource(sourcePath, err)
	}
	if !exists {
		return nil, adopterrors.NewErrAdoptSourceNotFound(sourcePath)
	}
	data, err := service.projectFileStore.ReadFile(sourcePath)
	if err != nil {
		return nil, adopterrors.NewErrLoadingAdoptSource(sourcePath, err)
	}
	limit := int64(MaxAdoptN8nBytes)
	if kind == AdoptKindScript {
		limit = int64(MaxAdoptScriptBytes)
	}
	if int64(len(data)) > limit {
		return nil, adopterrors.NewErrAdoptSourceTooLarge(sourcePath, int64(len(data)), limit)
	}
	return data, nil
}

// guardAdoptedSpecIsValid runs the S05 rules on the built spec (R17).
func (service *AdoptServiceImpl) guardAdoptedSpecIsValid(spec *designmodels.WorkflowSpec) error {
	problems := []string{}
	for _, problem := range service.specService.CheckSpec(spec) {
		problems = append(problems, problem.Path+": "+problem.Message)
	}
	if len(problems) == 0 {
		return nil
	}
	return adopterrors.NewErrAdoptedSpecInvalid(cutAdoptProblems(problems))
}

// guardAdoptedIntentIsValid runs the S04 rules on the built intent (R18).
func (service *AdoptServiceImpl) guardAdoptedIntentIsValid(intent *intakemodels.IntentContract) error {
	problems := []string{}
	for _, problem := range service.intentService.CheckIntent(intent) {
		problems = append(problems, problem.Path+": "+problem.Message)
	}
	if len(problems) == 0 {
		return nil
	}
	return adopterrors.NewErrAdoptedIntentInvalid(cutAdoptProblems(problems))
}

// cutAdoptProblems keeps at most 20 problems for an error message.
func cutAdoptProblems(problems []string) []string {
	if len(problems) > MaxAdoptProblemsShown {
		return problems[:MaxAdoptProblemsShown]
	}
	return problems
}

// guardAdoptPromptsAreNew refuses to overwrite a prompt file that already exists (R19).
func (service *AdoptServiceImpl) guardAdoptPromptsAreNew(prompts []adoptmodels.AdoptPrompt) error {
	for _, prompt := range prompts {
		exists, err := service.projectFileStore.FileExists(prompt.Path)
		if err != nil {
			return adopterrors.NewErrCheckingAdoptTarget(prompt.Path, err)
		}
		if exists {
			return adopterrors.NewErrAdoptWouldOverwrite(prompt.Path)
		}
	}
	return nil
}

// guardAdoptNotCancelled turns a cancelled or timed out context into ErrAdoptCancelled (R23).
func guardAdoptNotCancelled(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return adopterrors.NewErrAdoptCancelled(err)
	}
	return nil
}

// isAdoptContextError says whether an error is a cancel or a deadline.
func isAdoptContextError(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// adoptFileLabel is the name of the source file without its folder and extension, used as a spec id source.
func adoptFileLabel(sourcePath string) string {
	base := path.Base(strings.ReplaceAll(sourcePath, `\`, "/"))
	return strings.TrimSuffix(base, path.Ext(base))
}
