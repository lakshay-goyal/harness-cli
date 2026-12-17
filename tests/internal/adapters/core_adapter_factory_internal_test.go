package adapters_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	adapters "harness_cli/internal/adapters"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/config"
	"harness_cli/internal/sidecar"
	"harness_cli/internal/testutil"
)

// ADR 0008: the sidecar process gets the OpenRouter base URL, the user's key as the auth token, and a blank
// ANTHROPIC_API_KEY, on top of the parent environment; the rest of the spec is the plain sidecar spec.
func TestWithOpenRouterEnvironmentAddsTheOpenRouterVariables(t *testing.T) {
	sidecarConfig := types.SidecarConfig{Home: t.TempDir()}
	for _, coreName := range []string{config.CoreSidecarTypeScript, config.CoreSidecarPython} {
		t.Run(coreName, func(t *testing.T) {
			entryPath, err := adapters.SidecarEntryPathFor(coreName, sidecarConfig)
			if err != nil {
				t.Fatalf("entry path: %v", err)
			}
			plainSpec := adapters.ProcessSpecWithEntryPath(coreName, entryPath, sidecarConfig, nil)

			spec := adapters.WithOpenRouterEnvironment(plainSpec, testutil.TestOpenRouterAPIKey)

			expectedEnvironment := "ANTHROPIC_BASE_URL=https://openrouter.ai/api|ANTHROPIC_AUTH_TOKEN=" + testutil.TestOpenRouterAPIKey + "|ANTHROPIC_API_KEY=|CLAUDE_CODE_USE_BEDROCK=|CLAUDE_CODE_USE_VERTEX=|CLAUDE_CODE_DISABLE_TERMINAL_TITLE=1"
			if strings.Join(spec.Env, "|") != expectedEnvironment {
				t.Errorf("expected Env %q, got %q", expectedEnvironment, spec.Env)
			}
			if strings.Join(spec.Command, " ") != strings.Join(plainSpec.Command, " ") || spec.WorkingDirectory != plainSpec.WorkingDirectory {
				t.Errorf("expected the plain sidecar command and folder, got %q in %q", spec.Command, spec.WorkingDirectory)
			}
			if plainSpec.Env != nil {
				t.Errorf("expected the plain spec left unchanged, got %q", plainSpec.Env)
			}
		})
	}
}

// ADR 0008: the starter reads the key only when it starts, and a missing key stops the start with that error.
func TestOpenRouterSidecarStarterReadsTheKeyOnlyAtStart(t *testing.T) {
	keyReads := 0
	notLoggedIn := func() (string, error) {
		keyReads++
		return "", sharederrors.NewErrNotLoggedIn("/work/.forge")
	}
	starter := &adapters.OpenRouterSidecarStarter{Spec: types.ProcessSpec{Language: sidecar.LanguageTypeScript}, EntryPath: "/missing",
		OpenRouterAPIKey: notLoggedIn, StartProcess: adapters.NewProcessSidecarStarter}

	_, err := starter.StartSidecar(context.Background(), types.Handlers{})

	var notLoggedInError *sharederrors.ErrNotLoggedIn
	if !errors.As(err, &notLoggedInError) || keyReads != 1 {
		t.Errorf("expected one key read and ErrNotLoggedIn, got %d reads and %v", keyReads, err)
	}
	if starter.Language() != sidecar.LanguageTypeScript {
		t.Errorf("expected the spec language, got %q", starter.Language())
	}
}

// recordingProcessStarter records the spec it was made with and refuses to start, so no real process runs.
type recordingProcessStarter struct {
	startedSpecs *[]types.ProcessSpec
	spec         types.ProcessSpec
}

func (starter recordingProcessStarter) Language() string { return starter.spec.Language }

func (starter recordingProcessStarter) StartSidecar(ctx context.Context, handlers types.Handlers) (types.Client, error) {
	*starter.startedSpecs = append(*starter.startedSpecs, starter.spec)
	return nil, errRecordingStarterRefused
}

// errRecordingStarterRefused ends a recorded start without a process.
var errRecordingStarterRefused = errors.New("recording starter: no process started")

// ADR 0008 (review F16): a logged-in start runs the process with the OpenRouter variables and the user's key, on top
// of the plain sidecar spec built by the factory.
func TestOpenRouterSidecarStarterStartsTheProcessWithTheOpenRouterEnvironment(t *testing.T) {
	sidecarConfig := types.SidecarConfig{Home: t.TempDir()}
	entryPath, err := adapters.SidecarEntryPathFor(config.CoreSidecarTypeScript, sidecarConfig)
	if err != nil {
		t.Fatalf("entry path: %v", err)
	}
	startedSpecs := []types.ProcessSpec{}
	starter := &adapters.OpenRouterSidecarStarter{
		Spec:             adapters.ProcessSpecWithEntryPath(config.CoreSidecarTypeScript, entryPath, sidecarConfig, nil),
		EntryPath:        entryPath,
		OpenRouterAPIKey: func() (string, error) { return testutil.TestOpenRouterAPIKey, nil },
		StartProcess: func(spec types.ProcessSpec, startEntryPath string) types.SidecarStarter {
			return recordingProcessStarter{startedSpecs: &startedSpecs, spec: spec}
		},
	}

	_, err = starter.StartSidecar(context.Background(), types.Handlers{})

	if !errors.Is(err, errRecordingStarterRefused) || len(startedSpecs) != 1 {
		t.Fatalf("expected one recorded start, got %d and %v", len(startedSpecs), err)
	}
	expectedEnvironment := "ANTHROPIC_BASE_URL=https://openrouter.ai/api|ANTHROPIC_AUTH_TOKEN=" + testutil.TestOpenRouterAPIKey +
		"|ANTHROPIC_API_KEY=|CLAUDE_CODE_USE_BEDROCK=|CLAUDE_CODE_USE_VERTEX=|CLAUDE_CODE_DISABLE_TERMINAL_TITLE=1"
	if strings.Join(startedSpecs[0].Env, "|") != expectedEnvironment {
		t.Errorf("expected the process environment %q, got %q", expectedEnvironment, startedSpecs[0].Env)
	}
}

// ADR 0008 (review F16): the factory wires the real process starter into the OpenRouter starter.
func TestNewLazySidecarCoreAdapterUsesTheProcessStarter(t *testing.T) {
	sidecarConfig := types.SidecarConfig{Home: t.TempDir()}

	core, err := adapters.NewLazySidecarCoreAdapter(config.CoreSidecarTypeScript, sidecarConfig, testutil.AllowAllToolCallDecider{},
		func() (string, error) { return testutil.TestOpenRouterAPIKey, nil }, nil)

	if err != nil || core == nil {
		t.Fatalf("expected a core, got %v", err)
	}
	_, runError := core.Run(context.Background(), types.AgentRunRequest{RunID: "run-20261128T090000-a1b2c3", ProfileName: "builder",
		Prompt: "p", Model: "claude-opus-5-5", WorkingDirectory: t.TempDir()}, &testutil.RecordingEventSink{})
	var unavailableError *sharederrors.ErrSidecarUnavailable
	if !errors.As(runError, &unavailableError) {
		t.Errorf("expected the real process starter to report the missing host, got %v", runError)
	}
}
