package researchrepositories

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"unicode"

	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
)

// SharedResearchCacheDirectory is the folder of the shared research cache, relative to FORGE_HOME (~/.forge).
const SharedResearchCacheDirectory = "cache/research"

type sharedResearchCacheRepository struct {
	fileStore types.FileStore
}

// NewSharedResearchCacheRepository creates the repository on a FileStore rooted at FORGE_HOME.
func NewSharedResearchCacheRepository(fileStore types.FileStore) types.SharedResearchCacheRepository {
	return &sharedResearchCacheRepository{fileStore: fileStore}
}

// SharedResearchCacheFileName is cache/research/<target>-<version>/<question-hash>.json.
func SharedResearchCacheFileName(framework string, version string, questionHash string) string {
	return SharedResearchCacheDirectory + "/" + safeCacheSegment(framework) + "-" + safeCacheSegment(version) + "/" + safeCacheSegment(questionHash) + ".json"
}

// QuestionHash returns the sha256 hex of a sanitized question key.
func QuestionHash(questionKey string) string {
	sum := sha256.Sum256([]byte(strings.TrimSpace(questionKey)))
	return hex.EncodeToString(sum[:])
}

// safeCacheSegment keeps lowercase letters, digits, dash, dot and underscore only.
func safeCacheSegment(text string) string {
	cleaned := strings.Map(func(character rune) rune {
		lowered := unicode.ToLower(character)
		if (lowered >= 'a' && lowered <= 'z') || (lowered >= '0' && lowered <= '9') || lowered == '-' || lowered == '.' || lowered == '_' {
			return lowered
		}
		return '-'
	}, strings.TrimSpace(text))
	cleaned = strings.Trim(cleaned, "-.")
	if cleaned == "" {
		return "unknown"
	}
	return cleaned
}

// FindSharedAnswer reads one cache entry. A missing file matches fs.ErrNotExist.
func (repository *sharedResearchCacheRepository) FindSharedAnswer(framework string, version string, questionHash string) (*researchmodels.SharedResearchAnswer, error) {
	filePath := SharedResearchCacheFileName(framework, version, questionHash)
	data, err := repository.fileStore.ReadFile(filePath)
	if err != nil {
		return nil, err
	}
	var answer researchmodels.SharedResearchAnswer
	if err := json.Unmarshal(data, &answer); err != nil {
		return nil, err
	}
	if answer.SchemaVersion > researchmodels.CurrentSharedResearchAnswerSchemaVersion {
		return nil, errors.New("shared research answer has an unsupported schema version")
	}
	answer.SchemaVersion = researchmodels.CurrentSharedResearchAnswerSchemaVersion
	return &answer, nil
}

// SaveSharedAnswer writes one cache entry atomically as pretty JSON.
func (repository *sharedResearchCacheRepository) SaveSharedAnswer(framework string, version string, questionHash string, answer *researchmodels.SharedResearchAnswer) error {
	if answer == nil {
		return errors.New("shared research answer is required")
	}
	copied := *answer
	copied.SchemaVersion = researchmodels.CurrentSharedResearchAnswerSchemaVersion
	data, err := sharedrepositories.EncodePrettyJSON(copied)
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(SharedResearchCacheFileName(framework, version, questionHash), data)
}
