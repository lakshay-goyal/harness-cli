package adapters_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters"
	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/config"
	"harness_cli/internal/sidecar"
	"harness_cli/internal/testutil"
)

// sidecarCoreHandshakeTimeout is a handshake timeout that differs from S09's default, so the spec must copy it.
const sidecarCoreHandshakeTimeout = 7 * time.Second

// sidecarCoreHomeWithSpace makes an empty sidecar home whose path holds a space.
func sidecarCoreHomeWithSpace(t *testing.T) string {
	t.Helper()
	home := filepath.Join(t.TempDir(), "side car home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatalf("could not make the sidecar home: %v", err)
	}
	return home
}

// sidecarCoreMakePath creates a file (or a folder when asFolder is set) and its parent folders.
func sidecarCoreMakePath(t *testing.T, path string, asFolder bool) {
	t.Helper()
	if asFolder {
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatalf("could not make %s: %v", path, err)
		}
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("could not make the folder of %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatalf("could not write %s: %v", path, err)
	}
}

// sidecarCoreRunRequestIn is a valid builder request whose working directory exists.
func sidecarCoreRunRequestIn(workingDirectory string) coreadapters.AgentRunRequest {
	request := sidecarCoreBuilderRequest()
	request.WorkingDirectory = workingDirectory
	return request
}

// T34 (R24, D02; spec E45, E46; finder E45, E46): the factory builds the core FORGE_CORE names.
func TestNewCoreAdapterFromConfigPicksTheCore(t *testing.T) {
	t.Run("scripted replays the script and Close is a no-op", func(t *testing.T) {
		coreConfig := config.CoreConfig{Core: config.CoreScripted, ScriptPath: fixturePath("core_pipeline.json")}

		core, err := adapters.NewCoreAdapterFromConfig(coreConfig, config.SidecarConfig{}, nil, nil, testutil.DiscardLogger())

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		result, runError := core.Run(context.Background(), coreRequest("researcher", legalResearchPrompt), &testutil.RecordingEventSink{})
		if runError != nil || result.SessionID != "sess-legal-1" {
			t.Errorf("expected the scripted session sess-legal-1, got %+v, %v", result, runError)
		}
		if closeError := core.Close(context.Background()); closeError != nil {
			t.Errorf("expected Close to return nil, got %v", closeError)
		}
	})

	for _, coreName := range []string{config.CoreSidecarTypeScript, config.CoreSidecarPython} {
		t.Run(coreName+" starts lazily and reports a missing host on first Run", func(t *testing.T) {
			sidecarConfig := config.SidecarConfig{Home: sidecarCoreHomeWithSpace(t), HandshakeTimeout: sidecarCoreHandshakeTimeout}
			entryPath, entryError := adapters.SidecarEntryPathFor(coreName, sidecarConfig)
			if entryError != nil {
				t.Fatalf("expected an entry path, got %v", entryError)
			}

			core, err := adapters.NewCoreAdapterFromConfig(config.CoreConfig{Core: coreName}, sidecarConfig, testutil.AllowAllToolCallDecider{}, savedTestKey, testutil.DiscardLogger())

			if err != nil {
				t.Fatalf("expected no error before first use, got %v", err)
			}
			_, runError := core.Run(context.Background(), sidecarCoreRunRequestIn(t.TempDir()), &sidecarCoreRecordingSink{})
			var unavailableError *sharederrors.ErrSidecarUnavailable
			if !errors.As(runError, &unavailableError) || !strings.Contains(runError.Error(), entryPath) {
				t.Errorf("expected ErrSidecarUnavailable naming %s, got %v", entryPath, runError)
			}
			sidecarCoreAssertExitCode(t, runError, sharederrors.ExitCodeDependencyUnavailable)
			if closeError := core.Close(context.Background()); closeError != nil {
				t.Errorf("expected Close to return nil, got %v", closeError)
			}
		})
	}

	t.Run("scripted with nil decider is fine", func(t *testing.T) {
		coreConfig := config.CoreConfig{Core: config.CoreScripted, ScriptPath: fixturePath("core_pipeline.json")}

		_, err := adapters.NewCoreAdapterFromConfig(coreConfig, config.SidecarConfig{}, nil, nil, testutil.DiscardLogger())

		if err != nil {
			t.Errorf("expected the decider to be needed only by sidecar cores, got %v", err)
		}
	})

	t.Run("scripted with a missing script passes the script error through", func(t *testing.T) {
		coreConfig := config.CoreConfig{Core: config.CoreScripted, ScriptPath: filepath.Join(t.TempDir(), "missing.json")}

		_, err := adapters.NewCoreAdapterFromConfig(coreConfig, config.SidecarConfig{}, nil, nil, testutil.DiscardLogger())

		var scriptError *sharederrors.ErrCoreScriptInvalid
		if !errors.As(err, &scriptError) {
			t.Fatalf("expected ErrCoreScriptInvalid, got %v", err)
		}
		sidecarCoreAssertExitCode(t, err, sharederrors.ExitCodeInvalidInput)
	})

	testCases := []struct {
		name          string
		coreConfig    config.CoreConfig
		decider       coreadapters.ToolCallDecider
		expectedField string
	}{
		{name: "unknown core pi", coreConfig: config.CoreConfig{Core: "pi"}, decider: testutil.AllowAllToolCallDecider{}, expectedField: "FORGE_CORE"},
		{name: "blank core", coreConfig: config.CoreConfig{Core: ""}, decider: testutil.AllowAllToolCallDecider{}, expectedField: "FORGE_CORE"},
		{name: "upper-case core", coreConfig: config.CoreConfig{Core: "SIDECAR-TS"}, decider: testutil.AllowAllToolCallDecider{}, expectedField: "FORGE_CORE"},
		{name: "scripted with blank path", coreConfig: config.CoreConfig{Core: config.CoreScripted, ScriptPath: "  "}, decider: testutil.AllowAllToolCallDecider{}, expectedField: "FORGE_CORE_SCRIPT"},
		{name: "sidecar-ts with nil decider", coreConfig: config.CoreConfig{Core: config.CoreSidecarTypeScript}, decider: nil, expectedField: "tool_call_decider"},
		{name: "sidecar-py with nil decider", coreConfig: config.CoreConfig{Core: config.CoreSidecarPython}, decider: nil, expectedField: "tool_call_decider"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			sidecarConfig := config.SidecarConfig{Home: sidecarCoreHomeWithSpace(t), HandshakeTimeout: sidecarCoreHandshakeTimeout}

			core, err := adapters.NewCoreAdapterFromConfig(testCase.coreConfig, sidecarConfig, testCase.decider, savedTestKey, testutil.DiscardLogger())

			sidecarCoreAssertInvalidInput(t, err, testCase.expectedField)
			if core != nil {
				t.Errorf("expected no core with the error, got %T", core)
			}
		})
	}
}

// savedTestKey is a key source for a logged-in project.
func savedTestKey() (string, error) {
	return testutil.TestOpenRouterAPIKey, nil
}

// ADR 0008: a sidecar core reads the user's key on its first Run, not when it is built: building never reads the
// key, and the first Run without one returns ErrNotLoggedIn. A missing key source is a wiring mistake.
func TestNewCoreAdapterFromConfigReadsTheKeyOnFirstUse(t *testing.T) {
	for _, coreName := range []string{config.CoreSidecarTypeScript, config.CoreSidecarPython} {
		t.Run(coreName+" not logged in", func(t *testing.T) {
			keyReads := 0
			notLoggedIn := func() (string, error) {
				keyReads++
				return "", sharederrors.NewErrNotLoggedIn("/work/.forge")
			}

			core, err := adapters.NewCoreAdapterFromConfig(config.CoreConfig{Core: coreName}, config.SidecarConfig{Home: t.TempDir()}, testutil.AllowAllToolCallDecider{}, notLoggedIn, testutil.DiscardLogger())

			if err != nil || keyReads != 0 {
				t.Fatalf("expected a core built without reading the key, got %v and %d reads", err, keyReads)
			}
			_, runError := core.Run(context.Background(), sidecarCoreRunRequestIn(t.TempDir()), &sidecarCoreRecordingSink{})
			var notLoggedInError *sharederrors.ErrNotLoggedIn
			if !errors.As(runError, &notLoggedInError) || keyReads != 1 {
				t.Errorf("expected ErrNotLoggedIn after one key read, got %v and %d reads", runError, keyReads)
			}
		})
		t.Run(coreName+" without a key source", func(t *testing.T) {
			_, err := adapters.NewCoreAdapterFromConfig(config.CoreConfig{Core: coreName}, config.SidecarConfig{}, testutil.AllowAllToolCallDecider{}, nil, testutil.DiscardLogger())

			sidecarCoreAssertInvalidInput(t, err, "openrouter_api_key_source")
		})
	}
}

// sidecarCoreAssertProcessSpec compares every field of a ProcessSpec.
func sidecarCoreAssertProcessSpec(t *testing.T, actual sidecar.ProcessSpec, expected sidecar.ProcessSpec) {
	t.Helper()
	if actual.Language != expected.Language || actual.WorkingDirectory != expected.WorkingDirectory {
		t.Errorf("expected language %q in %q, got %q in %q", expected.Language, expected.WorkingDirectory, actual.Language, actual.WorkingDirectory)
	}
	if strings.Join(actual.Command, "|") != strings.Join(expected.Command, "|") || len(actual.Command) != len(expected.Command) {
		t.Errorf("expected command %q, got %q", expected.Command, actual.Command)
	}
	if actual.Env != nil {
		t.Errorf("expected a nil Env, got %q", actual.Env)
	}
	if actual.HandshakeTimeout != expected.HandshakeTimeout || actual.ShutdownGrace != 0 || actual.MaxLineBytes != 0 {
		t.Errorf("expected handshake %v and zero grace and line limit, got %v, %v, %d", expected.HandshakeTimeout, actual.HandshakeTimeout, actual.ShutdownGrace, actual.MaxLineBytes)
	}
	if actual.Logger != expected.Logger {
		t.Errorf("expected the given logger")
	}
}

// T35 (R25, D15; finder E07, E48): the process spec of each sidecar core is exact.
func TestSidecarProcessSpecForBuildsExactSpecs(t *testing.T) {
	logger := testutil.DiscardLogger()

	t.Run("typescript", func(t *testing.T) {
		home := sidecarCoreHomeWithSpace(t)
		sidecarConfig := config.SidecarConfig{Home: home, HandshakeTimeout: sidecarCoreHandshakeTimeout}
		entryPath := filepath.Join(home, "typescript", "bin", "forge-sidecar.mjs")

		spec, err := adapters.SidecarProcessSpecFor(config.CoreSidecarTypeScript, sidecarConfig, logger)
		actualEntryPath, entryError := adapters.SidecarEntryPathFor(config.CoreSidecarTypeScript, sidecarConfig)

		if err != nil || entryError != nil {
			t.Fatalf("expected no errors, got %v and %v", err, entryError)
		}
		sidecarCoreAssertProcessSpec(t, spec, sidecar.ProcessSpec{
			Language:         sidecar.LanguageTypeScript,
			Command:          []string{"node", entryPath},
			WorkingDirectory: filepath.Join(home, "typescript"),
			HandshakeTimeout: sidecarCoreHandshakeTimeout,
			Logger:           logger,
		})
		if actualEntryPath != entryPath {
			t.Errorf("expected entry %s, got %s", entryPath, actualEntryPath)
		}
	})

	testCases := []struct {
		name          string
		venvPython    string // "file", "folder" or "" (missing)
		expectVenvCmd bool
	}{
		{name: "python without .venv uses python3", venvPython: ""},
		{name: "python with .venv/bin/python uses it", venvPython: "file", expectVenvCmd: true},
		{name: "python with a .venv/bin/python folder uses python3", venvPython: "folder"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			home := sidecarCoreHomeWithSpace(t)
			venvPythonPath := filepath.Join(home, "python", ".venv", "bin", "python")
			if testCase.venvPython != "" {
				sidecarCoreMakePath(t, venvPythonPath, testCase.venvPython == "folder")
			}
			sidecarConfig := config.SidecarConfig{Home: home, HandshakeTimeout: sidecarCoreHandshakeTimeout}
			expectedProgram := "python3"
			if testCase.expectVenvCmd {
				expectedProgram = venvPythonPath
			}

			spec, err := adapters.SidecarProcessSpecFor(config.CoreSidecarPython, sidecarConfig, logger)
			entryPath, entryError := adapters.SidecarEntryPathFor(config.CoreSidecarPython, sidecarConfig)

			if err != nil || entryError != nil {
				t.Fatalf("expected no errors, got %v and %v", err, entryError)
			}
			sidecarCoreAssertProcessSpec(t, spec, sidecar.ProcessSpec{
				Language:         sidecar.LanguagePython,
				Command:          []string{expectedProgram, "-m", "forge_sidecar"},
				WorkingDirectory: filepath.Join(home, "python"),
				HandshakeTimeout: sidecarCoreHandshakeTimeout,
				Logger:           logger,
			})
			if entryPath != filepath.Join(home, "python", "forge_sidecar", "__main__.py") {
				t.Errorf("unexpected python entry path %s", entryPath)
			}
		})
	}

	t.Run("scripted is not a sidecar core", func(t *testing.T) {
		sidecarConfig := config.SidecarConfig{Home: sidecarCoreHomeWithSpace(t)}

		_, specError := adapters.SidecarProcessSpecFor(config.CoreScripted, sidecarConfig, logger)
		_, entryError := adapters.SidecarEntryPathFor(config.CoreScripted, sidecarConfig)

		sidecarCoreAssertInvalidInput(t, specError, "FORGE_CORE")
		sidecarCoreAssertInvalidInput(t, entryError, "FORGE_CORE")
	})
}

// T36 (R26, D15; spec E45; finder E47): a missing entry file is ErrSidecarUnavailable naming the path, and no process starts.
func TestProcessStarterWithMissingEntryReturnsSidecarUnavailable(t *testing.T) {
	testCases := []struct {
		name            string
		entryIsAFolder  bool
		expectedReasons []string
	}{
		{name: "entry file missing", expectedReasons: []string{"does not exist", "FORGE_SIDECAR_HOME"}},
		{name: "entry path is a folder", entryIsAFolder: true, expectedReasons: []string{"does not exist"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			entryPath := filepath.Join(sidecarCoreHomeWithSpace(t), "typescript", "bin", "forge-sidecar.mjs")
			if testCase.entryIsAFolder {
				sidecarCoreMakePath(t, entryPath, true)
			}
			spec := sidecar.ProcessSpec{Language: sidecar.LanguageTypeScript, Command: []string{"forge-s17-program-that-does-not-exist", entryPath}}
			starter := adapters.NewProcessSidecarStarter(spec, entryPath)

			client, err := starter.StartSidecar(context.Background(), sidecar.Handlers{})

			if starter.Language() != sidecar.LanguageTypeScript {
				t.Errorf("expected language typescript, got %q", starter.Language())
			}
			var unavailableError *sharederrors.ErrSidecarUnavailable
			if !errors.As(err, &unavailableError) || unavailableError.Language != sidecar.LanguageTypeScript {
				t.Fatalf("expected ErrSidecarUnavailable for typescript, got %v", err)
			}
			sidecarCoreAssertExitCode(t, err, sharederrors.ExitCodeDependencyUnavailable)
			if !strings.Contains(err.Error(), entryPath) {
				t.Errorf("expected the message to name %s, got %q", entryPath, err.Error())
			}
			for _, expectedReason := range testCase.expectedReasons {
				if !strings.Contains(err.Error(), expectedReason) {
					t.Errorf("expected %q in %q (the entry check, not a failed program start)", expectedReason, err.Error())
				}
			}
			if client != nil {
				t.Errorf("expected no client, got %T", client)
			}
		})
	}
}
