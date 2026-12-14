package deploy

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/design"
	"harness_cli/internal/types"
)

// The suffix and the separator the report path rules check.
const (
	versionReportFileSuffix = ".json"
	versionBackslash        = `\`
)

// ---------------------------------------------------------------------------
// Request shape guards (D17: the shape checks of the version requests are service guards)
// ---------------------------------------------------------------------------

// guardRecordVersionRequest checks the trigger detail and both paths before anything is read (R06).
// It returns the spec path to use: "" means spec.yaml.
func guardRecordVersionRequest(request types.RecordVersionRequest) (string, error) {
	if err := guardVersionText("trigger.detail", request.Trigger.Detail); err != nil {
		return "", err
	}
	specPath, err := guardVersionSpecPath(request.SpecPath)
	if err != nil {
		return "", err
	}
	if err := guardVersionReportPath(request.ReportPath); err != nil {
		return "", err
	}
	return specPath, nil
}

// guardVersionText refuses untrusted text longer than 500 characters or holding a control character (D06).
// Characters are counted, not bytes, and every Unicode control character (C0, DEL, C1) is refused.
func guardVersionText(field string, text string) error {
	if utf8.RuneCountInString(text) > maxVersionTextLength {
		return sharederrors.NewErrInvalidInput(field, fmt.Sprintf("must be at most %d characters", maxVersionTextLength))
	}
	if design.HasControlCharacter(text) {
		return sharederrors.NewErrInvalidInput(field, "must not contain control characters")
	}
	return nil
}

// guardVersionSpecPath applies the S05 spec path rules with the field "spec_path". "" means spec.yaml.
// These rules copy specService.guardSpecPath (spec_service_guards.go): change the two together.
func guardVersionSpecPath(specPath string) (string, error) {
	if specPath == "" {
		return designmodels.DefaultSpecPath, nil
	}
	if err := guardVersionSourcePath("spec_path", specPath); err != nil {
		return "", err
	}
	if !strings.HasSuffix(specPath, design.YAMLFileSuffix) && !strings.HasSuffix(specPath, design.YmlFileSuffix) {
		return "", sharederrors.NewErrInvalidInput("spec_path", "the path must end in .yaml or .yml")
	}
	return specPath, nil
}

// guardVersionReportPath checks the verify report path: a relative .json path inside the forge folder.
func guardVersionReportPath(reportPath string) error {
	if err := guardVersionSourcePath("report_path", reportPath); err != nil {
		return err
	}
	if strings.Contains(reportPath, versionBackslash) {
		return sharederrors.NewErrInvalidInput("report_path", "the path must use / between folders")
	}
	if !strings.HasSuffix(reportPath, versionReportFileSuffix) {
		return sharederrors.NewErrInvalidInput("report_path", "the path must end in .json")
	}
	return nil
}

// guardVersionSourcePath refuses a blank, absolute or escaping path, or one with a control character.
// No reason repeats the path, so a control character in it never reaches the terminal.
func guardVersionSourcePath(field string, sourcePath string) error {
	if strings.TrimSpace(sourcePath) == "" {
		return sharederrors.NewErrInvalidInput(field, "the path is blank")
	}
	if design.HasControlCharacter(sourcePath) {
		return sharederrors.NewErrInvalidInput(field, "the path must not contain control characters")
	}
	if strings.HasPrefix(sourcePath, "/") || filepath.IsAbs(sourcePath) {
		return sharederrors.NewErrInvalidInput(field, "the path must be relative to the forge folder")
	}
	if design.HasParentFolderSegment(sourcePath) {
		return sharederrors.NewErrInvalidInput(field, "the path must not contain a .. segment")
	}
	return nil
}

// guardRollbackRequest checks the cause, the note and the target's format before anything is read (R23, R26).
func guardRollbackRequest(request types.RollbackRequest) error {
	if request.Cause != deploymodels.RollbackCauseUser && request.Cause != deploymodels.RollbackCauseMonitorTrip {
		return sharederrors.NewErrInvalidInput("cause", "must be user or monitor_trip")
	}
	if err := guardVersionText("note", request.Note); err != nil {
		return err
	}
	if request.ToVersion == "" {
		return nil
	}
	_, err := ParseWorkflowVersion(request.ToVersion)
	return err
}

// ---------------------------------------------------------------------------
// Store guards (R15)
// ---------------------------------------------------------------------------

// guardVersionStoreSchemaVersion refuses a store file whose schema_version is not 1.
func guardVersionStoreSchemaVersion(storePath string, schemaVersion int) error {
	if schemaVersion == deploymodels.CurrentVersionStoreSchemaVersion {
		return nil
	}
	reason := fmt.Sprintf("schema_version %d is not supported (want %d)", schemaVersion, deploymodels.CurrentVersionStoreSchemaVersion)
	return deployerrors.NewErrVersionStoreCorrupt(storePath, reason)
}

// guardVersionIndex checks the index: schema 1, every entry a strict version, no number twice.
func guardVersionIndex(index *deploymodels.VersionIndex) error {
	if err := guardVersionStoreSchemaVersion(versionIndexStorePath, index.SchemaVersion); err != nil {
		return err
	}
	seenVersions := map[string]bool{}
	for _, entry := range index.Versions {
		if _, err := ParseWorkflowVersion(entry.Version); err != nil {
			return deployerrors.NewErrVersionStoreCorrupt(versionIndexStorePath, fmt.Sprintf("entry %q is not a version", entry.Version))
		}
		if seenVersions[entry.Version] {
			return deployerrors.NewErrVersionStoreCorrupt(versionIndexStorePath, fmt.Sprintf("version %s is listed twice", entry.Version))
		}
		seenVersions[entry.Version] = true
	}
	return nil
}

// guardLivePointer checks live.json: schema 1, and every version it names is in the index.
// A missing pointer, or an empty live_version, means nothing is live.
func guardLivePointer(pointer *deploymodels.LiveVersionPointer, index *deploymodels.VersionIndex) error {
	if pointer == nil {
		return nil
	}
	if err := guardVersionStoreSchemaVersion(versionLivePointerStorePath, pointer.SchemaVersion); err != nil {
		return err
	}
	if pointer.LiveVersion != "" && !isIndexedVersion(index, pointer.LiveVersion) {
		return deployerrors.NewErrVersionStoreCorrupt(versionLivePointerStorePath, fmt.Sprintf("live_version %q is not in the index", pointer.LiveVersion))
	}
	for _, change := range pointer.Changes {
		if !isIndexedVersion(index, change.ToVersion) {
			return deployerrors.NewErrVersionStoreCorrupt(versionLivePointerStorePath, fmt.Sprintf("a change names %q, which is not in the index", change.ToVersion))
		}
	}
	return nil
}

// guardVersionMeta checks a loaded meta.json: schema 1 and the version it belongs to.
func guardVersionMeta(metaPath string, version string, meta *deploymodels.WorkflowVersionMeta) error {
	if err := guardVersionStoreSchemaVersion(metaPath, meta.SchemaVersion); err != nil {
		return err
	}
	if meta.Version != version {
		return deployerrors.NewErrVersionStoreCorrupt(metaPath, fmt.Sprintf("it names version %q", meta.Version))
	}
	return nil
}

// ---------------------------------------------------------------------------
// Record guards
// ---------------------------------------------------------------------------

// guardBumpAndTriggerFitStore checks R04 and R05: the first version is "initial" for both, every later
// version needs a major, minor or patch bump and one of the three later trigger kinds.
func guardBumpAndTriggerFitStore(index *deploymodels.VersionIndex, bump string, triggerKind string) error {
	if len(index.Versions) == 0 {
		if bump != deploymodels.WorkflowVersionBumpInitial {
			return sharederrors.NewErrInvalidInput("bump", "the first version must use the bump initial")
		}
		if triggerKind != deploymodels.VersionTriggerInitial {
			return sharederrors.NewErrInvalidInput("trigger", "the first version must use the trigger initial")
		}
		return nil
	}
	if !isWorkflowVersionBump(bump) {
		return sharederrors.NewErrInvalidInput("bump", "must be major, minor or patch once a version exists")
	}
	if !isLaterVersionTrigger(triggerKind) {
		return sharederrors.NewErrInvalidInput("trigger", "must be user_request, monitor_alert or research_expiry once a version exists")
	}
	return nil
}

// isLaterVersionTrigger reports whether a trigger kind may cause a version after the first one.
func isLaterVersionTrigger(triggerKind string) bool {
	switch triggerKind {
	case deploymodels.VersionTriggerUserRequest, deploymodels.VersionTriggerMonitorAlert, deploymodels.VersionTriggerResearchExpiry:
		return true
	default:
		return false
	}
}

// guardVersionReportPassed accepts only a pass or pass_with_warnings verdict (D08).
func guardVersionReportPassed(report *verifymodels.VerifyReport) error {
	if report.Verdict == verifymodels.VerdictPass || report.Verdict == verifymodels.VerdictPassWithWarnings {
		return nil
	}
	return deployerrors.NewErrVersionNotVerified(report.Verdict)
}

// guardVersionReportMatchesSpec needs the report to have checked exactly this spec (R10). The match is exact.
func guardVersionReportMatchesSpec(specHash string, reportSpecHash string) error {
	if specHash == reportSpecHash {
		return nil
	}
	return deployerrors.NewErrVersionReportMismatch(specHash, reportSpecHash)
}

// ---------------------------------------------------------------------------
// Promote and rollback guards
// ---------------------------------------------------------------------------

// guardVersionIsIndexed needs the version to be a number that was handed out.
func guardVersionIsIndexed(index *deploymodels.VersionIndex, version string) error {
	if isIndexedVersion(index, version) {
		return nil
	}
	return deployerrors.NewErrVersionNotFound(version)
}

// guardVersionCanBePromoted needs the version not to be live and to be newer than the live one (R21).
func guardVersionCanBePromoted(version string, liveVersion string) error {
	if liveVersion == "" {
		return nil
	}
	if version == liveVersion {
		return deployerrors.NewErrVersionAlreadyLive(version)
	}
	comparison, err := compareWorkflowVersionTexts(version, liveVersion)
	if err != nil {
		return err
	}
	if comparison <= 0 {
		return deployerrors.NewErrVersionNotNewer(version, liveVersion)
	}
	return nil
}

// guardSomethingIsLive needs a live version before a rollback (R24).
func guardSomethingIsLive(liveVersion string) error {
	if liveVersion == "" {
		return deployerrors.NewErrNoLiveVersion()
	}
	return nil
}

// guardVersionCanBeRolledBackTo needs the target not to be live and to have been live before (R23).
func guardVersionCanBeRolledBackTo(targetVersion string, pointer *deploymodels.LiveVersionPointer) error {
	if targetVersion == pointer.LiveVersion {
		return deployerrors.NewErrVersionAlreadyLive(targetVersion)
	}
	if !wasEverLive(pointer, targetVersion) {
		return deployerrors.NewErrVersionNeverLive(targetVersion)
	}
	return nil
}

// chooseRollbackTarget returns the target asked for, or else the newest version lower than the live one
// that was ever live (D14), so two rollbacks in a row walk back and never toggle.
func chooseRollbackTarget(pointer *deploymodels.LiveVersionPointer, toVersion string) (string, error) {
	if toVersion != "" {
		return toVersion, nil
	}
	liveNumber, err := ParseWorkflowVersion(pointer.LiveVersion)
	if err != nil {
		return "", err
	}
	foundEarlier := false
	newestEarlier := deploymodels.WorkflowVersionNumber{}
	for _, change := range pointer.Changes {
		changeNumber, err := ParseWorkflowVersion(change.ToVersion)
		if err != nil {
			return "", err
		}
		isEarlier := CompareWorkflowVersions(changeNumber, liveNumber) < 0
		if isEarlier && (!foundEarlier || CompareWorkflowVersions(changeNumber, newestEarlier) > 0) {
			foundEarlier = true
			newestEarlier = changeNumber
		}
	}
	if !foundEarlier {
		return "", deployerrors.NewErrNoEarlierVersion(pointer.LiveVersion)
	}
	return FormatWorkflowVersion(newestEarlier), nil
}

// ---------------------------------------------------------------------------
// Small lookups the guards share
// ---------------------------------------------------------------------------

// isIndexedVersion reports whether the index lists the version.
func isIndexedVersion(index *deploymodels.VersionIndex, version string) bool {
	for _, entry := range index.Versions {
		if entry.Version == version {
			return true
		}
	}
	return false
}

// wasEverLive reports whether a change of the live pointer ever moved it to the version.
func wasEverLive(pointer *deploymodels.LiveVersionPointer, version string) bool {
	if pointer == nil {
		return false
	}
	for _, change := range pointer.Changes {
		if change.ToVersion == version {
			return true
		}
	}
	return false
}

// compareWorkflowVersionTexts parses two versions and compares them as numbers.
func compareWorkflowVersionTexts(left string, right string) (int, error) {
	leftNumber, err := ParseWorkflowVersion(left)
	if err != nil {
		return 0, err
	}
	rightNumber, err := ParseWorkflowVersion(right)
	if err != nil {
		return 0, err
	}
	return CompareWorkflowVersions(leftNumber, rightNumber), nil
}
