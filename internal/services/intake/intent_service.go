package intake

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/intakerepositories"
)

// IntentService reads, describes, checks and hashes the Intent Contract in .forge/intent.yaml.
type IntentService interface {
	// GetIntent loads the saved contract.
	GetIntent() (*intakemodels.IntentContract, error)
	// DescribeIntent loads the contract and adds its location, content hash and whether a signature still matches.
	DescribeIntent() (intakemodels.IntentDescription, error)
	// ValidateIntent loads the contract and checks every rule; with problems the error is ErrIntentInvalid.
	ValidateIntent() ([]sharedmodels.ValidationProblem, error)
	// CheckIntentFile loads the contract once, checks every rule and hashes that same contract (`forge intent validate`).
	CheckIntentFile() (intakemodels.IntentCheck, error)
	// CheckIntent runs every rule on a contract in memory (intake calls it before saving).
	CheckIntent(intent *intakemodels.IntentContract) []sharedmodels.ValidationProblem
	// IntentHash returns the SHA-256 content hash of the contract without its signature.
	IntentHash(intent *intakemodels.IntentContract) (string, error)
}

type intentService struct {
	intentRepository intakerepositories.IntentRepository
	logger           *slog.Logger
}

// NewIntentService is the factory for IntentService. Every dependency is passed in, so tests can use memory storage.
func NewIntentService(intentRepository intakerepositories.IntentRepository, logger *slog.Logger) IntentService {
	return &intentService{
		intentRepository: intentRepository,
		logger:           logger,
	}
}

// GetIntent loads the contract saved in intent.yaml.
func (service *intentService) GetIntent() (*intakemodels.IntentContract, error) {
	// 1. Make sure there is a contract to read.
	if err := service.guardIntentExists(); err != nil {
		return nil, err
	}

	// 2. Load it; storage and decode failures become typed errors.
	return service.loadIntent()
}

// DescribeIntent loads the contract and adds what `forge intent show` prints next to it.
func (service *intentService) DescribeIntent() (intakemodels.IntentDescription, error) {
	// 1. Make sure there is a contract, then load it.
	if err := service.guardIntentExists(); err != nil {
		return intakemodels.IntentDescription{}, err
	}
	intent, err := service.loadIntent()
	if err != nil {
		return intakemodels.IntentDescription{}, err
	}

	// 2. Compute the content hash a signature must carry.
	contentHash, err := service.IntentHash(intent)
	if err != nil {
		service.logger.Warn("hashing the intent contract failed", "error", err)
		return intakemodels.IntentDescription{}, err
	}

	// 3. Describe it, saying whether an existing signature still matches the content.
	description := intakemodels.IntentDescription{
		Intent:           intent,
		Location:         service.intentRepository.StorageLocation(),
		ContentHash:      contentHash,
		SignatureMatches: signatureMatchesContentHash(intent.Signature, contentHash),
	}
	return description, nil
}

// ValidateIntent loads the contract and returns every rule it breaks, in rule order.
func (service *intentService) ValidateIntent() ([]sharedmodels.ValidationProblem, error) {
	intentCheck, err := service.CheckIntentFile()
	return intentCheck.Problems, err
}

// CheckIntentFile is `forge intent validate`: it reads intent.yaml once, checks every rule and returns
// the content hash of exactly the contract it checked.
func (service *intentService) CheckIntentFile() (intakemodels.IntentCheck, error) {
	// 1. Make sure there is a contract, then load it once.
	if err := service.guardIntentExists(); err != nil {
		return intakemodels.IntentCheck{}, err
	}
	intent, err := service.loadIntent()
	if err != nil {
		return intakemodels.IntentCheck{}, err
	}

	// 2. Hash the loaded contract. The signature rules need the hash, and a contract that
	// cannot be hashed is reported by the rules as the problem at "(intent)".
	contentHash, hashError := computeIntentContentHash(intent)

	// 3. Check every rule on that same contract and remember what we found.
	problems := checkIntentRules(intent, contentHash, hashError)
	service.logger.Info("intent validated", "problems", len(problems))

	// 4. Any problem makes the contract invalid; the caller still gets the full list to print.
	if len(problems) > 0 {
		return intakemodels.IntentCheck{Problems: problems}, intakeerrors.NewErrIntentInvalid(len(problems))
	}

	// 5. A valid contract: return the hash a signature will carry.
	return intakemodels.IntentCheck{Problems: problems, ContentHash: contentHash}, nil
}

// CheckIntent runs every validation rule (spec S04 §4.4) on a contract in memory.
func (service *intentService) CheckIntent(intent *intakemodels.IntentContract) []sharedmodels.ValidationProblem {
	// The hash rules need the hash, so compute it once; a failure is itself a problem, not an error.
	contentHash, hashError := computeIntentContentHash(intent)
	return checkIntentRules(intent, contentHash, hashError)
}

// IntentHash returns the 64-character lowercase hex SHA-256 of the contract's canonical JSON, signature left out.
func (service *intentService) IntentHash(intent *intakemodels.IntentContract) (string, error) {
	contentHash, err := computeIntentContentHash(intent)
	if err != nil {
		return "", intakeerrors.NewErrIntentUnhashable(err)
	}
	return contentHash, nil
}

// signatureMatchesContentHash is true only when there is a signature and it carries the current content hash.
func signatureMatchesContentHash(signature *intakemodels.IntentSignature, contentHash string) bool {
	if signature == nil {
		return false
	}
	return signature.ContentHash == contentHash
}

// computeIntentContentHash hashes the canonical JSON of the contract and returns the raw error when it cannot.
func computeIntentContentHash(intent *intakemodels.IntentContract) (string, error) {
	canonicalJSON, err := CanonicalIntentJSON(intent)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(canonicalJSON)
	return hex.EncodeToString(digest[:]), nil
}

// CanonicalIntentJSON is Forge canonical JSON of the contract without its signature (spec S04 §4.3):
// marshal, decode into plain values (map keys then come out sorted), encode without HTML escaping,
// and drop the final newline. Key order, comments and YAML style therefore never change the result.
func CanonicalIntentJSON(intent *intakemodels.IntentContract) ([]byte, error) {
	unsignedIntent := *intent
	unsignedIntent.Signature = nil

	marshalledIntent, err := json.Marshal(unsignedIntent)
	if err != nil {
		return nil, err
	}

	var plainValue any
	decoder := json.NewDecoder(bytes.NewReader(marshalledIntent))
	decoder.UseNumber()
	if err := decoder.Decode(&plainValue); err != nil {
		return nil, err
	}

	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(plainValue); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buffer.Bytes(), []byte("\n")), nil
}
