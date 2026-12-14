package deploy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/shared"
)

// maxLiveProbeReportBytes is the longest report line Forge reads (R16).
const maxLiveProbeReportBytes = 1 << 20

// The reasons of ErrLiveProbeRunFailed (§4.5).
const (
	liveProbeReasonBadExit            = "bad_exit"
	liveProbeReasonBadReport          = "bad_report"
	liveProbeReasonInconsistentReport = "inconsistent_report"
	liveProbeReasonTimedOut           = "timed_out"
	liveProbeReasonNodeNotStarted     = "node_not_started"
)

// The stderr lines src/probe.ts writes start with this prefix; no other stderr text may reach a detail (R16).
const (
	liveProbeStderrPrefix        = "forge probe: "
	maxLiveProbeDetailCharacters = 200
)

// The exit codes src/probe.ts may end with when it printed a report (§4.3).
const (
	liveProbeExitPassed    = 0
	liveProbeExitNotPassed = 1
)

// The limits of a report line (§4.6) and of the problem list (R18).
const (
	lowestLiveProbeHTTPStatus  = 100
	highestLiveProbeHTTPStatus = 599
	maxLiveProbeProblems       = 10
)

// The field patterns of a report line (§4.6). A node id uses the spec's own design.NodeIDPattern (design/spec_service_guards.go).
var (
	liveProbeSpecHashPattern  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	liveProbeVersionPattern   = regexp.MustCompile(`^spec-[0-9a-f]{12}$`)
	liveProbeNamePattern      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)
	liveProbeErrorCodePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)
)

// liveProbeStatuses are the whole-probe statuses a report may hold.
var liveProbeStatuses = []string{deploymodels.LiveProbeStatusPassed, deploymodels.LiveProbeStatusFailed, deploymodels.LiveProbeStatusIncomplete, deploymodels.LiveProbeStatusNoReadNodes}

// liveProbeNodeStatuses are the node statuses a report may hold.
var liveProbeNodeStatuses = []string{deploymodels.LiveProbeNodeOK, deploymodels.LiveProbeNodeAuthFailed, deploymodels.LiveProbeNodeScopeMissing, deploymodels.LiveProbeNodeError, deploymodels.LiveProbeNodeSkipped, deploymodels.LiveProbeNodeWriteRefused}

// LiveProbeReport is the strict decode of the src/probe.ts JSON line (§4.6).
type LiveProbeReport struct {
	SchemaVersion int                   `json:"schema_version"`
	RunID         string                `json:"run_id"`
	SpecHash      string                `json:"spec_hash"`
	Version       string                `json:"version"`
	Status        string                `json:"status"`
	Nodes         []liveProbeNodeReport `json:"nodes"`
}

// liveProbeNodeReport is one node line of the report.
type liveProbeNodeReport struct {
	NodeID              string `json:"node_id"`
	Connector           string `json:"connector"`
	Operation           string `json:"operation"`
	Status              string `json:"status"`
	ErrorCode           string `json:"error_code"`
	HTTPStatus          int    `json:"http_status"`
	LatencyMilliseconds int64  `json:"latency_ms"`
}

// firstBadLiveProbeField returns the first nil dependency or bad setting, in struct order, or "" (R21).
func firstBadLiveProbeField(dependencies LiveProbeDependencies, settings LiveProbeSettings) string {
	checks := []struct {
		name string
		bad  bool
	}{
		{shared.DependencyNameSpecService, dependencies.SpecService == nil},
		{"LiveProbeRepository", dependencies.LiveProbeRepository == nil},
		{"NodeRunner", dependencies.NodeRunner == nil},
		{shared.DependencyNameProjectFileStore, dependencies.ProjectFileStore == nil},
		{"ForgeFileStore", dependencies.ForgeFileStore == nil},
		{"SecretScanner", dependencies.SecretScanner == nil},
		{"LookupEnvironment", dependencies.LookupEnvironment == nil},
		{shared.DependencyNameLogger, dependencies.Logger == nil},
		{"CurrentTime", dependencies.CurrentTime == nil},
		{"RandomSource", dependencies.RandomSource == nil},
		{"ForgeDirectory", !filepath.IsAbs(settings.ForgeDirectory)},
		{"ProjectDirectory", !filepath.IsAbs(settings.ProjectDirectory)},
		{"Timeout", settings.Timeout <= 0},
	}
	for _, check := range checks {
		if check.bad {
			return check.name
		}
	}
	return ""
}

// checkReadNodes refuses a requested node that is not in the spec, or is not a read node (R13).
func checkReadNodes(spec *designmodels.WorkflowSpec, nodeIDs []string) error {
	for _, nodeID := range nodeIDs {
		node, found := findLiveProbeSpecNode(spec, nodeID)
		if !found {
			return sharederrors.NewErrInvalidInput("node", fmt.Sprintf("no node %q in spec.yaml", nodeID))
		}
		if !IsLiveProbeReadNode(node) {
			return sharederrors.NewErrInvalidInput("node", fmt.Sprintf("node %q has effects %s; the live read probe runs read nodes only", nodeID, node.Effects))
		}
	}
	return nil
}

// findLiveProbeSpecNode returns the spec node with this id.
func findLiveProbeSpecNode(spec *designmodels.WorkflowSpec, nodeID string) (designmodels.SpecNode, bool) {
	for _, node := range spec.Nodes {
		if node.ID == nodeID {
			return node, true
		}
	}
	return designmodels.SpecNode{}, false
}

// IsLiveProbeReadNode reports whether a node is an action with effects read and a connector (D01).
func IsLiveProbeReadNode(node designmodels.SpecNode) bool {
	return node.Kind == designmodels.NodeKindAction && node.Effects == designmodels.NodeEffectRead && strings.TrimSpace(node.Uses) != ""
}

// checkWorkspaceDirectory refuses a workspace folder that is not a local relative path inside FORGE_DIR (R20).
func checkWorkspaceDirectory(workspaceDirectory string) error {
	if !filepath.IsLocal(workspaceDirectory) {
		return sharederrors.NewErrInvalidInput("project_directory", fmt.Sprintf("%q must be a folder inside the Forge folder", workspaceDirectory))
	}
	return nil
}

// checkProbeEntry refuses a project without src/probe.ts: it was compiled before the probe existed (R14).
func (service *liveProbeService) checkProbeEntry(plan liveProbePlan) error {
	found, err := plan.entryFileStore.FileExists(plan.entryPath)
	if err != nil {
		service.dependencies.Logger.Error("could not look for the probe entry", "error", err)
		return deployerrors.NewErrCheckingLiveProbeFile(plan.entryPath, err)
	}
	if !found {
		return deployerrors.NewErrLiveProbeEntryNotFound(plan.runDirectory)
	}
	return nil
}

// checkConnectorsFile refuses a live project without connectors.json: connectors start the way live runs do (D07).
func (service *liveProbeService) checkConnectorsFile() error {
	found, err := service.dependencies.ProjectFileStore.FileExists(liveProbeConnectorsFile)
	if err != nil {
		service.dependencies.Logger.Error("could not look for connectors.json", "error", err)
		return deployerrors.NewErrCheckingLiveProbeFile(liveProbeConnectorsFile, err)
	}
	if !found {
		return deployerrors.NewErrLiveProbeConnectorsNotFound(service.settings.ProjectDirectory)
	}
	return nil
}

// checkProbeSecrets loads the probe's secret environment and refuses when a required secret is unset or blank
// there, naming the missing ones sorted, once each. A value is read only to test that it is not blank; it is never
// kept in a record, logged or printed (R14, D08). shared.ContainsUpdateText is a plain "does this list hold this
// text" helper; the probe reuses it.
func (service *liveProbeService) checkProbeSecrets(secretNames []string) (buildmodels.SecretEnvironment, error) {
	secrets, err := service.loadProbeSecrets()
	if err != nil {
		return buildmodels.SecretEnvironment{}, err
	}
	missingNames := []string{}
	for _, name := range secretNames {
		value, found := service.lookupProbeSecret(secrets, name)
		if found && strings.TrimSpace(value) != "" {
			continue
		}
		if !shared.ContainsUpdateText(missingNames, name) {
			missingNames = append(missingNames, name)
		}
	}
	if len(missingNames) == 0 {
		return secrets, nil
	}
	sort.Strings(missingNames)
	return buildmodels.SecretEnvironment{}, deployerrors.NewErrLiveProbeSecretMissing(missingNames)
}

// loadProbeSecrets is Forge's environment plus the filled .env values, or nothing (Forge's own environment) without
// the secret service.
func (service *liveProbeService) loadProbeSecrets() (buildmodels.SecretEnvironment, error) {
	if service.dependencies.SecretEnvFileService == nil {
		return buildmodels.SecretEnvironment{}, nil
	}
	return service.dependencies.SecretEnvFileService.SecretEnvironment()
}

// lookupProbeSecret finds name in the loaded secret environment, the last entry winning as it does for a child
// process; without the secret service it asks LookupEnvironment.
func (service *liveProbeService) lookupProbeSecret(secrets buildmodels.SecretEnvironment, name string) (string, bool) {
	if service.dependencies.SecretEnvFileService == nil {
		return service.dependencies.LookupEnvironment(name)
	}
	value, found := "", false
	for _, variable := range secrets.Variables {
		variableName, variableValue, _ := strings.Cut(variable, "=")
		if variableName == name {
			value, found = variableValue, true
		}
	}
	return value, found
}

// acceptLiveProbeReport accepts a run's report only when the exit code, the line and the status all agree (R16).
// The detail of a refusal is the last redacted `forge probe: ` stderr line, never any other stderr text.
func acceptLiveProbeReport(result processadapters.NodeRunResult, runID string, requestedNodeIDs []string, scanner shared.SecretScanner) (LiveProbeReport, error) {
	detail := lastStderrLine(result.Stderr, scanner)
	if result.ExitCode != liveProbeExitPassed && result.ExitCode != liveProbeExitNotPassed {
		return LiveProbeReport{}, deployerrors.NewErrLiveProbeRunFailed(liveProbeReasonBadExit, detail, nil)
	}
	report, err := DecodeLiveProbeReport(result.Stdout, runID, requestedNodeIDs)
	if err != nil {
		return LiveProbeReport{}, withLiveProbeDetail(err, detail)
	}
	passed := report.Status == deploymodels.LiveProbeStatusPassed
	if passed != (result.ExitCode == liveProbeExitPassed) {
		return LiveProbeReport{}, deployerrors.NewErrLiveProbeRunFailed(liveProbeReasonInconsistentReport, detail, nil)
	}
	return report, nil
}

// withLiveProbeDetail adds the stderr detail to a refusal from decodeLiveProbeReport.
func withLiveProbeDetail(err error, detail string) error {
	var runFailedError *deployerrors.ErrLiveProbeRunFailed
	if errors.As(err, &runFailedError) {
		runFailedError.Detail = detail
	}
	return err
}

// DecodeLiveProbeReport decodes the first stdout line strictly and checks every field and the status (R16, §4.6).
// A refusal is ErrLiveProbeRunFailed bad_report or inconsistent_report with an empty detail; it never repeats stdout.
func DecodeLiveProbeReport(stdout []byte, runID string, requestedNodeIDs []string) (LiveProbeReport, error) {
	firstLine, rest, _ := bytes.Cut(stdout, []byte("\n"))
	if len(firstLine) > maxLiveProbeReportBytes || len(bytes.TrimSpace(rest)) != 0 {
		return LiveProbeReport{}, badLiveProbeReport()
	}
	decoder := json.NewDecoder(bytes.NewReader(firstLine))
	decoder.DisallowUnknownFields()
	var report LiveProbeReport
	if err := decoder.Decode(&report); err != nil {
		return LiveProbeReport{}, badLiveProbeReport()
	}
	if len(bytes.TrimSpace(firstLine[decoder.InputOffset():])) != 0 {
		return LiveProbeReport{}, badLiveProbeReport()
	}
	if !isValidLiveProbeReport(report, runID, requestedNodeIDs) {
		return LiveProbeReport{}, badLiveProbeReport()
	}
	if OverallLiveProbeStatus(liveProbeNodeResultsOf(report.Nodes)) != report.Status {
		return LiveProbeReport{}, deployerrors.NewErrLiveProbeRunFailed(liveProbeReasonInconsistentReport, "", nil)
	}
	return report, nil
}

// badLiveProbeReport is the refusal of a report that is not the §4.6 shape.
func badLiveProbeReport() error {
	return deployerrors.NewErrLiveProbeRunFailed(liveProbeReasonBadReport, "", nil)
}

// isValidLiveProbeReport checks the header fields and every node line against §4.6.
func isValidLiveProbeReport(report LiveProbeReport, runID string, requestedNodeIDs []string) bool {
	if !isValidLiveProbeHeader(report, runID) {
		return false
	}
	seenNodeIDs := []string{}
	for _, node := range report.Nodes {
		if !isValidLiveProbeNodeReport(node) || shared.ContainsUpdateText(seenNodeIDs, node.NodeID) {
			return false
		}
		if len(requestedNodeIDs) > 0 && !shared.ContainsUpdateText(requestedNodeIDs, node.NodeID) {
			return false
		}
		seenNodeIDs = append(seenNodeIDs, node.NodeID)
	}
	return true
}

// isValidLiveProbeHeader checks the schema version, run id, spec hash, version and status of a report.
func isValidLiveProbeHeader(report LiveProbeReport, runID string) bool {
	return report.SchemaVersion == deploymodels.CurrentLiveProbeSchemaVersion && report.RunID == runID &&
		liveProbeSpecHashPattern.MatchString(report.SpecHash) && liveProbeVersionPattern.MatchString(report.Version) &&
		shared.ContainsUpdateText(liveProbeStatuses, report.Status) && report.Nodes != nil
}

// isValidLiveProbeNodeReport checks one node line: patterns, ranges, and an error code exactly when not ok.
func isValidLiveProbeNodeReport(node liveProbeNodeReport) bool {
	namesValid := design.NodeIDPattern.MatchString(node.NodeID) && liveProbeNamePattern.MatchString(node.Connector) &&
		liveProbeNamePattern.MatchString(node.Operation) && shared.ContainsUpdateText(liveProbeNodeStatuses, node.Status)
	if !namesValid || node.LatencyMilliseconds < 0 {
		return false
	}
	if !isValidLiveProbeHTTPStatus(node.HTTPStatus) {
		return false
	}
	if node.ErrorCode != "" && !liveProbeErrorCodePattern.MatchString(node.ErrorCode) {
		return false
	}
	isOK := node.Status == deploymodels.LiveProbeNodeOK
	return isOK == (node.ErrorCode == "")
}

// OverallLiveProbeStatus is R08 in Go: nothing probed, or anything unknown, is never a pass (D05).
func OverallLiveProbeStatus(nodes []deploymodels.LiveProbeNodeResult) string {
	if len(nodes) == 0 {
		return deploymodels.LiveProbeStatusNoReadNodes
	}
	anySkipped := false
	for _, node := range nodes {
		if node.Status == deploymodels.LiveProbeNodeSkipped {
			anySkipped = true
			continue
		}
		if node.Status != deploymodels.LiveProbeNodeOK {
			return deploymodels.LiveProbeStatusFailed
		}
	}
	if anySkipped {
		return deploymodels.LiveProbeStatusIncomplete
	}
	return deploymodels.LiveProbeStatusPassed
}

// lastStderrLine returns the last `forge probe: ` stderr line, cut to 200 characters and redacted, or "".
// Other stderr lines (Node, an MCP server) may hold connector data, so they are never returned (R16, R32).
func lastStderrLine(stderr []byte, scanner shared.SecretScanner) string {
	lines := strings.Split(string(stderr), "\n")
	for index := len(lines) - 1; index >= 0; index-- {
		line := strings.TrimRight(lines[index], "\r")
		if strings.HasPrefix(line, liveProbeStderrPrefix) {
			return shared.RedactText(cutToCharacters(line, maxLiveProbeDetailCharacters), scanner)
		}
	}
	return ""
}

// cutToCharacters keeps at most maxCharacters runes of valid UTF-8.
func cutToCharacters(text string, maxCharacters int) string {
	text = strings.ToValidUTF8(text, "")
	if utf8.RuneCountInString(text) <= maxCharacters {
		return text
	}
	return string([]rune(text)[:maxCharacters])
}

// liveProbeProblems lists the nodes that are not ok as `<node> <status> (<error_code>[ <http_status>])`, at most 10,
// then `… and <n> more` (R18).
func liveProbeProblems(nodes []deploymodels.LiveProbeNodeResult) []string {
	problems := []string{}
	moreCount := 0
	for _, node := range nodes {
		if node.Status == deploymodels.LiveProbeNodeOK {
			continue
		}
		if len(problems) == maxLiveProbeProblems {
			moreCount++
			continue
		}
		problems = append(problems, liveProbeProblem(node))
	}
	if moreCount > 0 {
		problems = append(problems, fmt.Sprintf("… and %d more", moreCount))
	}
	return problems
}

// liveProbeProblem is one problem line, for example `fetch_mentions scope_missing (unauthorized 403)`.
func liveProbeProblem(node deploymodels.LiveProbeNodeResult) string {
	reason := node.ErrorCode
	if node.HTTPStatus != 0 {
		reason = fmt.Sprintf("%s %d", node.ErrorCode, node.HTTPStatus)
	}
	return fmt.Sprintf("%s %s (%s)", node.NodeID, node.Status, reason)
}

// isValidLiveProbeHTTPStatus allows no status at all (0) or a status in the HTTP range.
func isValidLiveProbeHTTPStatus(httpStatus int) bool {
	if httpStatus == 0 {
		return true
	}
	return httpStatus >= lowestLiveProbeHTTPStatus && httpStatus <= highestLiveProbeHTTPStatus
}
