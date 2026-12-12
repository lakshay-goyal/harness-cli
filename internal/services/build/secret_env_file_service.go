package build

import (
	"log/slog"
	"sort"
	"strings"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/buildrepositories"
	"harness_cli/internal/services/design"
)

// secretEnvSpecPathForDefault makes GetSpec load the project's spec.yaml.
const secretEnvSpecPathForDefault = ""

// SecretEnvFileService handles the secrets a workflow needs without ever asking for them during the build
// (feature 006). The build writes .env.example and an .env with empty values; the user fills in .env; the pipeline
// waits until every value is there; verify and simulate then run with those values.
type SecretEnvFileService interface {
	// WriteSecretEnvFiles writes .env.example, adds every missing name to .env and keeps .env out of git. A spec
	// without secrets writes nothing. A secrets entry that is not an environment name is refused.
	WriteSecretEnvFiles(spec *designmodels.WorkflowSpec) (buildmodels.SecretEnvFiles, error)
	// PrepareSecretEnvFiles loads the project's spec and writes its secret files like WriteSecretEnvFiles, so a
	// project built before .env existed, or whose spec gained a secret, still gets the names to fill in. Its
	// MissingNames are the secrets that have no value in .env or the shell.
	PrepareSecretEnvFiles() (buildmodels.SecretEnvFiles, error)
	// SecretEnvironment is the shell's environment plus every filled .env value whose name the shell does not set,
	// with the added values listed so output can be redacted. A value set in the shell wins over .env.
	SecretEnvironment() (buildmodels.SecretEnvironment, error)
}

// SecretEnvFileSettings are fixed for the process.
type SecretEnvFileSettings struct {
	BaseEnvironment []string // os.Environ() in wiring: a name set here counts as filled in
}

type secretEnvFileService struct {
	specService             design.SpecService
	secretEnvFileRepository buildrepositories.SecretEnvFileRepository
	settings                SecretEnvFileSettings
	logger                  *slog.Logger
}

// NewSecretEnvFileService is the factory for SecretEnvFileService.
func NewSecretEnvFileService(specService design.SpecService, secretEnvFileRepository buildrepositories.SecretEnvFileRepository, settings SecretEnvFileSettings, logger *slog.Logger) SecretEnvFileService {
	return &secretEnvFileService{specService: specService, secretEnvFileRepository: secretEnvFileRepository, settings: settings, logger: logger}
}

// WriteSecretEnvFiles lists the spec's secrets in .env.example and .env, so the user fills them in after the build.
func (service *secretEnvFileService) WriteSecretEnvFiles(spec *designmodels.WorkflowSpec) (buildmodels.SecretEnvFiles, error) {
	// 1. Take every secret name the spec needs, once each and sorted, and refuse anything that is not a name.
	//    No secret: nothing to write.
	result := buildmodels.SecretEnvFiles{SecretNames: []string{}, AddedNames: []string{}, MissingNames: []string{}}
	if spec != nil {
		if err := guardSecretNames(spec.Secrets); err != nil {
			service.logger.Error("the spec lists a secret that is not an environment name", "error", err)
			return result, err
		}
	}
	secretNames := uniqueSortedSecretNames(spec)
	result.SecretNames = secretNames
	if len(secretNames) == 0 {
		return result, nil
	}
	// 2. Keep .env out of git before any value can be written into it.
	if err := service.secretEnvFileRepository.IgnoreEnvFileInGit(); err != nil {
		return result, service.logAndWrapWriteError(err)
	}
	// 3. Write the example file: names only, safe to commit.
	if err := service.secretEnvFileRepository.SaveEnvExample(secretNames); err != nil {
		return result, service.logAndWrapWriteError(err)
	}
	// 4. Add the names .env does not list yet; values the user already filled in are never touched.
	entries, err := service.secretEnvFileRepository.FindEnvEntries()
	if err != nil {
		return result, service.logAndWrapReadError(err)
	}
	result.AddedNames = namesNotInEnvFile(secretNames, entries)
	if err := service.appendNamesWhenAny(result.AddedNames); err != nil {
		return result, err
	}
	// 5. Report which names still need a value, and where the files are.
	result.MissingNames = missingSecretNames(secretNames, entries, service.settings.BaseEnvironment)
	result.EnvFile = service.secretEnvFileRepository.EnvFilePath()
	result.ExampleFile = service.secretEnvFileRepository.EnvExamplePath()
	return result, nil
}

// PrepareSecretEnvFiles loads the project's spec and makes sure its secret files list every name.
func (service *secretEnvFileService) PrepareSecretEnvFiles() (buildmodels.SecretEnvFiles, error) {
	spec, err := service.specService.GetSpec(secretEnvSpecPathForDefault)
	if err != nil {
		return buildmodels.SecretEnvFiles{}, err
	}
	return service.WriteSecretEnvFiles(spec)
}

// SecretEnvironment adds the filled .env values to the shell's environment for the runs that need them.
func (service *secretEnvFileService) SecretEnvironment() (buildmodels.SecretEnvironment, error) {
	entries, err := service.secretEnvFileRepository.FindEnvEntries()
	if err != nil {
		return buildmodels.SecretEnvironment{}, service.logAndWrapReadError(err)
	}
	secretEnvironment := buildmodels.SecretEnvironment{
		Variables:    append([]string{}, service.settings.BaseEnvironment...),
		SecretValues: []string{},
	}
	for _, entry := range entries {
		if strings.TrimSpace(entry.Value) == "" || environmentHasValue(service.settings.BaseEnvironment, entry.Name) {
			continue
		}
		secretEnvironment.Variables = append(secretEnvironment.Variables, entry.Name+"="+entry.Value)
		secretEnvironment.SecretValues = append(secretEnvironment.SecretValues, entry.Value)
	}
	return secretEnvironment, nil
}

// appendNamesWhenAny adds the names to .env, and does not touch the file when there is none to add.
func (service *secretEnvFileService) appendNamesWhenAny(names []string) error {
	if len(names) == 0 {
		return nil
	}
	if err := service.secretEnvFileRepository.AppendEnvNames(names); err != nil {
		return service.logAndWrapWriteError(err)
	}
	return nil
}

// logAndWrapWriteError logs a failed write and returns it as a typed error.
func (service *secretEnvFileService) logAndWrapWriteError(err error) error {
	service.logger.Error("could not write the secret files", "error", err)
	return builderrors.NewErrWritingSecretEnvFiles(err)
}

// logAndWrapReadError logs a failed read of .env and returns it as a typed error.
func (service *secretEnvFileService) logAndWrapReadError(err error) error {
	service.logger.Error("could not read the secret file", "error", err)
	return builderrors.NewErrReadingSecretEnvFile(err)
}

// uniqueSortedSecretNames returns the spec's secret names, trimmed, without blanks or repeats, sorted.
func uniqueSortedSecretNames(spec *designmodels.WorkflowSpec) []string {
	names := []string{}
	if spec == nil {
		return names
	}
	seen := map[string]bool{}
	for _, rawName := range spec.Secrets {
		name := strings.TrimSpace(rawName)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// namesNotInEnvFile returns the names that have no line in .env yet, blank or not.
func namesNotInEnvFile(names []string, entries []buildmodels.SecretEnvEntry) []string {
	listed := map[string]bool{}
	for _, entry := range entries {
		listed[entry.Name] = true
	}
	notListed := []string{}
	for _, name := range names {
		if !listed[name] {
			notListed = append(notListed, name)
		}
	}
	return notListed
}

// missingSecretNames returns the names with neither a non-blank .env value nor a non-blank shell value.
func missingSecretNames(names []string, entries []buildmodels.SecretEnvEntry, environment []string) []string {
	filled := map[string]bool{}
	for _, entry := range entries {
		if strings.TrimSpace(entry.Value) != "" {
			filled[entry.Name] = true
		}
	}
	missing := []string{}
	for _, name := range names {
		if !filled[name] && !environmentHasValue(environment, name) {
			missing = append(missing, name)
		}
	}
	return missing
}

// environmentHasValue reports whether the environment sets the name to a non-blank value.
func environmentHasValue(environment []string, name string) bool {
	for _, variable := range environment {
		variableName, value, hasValue := strings.Cut(variable, "=")
		if hasValue && variableName == name && strings.TrimSpace(value) != "" {
			return true
		}
	}
	return false
}
