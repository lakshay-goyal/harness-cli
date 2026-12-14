package types

import (
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
)

// LiveProbeRepository saves and loads live read probe records (probes/<run-id>.json, spec S77 §4.7).
type LiveProbeRepository interface {
	// SaveLiveProbe writes probes/<run-id>.json atomically, as 2-space JSON with a final newline.
	SaveLiveProbe(record *deploymodels.LiveProbeRecord) error
	// FindLiveProbe returns the record: fs.ErrNotExist when missing, ErrLiveProbeRecordCorrupt for bad JSON or a
	// missing schema_version, ErrUnsupportedLiveProbeVersion for a newer version.
	FindLiveProbe(runID string) (*deploymodels.LiveProbeRecord, error)
	// LiveProbePath returns "probes/<run-id>.json", relative to the Forge folder.
	LiveProbePath(runID string) string
}

// DeploymentRepository saves and loads deploy/deployment.json.
type DeploymentRepository interface {
	SaveDeployment(deployment *deploymodels.Deployment) error
	// FindDeployment returns an fs.ErrNotExist error when nothing was ever deployed.
	FindDeployment() (*deploymodels.Deployment, error)
	// StorageLocation says where the deployment is kept (used in error messages).
	StorageLocation() string
}

// RunRepository appends to the run index and reads what the runtime wrote for each run.
type RunRepository interface {
	AppendRunIndexEntry(entry deploymodels.RunIndexEntry) error
	// ListRunIndexEntries returns every index line in file order; a missing index is empty.
	ListRunIndexEntries() ([]deploymodels.RunIndexEntry, error)
	// FindRuntimeRunRecord returns an fs.ErrNotExist error when runs/<id>/run.json is missing.
	FindRuntimeRunRecord(runID string) (*deploymodels.RuntimeRunRecord, error)
	// FindTraceSpans returns the run's trace lines; a missing trace is empty.
	FindTraceSpans(runID string) ([]deploymodels.TraceSpan, error)
	AppendRunOutput(runID string, text string) error
	// FindRunOutput returns runs/<id>/output.log; a missing file is "".
	FindRunOutput(runID string) (string, error)
}

// ApprovalRepository loads and saves approvals/<run-id>.json.
type ApprovalRepository interface {
	// FindApprovalFile returns an fs.ErrNotExist error when the run asked for no approval.
	FindApprovalFile(runID string) (*deploymodels.ApprovalFile, error)
	// SaveApprovalFile writes the file atomically with the entries sorted by node_id.
	SaveApprovalFile(file *deploymodels.ApprovalFile) error
	// ListApprovalRunIDs returns the run ids of every *.json file in approvals/, sorted.
	ListApprovalRunIDs() ([]string, error)
}

// VersionRepository reads the working files a version is made from and keeps the version store.
// Raw store and decode errors are returned unchanged; fs.ErrNotExist marks a missing file.
type VersionRepository interface {
	// ReadSpecSource reads the working spec from the forge folder.
	ReadSpecSource(specPath string) ([]byte, error)
	// ReadReportSource reads the working verify report from the forge folder.
	ReadReportSource(reportPath string) ([]byte, error)
	// ReadLockSource reads forge.lock from the project root; a missing lock gives nil, false, nil.
	ReadLockSource() (data []byte, found bool, err error)
	// ReadPromptSources reads every file directly in the project's prompts/ folder as "prompts/<name>".
	ReadPromptSources() ([]deploymodels.VersionSourceFile, error)
	// WriteVersionFile writes one file under versions/<version>/.
	WriteVersionFile(version string, relativePath string, data []byte) error
	// ReadVersionFile reads one file under versions/<version>/.
	ReadVersionFile(version string, relativePath string) ([]byte, error)
	// SaveVersionDiff writes versions/<version>/diff.json as two-space indented JSON.
	SaveVersionDiff(version string, diff designmodels.SpecDiff) error
	// VersionMetaExists reports whether versions/<version>/meta.json exists.
	VersionMetaExists(version string) (bool, error)
	// FindVersionMeta reads versions/<version>/meta.json; a missing file gives fs.ErrNotExist.
	FindVersionMeta(version string) (*deploymodels.WorkflowVersionMeta, error)
	// SaveVersionMeta writes versions/<meta.Version>/meta.json.
	SaveVersionMeta(meta *deploymodels.WorkflowVersionMeta) error
	// FindVersionIndex reads versions/index.json; a missing file gives an empty version-1 index.
	FindVersionIndex() (*deploymodels.VersionIndex, error)
	// SaveVersionIndex writes versions/index.json.
	SaveVersionIndex(index *deploymodels.VersionIndex) error
	// FindLivePointer reads versions/live.json; a missing file gives nil, nil.
	FindLivePointer() (*deploymodels.LiveVersionPointer, error)
	// SaveLivePointer rewrites versions/live.json whole (the store writes atomically).
	SaveLivePointer(pointer *deploymodels.LiveVersionPointer) error
	// VersionFilePath is the forge-folder path "versions/<version>/<relativePath>".
	VersionFilePath(version string, relativePath string) string
	// StorageLocation is the forge store root plus "/" plus the path (used in history and messages).
	StorageLocation(relativePath string) string
}
