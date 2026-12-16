package sharederrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/models/sharedmodels"
)

// ErrUnknownFramework means the project config or intent.yaml names a framework Forge cannot build, usually after
// a hand edit.
type ErrUnknownFramework struct {
	Framework string
	Known     []string
}

// NewErrUnknownFramework creates an ErrUnknownFramework.
func NewErrUnknownFramework(framework string, known []string) error {
	return &ErrUnknownFramework{Framework: framework, Known: known}
}

func (e *ErrUnknownFramework) Error() string {
	// %q escapes control characters, so hand-edited text cannot disturb the terminal.
	return fmt.Sprintf("Forge cannot build the framework %q; edit \"framework\" in .forge/config.json. Names you can use: %s",
		e.Framework, strings.Join(e.Known, ", "))
}

func (e *ErrUnknownFramework) ExitCode() int     { return ExitCodeInvalidInput }
func (e *ErrUnknownFramework) ErrorCode() string { return "unknown_framework" }

// ErrFrameworkIsFixed means something tried to replace the framework this project already saved.
type ErrFrameworkIsFixed struct {
	Framework string
	Known     []string
}

// NewErrFrameworkIsFixed creates an ErrFrameworkIsFixed.
func NewErrFrameworkIsFixed(framework string, known []string) error {
	return &ErrFrameworkIsFixed{Framework: framework, Known: known}
}

func (e *ErrFrameworkIsFixed) Error() string { return FrameworkFixedMessage(e.Framework, e.Known) }

func (e *ErrFrameworkIsFixed) ExitCode() int     { return ExitCodeInvalidInput }
func (e *ErrFrameworkIsFixed) ErrorCode() string { return "framework_is_fixed" }

// FrameworkFixedMessage is the three lines that say the framework is fixed and where the user changes it. A later
// login prints the same text, although keeping the framework is not an error there. Control characters of a
// hand-edited name are replaced, so it cannot disturb the terminal.
func FrameworkFixedMessage(framework string, known []string) string {
	return fmt.Sprintf("Framework for this project: %s. It cannot be changed here.\n"+
		"To change it, edit \"framework\" in .forge/config.json yourself.\n"+
		"Names you can use: %s", printableGitText(framework), strings.Join(known, ", "))
}

// ErrFrameworkMismatch means the framework in .forge/config.json is not the one the signed intent.yaml names, and
// nobody agreed to sign again.
type ErrFrameworkMismatch struct {
	SignedFramework string
	ConfigFramework string
}

// NewErrFrameworkMismatch creates an ErrFrameworkMismatch.
func NewErrFrameworkMismatch(signedFramework string, configFramework string) error {
	return &ErrFrameworkMismatch{SignedFramework: signedFramework, ConfigFramework: configFramework}
}

func (e *ErrFrameworkMismatch) Error() string {
	return fmt.Sprintf("the signed contract is for %s, but \"framework\" in .forge/config.json is %s; nothing was changed. "+
		"Run forge and sign again for %s, or set it back to %s",
		e.SignedFramework, e.ConfigFramework, e.ConfigFramework, e.SignedFramework)
}

func (e *ErrFrameworkMismatch) ExitCode() int     { return ExitCodeCheckFailed }
func (e *ErrFrameworkMismatch) ErrorCode() string { return "framework_mismatch" }

// ErrSpecTargetMismatch means .forge/spec.yaml names another target than the signed intent.yaml, usually after a hand
// edit. A nil target means the file names none.
type ErrSpecTargetMismatch struct {
	SpecTarget   *sharedmodels.ProductTarget
	SignedTarget *sharedmodels.ProductTarget
}

// NewErrSpecTargetMismatch creates an ErrSpecTargetMismatch.
func NewErrSpecTargetMismatch(specTarget *sharedmodels.ProductTarget, signedTarget *sharedmodels.ProductTarget) error {
	return &ErrSpecTargetMismatch{SpecTarget: specTarget, SignedTarget: signedTarget}
}

func (e *ErrSpecTargetMismatch) Error() string {
	return fmt.Sprintf(".forge/spec.yaml is for %s, but the signed contract is for %s; nothing was changed. "+
		"Set the target in .forge/spec.yaml back, or run the design again",
		productTargetText(e.SpecTarget), productTargetText(e.SignedTarget))
}

func (e *ErrSpecTargetMismatch) ExitCode() int     { return ExitCodeCheckFailed }
func (e *ErrSpecTargetMismatch) ErrorCode() string { return "framework_mismatch" }

// productTargetText is `framework "n8n", hosting "n8n_self_hosted"`. %q escapes control characters of a hand edit.
func productTargetText(target *sharedmodels.ProductTarget) string {
	if target == nil {
		return "an unknown framework"
	}
	text := fmt.Sprintf("framework %q, hosting %q", target.Framework, target.Hosting)
	if target.Version != "" {
		text += fmt.Sprintf(", version %q", target.Version)
	}
	return text
}
