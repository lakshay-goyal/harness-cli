package deployerrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// Live read probe errors (spec S77 §4.5). No message holds a secret value, a node output or raw stderr.

// ErrLiveProbeFailed means the live read probe ran and did not pass: a node failed, was skipped, or nothing was probed.
type ErrLiveProbeFailed struct {
	RunID    string
	Status   string
	Problems []string // at most 10, plus "… and <n> more"
}

// NewErrLiveProbeFailed creates an ErrLiveProbeFailed.
func NewErrLiveProbeFailed(runID string, status string, problems []string) error {
	return &ErrLiveProbeFailed{RunID: runID, Status: status, Problems: problems}
}

func (e *ErrLiveProbeFailed) Error() string {
	if e.Status == liveProbeStatusNoReadNodes {
		return fmt.Sprintf("live read probe %s found no read node to probe; nothing was confirmed", e.RunID)
	}
	if len(e.Problems) == 0 {
		return fmt.Sprintf("live read probe %s did not pass (%s); nothing was written", e.RunID, e.Status)
	}
	return fmt.Sprintf("live read probe %s did not pass (%s): %s; nothing was written", e.RunID, e.Status, strings.Join(e.Problems, ", "))
}

func (e *ErrLiveProbeFailed) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrLiveProbeFailed) ErrorCode() string { return "live_probe_failed" }

// liveProbeStatusNoReadNodes is models.LiveProbeStatusNoReadNodes; apperrors does not import models.
const liveProbeStatusNoReadNodes = "no_read_nodes"

// ErrLiveProbeEntryNotFound means the compiled project has no src/probe.ts (it was built before the probe existed).
type ErrLiveProbeEntryNotFound struct {
	Path string
}

// NewErrLiveProbeEntryNotFound creates an ErrLiveProbeEntryNotFound.
func NewErrLiveProbeEntryNotFound(path string) error {
	return &ErrLiveProbeEntryNotFound{Path: path}
}

func (e *ErrLiveProbeEntryNotFound) Error() string {
	return fmt.Sprintf("src/probe.ts not found in %s; run forge build to recompile the workflow", e.Path)
}

func (e *ErrLiveProbeEntryNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrLiveProbeEntryNotFound) ErrorCode() string { return "live_probe_entry_not_found" }

// ErrLiveProbeConnectorsNotFound means the live project has no connectors.json, so no connector can start.
type ErrLiveProbeConnectorsNotFound struct {
	Path string
}

// NewErrLiveProbeConnectorsNotFound creates an ErrLiveProbeConnectorsNotFound.
func NewErrLiveProbeConnectorsNotFound(path string) error {
	return &ErrLiveProbeConnectorsNotFound{Path: path}
}

func (e *ErrLiveProbeConnectorsNotFound) Error() string {
	return fmt.Sprintf("connectors.json not found in %s; the live read probe starts connectors the same way live runs do (see connectors.example.json)", e.Path)
}

func (e *ErrLiveProbeConnectorsNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrLiveProbeConnectorsNotFound) ErrorCode() string { return "live_probe_connectors_not_found" }

// ErrLiveProbeSecretMissing means a secret the spec needs is not set. It holds names only, never values.
type ErrLiveProbeSecretMissing struct {
	Names []string
}

// NewErrLiveProbeSecretMissing creates an ErrLiveProbeSecretMissing.
func NewErrLiveProbeSecretMissing(names []string) error {
	return &ErrLiveProbeSecretMissing{Names: names}
}

func (e *ErrLiveProbeSecretMissing) Error() string {
	verb := "is"
	if len(e.Names) > 1 {
		verb = "are"
	}
	return fmt.Sprintf("the live read probe needs %s, which %s not set; Forge never stores secret values", strings.Join(e.Names, ", "), verb)
}

func (e *ErrLiveProbeSecretMissing) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrLiveProbeSecretMissing) ErrorCode() string { return "live_probe_secret_missing" }

// ErrLiveProbeRunFailed means the probe process did not give a report Forge can trust.
// Reason is bad_exit, bad_report, inconsistent_report, timed_out or node_not_started.
// Detail is the last redacted `forge probe: ` stderr line, or "".
type ErrLiveProbeRunFailed struct {
	Reason string
	Detail string
	Err    error
}

// NewErrLiveProbeRunFailed creates an ErrLiveProbeRunFailed.
func NewErrLiveProbeRunFailed(reason string, detail string, err error) error {
	return &ErrLiveProbeRunFailed{Reason: reason, Detail: detail, Err: err}
}

func (e *ErrLiveProbeRunFailed) Error() string {
	if e.Detail != "" {
		return fmt.Sprintf("the live read probe could not run (%s): %s", e.Reason, e.Detail)
	}
	if e.Err != nil {
		return fmt.Sprintf("the live read probe could not run (%s): %v", e.Reason, e.Err)
	}
	return fmt.Sprintf("the live read probe could not run (%s)", e.Reason)
}

func (e *ErrLiveProbeRunFailed) Unwrap() error     { return e.Err }
func (e *ErrLiveProbeRunFailed) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrLiveProbeRunFailed) ErrorCode() string { return "live_probe_run_failed" }

// ErrLiveProbeCancelled means the user stopped the probe; nothing was saved.
type ErrLiveProbeCancelled struct {
	RunID string
}

// NewErrLiveProbeCancelled creates an ErrLiveProbeCancelled.
func NewErrLiveProbeCancelled(runID string) error {
	return &ErrLiveProbeCancelled{RunID: runID}
}

func (e *ErrLiveProbeCancelled) Error() string {
	return fmt.Sprintf("live read probe %s was cancelled; nothing was saved", e.RunID)
}

func (e *ErrLiveProbeCancelled) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrLiveProbeCancelled) ErrorCode() string { return "live_probe_cancelled" }

// ErrLiveProbeUnavailable means this forge was built without the live read probe, but a command needs it.
type ErrLiveProbeUnavailable struct{}

// NewErrLiveProbeUnavailable creates an ErrLiveProbeUnavailable.
func NewErrLiveProbeUnavailable() error {
	return &ErrLiveProbeUnavailable{}
}

func (e *ErrLiveProbeUnavailable) Error() string {
	return "this forge command was built without the live read probe, which --probe and an update whose plan lists live_read_probe need"
}

func (e *ErrLiveProbeUnavailable) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrLiveProbeUnavailable) ErrorCode() string { return "live_probe_unavailable" }

// ErrLiveProbeMisconfigured means the live probe service was built with a missing or invalid dependency.
type ErrLiveProbeMisconfigured struct {
	Field string
}

// NewErrLiveProbeMisconfigured creates an ErrLiveProbeMisconfigured.
func NewErrLiveProbeMisconfigured(field string) error {
	return &ErrLiveProbeMisconfigured{Field: field}
}

func (e *ErrLiveProbeMisconfigured) Error() string {
	return fmt.Sprintf("live read probe is not wired: %s is missing or invalid", e.Field)
}

func (e *ErrLiveProbeMisconfigured) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLiveProbeMisconfigured) ErrorCode() string { return "live_probe_misconfigured" }

// ErrSavingLiveProbe wraps a failure while writing probes/<run-id>.json.
type ErrSavingLiveProbe struct {
	Err error
}

// NewErrSavingLiveProbe creates an ErrSavingLiveProbe.
func NewErrSavingLiveProbe(err error) error {
	return &ErrSavingLiveProbe{Err: err}
}

func (e *ErrSavingLiveProbe) Error() string {
	return fmt.Sprintf("could not save the live read probe record: %v", e.Err)
}

func (e *ErrSavingLiveProbe) Unwrap() error     { return e.Err }
func (e *ErrSavingLiveProbe) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingLiveProbe) ErrorCode() string { return "live_probe_save_failed" }

// ErrCheckingLiveProbeFile wraps a storage failure while checking that src/probe.ts or connectors.json exists.
// It is a storage bug, so exit 1 (D17), not a missing dependency.
type ErrCheckingLiveProbeFile struct {
	Path string
	Err  error
}

// NewErrCheckingLiveProbeFile creates an ErrCheckingLiveProbeFile.
func NewErrCheckingLiveProbeFile(path string, err error) error {
	return &ErrCheckingLiveProbeFile{Path: path, Err: err}
}

func (e *ErrCheckingLiveProbeFile) Error() string {
	return fmt.Sprintf("could not check whether %s exists: %v", e.Path, e.Err)
}

func (e *ErrCheckingLiveProbeFile) Unwrap() error     { return e.Err }
func (e *ErrCheckingLiveProbeFile) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrCheckingLiveProbeFile) ErrorCode() string { return "live_probe_file_check_failed" }

// ErrLiveProbeRecordCorrupt means a probes/<run-id>.json file is not a valid probe record.
type ErrLiveProbeRecordCorrupt struct {
	Path string
}

// NewErrLiveProbeRecordCorrupt creates an ErrLiveProbeRecordCorrupt.
func NewErrLiveProbeRecordCorrupt(path string) error {
	return &ErrLiveProbeRecordCorrupt{Path: path}
}

func (e *ErrLiveProbeRecordCorrupt) Error() string {
	return fmt.Sprintf("%s is not a valid probe record", e.Path)
}

func (e *ErrLiveProbeRecordCorrupt) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLiveProbeRecordCorrupt) ErrorCode() string { return "live_probe_record_corrupt" }

// ErrUnsupportedLiveProbeVersion means a probe record was written by a newer forge.
type ErrUnsupportedLiveProbeVersion struct {
	Found     int
	Supported int
}

// NewErrUnsupportedLiveProbeVersion creates an ErrUnsupportedLiveProbeVersion.
func NewErrUnsupportedLiveProbeVersion(found int, supported int) error {
	return &ErrUnsupportedLiveProbeVersion{Found: found, Supported: supported}
}

func (e *ErrUnsupportedLiveProbeVersion) Error() string {
	return fmt.Sprintf("probe record has schema_version %d, but this forge reads up to %d", e.Found, e.Supported)
}

func (e *ErrUnsupportedLiveProbeVersion) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrUnsupportedLiveProbeVersion) ErrorCode() string { return "live_probe_version_unsupported" }
