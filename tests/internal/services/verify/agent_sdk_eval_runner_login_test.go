package verify_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/testutil"
)

// ADR 0008: the sandbox's own forge folder (the agent's FORGE_DIR) gets the user's key, readable by the owner only.
func TestAgentEvalSavesTheUsersKeyInTheSandbox(t *testing.T) {
	environment := newAgentEvalEnvironment(t, agentEvalScript{events: agentEvalDefaultEvents(), hasStructured: true})

	err := environment.run(context.Background(), agentEvalTriageNode())

	if err != nil {
		t.Fatalf("expected the run to work, got %v", err)
	}
	credentialsPath := filepath.Join(environment.sandbox(), ".forge", "credentials.json")
	credentialsInfo, err := os.Stat(credentialsPath)
	if err != nil || credentialsInfo.Mode().Perm() != 0o600 {
		t.Fatalf("expected an owner-only credentials file, got %v (%v)", credentialsInfo, err)
	}
	credentialsText, err := os.ReadFile(credentialsPath)
	if err != nil || !strings.Contains(string(credentialsText), testutil.TestOpenRouterAPIKey) {
		t.Errorf("expected the saved key in the sandbox, got %v", err)
	}
}

// ADR 0008: without a saved key the eval stops with ErrNotLoggedIn before any sandbox or node run.
func TestAgentEvalWithoutASavedKeyIsNotLoggedIn(t *testing.T) {
	dependencies, nodeRunner, eventStore := agentEvalDefaultDependencies(t, agentEvalScript{events: agentEvalDefaultEvents(), hasStructured: true})
	dependencies.LoginService = &testutil.FakeLoginService{Err: sharederrors.NewErrNotLoggedIn("/work/.forge")}
	environment := newAgentEvalEnvironmentFrom(t, dependencies, nodeRunner, eventStore)

	err := environment.run(context.Background(), agentEvalTriageNode())

	var notLoggedInError *sharederrors.ErrNotLoggedIn
	if !errors.As(err, &notLoggedInError) {
		t.Fatalf("expected ErrNotLoggedIn, got %v", err)
	}
	if len(nodeRunner.requests) != 0 {
		t.Errorf("expected node not to run, got %d runs", len(nodeRunner.requests))
	}
	if _, statError := os.Stat(environment.sandbox()); !errors.Is(statError, os.ErrNotExist) {
		t.Errorf("expected no sandbox, got %v", statError)
	}
}
