package compiletarget

import (
	"context"
	"errors"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/types"
)

type nodeVersionChecker struct {
	nodeRunner types.NodeRunner
}

// NewNodeVersionChecker returns the setup check's node --version check using the existing version rule.
func NewNodeVersionChecker(nodeRunner types.NodeRunner) types.NodeVersionChecker {
	return nodeVersionChecker{nodeRunner: nodeRunner}
}

// CheckNodeVersion runs node --version and applies GuardNodeVersion.
func (checker nodeVersionChecker) CheckNodeVersion(ctx context.Context) (string, error) {
	versionText, err := checker.nodeRunner.CheckVersion(ctx)
	if err != nil {
		var unreadableError *builderrors.ErrNodeVersionUnreadable
		if errors.As(err, &unreadableError) || IsContextError(err) {
			return "", err
		}
		return "", builderrors.NewErrNodeNotInstalled(nodeProgramNameOf(err), err)
	}
	if err := GuardNodeVersion(DefaultNodeProgramName, versionText); err != nil {
		return versionText, err
	}
	return versionText, nil
}
