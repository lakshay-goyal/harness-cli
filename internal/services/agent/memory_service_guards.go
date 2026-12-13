package agent

import (
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/models/agentmodels"
	"harness_cli/internal/services/shared"
)

// guardMemoryHoldsNoSecret refuses text that holds a literal secret or talks about a password, key or token value.
func guardMemoryHoldsNoSecret(secretScanner shared.SecretScanner, text string) error {
	if secretScanner != nil && len(secretScanner.FindLiteralSecrets(text)) > 0 {
		return agenterrors.NewErrMemoryHoldsSecret()
	}
	return nil
}

// guardMemoryHasRoom refuses a new entry when the file already holds MaxMemoryEntriesPerFile entries.
func guardMemoryHasRoom(notes *agentmodels.MemoryNotes, scope string, kind string) error {
	if len(notes.Entries) >= MaxMemoryEntriesPerFile {
		return agenterrors.NewErrMemoryFull(scope, kind, MaxMemoryEntriesPerFile)
	}
	return nil
}
