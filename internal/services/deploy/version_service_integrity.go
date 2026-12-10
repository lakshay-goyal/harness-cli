package deploy

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/services/design"
)

// The reasons ErrVersionCorrupt gives for one stored file.
const (
	versionFileMissingReason    = "is missing"
	versionFileChangedReason    = "sha256 differs"
	versionFileUnsafeReason     = "is not a path inside the version folder"
	versionContentHashReason    = "content_hash differs"
	versionContentHashSeparator = "  " // between the hash and the path, as sha256sum writes it
)

// sha256Hex is the 64-character lowercase hex SHA-256 of data, without a prefix (D20).
func sha256Hex(data []byte) string {
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:])
}

// contentHash is the SHA-256 over the lines "<sha256>  <path>\n" of the file list, the sha256sum
// line format (D20). The list must already be sorted by path.
func contentHash(files []deploymodels.VersionFileRecord) string {
	var lines strings.Builder
	for _, file := range files {
		lines.WriteString(file.SHA256 + versionContentHashSeparator + file.Path + "\n")
	}
	return sha256Hex([]byte(lines.String()))
}

// verifyVersionFiles re-hashes every file listed in meta.json before the live pointer moves to the
// version (D15, R25). A listed path that leaves the version folder, a content hash that does not match
// the list, a missing file or a changed file each stop the swap with ErrVersionCorrupt.
// Files that are not listed are ignored.
func (service *versionService) verifyVersionFiles(meta *deploymodels.WorkflowVersionMeta) error {
	for _, file := range meta.Files {
		if !isSafeVersionFilePath(file.Path) {
			return deployerrors.NewErrVersionCorrupt(meta.Version, file.Path, versionFileUnsafeReason)
		}
	}
	if contentHash(meta.Files) != meta.ContentHash {
		return deployerrors.NewErrVersionCorrupt(meta.Version, versionStoredMetaFileName, versionContentHashReason)
	}
	for _, file := range meta.Files {
		if err := service.verifyVersionFile(meta.Version, file); err != nil {
			return err
		}
	}
	return nil
}

// verifyVersionFile checks that one listed file exists and still has its recorded SHA-256.
func (service *versionService) verifyVersionFile(version string, file deploymodels.VersionFileRecord) error {
	data, err := service.versionRepository.ReadVersionFile(version, file.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return deployerrors.NewErrVersionCorrupt(version, file.Path, versionFileMissingReason)
	}
	if err != nil {
		return service.versionStoreReadError(err)
	}
	if sha256Hex(data) != file.SHA256 {
		return deployerrors.NewErrVersionCorrupt(version, file.Path, versionFileChangedReason)
	}
	return nil
}

// isSafeVersionFilePath reports whether a listed path stays inside the version folder:
// not empty, relative, no ".." segment, no backslash and no control character.
func isSafeVersionFilePath(filePath string) bool {
	if strings.TrimSpace(filePath) == "" || strings.HasPrefix(filePath, "/") || filepath.IsAbs(filePath) {
		return false
	}
	if strings.Contains(filePath, versionBackslash) || design.HasParentFolderSegment(filePath) || design.HasControlCharacter(filePath) {
		return false
	}
	return true
}
