package bench

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sort"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/config"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/types"
)

// The fixed values of one bench task's child process (spec S67 §4.3).
const (
	BenchStopAfterPhase      = "simulate"
	benchMaxOutputBytes      = 16 * 1024 * 1024
	benchRedactedText        = "[redacted]"
	benchMinimumSecretLength = 8
)

// The variables the runner sets for every child; they always win over the parent's values.
const (
	benchForgeDirectoryVariable   = "FORGE_DIR"
	benchProjectDirectoryVariable = "FORGE_PROJECT_DIR"
	benchDeployerVariable         = "FORGE_DEPLOYER"
	benchTemporaryFolderVariable  = "TMPDIR"
	benchFakeDeployer             = "fake"
)

// BenchPassThroughVariables are the only parent variables a task's child process may see.
var BenchPassThroughVariables = []string{
	"PATH", "HOME", "USER", "LOGNAME", "LANG", "LC_ALL", "TZ",
	"ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL", "OPENAI_API_KEY", "CODEX_HOME",
	"FORGE_LOG_LEVEL", "FORGE_CORE", "FORGE_CORE_SCRIPT", "FORGE_BUILDER_MODEL", "FORGE_HELPER_MODEL",
	"FORGE_SIDECAR_HOME", "FORGE_SIDECAR_TIMEOUT", "FORGE_JUDGE", "FORGE_CODEX_COMMAND",
	"FORGE_JUDGE_FALLBACK_MODEL", "FORGE_NODE_COMMAND", "FORGE_EVAL_LLM_FIXTURE",
	"FORGE_FIX_MAX_TRIES", "FORGE_FIX_TOKEN_BUDGET",
}

// BenchPathVariables hold paths; a relative value is made absolute against the project folder.
var BenchPathVariables = []string{"FORGE_CORE_SCRIPT", "FORGE_SIDECAR_HOME", "FORGE_EVAL_LLM_FIXTURE", "CODEX_HOME"}

// BenchSecretVariables hold secrets; their values are scrubbed from saved output.
var BenchSecretVariables = []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY"}

// PlanBenchWorkspace computes a task's folders. projectDirectory is absolute.
func PlanBenchWorkspace(projectDirectory string, outputDirectory string, runID string, taskID string) types.BenchWorkspace {
	taskFolderRelative := benchrepositories.BenchTaskFolder(outputDirectory, runID, taskID)
	taskFolder := filepath.Join(projectDirectory, filepath.FromSlash(taskFolderRelative))
	workspaceFolder := filepath.Join(taskFolder, benchrepositories.BenchWorkspaceFolderName)
	return types.BenchWorkspace{
		TaskFolderRelative: taskFolderRelative,
		TaskFolder:         taskFolder,
		WorkspaceFolder:    workspaceFolder,
		ForgeFolder:        filepath.Join(workspaceFolder, benchrepositories.BenchForgeFolderName),
		TemporaryFolder:    filepath.Join(taskFolder, benchrepositories.BenchTemporaryFolderName),
		ForgeHomeFolder:    filepath.Join(taskFolder, benchrepositories.BenchForgeHomeFolderName),
		PersonaPath:        filepath.Join(taskFolder, benchrepositories.BenchPersonaFileName),
	}
}

// BuildBenchEnvironment returns the child's sorted, never-nil environment (R15).
func BuildBenchEnvironment(baseEnvironment []string, projectDirectory string, workspace types.BenchWorkspace) []string {
	// 1. Read the parent's variables; a malformed entry is dropped and the last duplicate wins.
	parentValues := benchEnvironmentValues(baseEnvironment)

	// 2. Copy only the allowlisted names that are set, making relative paths absolute.
	childValues := map[string]string{}
	for _, name := range BenchPassThroughVariables {
		value, isSet := parentValues[name]
		if !isSet {
			continue
		}
		if benchIsPathVariable(name) && value != "" && !filepath.IsAbs(value) {
			value = filepath.Join(projectDirectory, value)
		}
		childValues[name] = value
	}

	// 3. Set the task's own folders last, so they always win. The child is started by the harness, so it gets the
	// internal command switch that registers `forge exec` for it and no user process.
	childValues[benchForgeDirectoryVariable] = workspace.ForgeFolder
	childValues[benchProjectDirectoryVariable] = workspace.WorkspaceFolder
	childValues[benchDeployerVariable] = benchFakeDeployer
	childValues[benchTemporaryFolderVariable] = workspace.TemporaryFolder
	// Its own Forge home: a shared one would let a task reuse the research answers another task paid for.
	childValues[config.ForgeHomeEnvName] = workspace.ForgeHomeFolder
	childValues[config.InternalCommandsEnvName] = config.InternalCommandsEnvValue

	// 4. Return "NAME=value" entries sorted by name.
	names := []string{}
	for name := range childValues {
		names = append(names, name)
	}
	sort.Strings(names)
	environment := []string{}
	for _, name := range names {
		environment = append(environment, name+"="+childValues[name])
	}
	return environment
}

// benchEnvironmentValues turns "NAME=value" entries into a map, skipping entries without a name or "=".
func benchEnvironmentValues(environment []string) map[string]string {
	values := map[string]string{}
	for _, entry := range environment {
		name, value, hasEqualsSign := strings.Cut(entry, "=")
		if !hasEqualsSign || name == "" {
			continue
		}
		values[name] = value
	}
	return values
}

// benchIsPathVariable reports whether the variable holds a path.
func benchIsPathVariable(name string) bool {
	for _, pathName := range BenchPathVariables {
		if pathName == name {
			return true
		}
	}
	return false
}

// BuildBenchExecCommand returns the argv of R14. The goal goes after "--", so a goal starting with "-" is no flag.
func BuildBenchExecCommand(binaryPath string, workspace types.BenchWorkspace, request string) []string {
	return []string{binaryPath, "exec", "--json", "--persona", workspace.PersonaPath, "--stop-after", BenchStopAfterPhase, "--", request}
}

// RedactBenchOutput replaces each secret value (≥ 8 bytes) found in environment with "[redacted]".
// Longer secrets are replaced first, so a secret that holds another one is replaced whole.
func RedactBenchOutput(output []byte, environment []string) []byte {
	environmentValues := benchEnvironmentValues(environment)
	secretValues := []string{}
	for _, name := range BenchSecretVariables {
		value := environmentValues[name]
		if len(value) >= benchMinimumSecretLength {
			secretValues = append(secretValues, value)
		}
	}
	sort.Slice(secretValues, func(first int, second int) bool {
		return len(secretValues[first]) > len(secretValues[second])
	})

	redacted := output
	for _, secretValue := range secretValues {
		redacted = bytes.ReplaceAll(redacted, []byte(secretValue), []byte(benchRedactedText))
	}
	return redacted
}

// CountBenchEventLines returns the number of non-blank lines and whether every one is a JSON object.
func CountBenchEventLines(stdout []byte) (lines int, wellFormed bool) {
	wellFormed = true
	for _, line := range bytes.Split(stdout, []byte("\n")) {
		trimmedLine := bytes.TrimSpace(line)
		if len(trimmedLine) == 0 {
			continue
		}
		lines++
		if !benchIsJSONObjectLine(trimmedLine) {
			wellFormed = false
		}
	}
	return lines, wellFormed
}

// benchIsJSONObjectLine reports whether the line is exactly one JSON object.
func benchIsJSONObjectLine(line []byte) bool {
	return line[0] == '{' && json.Valid(line)
}

// ClassifyBenchTaskOutcome turns one finished child process into a status and reason (R17, R18; §4.4 table).
func ClassifyBenchTaskOutcome(runContextError error, runError error, result types.ProcessResult) (benchmodels.BenchTaskStatus, benchmodels.BenchInfraReason) {
	switch {
	case runContextError != nil:
		return benchmodels.BenchTaskStatusCancelled, benchmodels.BenchInfraReasonNone
	case errors.Is(runError, context.DeadlineExceeded):
		return benchmodels.BenchTaskStatusErrorInfra, benchmodels.BenchInfraReasonTimeout
	case runError != nil:
		return benchmodels.BenchTaskStatusErrorInfra, benchmodels.BenchInfraReasonStartFailed
	case result.StdoutTruncated:
		return benchmodels.BenchTaskStatusErrorInfra, benchmodels.BenchInfraReasonOutputTruncated
	}
	return classifyBenchExitCode(result)
}

// classifyBenchExitCode applies rows 5 to 10 of the §4.4 table to a child that exited by itself.
// Forge outcomes (finished, gate not approved, check failed, blocked, refused, its own budget abort) are scorable;
// the rest mean the child or the runner broke (D08).
func classifyBenchExitCode(result types.ProcessResult) (benchmodels.BenchTaskStatus, benchmodels.BenchInfraReason) {
	switch result.ExitCode {
	case sharederrors.ExitCodeSuccess, sharederrors.ExitCodeGateNotPassed, sharederrors.ExitCodeCheckFailed,
		sharederrors.ExitCodeBlocked, sharederrors.ExitCodePolicyRefused, sharederrors.ExitCodeCancelled:
		lines, wellFormed := CountBenchEventLines(result.Stdout)
		if lines >= 1 && wellFormed {
			return benchmodels.BenchTaskStatusCompleted, benchmodels.BenchInfraReasonNone
		}
		return benchmodels.BenchTaskStatusErrorInfra, benchmodels.BenchInfraReasonMalformedOutput
	case sharederrors.ExitCodeInternalError:
		return benchmodels.BenchTaskStatusErrorInfra, benchmodels.BenchInfraReasonInternalError
	case sharederrors.ExitCodeDependencyUnavailable:
		return benchmodels.BenchTaskStatusErrorInfra, benchmodels.BenchInfraReasonDependencyUnavailable
	case sharederrors.ExitCodeInvalidInput, sharederrors.ExitCodeNotFound, sharederrors.ExitCodeConflict:
		return benchmodels.BenchTaskStatusErrorInfra, benchmodels.BenchInfraReasonHarnessError
	}
	return benchmodels.BenchTaskStatusErrorInfra, benchmodels.BenchInfraReasonCrashed
}

// BenchTaskRunKey is the stable key of one task run: its combination folder when it has one, else its task id.
func BenchTaskRunKey(taskRun benchmodels.BenchTaskRun) string {
	if taskRun.TaskFolderName != "" {
		return taskRun.TaskFolderName
	}
	if taskRun.CombinationID != "" {
		return taskRun.CombinationID
	}
	return taskRun.TaskID
}

// BenchInfraBlockedTasks maps every task run that is not completed to "<status>:<reason>" (R28), keyed by
// its combination folder (or task id for legacy runs) so combinations of one task do not collide.
// S70 passes it as S66's ScoreRunRequest.InfraBlockedTasks.
func BenchInfraBlockedTasks(run *benchmodels.BenchRun) map[string]string {
	blockedTasks := map[string]string{}
	if run == nil {
		return blockedTasks
	}
	for _, taskRun := range run.Tasks {
		if taskRun.Status == benchmodels.BenchTaskStatusCompleted {
			continue
		}
		blockedTasks[BenchTaskRunKey(taskRun)] = string(taskRun.Status) + ":" + string(taskRun.InfraReason)
	}
	return blockedTasks
}
