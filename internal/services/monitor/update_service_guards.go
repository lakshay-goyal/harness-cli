package monitor

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
	"harness_cli/internal/validators"
)

// The input limits of an update request (R02, R03).
const (
	maxUpdateChangeLength        = 2000
	maxUpdateTriggerDetailLength = 500
)

// The limits of the architect's proposal (R11, R12).
const (
	maxUpdateProposalBytes        = 1 << 20
	maxUpdateProposalSummaryRunes = 600
	maxUpdateProposalProblems     = 20
	updateProposalSchemaVersion   = 1
)

// The answer when an update workspace folder is not inside FORGE_DIR (D06).
const (
	updateWorkspaceField          = "workspace"
	updateWorkspaceOutsideMessage = "update workspace folders must be relative paths inside the Forge folder"
)

// updateClaimIDPattern is the shape of one changed-claim id, for example C7.
var updateClaimIDPattern = regexp.MustCompile(`^C[0-9]+$`)

// ValidateUpdateRequest checks the shape of the request (R02, R03): the change, the trigger kind, the trigger
// detail and every changed-claim id.
func ValidateUpdateRequest(request types.UpdateRequest) error {
	if err := validateUpdateChange(request.Change); err != nil {
		return err
	}
	if !isUpdateTriggerKind(request.TriggerKind) {
		return sharederrors.NewErrInvalidInput("trigger", "must be user_request, monitor_alert or research_expiry")
	}
	if err := validators.RequireMaxLength("detail", request.TriggerDetail, maxUpdateTriggerDetailLength); err != nil {
		return err
	}
	if hasUpdateControlCharacter(request.TriggerDetail, "") {
		return sharederrors.NewErrInvalidInput("detail", "must be one line without control characters")
	}
	for _, claimID := range request.ChangedClaims {
		if !updateClaimIDPattern.MatchString(claimID) {
			return sharederrors.NewErrInvalidInput("changed_claims", fmt.Sprintf("%q is not a claim id like C7", claimID))
		}
	}
	return nil
}

// validateUpdateChange needs a change that is not blank, at most 2000 characters, and holds no control character
// other than newline and tab.
func validateUpdateChange(change string) error {
	if err := validators.RequireNotBlank("change", change); err != nil {
		return err
	}
	if err := validators.RequireMaxLength("change", change, maxUpdateChangeLength); err != nil {
		return err
	}
	if hasUpdateControlCharacter(change, "\n\t") {
		return sharederrors.NewErrInvalidInput("change", "must not hold control characters other than newline and tab")
	}
	return nil
}

// isUpdateTriggerKind allows a blank kind (user_request) and the three S56 trigger kinds, spelled exactly.
func isUpdateTriggerKind(kind string) bool {
	switch kind {
	case "", deploymodels.VersionTriggerUserRequest, deploymodels.VersionTriggerMonitorAlert, deploymodels.VersionTriggerResearchExpiry:
		return true
	}
	return false
}

// hasUpdateControlCharacter reports whether text holds a control character that is not in allowed.
func hasUpdateControlCharacter(text string, allowed string) bool {
	for _, character := range text {
		if unicode.IsControl(character) && !strings.ContainsRune(allowed, character) {
			return true
		}
	}
	return false
}

// guardNoUpdateInProgress refuses to start while updates/current/update.json exists (R04).
func guardNoUpdateInProgress(record *monitormodels.UpdateRecord) error {
	if record == nil {
		return nil
	}
	return monitorerrors.NewErrUpdateInProgress(record.UpdateID, record.Status)
}

// guardDeploymentStatus needs one of the allowed deployment statuses (R05, R44).
func guardDeploymentStatus(deployment *deploymodels.Deployment, allowedStatuses []string) error {
	for _, allowedStatus := range allowedStatuses {
		if deployment.Status == allowedStatus {
			return nil
		}
	}
	return monitorerrors.NewErrUpdateNeedsLiveDeployment(deployment.Status)
}

// guardLiveSpecMatchesDeployment refuses a spec.yaml edited by hand after deploy (R06, R44).
func guardLiveSpecMatchesDeployment(liveSpecHash string, deployment *deploymodels.Deployment) error {
	if liveSpecHash == deployment.SpecHash {
		return nil
	}
	return monitorerrors.NewErrUpdateLiveMismatch(designmodels.DefaultSpecPath, monitorerrors.UpdateLiveSourceDeployment, liveSpecHash, deployment.SpecHash)
}

// guardLiveVersionMatchesDeployment refuses a live version whose meta.json is not what is deployed, which is what
// `forge rollback` after a promotion leaves; the message then points to --reinstall (R06).
func guardLiveVersionMatchesDeployment(live updateLiveState) error {
	if live.meta.SpecHash == live.deployment.SpecHash {
		return nil
	}
	metaPath := "versions/" + live.meta.Version + "/meta.json"
	return monitorerrors.NewErrUpdateLiveMismatch(monitorerrors.UpdateLiveSourceDeployment, metaPath, live.deployment.SpecHash, live.meta.SpecHash)
}

// guardUsablePlan refuses a plan with no change (R14) and a bump that is not patch, minor or major.
func guardUsablePlan(plan designmodels.ReverifyPlan) error {
	if plan.NoChanges {
		return monitorerrors.NewErrUpdateNoChange()
	}
	switch plan.Bump {
	case designmodels.VersionBumpPatch, designmodels.VersionBumpMinor, designmodels.VersionBumpMajor:
		return nil
	}
	return monitorerrors.NewErrUpdatePlanInvalid(fmt.Sprintf("bump %q is not patch, minor or major", plan.Bump))
}

// guardUpdateInCanary lets --check run only while the update is in its canary (R38).
func guardUpdateInCanary(record *monitormodels.UpdateRecord) error {
	if record.Status == monitormodels.UpdateStatusCanary {
		return nil
	}
	return monitorerrors.NewErrUpdateNotInCanary(record.Status)
}

// guardDeploymentRunsCandidate refuses --check when someone undeployed or deployed another spec (R32).
func guardDeploymentRunsCandidate(record *monitormodels.UpdateRecord, deployment *deploymodels.Deployment) error {
	if deployment.Status == deploymodels.DeploymentStatusUndeployed {
		return monitorerrors.NewErrUpdateDeploymentChanged(record.CandidateSpecHash, deploymodels.DeploymentStatusUndeployed)
	}
	if deployment.SpecHash != record.CandidateSpecHash {
		return monitorerrors.NewErrUpdateDeploymentChanged(record.CandidateSpecHash, deployment.SpecHash)
	}
	return nil
}

// updateTouchedLive reports whether an update in this status may have changed the live folders, so --abort must
// put the baseline back (R37).
func updateTouchedLive(status string) bool {
	return status == monitormodels.UpdateStatusCanary || status == monitormodels.UpdateStatusInstalling || status == monitormodels.UpdateStatusRecoveryFailed
}

// needsReacceptance applies S52's reaccept rule (D10): never → no; if_outputs_change → only when the shadow shows a
// difference; always, if_limit_tightened and anything unknown → yes.
func needsReacceptance(reaccept string, shadow *monitormodels.ShadowComparison) bool {
	switch reaccept {
	case designmodels.ReacceptNever:
		return false
	case designmodels.ReacceptIfOutputsChange:
		return shadow != nil && shadow.ExpectedDifferences+shadow.UnexpectedDifferences > 0
	}
	return true
}

// isConfirmYes accepts exactly one answer "yes"; anything else (including "y" or nothing) is a no.
func isConfirmYes(answer sharedmodels.Answer) bool {
	return len(answer.Values) == 1 && answer.Values[0] == sharedmodels.ConfirmAnswerYes
}

// regressionFixturePassed is R19: a fixture passes when it names a failed node and that node was removed by the
// change, or its L1 result in the candidate report is pass or warn. A fixture without a failed node fails closed.
func regressionFixturePassed(fixture *monitormodels.RegressionFixture, candidateSpec *designmodels.WorkflowSpec, report *verifymodels.VerifyReport) bool {
	if strings.TrimSpace(fixture.FailedNode) == "" {
		return false
	}
	if !build.SpecHasNode(candidateSpec, fixture.FailedNode) {
		return true
	}
	if report == nil {
		return false
	}
	for _, nodeResult := range report.Layers[verifymodels.LayerL1].Nodes {
		if nodeResult.ID == fixture.FailedNode {
			return nodeResult.Status == sharedmodels.CheckStatusPass || nodeResult.Status == sharedmodels.CheckStatusWarn
		}
	}
	return false
}

// updateProposal is the architect's structured output (spec §4.5 schema).
type updateProposal struct {
	SchemaVersion int                        `json:"schema_version"`
	Summary       string                     `json:"summary"`
	Spec          *designmodels.WorkflowSpec `json:"spec"`
}

// checkUpdateProposal checks one architect result in the R11 order and collects every problem. It returns the
// proposed spec, with its schema names corrected like a design's, and the line about the corrected names only when
// there is no problem.
func checkUpdateProposal(result types.AgentRunResult, liveSpecID string, specService types.SpecService) (*designmodels.WorkflowSpec, string, []string) {
	problems := []string{}
	if result.StopReason != coreadapters.StopReasonCompleted {
		problems = append(problems, "the run stopped: "+result.StopReason)
	}
	proposal, decodeProblem := decodeUpdateProposal(result.StructuredOutputJSON)
	if decodeProblem != "" {
		return nil, "", append(problems, decodeProblem)
	}
	if proposal.SchemaVersion != updateProposalSchemaVersion {
		problems = append(problems, "schema_version must be 1")
	}
	if strings.TrimSpace(proposal.Summary) == "" || utf8.RuneCountInString(proposal.Summary) > maxUpdateProposalSummaryRunes {
		problems = append(problems, "summary must be 1 to 600 characters")
	}
	if proposal.Spec == nil {
		return nil, "", append(problems, "spec is missing")
	}
	if proposal.Spec.ID != liveSpecID {
		problems = append(problems, fmt.Sprintf("spec id must stay %q", liveSpecID))
	}
	correctedSpec, schemaRenames, schemaNameProblems := design.NormalizeSchemaNames(proposal.Spec)
	for _, specProblem := range append(schemaNameProblems, specService.CheckSpec(correctedSpec)...) {
		problems = append(problems, "spec: "+specProblem.Path+": "+specProblem.Message)
	}
	if len(problems) > 0 {
		return nil, "", problems
	}
	return correctedSpec, design.DescribeSchemaRenames(schemaRenames), nil
}

// lintCandidateSpec lints the saved candidate spec.yaml and returns one line per lint error, because the build or
// the verification would refuse it later, after more paid work. Warnings do not stop an update: they come back as lines
// for the user. The error means the lint could not run.
func lintCandidateSpec(specLintService types.SpecLintService) ([]string, []string, error) {
	report, err := specLintService.LintSpec(designmodels.DefaultSpecPath)
	var lintFailed *designerrors.ErrLintFailed
	if err != nil && !errors.As(err, &lintFailed) {
		return nil, nil, err
	}
	problems := []string{}
	warnings := []string{}
	for _, finding := range report.Findings {
		if finding.Severity == designmodels.LintSeverityError {
			problems = append(problems, "lint: "+finding.RuleID+" "+finding.Path+": "+finding.Message)
		}
		if finding.Severity == designmodels.LintSeverityWarning {
			warnings = append(warnings, shared.LintWarningLine(finding))
		}
	}
	return problems, warnings, nil
}

// decodeUpdateProposal decodes the structured output strictly: present, at most 1 MiB, one object, no unknown
// field and nothing after it. It returns the problem text, or "" when the output decoded.
func decodeUpdateProposal(structuredOutput json.RawMessage) (updateProposal, string) {
	if len(bytes.TrimSpace(structuredOutput)) == 0 {
		return updateProposal{}, "no structured output"
	}
	if len(structuredOutput) > maxUpdateProposalBytes {
		return updateProposal{}, "structured output is larger than 1 MiB"
	}
	decoder := json.NewDecoder(bytes.NewReader(structuredOutput))
	decoder.DisallowUnknownFields()
	var proposal updateProposal
	if err := decoder.Decode(&proposal); err != nil {
		return updateProposal{}, "proposal is not valid JSON: " + err.Error()
	}
	var trailingValue json.RawMessage
	if err := decoder.Decode(&trailingValue); !errors.Is(err, io.EOF) {
		return updateProposal{}, "proposal is not valid JSON: there is data after the proposal object"
	}
	return proposal, ""
}

// limitUpdateProblems keeps at most 20 problems for ErrUpdateProposalInvalid (R12).
func limitUpdateProblems(problems []string) []string {
	if len(problems) <= maxUpdateProposalProblems {
		return problems
	}
	return problems[:maxUpdateProposalProblems]
}

// GuardWorkspaceInsideForgeDirectory refuses workspace folders that are blank, absolute or leave FORGE_DIR (D06), so
// a hand-edited update.json can never point the candidate services at a folder outside the Forge folder. The update
// service runs it before every OpenWorkspace, and the app's candidate factory runs it again for any other caller.
func GuardWorkspaceInsideForgeDirectory(workspace monitormodels.UpdateWorkspace) error {
	if !isFolderInsideForgeDirectory(workspace.ForgeDirectory) || !isFolderInsideForgeDirectory(workspace.ProjectDirectory) {
		return sharederrors.NewErrInvalidInput(updateWorkspaceField, updateWorkspaceOutsideMessage)
	}
	return nil
}

// isFolderInsideForgeDirectory is true for a relative folder that stays below FORGE_DIR and is not FORGE_DIR itself.
func isFolderInsideForgeDirectory(folder string) bool {
	return filepath.IsLocal(folder) && filepath.Clean(folder) != "."
}
