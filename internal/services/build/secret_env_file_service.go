package build

import (
	"log/slog"
	"sort"
	"strings"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// secretEnvSpecPathForDefault makes GetSpec load the project's spec.yaml.
const secretEnvSpecPathForDefault = ""

// mcpUsesPrefix starts the uses text of a connector node: mcp:<connector>/<operation>.
const mcpUsesPrefix = "mcp:"

type secretEnvFileService struct {
	specService             types.SpecService
	secretEnvFileRepository types.SecretEnvFileRepository
	settings                types.SecretEnvFileSettings
	logger                  *slog.Logger
}

// NewSecretEnvFileService is the factory for SecretEnvFileService.
func NewSecretEnvFileService(specService types.SpecService, secretEnvFileRepository types.SecretEnvFileRepository, settings types.SecretEnvFileSettings, logger *slog.Logger) types.SecretEnvFileService {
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
	result.OpenRouterKey = "Your OpenRouter key is already saved"
	result.Purpose = secretPurposes(spec, secretNames)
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

// SecretEnvironment adds the filled .env values to the shell's environment for the runs that need them. A name that the
// shell sets too keeps the shell's value. SecretValues holds the value each listed name really has in the run.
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
		if shellValue := environmentValue(service.settings.BaseEnvironment, entry.Name); shellValue != "" {
			secretEnvironment.SecretValues = append(secretEnvironment.SecretValues, shellValue)
			continue
		}
		if strings.TrimSpace(entry.Value) == "" {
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
		if !filled[name] && environmentValue(environment, name) == "" {
			missing = append(missing, name)
		}
	}
	return missing
}

// environmentValue returns the non-blank value the environment gives the name, or "".
func environmentValue(environment []string, name string) string {
	for _, variable := range environment {
		variableName, value, hasValue := strings.Cut(variable, "=")
		if hasValue && variableName == name && strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// secretPurposes lists a plain-words purpose for every secret name, from its connector or the step that uses it.
func secretPurposes(spec *designmodels.WorkflowSpec, secretNames []string) map[string]string {
	purposes := map[string]string{}
	if spec == nil {
		return purposes
	}
	for _, name := range secretNames {
		purposes[name] = secretPurposeOf(spec, name)
	}
	return purposes
}

// secretPurposeOf finds the connector that needs a secret, else the step that uses it.
func secretPurposeOf(spec *designmodels.WorkflowSpec, secretName string) string {
	for _, node := range spec.Nodes {
		if !nodeMentionsSecret(node, secretName) {
			continue
		}
		return purposeOfNode(node)
	}
	for _, connector := range connectorsOfSpec(spec) {
		if secretMatchesConnector(secretName, connector) {
			return purposeOfConnector(spec, connector)
		}
	}
	return "used by your workflow"
}

// purposeOfNode names the connector purpose of a node, else the step that names the secret.
func purposeOfNode(node designmodels.SpecNode) string {
	if connector := connectorNameOfNode(node); connector != "" {
		if purpose, known := knownConnectorPurpose(connector); known {
			return purpose
		}
	}
	return "used by step " + node.ID
}

// purposeOfConnector names the connector purpose, else the step or connector that uses it.
func purposeOfConnector(spec *designmodels.WorkflowSpec, connector string) string {
	if purpose, known := knownConnectorPurpose(connector); known {
		return purpose
	}
	if nodeID := nodeIDForConnector(spec, connector); nodeID != "" {
		return "used by step " + nodeID
	}
	return "uses " + connector
}

// nodeIDForConnector returns the first node whose uses names the connector, or "".
func nodeIDForConnector(spec *designmodels.WorkflowSpec, connector string) string {
	for _, node := range spec.Nodes {
		if connectorNameOfNode(node) == connector {
			return node.ID
		}
	}
	return ""
}

// nodeMentionsSecret reports whether the node's text names the secret.
func nodeMentionsSecret(node designmodels.SpecNode, secretName string) bool {
	texts := []string{node.ID, node.Uses, node.Prompt, node.Model}
	texts = append(texts, node.Rules...)
	for _, binding := range node.In {
		texts = append(texts, binding)
	}
	for _, text := range texts {
		if strings.Contains(text, secretName) {
			return true
		}
	}
	return false
}

// connectorsOfSpec lists the connector names of every node that uses one, once each.
func connectorsOfSpec(spec *designmodels.WorkflowSpec) []string {
	connectors := []string{}
	seen := map[string]bool{}
	for _, node := range spec.Nodes {
		connector := connectorNameOfNode(node)
		if connector == "" || seen[connector] {
			continue
		}
		seen[connector] = true
		connectors = append(connectors, connector)
	}
	return connectors
}

// connectorNameOfNode returns the connector of mcp:<connector>/<operation>, or "".
func connectorNameOfNode(node designmodels.SpecNode) string {
	trimmed := strings.TrimSpace(node.Uses)
	if !strings.HasPrefix(trimmed, mcpUsesPrefix) {
		return ""
	}
	connector, _, found := strings.Cut(strings.TrimPrefix(trimmed, mcpUsesPrefix), "/")
	if !found {
		return ""
	}
	return connector
}

// secretMatchesConnector reports whether a secret name names its connector or an alias.
func secretMatchesConnector(secretName string, connector string) bool {
	compactSecret := compactIdentifier(secretName)
	compactConnector := compactIdentifier(connector)
	if compactConnector != "" && strings.Contains(compactSecret, compactConnector) {
		return true
	}
	for _, alias := range connectorAliases(connector) {
		if strings.Contains(compactSecret, compactIdentifier(alias)) {
			return true
		}
	}
	return false
}

// compactIdentifier replaces non-alphanumeric characters so GOOGLE_SHEETS matches google-sheets.
func compactIdentifier(text string) string {
	builder := strings.Builder{}
	for _, character := range strings.ToLower(text) {
		if character >= 'a' && character <= 'z' || character >= '0' && character <= '9' {
			builder.WriteRune(character)
		}
	}
	return builder.String()
}

// connectorAliases lists other words a secret for the connector may use.
func connectorAliases(connector string) []string {
	switch strings.ToLower(connector) {
	case "gmail", formatEmail:
		return []string{"gmail", formatEmail, "smtp"}
	case "google-sheets":
		return []string{"googlesheets", "sheets", "google"}
	case "x", "twitter":
		return []string{"x", "twitter"}
	case "slack":
		return []string{"slack"}
	}
	return nil
}

// knownConnectorPurpose lists the plain-words purpose of the connectors Forge knows.
func knownConnectorPurpose(connector string) (string, bool) {
	purposes := map[string]string{
		"gmail":         "sends your email",
		formatEmail:     "sends your email",
		"smtp":          "sends your email",
		"google-sheets": "reads and writes your Google Sheets",
		"slack":         "sends Slack messages",
		"x":             "posts to X",
		"twitter":       "posts to X",
		"linkedin":      "posts to LinkedIn",
		"stripe":        "creates invoices in Stripe",
		"hubspot":       "updates your CRM",
		"crm":           "updates your CRM",
		"freshdesk":     "replies to support tickets",
		"support":       "replies to support tickets",
		"github":        "uses your GitHub account",
		httpScheme:      "calls an outside service",
		"filesystem":    "reads local files",
	}
	purpose, known := purposes[strings.ToLower(connector)]
	return purpose, known
}
