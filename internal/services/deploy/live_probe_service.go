package deploy

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"time"

	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
)

// The live read probe (spec S77, REQ-C18) makes the real read calls of the compiled workflow with the user's
// credentials, to confirm auth and scopes before deploy. node runs src/probe.ts, which refuses every write in its
// effect gate and prints one JSON report; Forge checks that report strictly and saves probes/<run-id>.json.

// LiveProbeTimeout is how long one probe may run. It is a constant, not an env var (06-contracts §4 lists none; Q02).
const LiveProbeTimeout = 120 * time.Second

// The files and arguments of a probe run.
const (
	liveProbeEntryFile          = "src/probe.ts"
	liveProbeConnectorsFile     = "connectors.json"
	liveProbeRunIDFlag          = "--run-id"
	liveProbeConnectorsFromFlag = "--connectors-from"
	liveProbeNodeFlag           = "--node"
	liveProbeLiveProjectFolder  = "." // the record's project_directory for the live project
)

// LiveProbeService runs the live read probe.
type LiveProbeService interface {
	// ProbeLive probes the live project's read nodes (`forge probe`, `forge deploy --probe`).
	ProbeLive(ctx context.Context, request requests.ProbeRequest) (*deploymodels.LiveProbeRecord, error)
	// ProbeWorkspace probes a workspace project (the update flow), with connectors from the live project.
	ProbeWorkspace(ctx context.Context, target deploymodels.LiveProbeTarget) (*deploymodels.LiveProbeRecord, error)
}

// LiveProbeDependencies are what the live probe service uses. None may be nil.
type LiveProbeDependencies struct {
	SpecService         design.SpecService // S05, live
	LiveProbeRepository deployrepositories.LiveProbeRepository
	NodeRunner          processadapters.NodeRunner       // S34
	ProjectFileStore    storage.FileStore                // live project root (src/probe.ts, connectors.json)
	ForgeFileStore      storage.FileStore                // FORGE_DIR root (workspace src/probe.ts)
	SecretScanner       shared.SecretScanner             // S13
	LookupEnvironment   func(name string) (string, bool) // os.LookupEnv in production
	// SecretEnvFileService adds the filled .env values to the probe's secrets and environment (feature 006). nil:
	// LookupEnvironment and Forge's own environment only.
	SecretEnvFileService build.SecretEnvFileService
	Logger               *slog.Logger
	CurrentTime          func() time.Time
	RandomSource         io.Reader // crypto/rand.Reader in production
}

// LiveProbeSettings are the absolute folders and the time limit of the live probe service.
type LiveProbeSettings struct {
	ForgeDirectory, ProjectDirectory string        // absolute
	Timeout                          time.Duration // LiveProbeTimeout in production
}

type liveProbeService struct {
	dependencies LiveProbeDependencies
	settings     LiveProbeSettings
}

// NewLiveProbeService creates a LiveProbeService. A nil dependency, a folder that is not absolute or a timeout of 0
// or less is ErrLiveProbeMisconfigured naming the first bad field (R21).
func NewLiveProbeService(dependencies LiveProbeDependencies, settings LiveProbeSettings) (LiveProbeService, error) {
	if badField := firstBadLiveProbeField(dependencies, settings); badField != "" {
		return nil, deployerrors.NewErrLiveProbeMisconfigured(badField)
	}
	return &liveProbeService{dependencies: dependencies, settings: settings}, nil
}

// liveProbePlan is one probe about to run: what is checked, where node runs, and what the record will say.
type liveProbePlan struct {
	trigger          string
	triggerDetail    string
	recordDirectory  string            // "." for the live project, the FORGE_DIR-relative workspace otherwise
	entryFileStore   storage.FileStore // where src/probe.ts must exist
	entryPath        string            // src/probe.ts, relative to entryFileStore
	runDirectory     string            // the absolute folder node runs in
	requestedNodeIDs []string          // empty = every read node
	secretNames      []string
}

// ProbeLive probes the live project: `forge probe` (trigger manual) and `forge deploy --probe` (trigger deploy).
func (service *liveProbeService) ProbeLive(ctx context.Context, request requests.ProbeRequest) (*deploymodels.LiveProbeRecord, error) {
	// 1. Check the shape of the request: trigger, node ids (R12).
	if err := request.Validate(); err != nil {
		return nil, err
	}
	// 2. Load the live spec; its errors come back unchanged (R13).
	spec, err := service.dependencies.SpecService.GetSpec(designmodels.DefaultSpecPath)
	if err != nil {
		return nil, err
	}
	// 3. Every requested node must be a read node of the spec (R13).
	if err := checkReadNodes(spec, request.NodeIDs); err != nil {
		return nil, err
	}
	// 4. Probe the live project, with the spec's secrets as the required names (R14–R19).
	return service.runProbe(ctx, liveProbePlan{
		trigger:          request.Trigger,
		recordDirectory:  liveProbeLiveProjectFolder,
		entryFileStore:   service.dependencies.ProjectFileStore,
		entryPath:        liveProbeEntryFile,
		runDirectory:     service.settings.ProjectDirectory,
		requestedNodeIDs: request.NodeIDs,
		secretNames:      spec.Secrets,
	})
}

// ProbeWorkspace probes a workspace project under FORGE_DIR (the update flow), with the live project's connectors (R20).
func (service *liveProbeService) ProbeWorkspace(ctx context.Context, target deploymodels.LiveProbeTarget) (*deploymodels.LiveProbeRecord, error) {
	// 1. The workspace must be a folder inside FORGE_DIR.
	if err := checkWorkspaceDirectory(target.WorkspaceProjectDirectory); err != nil {
		return nil, err
	}
	// 2. Probe it: its src/probe.ts is checked through the Forge store, node runs in <FORGE_DIR>/<workspace>.
	return service.runProbe(ctx, liveProbePlan{
		trigger:          target.Trigger,
		triggerDetail:    target.TriggerDetail,
		recordDirectory:  target.WorkspaceProjectDirectory,
		entryFileStore:   service.dependencies.ForgeFileStore,
		entryPath:        target.WorkspaceProjectDirectory + "/" + liveProbeEntryFile,
		runDirectory:     filepath.Join(service.settings.ForgeDirectory, target.WorkspaceProjectDirectory),
		requestedNodeIDs: target.NodeIDs,
		secretNames:      target.SecretNames,
	})
}

// runProbe is the probe itself: check, run node, accept the report, save the record, and pass or fail (R14–R19).
func (service *liveProbeService) runProbe(ctx context.Context, plan liveProbePlan) (*deploymodels.LiveProbeRecord, error) {
	// 1. Check the entry, connectors.json and every secret, in this order, before any node process (R14).
	if err := service.checkProbeEntry(plan); err != nil {
		return nil, err
	}
	if err := service.checkConnectorsFile(); err != nil {
		return nil, err
	}
	secrets, err := service.checkProbeSecrets(plan.secretNames)
	if err != nil {
		return nil, err
	}
	// 2. Make the run id the TypeScript runtime accepts (R15, D16).
	startedAt := service.dependencies.CurrentTime().UTC()
	runID, err := NewLiveRunID(startedAt, service.dependencies.RandomSource)
	if err != nil {
		service.dependencies.Logger.Error("could not make a live read probe run id", "error", err)
		return nil, err
	}
	service.dependencies.Logger.Info("live read probe started", "run_id", runID, "trigger", plan.trigger, "requested_nodes", len(plan.requestedNodeIDs))
	// 3. Run `node src/probe.ts` once (R15).
	result, err := service.dependencies.NodeRunner.Run(ctx, service.probeRunRequest(runID, plan, secrets.Variables))
	if err != nil {
		return nil, service.runnerFailure(ctx, runID, err)
	}
	result = redactProbeResult(result, secrets.SecretValues)
	// 4. Accept the report only when it is strict and consistent (R16).
	report, err := acceptLiveProbeReport(result, runID, plan.requestedNodeIDs, service.dependencies.SecretScanner)
	if err != nil {
		service.dependencies.Logger.Error("live read probe report refused", "run_id", runID, "error", err)
		return nil, err
	}
	// 5. Save probes/<run-id>.json (R17).
	record := newLiveProbeRecord(runID, plan, report, startedAt, service.dependencies.CurrentTime().UTC())
	if err := service.dependencies.LiveProbeRepository.SaveLiveProbe(record); err != nil {
		service.dependencies.Logger.Error("could not save the live read probe record", "run_id", runID, "error", err)
		return nil, deployerrors.NewErrSavingLiveProbe(err)
	}
	service.logProbeFinished(record)
	// 6. Only "passed" is a pass; every other status returns the record and ErrLiveProbeFailed (R18, D05).
	if record.Status != deploymodels.LiveProbeStatusPassed {
		return record, deployerrors.NewErrLiveProbeFailed(runID, record.Status, liveProbeProblems(record.Nodes))
	}
	return record, nil
}

// probeRunRequest is `node src/probe.ts --run-id <id> --connectors-from <live project> [--node <id>]…` (R15).
// Its environment is Forge's own plus the filled .env values; nil means Forge's own.
func (service *liveProbeService) probeRunRequest(runID string, plan liveProbePlan, environment []string) processadapters.NodeRunRequest {
	arguments := []string{liveProbeEntryFile, liveProbeRunIDFlag, runID, liveProbeConnectorsFromFlag, service.settings.ProjectDirectory}
	for _, nodeID := range plan.requestedNodeIDs {
		arguments = append(arguments, liveProbeNodeFlag, nodeID)
	}
	return processadapters.NodeRunRequest{
		Directory:   plan.runDirectory,
		Arguments:   arguments,
		Environment: environment, // so connectors find the user's secrets
		Timeout:     service.settings.Timeout,
	}
}

// redactProbeResult hides the filled .env values in what node printed, before the report is read and saved.
func redactProbeResult(result processadapters.NodeRunResult, secretValues []string) processadapters.NodeRunResult {
	result.Stdout = []byte(build.RedactSecretValues(string(result.Stdout), secretValues))
	result.Stderr = []byte(build.RedactSecretValues(string(result.Stderr), secretValues))
	return result
}

// runnerFailure turns a NodeRunner error into the typed error: cancelled, timed out, or node did not start (R16).
func (service *liveProbeService) runnerFailure(ctx context.Context, runID string, runError error) error {
	if ctx.Err() != nil {
		service.dependencies.Logger.Error("live read probe cancelled", "run_id", runID)
		return deployerrors.NewErrLiveProbeCancelled(runID)
	}
	reason := liveProbeReasonNodeNotStarted
	if errors.Is(runError, context.DeadlineExceeded) {
		reason = liveProbeReasonTimedOut
	}
	service.dependencies.Logger.Error("live read probe could not run", "run_id", runID, "reason", reason, "error", runError)
	return deployerrors.NewErrLiveProbeRunFailed(reason, "", runError)
}

// newLiveProbeRecord builds the record to save from an accepted report.
func newLiveProbeRecord(runID string, plan liveProbePlan, report liveProbeReport, startedAt time.Time, finishedAt time.Time) *deploymodels.LiveProbeRecord {
	return &deploymodels.LiveProbeRecord{
		SchemaVersion:    deploymodels.CurrentLiveProbeSchemaVersion,
		RunID:            runID,
		Trigger:          plan.trigger,
		TriggerDetail:    plan.triggerDetail,
		ProjectDirectory: plan.recordDirectory,
		SpecHash:         report.SpecHash,
		Version:          report.Version,
		Status:           report.Status,
		Nodes:            liveProbeNodeResultsOf(report.Nodes),
		StartedAt:        startedAt,
		FinishedAt:       finishedAt,
	}
}

// liveProbeNodeResultsOf copies the report's node lines into record node results; never nil.
func liveProbeNodeResultsOf(nodeReports []liveProbeNodeReport) []deploymodels.LiveProbeNodeResult {
	nodeResults := []deploymodels.LiveProbeNodeResult{}
	for _, nodeReport := range nodeReports {
		nodeResults = append(nodeResults, deploymodels.LiveProbeNodeResult{
			NodeID:              nodeReport.NodeID,
			Connector:           nodeReport.Connector,
			Operation:           nodeReport.Operation,
			Status:              nodeReport.Status,
			ErrorCode:           nodeReport.ErrorCode,
			HTTPStatus:          nodeReport.HTTPStatus,
			LatencyMilliseconds: nodeReport.LatencyMilliseconds,
		})
	}
	return nodeResults
}

// logProbeFinished writes the end line: run id, status and how many nodes got each status. Never a value (R19).
func (service *liveProbeService) logProbeFinished(record *deploymodels.LiveProbeRecord) {
	attributes := []any{shared.LogKeyRunID, record.RunID, "status", record.Status}
	for _, nodeStatus := range liveProbeNodeStatuses {
		count := 0
		for _, node := range record.Nodes {
			if node.Status == nodeStatus {
				count++
			}
		}
		attributes = append(attributes, nodeStatus, count)
	}
	service.dependencies.Logger.Info("live read probe finished", attributes...)
}

type probeCheckedDeployService struct {
	inner            DeployService
	liveProbeService LiveProbeService
}

// ProbeDeployService is S51's DeployService plus a Deploy that runs the live read probe first (D10).
type ProbeDeployService interface {
	DeployService
	// DeployWithProbe is `forge deploy --probe`: probe the live project, and deploy only when the probe passed.
	DeployWithProbe(ctx context.Context, target string) (*deploymodels.ProbedDeployment, error)
}

// NewProbeCheckedDeployService returns a DeployService that can run a live read probe before Deploy when asked.
func NewProbeCheckedDeployService(inner DeployService, liveProbeService LiveProbeService) ProbeDeployService {
	return &probeCheckedDeployService{inner: inner, liveProbeService: liveProbeService}
}

// DeployWithProbe probes the live project with trigger deploy, then deploys only after a passed probe (R24).
func (service *probeCheckedDeployService) DeployWithProbe(ctx context.Context, target string) (*deploymodels.ProbedDeployment, error) {
	// 1. Probe first; any probe error stops here, with the record when one was saved.
	record, err := service.liveProbeService.ProbeLive(ctx, requests.ProbeRequest{Trigger: deploymodels.LiveProbeTriggerDeploy})
	if err != nil {
		return &deploymodels.ProbedDeployment{Probe: record}, err
	}
	// 2. The probe passed: deploy once; a deploy error comes back unchanged with the probe record.
	deployment, err := service.inner.Deploy(ctx, target)
	return &deploymodels.ProbedDeployment{Probe: record, Deployment: deployment}, err
}

// Deploy goes straight to the inner service; only DeployWithProbe probes (R23).
func (service *probeCheckedDeployService) Deploy(ctx context.Context, target string) (*deploymodels.Deployment, error) {
	return service.inner.Deploy(ctx, target)
}

// Undeploy goes straight to the inner service.
func (service *probeCheckedDeployService) Undeploy(ctx context.Context) (*deploymodels.Deployment, error) {
	return service.inner.Undeploy(ctx)
}

// StartRun goes straight to the inner service.
func (service *probeCheckedDeployService) StartRun(ctx context.Context, scheduled bool) (deploymodels.RunOutcome, error) {
	return service.inner.StartRun(ctx, scheduled)
}

// DecideRun goes straight to the inner service.
func (service *probeCheckedDeployService) DecideRun(ctx context.Context, decision deploymodels.ApprovalDecision) (deploymodels.RunOutcome, error) {
	return service.inner.DecideRun(ctx, decision)
}
