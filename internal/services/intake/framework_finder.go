package intake

import (
	"errors"
	"strings"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// frameworkFinder is the one place that answers "which framework, and where does it come from" (D75).
type frameworkFinder struct {
	config                types.ProjectConfigService
	intentService         types.IntentService
	credentialsRepository types.CredentialsRepository // nil: there is no credentials.json copy to read
}

// NewFrameworkFinder builds the finder. Login and the status line use it with the credentials repository; the
// framework check passes nil, because it only asks when a signed contract exists, and then no old copy is ever read.
func NewFrameworkFinder(config types.ProjectConfigService, intentService types.IntentService,
	credentialsRepository types.CredentialsRepository) types.FrameworkFinder {
	return &frameworkFinder{config: config, intentService: intentService, credentialsRepository: credentialsRepository}
}

// FindFramework applies the rule: config.json, then the signed contract when its signature fits, then an old copy
// only when no contract exists. It never writes a file.
func (finder *frameworkFinder) FindFramework() (types.FrameworkFinding, error) {
	config, err := finder.config.LoadConfig()
	if err != nil {
		return types.FrameworkFinding{}, err
	}
	finding := types.FrameworkFinding{Config: config.Framework}
	finder.readContract(&finding)
	finder.chooseFramework(&finding, config)
	return finding, nil
}

// chooseFramework applies the order of the rule to a finding that has its parts filled in.
func (finder *frameworkFinder) chooseFramework(finding *types.FrameworkFinding, config *sharedmodels.ProjectConfig) {
	switch {
	case finding.Config != "":
		finding.Framework, finding.Source = finding.Config, types.FrameworkSourceConfig
	case finding.ContractError != nil:
		// A contract that cannot be read hides the framework: an old copy must not take its place.
	case finding.SignatureFits:
		finding.Framework, finding.Source = finding.Signed, types.FrameworkSourceContract
	case !finding.ContractExists:
		finding.Framework = finder.findOldCopy(config)
		if finding.Framework != "" {
			finding.Source = types.FrameworkSourceOldCopy
		}
	}
}

// readContract fills the contract part of the finding from intent.yaml.
func (finder *frameworkFinder) readContract(finding *types.FrameworkFinding) {
	intent, err := finder.intentService.GetIntent()
	var notFoundError *intakeerrors.ErrIntentNotFound
	if errors.As(err, &notFoundError) {
		return
	}
	finding.ContractExists = true
	if err != nil {
		finding.ContractError = err
		return
	}
	if intent.Signature == nil {
		return
	}
	finding.Signed = strings.ToLower(strings.TrimSpace(rawFrameworkOf(intent)))
	finding.SignatureFits, _ = contractSignatureFits(finder.intentService, intent) // a hash error means: does not fit
}

// findOldCopy returns the first old copy: preferences, answers, then credentials.json.
func (finder *frameworkFinder) findOldCopy(config *sharedmodels.ProjectConfig) string {
	if copied := shared.FindFrameworkCopy(config); copied != "" {
		return copied
	}
	if finder.credentialsRepository == nil {
		return ""
	}
	credentials, err := finder.credentialsRepository.FindCredentials()
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(credentials.Framework))
}

// contractSignatureFits reports whether the contract is signed and its content is still what was signed. A contract
// from before the target existed has the same hash as on the day it was signed. The one function that says it.
func contractSignatureFits(intentService types.IntentService, intent *intakemodels.IntentContract) (bool, error) {
	if intent.Signature == nil {
		return false, nil
	}
	contentHash, err := intentService.IntentHash(intentWithoutSignature(intent))
	return err == nil && contentHash == intent.Signature.ContentHash, err
}
