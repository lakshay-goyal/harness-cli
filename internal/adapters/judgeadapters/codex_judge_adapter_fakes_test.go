package judgeadapters_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/judgeadapters"
	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/models/sharedmodels"
)

// codexJudgeCapturedFile is one file the fake runner saw in the judge folder while it was called.
type codexJudgeCapturedFile struct {
	Content string
	Mode    os.FileMode
}

// codexJudgeFakeProcessRunner records every request, shows what the judge folder held, and answers as programmed.
type codexJudgeFakeProcessRunner struct {
	Requests         []processadapters.ProcessRequest
	FilesSeen        []map[string]codexJudgeCapturedFile
	FolderModesSeen  []os.FileMode
	WriteVerdictFile bool
	VerdictContent   string
	Result           processadapters.ProcessResult
	RunError         error
	LookPathResult   string
	LookPathError    error
	LookPathPrograms []string
	BeforeReturn     func(request processadapters.ProcessRequest)
}

// Run records the request, writes the verdict file when asked, and returns the programmed answer.
func (runner *codexJudgeFakeProcessRunner) Run(ctx context.Context, request processadapters.ProcessRequest) (processadapters.ProcessResult, error) {
	runner.Requests = append(runner.Requests, request)
	runner.FilesSeen = append(runner.FilesSeen, readCodexJudgeFolder(request.WorkingDirectory))
	runner.FolderModesSeen = append(runner.FolderModesSeen, codexJudgeFolderMode(request.WorkingDirectory))
	if runner.WriteVerdictFile {
		_ = os.WriteFile(codexJudgeArgumentAfter(request.Command, "--output-last-message"), []byte(runner.VerdictContent), 0o600)
	}
	if runner.BeforeReturn != nil {
		runner.BeforeReturn(request)
	}
	return runner.Result, runner.RunError
}

// LookPath records the program and returns the programmed answer.
func (runner *codexJudgeFakeProcessRunner) LookPath(program string) (string, error) {
	runner.LookPathPrograms = append(runner.LookPathPrograms, program)
	return runner.LookPathResult, runner.LookPathError
}

// readCodexJudgeFolder returns every file of a folder with its content and mode.
func readCodexJudgeFolder(folder string) map[string]codexJudgeCapturedFile {
	capturedFiles := map[string]codexJudgeCapturedFile{}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return capturedFiles
	}
	for _, entry := range entries {
		content, _ := os.ReadFile(filepath.Join(folder, entry.Name()))
		info, _ := entry.Info()
		capturedFiles[entry.Name()] = codexJudgeCapturedFile{Content: string(content), Mode: info.Mode().Perm()}
	}
	return capturedFiles
}

// codexJudgeFolderMode returns the permission bits of a folder, or 0 when it does not exist.
func codexJudgeFolderMode(folder string) os.FileMode {
	info, err := os.Stat(folder)
	if err != nil {
		return 0
	}
	return info.Mode().Perm()
}

// codexJudgeArgumentAfter returns the item that follows flagName in a command line.
func codexJudgeArgumentAfter(command []string, flagName string) string {
	for position, item := range command {
		if item == flagName && position+1 < len(command) {
			return command[position+1]
		}
	}
	return ""
}

// codexJudgeFakeCoreAdapter records the run request and answers as programmed.
type codexJudgeFakeCoreAdapter struct {
	Requests        []coreadapters.AgentRunRequest
	SinksWereNotNil []bool
	FolderWasEmpty  []bool
	FolderModesSeen []os.FileMode
	Result          coreadapters.AgentRunResult
	RunError        error
}

// Run records the request and the state of the working folder, then returns the programmed answer.
func (core *codexJudgeFakeCoreAdapter) Run(ctx context.Context, request coreadapters.AgentRunRequest, sink eventadapters.EventSink) (coreadapters.AgentRunResult, error) {
	core.Requests = append(core.Requests, request)
	core.SinksWereNotNil = append(core.SinksWereNotNil, sink != nil)
	entries, err := os.ReadDir(request.WorkingDirectory)
	core.FolderWasEmpty = append(core.FolderWasEmpty, err == nil && len(entries) == 0)
	core.FolderModesSeen = append(core.FolderModesSeen, codexJudgeFolderMode(request.WorkingDirectory))
	return core.Result, core.RunError
}

// Fork is never used by a judge.
func (core *codexJudgeFakeCoreAdapter) Fork(ctx context.Context, sessionID string) (string, error) {
	return "", nil
}

// codexJudgeProfile is the judge profile the tests pass to the core judge.
func codexJudgeProfile() sharedmodels.AgentProfile {
	return sharedmodels.AgentProfile{Name: "judge", Model: "claude-sonnet-5-5", MaxTurns: 3, TokenBudget: 20000}
}

// codexJudgeValidRequest is a request that passes validation.
func codexJudgeValidRequest() judgeadapters.JudgeRequest {
	return judgeadapters.JudgeRequest{
		RunID:            "run-1",
		RubricText:       "Score faithfulness 0-1",
		MaterialsJSON:    json.RawMessage(`{"claims": ["a"]}`),
		OutputSchemaJSON: json.RawMessage(`{"type":"object"}`),
	}
}

// codexJudgeCompletedResult is a core result that completed with the given structured output.
func codexJudgeCompletedResult(structuredOutput string) coreadapters.AgentRunResult {
	return coreadapters.AgentRunResult{
		StopReason:           coreadapters.StopReasonCompleted,
		StructuredOutputJSON: json.RawMessage(structuredOutput),
		Usage:                eventadapters.Usage{Model: "claude-sonnet-5-5", InputTokens: 10, OutputTokens: 5, CostUSD: 0.01},
	}
}

// codexJudgeOkRunner is a fake runner whose codex wrote a valid verdict and exited 0.
func codexJudgeOkRunner() *codexJudgeFakeProcessRunner {
	return &codexJudgeFakeProcessRunner{WriteVerdictFile: true, VerdictContent: `{"score":4}`}
}

// assertCodexJudgeFolderRemoved checks the working folder of the first recorded request no longer exists.
func assertCodexJudgeFolderRemoved(t *testing.T, runner *codexJudgeFakeProcessRunner) {
	t.Helper()
	if len(runner.Requests) == 0 {
		t.Fatalf("expected the runner to be called")
	}
	folder := runner.Requests[0].WorkingDirectory
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Errorf("expected the judge folder %s to be removed, stat gave %v", folder, err)
	}
}
