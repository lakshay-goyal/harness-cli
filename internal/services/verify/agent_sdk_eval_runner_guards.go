package verify

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"

	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Reasons of ErrAgentEvalInvalid (S58 §4.9).
const (
	agentEvalNodeReason          = "node must be an agent node"
	agentEvalRunIDPrefixReason   = "run_id must start with agent-eval-"
	agentEvalRunIDCharsReason    = "run_id may hold only A-Z, a-z, 0-9, _ and -"
	agentEvalRunIDLengthReason   = "run_id must be at most 200 bytes"
	agentEvalCaseIDReason        = "case_id must not be blank"
	agentEvalCaseInputReason     = "case_input must be a JSON object"
	agentEvalRunIDCharacterRange = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_-"
)

// checkAgentEvalDependencies returns ErrAgentEvalMisconfigured naming the first missing dependency, in field order (R31).
func checkAgentEvalDependencies(dependencies types.AgentSDKEvalRunnerDependencies) error {
	checks := []struct {
		name      string
		isMissing bool
	}{
		{"TemplateFiles", dependencies.TemplateFiles == nil},
		{"HashSpec", dependencies.HashSpec == nil},
		{"NodeRunner", dependencies.NodeRunner == nil},
		{"EventRepository", dependencies.EventRepository == nil},
		{shared.DependencyNameProjectFileStore, dependencies.ProjectFileStore == nil},
		{"SandboxDirectory", !isAbsoluteDirectory(dependencies.SandboxDirectory)},
		{"FixturesDirectory", !isAbsoluteDirectory(dependencies.FixturesDirectory)},
		{"SDKModulesDirectory", !isAbsoluteDirectory(dependencies.SDKModulesDirectory)},
		{"LoginService", dependencies.LoginService == nil},
		{"RunCostService", dependencies.RunCostService == nil},
	}
	for _, check := range checks {
		if check.isMissing {
			return verifyerrors.NewErrAgentEvalMisconfigured(check.name)
		}
	}
	return nil
}

// isAbsoluteDirectory reports whether the text is a non-blank absolute path.
func isAbsoluteDirectory(directory string) bool {
	return strings.TrimSpace(directory) != "" && filepath.IsAbs(directory)
}

// CheckAgentEvalRequest checks the node, the run id, the case id and the case input (R32).
func CheckAgentEvalRequest(node designmodels.SpecNode, runID string, caseID string, caseInput json.RawMessage) error {
	if node.Kind != designmodels.NodeKindAgent {
		return verifyerrors.NewErrAgentEvalInvalid("node", agentEvalNodeReason)
	}
	if err := checkAgentEvalRunID(runID); err != nil {
		return err
	}
	if strings.TrimSpace(caseID) == "" {
		return verifyerrors.NewErrAgentEvalInvalid("case_id", agentEvalCaseIDReason)
	}
	return checkAgentEvalCaseInput(caseInput)
}

// checkAgentEvalRunID accepts agent-eval-<one or more of A-Z a-z 0-9 _ ->, at most 200 bytes.
func checkAgentEvalRunID(runID string) error {
	suffix, hasPrefix := strings.CutPrefix(runID, agentEvalRunIDPrefix)
	if !hasPrefix {
		return verifyerrors.NewErrAgentEvalInvalid("run_id", agentEvalRunIDPrefixReason)
	}
	if len(runID) > maxAgentEvalRunIDLength {
		return verifyerrors.NewErrAgentEvalInvalid("run_id", agentEvalRunIDLengthReason)
	}
	if suffix == "" || strings.Trim(suffix, agentEvalRunIDCharacterRange) != "" {
		return verifyerrors.NewErrAgentEvalInvalid("run_id", agentEvalRunIDCharsReason)
	}
	return nil
}

// checkAgentEvalCaseInput accepts a JSON object and nothing else (not null, not an array).
func checkAgentEvalCaseInput(caseInput json.RawMessage) error {
	trimmedInput := bytes.TrimSpace(caseInput)
	if len(trimmedInput) == 0 || trimmedInput[0] != '{' {
		return verifyerrors.NewErrAgentEvalInvalid("case_input", agentEvalCaseInputReason)
	}
	var decoded map[string]json.RawMessage
	if err := json.Unmarshal(trimmedInput, &decoded); err != nil {
		return verifyerrors.NewErrAgentEvalInvalid("case_input", agentEvalCaseInputReason)
	}
	return nil
}
