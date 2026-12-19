package types

import "context"

// N8nContainerRun is what one temporary n8n container call did. Available is false when the pinned image or
// docker is absent; the reason says why, and the caller records "not checked: <reason>", never passed.
type N8nContainerRun struct {
	Available         bool
	UnavailableReason string
	ExitCode          int
	Stdout            []byte
	Stderr            []byte
	RunExitCodes      []int            // one per workflow execution of ExecuteWorkflow
	Runs              []map[string]any // optional structured outputs, one per execution
}

// N8nContainerRunner is the optional check tool: a pinned n8n container with a temporary folder and no internet.
// It is never Forge's production runtime; the user activates workflow.json in their own n8n.
type N8nContainerRunner interface {
	ImportWorkflow(ctx context.Context, workflowJSON []byte) (N8nContainerRun, error)
	ExecuteWorkflow(ctx context.Context, workflowJSON []byte, runs int) (N8nContainerRun, error)
}

// N8nImageInstaller finds out whether the pinned n8n image is on this computer and downloads it. Only a person's
// yes starts a download: the check runs offline and never pulls by itself.
type N8nImageInstaller interface {
	// ImageName is the pinned image, for example n8nio/n8n:2.50.14.
	ImageName() string
	// ImageMissing reports true when docker is installed and the pinned image is not on this computer.
	ImageMissing(ctx context.Context) bool
	// PullImage downloads the pinned image.
	PullImage(ctx context.Context) error
}
