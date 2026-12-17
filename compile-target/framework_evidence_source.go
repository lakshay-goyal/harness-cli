package compiletarget

import (
	"harness_cli/internal/services/intake"
	"harness_cli/internal/types"
)

// FrameworkEvidenceDependencies is what the evidence source reads. STUB for the red tests of slice 5.
type FrameworkEvidenceDependencies struct {
	ProjectStore         types.FileStore            // the project folder: package.json, src/, exports/<framework>/
	SignedFramework      func() (string, error)     // the framework of the signed contract
	SpecHash             func() (string, error)     // the hash of the current spec.yaml
	DeploymentRepository types.DeploymentRepository // deployment.json; nothing deployed gives fs.ErrNotExist
}

// NewFrameworkEvidenceSource builds the source that reads the product itself.
func NewFrameworkEvidenceSource(_ FrameworkEvidenceDependencies) intake.FrameworkEvidenceSource {
	return emptyEvidenceSource{}
}

type emptyEvidenceSource struct{}

func (emptyEvidenceSource) CollectFrameworkEvidence(string, string) (intake.FrameworkEvidenceBatch, error) {
	return intake.FrameworkEvidenceBatch{}, nil
}
