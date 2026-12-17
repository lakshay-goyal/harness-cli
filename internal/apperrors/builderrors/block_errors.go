package builderrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrBlockUnknown means a spec names a block the catalogue does not know.
type ErrBlockUnknown struct {
	Block string
	Known []string
}

// NewErrBlockUnknown creates an ErrBlockUnknown.
func NewErrBlockUnknown(block string, known []string) error {
	return &ErrBlockUnknown{Block: block, Known: known}
}

func (e *ErrBlockUnknown) Error() string {
	return fmt.Sprintf("unknown block %q; known blocks: %s", e.Block, strings.Join(e.Known, ", "))
}

func (e *ErrBlockUnknown) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrBlockUnknown) ErrorCode() string { return "block_unknown" }

// ErrBlockNotForFramework means a block has no writer for the chosen framework yet.
type ErrBlockNotForFramework struct {
	Block      string
	Framework  string
	Supporting []string // frameworks that do support the block, sorted
}

// NewErrBlockNotForFramework creates an ErrBlockNotForFramework.
func NewErrBlockNotForFramework(block string, framework string, supporting []string) error {
	return &ErrBlockNotForFramework{Block: block, Framework: framework, Supporting: supporting}
}

func (e *ErrBlockNotForFramework) Error() string {
	supporting := strings.Join(e.Supporting, ", ")
	if e.Block == "trigger.webhook" {
		return fmt.Sprintf("block trigger.webhook is not available for %s yet; it is supported by: %s; use n8n or choose trigger.schedule instead", e.Framework, supporting)
	}
	return fmt.Sprintf("block %s is not available for %s yet; it is supported by: %s", e.Block, e.Framework, supporting)
}

func (e *ErrBlockNotForFramework) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrBlockNotForFramework) ErrorCode() string { return "block_not_for_framework" }

// ErrBlockSettingsInvalid means a block setting is missing or has the wrong shape.
type ErrBlockSettingsInvalid struct {
	Block   string
	Setting string
	Reason  string
}

// NewErrBlockSettingsInvalid creates an ErrBlockSettingsInvalid.
func NewErrBlockSettingsInvalid(block string, setting string, reason string) error {
	return &ErrBlockSettingsInvalid{Block: block, Setting: setting, Reason: reason}
}

func (e *ErrBlockSettingsInvalid) Error() string {
	if e.Setting == "" {
		return fmt.Sprintf("block %s settings are invalid: %s", e.Block, e.Reason)
	}
	return fmt.Sprintf("block %s setting %q is invalid: %s", e.Block, e.Setting, e.Reason)
}

func (e *ErrBlockSettingsInvalid) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrBlockSettingsInvalid) ErrorCode() string { return "block_settings_invalid" }

// ErrBlockCatalogueInvalid means the embedded block files are broken (for example a block without cases.json).
type ErrBlockCatalogueInvalid struct {
	Block  string
	Reason string
}

// NewErrBlockCatalogueInvalid creates an ErrBlockCatalogueInvalid.
func NewErrBlockCatalogueInvalid(block string, reason string) error {
	return &ErrBlockCatalogueInvalid{Block: block, Reason: reason}
}

func (e *ErrBlockCatalogueInvalid) Error() string {
	if e.Block == "" {
		return "block catalogue is invalid: " + e.Reason
	}
	return fmt.Sprintf("block %s is invalid: %s", e.Block, e.Reason)
}

func (e *ErrBlockCatalogueInvalid) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrBlockCatalogueInvalid) ErrorCode() string { return "block_catalogue_invalid" }

// ErrBlockWriterMissing means no writer is registered for a runtime.
type ErrBlockWriterMissing struct {
	Runtime string
}

// NewErrBlockWriterMissing creates an ErrBlockWriterMissing.
func NewErrBlockWriterMissing(runtime string) error {
	return &ErrBlockWriterMissing{Runtime: runtime}
}

func (e *ErrBlockWriterMissing) Error() string {
	return fmt.Sprintf("no block writer is registered for runtime %q", e.Runtime)
}

func (e *ErrBlockWriterMissing) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrBlockWriterMissing) ErrorCode() string { return "block_writer_missing" }

// ErrN8nSafeReadingUnsupported explains that n8n's read nodes cannot enforce Forge's safe-reading rules yet.
type ErrN8nSafeReadingUnsupported struct {
	Block string
}

// NewErrN8nSafeReadingUnsupported creates an ErrN8nSafeReadingUnsupported.
func NewErrN8nSafeReadingUnsupported(block string) error {
	return &ErrN8nSafeReadingUnsupported{Block: block}
}

func (e *ErrN8nSafeReadingUnsupported) Error() string {
	return fmt.Sprintf("block %s safe reading is not enforced by n8n yet: http/https-only, private or DNS-resolved local addresses, response size, time limit and XML DOCTYPE refusal must be enforced by an egress proxy or checked before enabling this node", e.Block)
}

func (e *ErrN8nSafeReadingUnsupported) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrN8nSafeReadingUnsupported) ErrorCode() string { return "n8n_safe_reading_unsupported" }
