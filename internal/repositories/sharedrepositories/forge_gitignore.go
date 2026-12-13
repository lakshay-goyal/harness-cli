package sharedrepositories

import (
	"errors"
	"io/fs"
	"strings"
	"sync"

	"harness_cli/internal/storage"
)

// forgeGitignoreFileName keeps files Forge writes for itself (credentials, offloaded tool results) out of git,
// whatever the project's own .gitignore says.
const forgeGitignoreFileName = ".gitignore"

// forgeGitignoreLock serializes the read-modify-write of .forge/.gitignore: /login saves the key on its own
// goroutine while a turn may move tool results, and losing the credentials line would let git pick up the key.
var forgeGitignoreLock sync.Mutex

// AddForgeGitignoreLine adds the line to the forge folder's .gitignore when it is not there yet. Other lines the
// user wrote are kept.
func AddForgeGitignoreLine(fileStore storage.FileStore, wantedLine string) error {
	forgeGitignoreLock.Lock()
	defer forgeGitignoreLock.Unlock()
	existing, err := fileStore.ReadFile(forgeGitignoreFileName)
	if errors.Is(err, fs.ErrNotExist) {
		return fileStore.WriteFile(forgeGitignoreFileName, []byte(wantedLine+"\n"))
	}
	if err != nil {
		return err
	}
	if gitignoreHasLine(string(existing), wantedLine) {
		return nil
	}
	updated := string(existing)
	if updated != "" && !strings.HasSuffix(updated, "\n") {
		updated += "\n"
	}
	return fileStore.WriteFile(forgeGitignoreFileName, []byte(updated+wantedLine+"\n"))
}

// gitignoreHasLine reports whether the .gitignore text already holds the line.
func gitignoreHasLine(text string, wantedLine string) bool {
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == wantedLine {
			return true
		}
	}
	return false
}
