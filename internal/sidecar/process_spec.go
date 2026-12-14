package sidecar

import (
	"log/slog"
	"os"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// Reasons given when a ProcessSpec field is not acceptable.
const (
	unknownLanguageReason     = "must be typescript or python"
	blankCommandReason        = "must name a program to run"
	notAFolderReason          = "must be an existing folder"
	negativeValueReason       = "must not be negative"
	languageFieldName         = "language"
	commandFieldName          = "command"
	workingDirectoryFieldName = "working_directory"
	handshakeTimeoutFieldName = "handshake_timeout"
	shutdownGraceFieldName    = "shutdown_grace"
	maxLineBytesFieldName     = "max_line_bytes"
)

// validateProcessSpec checks every field of the spec, in order, and names the first bad one (spec R03).
func validateProcessSpec(spec types.ProcessSpec) error {
	if spec.Language != LanguageTypeScript && spec.Language != LanguagePython {
		return sharederrors.NewErrInvalidInput(languageFieldName, unknownLanguageReason)
	}
	if len(spec.Command) == 0 || strings.TrimSpace(spec.Command[0]) == "" {
		return sharederrors.NewErrInvalidInput(commandFieldName, blankCommandReason)
	}
	if spec.WorkingDirectory != "" && !isFolder(spec.WorkingDirectory) {
		return sharederrors.NewErrInvalidInput(workingDirectoryFieldName, notAFolderReason)
	}
	if spec.HandshakeTimeout < 0 {
		return sharederrors.NewErrInvalidInput(handshakeTimeoutFieldName, negativeValueReason)
	}
	if spec.ShutdownGrace < 0 {
		return sharederrors.NewErrInvalidInput(shutdownGraceFieldName, negativeValueReason)
	}
	if spec.MaxLineBytes < 0 {
		return sharederrors.NewErrInvalidInput(maxLineBytesFieldName, negativeValueReason)
	}
	return nil
}

// isFolder reports whether the path is an existing folder.
func isFolder(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// withDefaults fills every zero duration, size and logger with its default (spec D11, D12).
func withDefaults(spec types.ProcessSpec) types.ProcessSpec {
	if spec.HandshakeTimeout == 0 {
		spec.HandshakeTimeout = defaultHandshakeTimeout
	}
	if spec.ShutdownGrace == 0 {
		spec.ShutdownGrace = defaultShutdownGrace
	}
	if spec.MaxLineBytes == 0 {
		spec.MaxLineBytes = DefaultMaxLineBytes
	}
	if spec.Logger == nil {
		spec.Logger = slog.New(slog.DiscardHandler)
	}
	return spec
}
