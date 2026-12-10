package deployerrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// versionShortHashLength is how many hex characters of a spec hash an error message shows.
const versionShortHashLength = 12

// ErrVersionNotFound means the version is not in versions/index.json.
type ErrVersionNotFound struct {
	Version string
}

// NewErrVersionNotFound creates an ErrVersionNotFound.
func NewErrVersionNotFound(version string) error {
	return &ErrVersionNotFound{Version: version}
}

func (e *ErrVersionNotFound) Error() string {
	return fmt.Sprintf("version %s is not in the version store", e.Version)
}

func (e *ErrVersionNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrVersionNotFound) ErrorCode() string { return "version_not_found" }

// ErrVersionIncomplete means the version was handed out but its meta.json was never written.
type ErrVersionIncomplete struct {
	Version string
}

// NewErrVersionIncomplete creates an ErrVersionIncomplete.
func NewErrVersionIncomplete(version string) error {
	return &ErrVersionIncomplete{Version: version}
}

func (e *ErrVersionIncomplete) Error() string {
	return fmt.Sprintf("version %s was never finished (no meta.json); record a new version instead", e.Version)
}

func (e *ErrVersionIncomplete) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrVersionIncomplete) ErrorCode() string { return "version_incomplete" }

// ErrNoLiveVersion means a rollback or an update was asked for while no version is live.
type ErrNoLiveVersion struct{}

// NewErrNoLiveVersion creates an ErrNoLiveVersion.
func NewErrNoLiveVersion() error {
	return &ErrNoLiveVersion{}
}

func (e *ErrNoLiveVersion) Error() string {
	return "no version is live yet; deploy the workflow and let its canary pass first"
}

func (e *ErrNoLiveVersion) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrNoLiveVersion) ErrorCode() string { return "no_live_version" }

// ErrNoEarlierVersion means no version older than the live one was ever live.
type ErrNoEarlierVersion struct {
	LiveVersion string
}

// NewErrNoEarlierVersion creates an ErrNoEarlierVersion.
func NewErrNoEarlierVersion(liveVersion string) error {
	return &ErrNoEarlierVersion{LiveVersion: liveVersion}
}

func (e *ErrNoEarlierVersion) Error() string {
	return fmt.Sprintf("no version older than %s was ever live; nothing to roll back to", e.LiveVersion)
}

func (e *ErrNoEarlierVersion) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrNoEarlierVersion) ErrorCode() string { return "no_earlier_live_version" }

// ErrVersionSourceNotFound means the spec or the verify report to record does not exist.
type ErrVersionSourceNotFound struct {
	Path string
}

// NewErrVersionSourceNotFound creates an ErrVersionSourceNotFound.
func NewErrVersionSourceNotFound(path string) error {
	return &ErrVersionSourceNotFound{Path: path}
}

func (e *ErrVersionSourceNotFound) Error() string {
	return fmt.Sprintf("cannot record a version: %s does not exist", e.Path)
}

func (e *ErrVersionSourceNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrVersionSourceNotFound) ErrorCode() string { return "version_source_not_found" }

// ErrVersionAlreadyExists means meta.json of the number about to be recorded is already there.
type ErrVersionAlreadyExists struct {
	Version string
}

// NewErrVersionAlreadyExists creates an ErrVersionAlreadyExists.
func NewErrVersionAlreadyExists(version string) error {
	return &ErrVersionAlreadyExists{Version: version}
}

func (e *ErrVersionAlreadyExists) Error() string {
	return fmt.Sprintf("version %s already exists and versions are never rewritten", e.Version)
}

func (e *ErrVersionAlreadyExists) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrVersionAlreadyExists) ErrorCode() string { return "version_already_exists" }

// ErrVersionAlreadyLive means the version asked for is the live one already.
type ErrVersionAlreadyLive struct {
	Version string
}

// NewErrVersionAlreadyLive creates an ErrVersionAlreadyLive.
func NewErrVersionAlreadyLive(version string) error {
	return &ErrVersionAlreadyLive{Version: version}
}

func (e *ErrVersionAlreadyLive) Error() string {
	return fmt.Sprintf("version %s is already live", e.Version)
}

func (e *ErrVersionAlreadyLive) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrVersionAlreadyLive) ErrorCode() string { return "version_already_live" }

// ErrVersionNotNewer means a promotion asked for a version that is not newer than the live one.
type ErrVersionNotNewer struct {
	Version     string
	LiveVersion string
}

// NewErrVersionNotNewer creates an ErrVersionNotNewer.
func NewErrVersionNotNewer(version string, liveVersion string) error {
	return &ErrVersionNotNewer{Version: version, LiveVersion: liveVersion}
}

func (e *ErrVersionNotNewer) Error() string {
	return fmt.Sprintf("version %s is not newer than the live version %s; use forge rollback to go back", e.Version, e.LiveVersion)
}

func (e *ErrVersionNotNewer) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrVersionNotNewer) ErrorCode() string { return "version_not_newer" }

// ErrVersionNeverLive means a rollback target never passed promotion.
type ErrVersionNeverLive struct {
	Version string
}

// NewErrVersionNeverLive creates an ErrVersionNeverLive.
func NewErrVersionNeverLive(version string) error {
	return &ErrVersionNeverLive{Version: version}
}

func (e *ErrVersionNeverLive) Error() string {
	return fmt.Sprintf("version %s was never live; only versions that passed promotion can be rolled back to", e.Version)
}

func (e *ErrVersionNeverLive) ExitCode() int     { return sharederrors.ExitCodeGateNotPassed }
func (e *ErrVersionNeverLive) ErrorCode() string { return "version_never_live" }

// ErrVersionNotVerified means the verify report of a new version did not pass.
type ErrVersionNotVerified struct {
	Verdict string
}

// NewErrVersionNotVerified creates an ErrVersionNotVerified.
func NewErrVersionNotVerified(verdict string) error {
	return &ErrVersionNotVerified{Verdict: verdict}
}

func (e *ErrVersionNotVerified) Error() string {
	return fmt.Sprintf("the verify report verdict is %s; only pass or pass_with_warnings can be recorded", e.Verdict)
}

func (e *ErrVersionNotVerified) ExitCode() int     { return sharederrors.ExitCodeGateNotPassed }
func (e *ErrVersionNotVerified) ErrorCode() string { return "version_not_verified" }

// ErrVersionReportMismatch means the verify report was made for another spec.
type ErrVersionReportMismatch struct {
	SpecHash       string
	ReportSpecHash string
}

// NewErrVersionReportMismatch creates an ErrVersionReportMismatch.
func NewErrVersionReportMismatch(specHash string, reportSpecHash string) error {
	return &ErrVersionReportMismatch{SpecHash: specHash, ReportSpecHash: reportSpecHash}
}

func (e *ErrVersionReportMismatch) Error() string {
	return fmt.Sprintf("the verify report checked spec %s, not this spec %s; run forge verify again",
		versionShortHash(e.ReportSpecHash), versionShortHash(e.SpecHash))
}

func (e *ErrVersionReportMismatch) ExitCode() int     { return sharederrors.ExitCodeGateNotPassed }
func (e *ErrVersionReportMismatch) ErrorCode() string { return "version_report_mismatch" }

// versionShortHash keeps the first 12 characters of a hash; a shorter text is kept whole.
func versionShortHash(hash string) string {
	if len(hash) <= versionShortHashLength {
		return hash
	}
	return hash[:versionShortHashLength]
}

// ErrPromotionRefused means the promotion rule found at least one failing rule.
type ErrPromotionRefused struct {
	Version string
	Rules   []string
}

// NewErrPromotionRefused creates an ErrPromotionRefused.
func NewErrPromotionRefused(version string, rules []string) error {
	return &ErrPromotionRefused{Version: version, Rules: rules}
}

func (e *ErrPromotionRefused) Error() string {
	return fmt.Sprintf("version %s cannot be promoted: %s", e.Version, strings.Join(e.Rules, ", "))
}

func (e *ErrPromotionRefused) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrPromotionRefused) ErrorCode() string { return "promotion_refused" }

// ErrVersionSourceInvalid means the verify report to record is not a report Forge can read.
type ErrVersionSourceInvalid struct {
	Path string
	Err  error
}

// NewErrVersionSourceInvalid creates an ErrVersionSourceInvalid.
func NewErrVersionSourceInvalid(path string, err error) error {
	return &ErrVersionSourceInvalid{Path: path, Err: err}
}

func (e *ErrVersionSourceInvalid) Error() string {
	return fmt.Sprintf("%s is not a valid verify report: %v", e.Path, e.Err)
}

func (e *ErrVersionSourceInvalid) Unwrap() error     { return e.Err }
func (e *ErrVersionSourceInvalid) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrVersionSourceInvalid) ErrorCode() string { return "version_source_invalid" }

// ErrLoadingVersionSource wraps a failure while reading a file a new version is made from.
type ErrLoadingVersionSource struct {
	Path string
	Err  error
}

// NewErrLoadingVersionSource creates an ErrLoadingVersionSource.
func NewErrLoadingVersionSource(path string, err error) error {
	return &ErrLoadingVersionSource{Path: path, Err: err}
}

func (e *ErrLoadingVersionSource) Error() string {
	return fmt.Sprintf("could not read %s: %v", e.Path, e.Err)
}

func (e *ErrLoadingVersionSource) Unwrap() error     { return e.Err }
func (e *ErrLoadingVersionSource) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingVersionSource) ErrorCode() string { return "version_source_load_failed" }

// ErrSavingVersion wraps a failure while writing to the version store.
type ErrSavingVersion struct {
	Version string
	Err     error
}

// NewErrSavingVersion creates an ErrSavingVersion.
func NewErrSavingVersion(version string, err error) error {
	return &ErrSavingVersion{Version: version, Err: err}
}

func (e *ErrSavingVersion) Error() string {
	return fmt.Sprintf("could not save version %s: %v", e.Version, e.Err)
}

func (e *ErrSavingVersion) Unwrap() error     { return e.Err }
func (e *ErrSavingVersion) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingVersion) ErrorCode() string { return "version_save_failed" }

// ErrLoadingVersionStore wraps a storage failure while reading the version store.
type ErrLoadingVersionStore struct {
	Err error
}

// NewErrLoadingVersionStore creates an ErrLoadingVersionStore.
func NewErrLoadingVersionStore(err error) error {
	return &ErrLoadingVersionStore{Err: err}
}

func (e *ErrLoadingVersionStore) Error() string {
	return fmt.Sprintf("could not read the version store: %v", e.Err)
}

func (e *ErrLoadingVersionStore) Unwrap() error     { return e.Err }
func (e *ErrLoadingVersionStore) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingVersionStore) ErrorCode() string { return "version_store_load_failed" }

// ErrVersionStoreCorrupt means index.json, live.json or a meta.json cannot be trusted.
type ErrVersionStoreCorrupt struct {
	Path   string
	Reason string
}

// NewErrVersionStoreCorrupt creates an ErrVersionStoreCorrupt.
func NewErrVersionStoreCorrupt(path string, reason string) error {
	return &ErrVersionStoreCorrupt{Path: path, Reason: reason}
}

func (e *ErrVersionStoreCorrupt) Error() string {
	return fmt.Sprintf("the version store file %s is damaged: %s", e.Path, e.Reason)
}

func (e *ErrVersionStoreCorrupt) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrVersionStoreCorrupt) ErrorCode() string { return "version_store_corrupt" }

// ErrVersionCorrupt means a stored file of a version is missing or no longer matches meta.json.
type ErrVersionCorrupt struct {
	Version string
	Path    string
	Reason  string
}

// NewErrVersionCorrupt creates an ErrVersionCorrupt.
func NewErrVersionCorrupt(version string, path string, reason string) error {
	return &ErrVersionCorrupt{Version: version, Path: path, Reason: reason}
}

func (e *ErrVersionCorrupt) Error() string {
	return fmt.Sprintf("version %s is damaged: %s %s; it cannot be made live", e.Version, e.Path, e.Reason)
}

func (e *ErrVersionCorrupt) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrVersionCorrupt) ErrorCode() string { return "version_corrupt" }
