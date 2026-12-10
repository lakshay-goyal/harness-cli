package design

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
)

// errNoSpecToHash is the cause of ErrSpecUnhashable when SpecHash is given a nil spec.
var errNoSpecToHash = errors.New("there is no workflow spec to hash")

// SpecService reads, checks and hashes the workflow spec (spec.yaml).
// For GetSpec, DescribeSpec, ValidateSpec and ValidateSpecFile an empty path means models.DefaultSpecPath.
type SpecService interface {
	// GetSpec loads the spec at path without validating it.
	GetSpec(path string) (*designmodels.WorkflowSpec, error)
	// DescribeSpec loads the spec at path and adds its location and content hash.
	DescribeSpec(path string) (designmodels.SpecDescription, error)
	// ValidateSpec loads the spec at path and checks every rule. Problems come with ErrSpecInvalid.
	ValidateSpec(path string) ([]designmodels.SpecValidationProblem, error)
	// ValidateSpecFile reads the spec at path once, checks every rule and hashes that same spec.
	// Problems come with ErrSpecInvalid. It is the `forge spec validate` feature.
	ValidateSpecFile(path string) (designmodels.SpecCheck, error)
	// CheckSpec runs every rule on a spec that is already in memory.
	CheckSpec(spec *designmodels.WorkflowSpec) []designmodels.SpecValidationProblem
	// SpecHash returns the SHA-256 of the spec's canonical JSON as 64 lowercase hex characters.
	SpecHash(spec *designmodels.WorkflowSpec) (string, error)
	// SchemaJSON returns the published JSON Schema of spec.yaml.
	SchemaJSON() []byte
}

type specService struct {
	specRepository designrepositories.SpecRepository
	logger         *slog.Logger
}

// NewSpecService is the factory for SpecService. Every dependency is passed in, so tests can
// give it an in-memory repository.
func NewSpecService(specRepository designrepositories.SpecRepository, logger *slog.Logger) SpecService {
	return &specService{
		specRepository: specRepository,
		logger:         logger,
	}
}

// GetSpec loads the spec at path (`forge spec show` and later phases read it through here).
func (service *specService) GetSpec(path string) (*designmodels.WorkflowSpec, error) {
	// 1. Check that the path is a safe .yaml path inside the forge folder.
	specPath, err := service.guardSpecPath(path)
	if err != nil {
		return nil, err
	}
	// 2. Make sure there is a spec file, then read and decode it.
	return service.loadExistingSpec(specPath)
}

// DescribeSpec loads the spec and adds where it lives and its content hash, for `forge spec show`.
func (service *specService) DescribeSpec(path string) (designmodels.SpecDescription, error) {
	// 1. Check that the path is a safe .yaml path inside the forge folder.
	specPath, err := service.guardSpecPath(path)
	if err != nil {
		return designmodels.SpecDescription{}, err
	}
	// 2. Make sure there is a spec file, then read and decode it.
	spec, err := service.loadExistingSpec(specPath)
	if err != nil {
		return designmodels.SpecDescription{}, err
	}
	// 3. Compute the content hash.
	contentHash, err := service.SpecHash(spec)
	if err != nil {
		return designmodels.SpecDescription{}, err
	}
	// 4. Put it all together.
	description := designmodels.SpecDescription{
		Spec:        spec,
		Path:        specPath,
		Location:    service.specRepository.StorageLocation(specPath),
		ContentHash: contentHash,
	}
	return description, nil
}

// ValidateSpec loads the spec and checks every rule, for `forge spec validate`. It never writes.
func (service *specService) ValidateSpec(path string) ([]designmodels.SpecValidationProblem, error) {
	// 1. Check that the path is a safe .yaml path inside the forge folder.
	specPath, err := service.guardSpecPath(path)
	if err != nil {
		return nil, err
	}
	// 2. Make sure there is a spec file, then read and decode it.
	spec, err := service.loadExistingSpec(specPath)
	if err != nil {
		return nil, err
	}
	// 3. Run every rule; any problem makes the spec invalid.
	return service.checkLoadedSpec(specPath, spec)
}

// ValidateSpecFile is the `forge spec validate` feature. It reads the spec once, so the content hash
// it returns is always the hash of the content it checked. It never writes.
func (service *specService) ValidateSpecFile(path string) (designmodels.SpecCheck, error) {
	// 1. Check that the path is a safe .yaml path inside the forge folder ("" means spec.yaml).
	specPath, err := service.guardSpecPath(path)
	if err != nil {
		return designmodels.SpecCheck{}, err
	}
	// 2. Make sure there is a spec file, then read and decode it. This is the only read.
	spec, err := service.loadExistingSpec(specPath)
	if err != nil {
		return designmodels.SpecCheck{}, err
	}
	// 3. Run every rule on the loaded spec; any problem makes the spec invalid.
	problems, err := service.checkLoadedSpec(specPath, spec)
	if err != nil {
		return designmodels.SpecCheck{Path: specPath, Problems: problems}, err
	}
	// 4. Hash the same spec that was just checked.
	contentHash, err := service.SpecHash(spec)
	if err != nil {
		return designmodels.SpecCheck{}, err
	}
	return designmodels.SpecCheck{Path: specPath, ContentHash: contentHash}, nil
}

// loadExistingSpec loads the spec at a path that guardSpecPath has already checked.
// GetSpec, DescribeSpec, ValidateSpec and ValidateSpecFile share it, so each checks the path only once.
func (service *specService) loadExistingSpec(specPath string) (*designmodels.WorkflowSpec, error) {
	if err := service.guardSpecExists(specPath); err != nil {
		return nil, err
	}
	return service.loadSpec(specPath)
}

// checkLoadedSpec runs every rule, in the order of spec §4.4, on a spec that is already loaded and
// logs the path and the problem count (never spec content). Any problem gives ErrSpecInvalid.
// ValidateSpec and ValidateSpecFile share it.
func (service *specService) checkLoadedSpec(specPath string, spec *designmodels.WorkflowSpec) ([]designmodels.SpecValidationProblem, error) {
	problems := service.CheckSpec(spec)
	service.logger.Info("spec validated", "path", specPath, "problems", len(problems))
	if len(problems) > 0 {
		return problems, designerrors.NewErrSpecInvalid(specPath, len(problems))
	}
	return nil, nil
}

// CheckSpec runs every validation rule on the spec and returns the problems in rule order.
// A nil spec is checked as an empty one.
func (service *specService) CheckSpec(spec *designmodels.WorkflowSpec) []designmodels.SpecValidationProblem {
	if spec == nil {
		spec = &designmodels.WorkflowSpec{}
	}
	problems := []designmodels.SpecValidationProblem{}
	// 1. The header: version, id and intent.
	problems = append(problems, checkSpecHeader(spec)...)
	// 2. The trigger.
	problems = append(problems, checkSpecTrigger(spec.Trigger)...)
	// 3. The schemas, by sorted name.
	problems = append(problems, checkSpecSchemas(spec.Schemas)...)
	// 4. The secret names.
	problems = append(problems, checkSpecSecrets(spec.Secrets)...)
	// 5. Every node, in file order.
	problems = append(problems, checkSpecNodes(spec)...)
	// 6. The edges.
	problems = append(problems, checkSpecEdges(spec)...)
	return problems
}

// SpecHash returns the SHA-256 of the spec's Forge canonical JSON as 64 lowercase hex characters.
func (service *specService) SpecHash(spec *designmodels.WorkflowSpec) (string, error) {
	if spec == nil {
		return "", designerrors.NewErrSpecUnhashable(errNoSpecToHash)
	}
	canonicalJSON, err := canonicalSpecJSON(spec)
	if err != nil {
		return "", designerrors.NewErrSpecUnhashable(err)
	}
	digest := sha256.Sum256(canonicalJSON)
	return hex.EncodeToString(digest[:]), nil
}

// SchemaJSON returns the embedded JSON Schema of spec.yaml, unchanged.
func (service *specService) SchemaJSON() []byte {
	return assets.WorkflowSpecSchemaJSON
}

// canonicalSpecJSON encodes the spec as Forge canonical JSON: map keys sorted, numbers in their
// shortest form, no HTML escaping, and no final newline. Struct field order does not matter,
// because the second pass turns every object into a map.
func canonicalSpecJSON(spec *designmodels.WorkflowSpec) ([]byte, error) {
	firstPass, err := json.Marshal(spec)
	if err != nil {
		return nil, err
	}

	decoder := json.NewDecoder(bytes.NewReader(firstPass))
	decoder.UseNumber()
	var genericValue any
	if err := decoder.Decode(&genericValue); err != nil {
		return nil, err
	}

	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(genericValue); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}
