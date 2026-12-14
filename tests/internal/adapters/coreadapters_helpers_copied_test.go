package adapters_test

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// Test helpers copied from the coreadapters package tests, because a test can only use helpers of its own package.

// Wire names the fake host understands (S09 §4.2).
const (
	sidecarCoreMethodAgentRun       = "agent.run"
	sidecarCoreMethodAgentFork      = "agent.fork"
	sidecarCoreMethodAgentAbort     = "agent.abort"
	sidecarCoreNotificationEvent    = "agent.event"
	sidecarCoreRequestGateDecide    = "gate.decide_tool_call"
	sidecarCoreDefaultAbortResult   = `{"aborted":true}`
	sidecarCoreTestRunID            = "run-20261128T090000-a1b2c3"
	sidecarCoreFailedSessionPrefix  = "sidecar-failed-"
	sidecarCoreDefaultResultJSON    = `{"session_id":"sess-1","final_text":"done","usage":{"model":"claude-opus-5-5","input_tokens":100,"output_tokens":40,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0.25},"stop_reason":"completed"}`
	sidecarCoreDefaultWorkDirectory = "/work/demo"
)

// sidecarCoreRecordingSink keeps every event and counts every Emit call. It is safe for concurrent use.
// When failOnCall > 0, that call (1-based) returns testutil.ErrDiskFull and the event is not kept.
type sidecarCoreRecordingSink struct {
	mutex      sync.Mutex
	events     []eventadapters.Event
	failOnCall int
	emitCalls  int
}

// Emit keeps the event, or fails on the call named by failOnCall.
func (sink *sidecarCoreRecordingSink) Emit(event eventadapters.Event) error {
	sink.mutex.Lock()
	defer sink.mutex.Unlock()
	sink.emitCalls++
	if sink.failOnCall > 0 && sink.emitCalls == sink.failOnCall {
		return testutil.ErrDiskFull
	}
	sink.events = append(sink.events, event)
	return nil
}

// sidecarCoreBuilderRequest is the builder run of the spec's §4.3 example.
func sidecarCoreBuilderRequest() coreadapters.AgentRunRequest {
	return coreadapters.AgentRunRequest{
		RunID:            sidecarCoreTestRunID,
		ProfileName:      sharedmodels.ProfileBuilder,
		Prompt:           "Build node draft_post",
		Model:            testModel,
		AllowedTools:     []string{"Read", "Glob", "Grep", "Write", "Edit"},
		WriteAllowlist:   []string{"src/nodes/*/body.ts", "prompts/**"},
		MaxTurns:         60,
		TokenBudget:      300000,
		WorkingDirectory: sidecarCoreDefaultWorkDirectory,
	}
}

// sidecarCoreAssertInvalidInput checks err is ErrInvalidInput (exit 2) naming the field.
func sidecarCoreAssertInvalidInput(t *testing.T, err error, expectedField string) {
	t.Helper()
	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput naming %s, got %v", expectedField, err)
	}
	if invalidInputError.Field != expectedField {
		t.Errorf("expected field %q, got %q", expectedField, invalidInputError.Field)
	}
	if invalidInputError.ExitCode() != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInvalidInput, invalidInputError.ExitCode())
	}
}

// sidecarCoreAssertExitCode checks the error knows the expected exit code.
func sidecarCoreAssertExitCode(t *testing.T, err error, expectedExitCode int) {
	t.Helper()
	var exitCoder sharederrors.ExitCoder
	if !errors.As(err, &exitCoder) {
		t.Fatalf("expected an error with an exit code, got %v", err)
	}
	if exitCoder.ExitCode() != expectedExitCode {
		t.Errorf("expected exit code %d, got %d (%v)", expectedExitCode, exitCoder.ExitCode(), err)
	}
}

// legalResearchPrompt matches the researcher entry of core_pipeline.json.
const legalResearchPrompt = "Research facet: legal for the newsletter"

// scriptsFolder holds the shared script fixtures (spec §4.9).
const scriptsFolder = "../../../internal/testutil/testdata/scripts"

// testModel is the model every scripted request asks for.
const testModel = "claude-opus-5-5"

// fixturePath returns the path of one shared script fixture.
func fixturePath(fixtureName string) string {
	return filepath.Join(scriptsFolder, fixtureName)
}

// coreRequest builds a request for one profile and prompt.
func coreRequest(profileName string, prompt string) coreadapters.AgentRunRequest {
	return coreadapters.AgentRunRequest{RunID: "run-1", ProfileName: profileName, Prompt: prompt, Model: testModel}
}
