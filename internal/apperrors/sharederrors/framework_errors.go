package sharederrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/models/sharedmodels"
)

// frameworkMismatchCode is the error code of every difference between the frameworks a project names.
const frameworkMismatchCode = "framework_mismatch"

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
func (e *ErrFrameworkMismatch) ErrorCode() string { return frameworkMismatchCode }

// ErrDeployedFrameworkMismatch means the deployed workflow runs on another framework than the signed intent.yaml names,
// for example because the contract was signed again after the deploy.
type ErrDeployedFrameworkMismatch struct {
	DeployedFramework string
	SignedFramework   string
}

// NewErrDeployedFrameworkMismatch creates an ErrDeployedFrameworkMismatch.
func NewErrDeployedFrameworkMismatch(deployedFramework string, signedFramework string) error {
	return &ErrDeployedFrameworkMismatch{DeployedFramework: deployedFramework, SignedFramework: signedFramework}
}

func (e *ErrDeployedFrameworkMismatch) Error() string {
	return fmt.Sprintf("the deployed workflow runs on %s, but the signed contract is for %s; nothing was run. "+
		"Build and deploy the workflow for %s, or run forge and sign again for %s",
		e.DeployedFramework, e.SignedFramework, e.SignedFramework, e.DeployedFramework)
}

func (e *ErrDeployedFrameworkMismatch) ExitCode() int     { return ExitCodeCheckFailed }
func (e *ErrDeployedFrameworkMismatch) ErrorCode() string { return frameworkMismatchCode }

// ErrSignedTargetMissing means the target was deleted from intent.yaml after it was signed, so nobody can tell which
// framework was signed.
type ErrSignedTargetMissing struct {
	DeployedFramework string
}

// NewErrSignedTargetMissing creates an ErrSignedTargetMissing.
func NewErrSignedTargetMissing(deployedFramework string) error {
	return &ErrSignedTargetMissing{DeployedFramework: deployedFramework}
}

func (e *ErrSignedTargetMissing) Error() string {
	return fmt.Sprintf(".forge/intent.yaml was changed after it was signed and names no target; the deployed workflow is for %q; "+
		"nothing was run. Put the target back in .forge/intent.yaml, or run forge and sign again", e.DeployedFramework)
}

func (e *ErrSignedTargetMissing) ExitCode() int     { return ExitCodeCheckFailed }
func (e *ErrSignedTargetMissing) ErrorCode() string { return frameworkMismatchCode }

// ErrFrameworkCheckMissing means a service was built without the framework check, so nothing would notice a changed
// framework. It is a wiring bug.
type ErrFrameworkCheckMissing struct{}

// NewErrFrameworkCheckMissing creates an ErrFrameworkCheckMissing.
func NewErrFrameworkCheckMissing() error {
	return &ErrFrameworkCheckMissing{}
}

func (e *ErrFrameworkCheckMissing) Error() string {
	return "the framework check is not wired into this service, so nothing was done; this is a bug in Forge"
}

func (e *ErrFrameworkCheckMissing) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrFrameworkCheckMissing) ErrorCode() string { return "framework_check_missing" }

// ErrTargetEditedByHand means the contract names a target that is not the framework chosen for this project. Signing
// would replace it without asking, so Forge stops and nothing is signed or changed (D75).
type ErrTargetEditedByHand struct {
	Target string
	Chosen string
}

// NewErrTargetEditedByHand creates an ErrTargetEditedByHand.
func NewErrTargetEditedByHand(target string, chosen string) error {
	return &ErrTargetEditedByHand{Target: target, Chosen: chosen}
}

func (e *ErrTargetEditedByHand) Error() string {
	return fmt.Sprintf(".forge/intent.yaml names the target %q, but this project's framework is %q; nothing was signed. "+
		"Take the target line out of .forge/intent.yaml to sign for %s, or set \"framework\" in .forge/config.json to %s first",
		e.Target, e.Chosen, e.Chosen, e.Target)
}

func (e *ErrTargetEditedByHand) ExitCode() int     { return ExitCodeCheckFailed }
func (e *ErrTargetEditedByHand) ErrorCode() string { return frameworkMismatchCode }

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
	if e.SpecTarget == nil {
		return fmt.Sprintf(".forge/spec.yaml names no framework, but the signed contract is for %s; nothing was changed. "+
			"Run the design again", productTargetText(e.SignedTarget))
	}
	return fmt.Sprintf(".forge/spec.yaml is for %s, but the signed contract is for %s; nothing was changed. "+
		"Set the target in .forge/spec.yaml back, or run the design again",
		productTargetText(e.SpecTarget), productTargetText(e.SignedTarget))
}

func (e *ErrSpecTargetMismatch) ExitCode() int     { return ExitCodeCheckFailed }
func (e *ErrSpecTargetMismatch) ErrorCode() string { return frameworkMismatchCode }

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

// ErrFrameworkVersionMissing means the version list inside the forge binary has no entry for a framework, or cannot be
// read. Only a broken build of Forge has that.
type ErrFrameworkVersionMissing struct {
	Framework string // "" when the whole list cannot be read
	Cause     error  // nil when only the entry is missing
}

// NewErrFrameworkVersionMissing creates an ErrFrameworkVersionMissing.
func NewErrFrameworkVersionMissing(framework string, cause error) error {
	return &ErrFrameworkVersionMissing{Framework: framework, Cause: cause}
}

func (e *ErrFrameworkVersionMissing) Error() string {
	if e.Cause != nil {
		return fmt.Sprintf("the list of framework versions inside Forge cannot be read: %v", e.Cause)
	}
	return fmt.Sprintf("the list of framework versions inside Forge has no entry for %q", e.Framework)
}

func (e *ErrFrameworkVersionMissing) Unwrap() error     { return e.Cause }
func (e *ErrFrameworkVersionMissing) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrFrameworkVersionMissing) ErrorCode() string { return "framework_version_missing" }
