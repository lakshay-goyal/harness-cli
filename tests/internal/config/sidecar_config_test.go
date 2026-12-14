package config_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	config "harness_cli/internal/config"

	"harness_cli/internal/apperrors/sharederrors"
)

// Fixed paths the sidecar config tests use instead of the real binary and folder.
const (
	testWorkingDirectory = "/work/project"
	testExecutablePath   = "/opt/forge/bin/forge"
	testSidecarsBeside   = "/opt/forge/sidecars"
)

// executableAt returns an executablePath seam that always reports the given path.
func executableAt(path string) func() (string, error) {
	return func() (string, error) { return path, nil }
}

// onlyFolder returns an isDirectory seam that says yes for exactly one folder.
func onlyFolder(folder string) func(string) bool {
	return func(path string) bool { return path == folder }
}

// noFolders is an isDirectory seam that says no for every path.
func noFolders(path string) bool {
	return false
}

// realFolderCheck is an isDirectory seam that asks the real file system.
func realFolderCheck(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// T01 (R18, E28, E29, E53, E55): FORGE_SIDECAR_HOME wins (made absolute), else sidecars beside the
// binary, else ./sidecars made absolute; FORGE_SIDECAR_TIMEOUT defaults to 30s.
func TestLoadSidecarConfigUsesDefaultsAndOverrides(t *testing.T) {
	testCases := []struct {
		name              string
		homeValue         string
		timeoutValue      string
		isDirectory       func(string) bool
		expectedHome      string
		expectedHandshake time.Duration
	}{
		{name: "home set and absolute", homeValue: "/srv/forge sidecars", isDirectory: onlyFolder(testSidecarsBeside), expectedHome: "/srv/forge sidecars", expectedHandshake: 30 * time.Second},
		{name: "home set and relative", homeValue: "my sidecars", isDirectory: onlyFolder(testSidecarsBeside), expectedHome: filepath.Join(testWorkingDirectory, "my sidecars"), expectedHandshake: 30 * time.Second},
		{name: "sidecars beside the binary", isDirectory: onlyFolder(testSidecarsBeside), expectedHome: testSidecarsBeside, expectedHandshake: 30 * time.Second},
		{name: "no sidecars beside the binary", isDirectory: noFolders, expectedHome: filepath.Join(testWorkingDirectory, config.SidecarFolderName), expectedHandshake: 30 * time.Second},
		{name: "timeout set", timeoutValue: "45s", isDirectory: noFolders, expectedHome: filepath.Join(testWorkingDirectory, config.SidecarFolderName), expectedHandshake: 45 * time.Second},
		{name: "timeout in minutes", timeoutValue: "2m", isDirectory: noFolders, expectedHome: filepath.Join(testWorkingDirectory, config.SidecarFolderName), expectedHandshake: 2 * time.Minute},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Setenv(config.SidecarHomeEnvName, testCase.homeValue)
			t.Setenv(config.SidecarTimeoutEnvName, testCase.timeoutValue)

			sidecarConfig, err := config.LoadSidecarConfigWith(executableAt(testExecutablePath), testCase.isDirectory, testWorkingDirectory)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if sidecarConfig.Home != testCase.expectedHome {
				t.Errorf("expected home %q, got %q", testCase.expectedHome, sidecarConfig.Home)
			}
			if sidecarConfig.HandshakeTimeout != testCase.expectedHandshake {
				t.Errorf("expected handshake timeout %v, got %v", testCase.expectedHandshake, sidecarConfig.HandshakeTimeout)
			}
		})
	}

	t.Run("LoadSidecarConfig reads the real environment", func(t *testing.T) {
		t.Setenv(config.SidecarHomeEnvName, "/srv/forge-sidecars")
		t.Setenv(config.SidecarTimeoutEnvName, "")

		sidecarConfig, err := config.LoadSidecarConfig()

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if sidecarConfig.Home != "/srv/forge-sidecars" || sidecarConfig.HandshakeTimeout != config.DefaultSidecarTimeout {
			t.Errorf("expected /srv/forge-sidecars and %v, got %+v", config.DefaultSidecarTimeout, sidecarConfig)
		}
	})
}

// T02 (R18, E27, E52): a timeout that is not a positive duration is ErrInvalidInput naming the
// variable with S02's exact reason, exit 2.
func TestLoadSidecarConfigRejectsBadTimeout(t *testing.T) {
	badValues := []string{"abc", "0s", "-1s", "30", "30s ", " 30s"}

	for _, badValue := range badValues {
		t.Run(badValue, func(t *testing.T) {
			t.Setenv(config.SidecarHomeEnvName, "")
			t.Setenv(config.SidecarTimeoutEnvName, badValue)

			_, err := config.LoadSidecarConfigWith(executableAt(testExecutablePath), noFolders, testWorkingDirectory)

			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) {
				t.Fatalf("expected ErrInvalidInput, got %v", err)
			}
			if invalidInputError.Field != "FORGE_SIDECAR_TIMEOUT" || invalidInputError.Reason != "must be a positive duration such as 30s" {
				t.Errorf("expected FORGE_SIDECAR_TIMEOUT with S02's reason, got %q / %q", invalidInputError.Field, invalidInputError.Reason)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit code 2, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}
}

// T40 (R18, E54): a binary reached through a symbolic link finds the sidecars beside the real
// binary, and a binary location that cannot be found falls back to ./sidecars.
func TestLoadSidecarConfigFollowsSymlinksAndSurvivesExecutableError(t *testing.T) {
	t.Run("symbolic link to the binary", func(t *testing.T) {
		rootFolder := t.TempDir()
		realBinary := filepath.Join(rootFolder, "real", "bin", "forge")
		realSidecars := filepath.Join(rootFolder, "real", "sidecars")
		linkFolder := filepath.Join(rootFolder, "link", "bin")
		for _, folder := range []string{filepath.Dir(realBinary), realSidecars, linkFolder} {
			if err := os.MkdirAll(folder, 0o755); err != nil {
				t.Fatalf("expected to make %s, got %v", folder, err)
			}
		}
		if err := os.WriteFile(realBinary, []byte("binary"), 0o755); err != nil {
			t.Fatalf("expected to write the binary, got %v", err)
		}
		linkedBinary := filepath.Join(linkFolder, "forge")
		if err := os.Symlink(realBinary, linkedBinary); err != nil {
			t.Fatalf("expected to make a symbolic link, got %v", err)
		}
		t.Setenv(config.SidecarHomeEnvName, "")
		t.Setenv(config.SidecarTimeoutEnvName, "")

		sidecarConfig, err := config.LoadSidecarConfigWith(executableAt(linkedBinary), realFolderCheck, testWorkingDirectory)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		expectedHome, err := filepath.EvalSymlinks(realSidecars)
		if err != nil {
			t.Fatalf("expected to resolve %s, got %v", realSidecars, err)
		}
		if sidecarConfig.Home != expectedHome {
			t.Errorf("expected home %q beside the real binary, got %q", expectedHome, sidecarConfig.Home)
		}
	})

	t.Run("binary location unknown", func(t *testing.T) {
		t.Setenv(config.SidecarHomeEnvName, "")
		t.Setenv(config.SidecarTimeoutEnvName, "")
		failingExecutable := func() (string, error) { return "", errors.New("no executable path") }

		sidecarConfig, err := config.LoadSidecarConfigWith(failingExecutable, realFolderCheck, testWorkingDirectory)

		if err != nil {
			t.Fatalf("expected the ./sidecars fallback, got %v", err)
		}
		if sidecarConfig.Home != filepath.Join(testWorkingDirectory, config.SidecarFolderName) {
			t.Errorf("expected home %q, got %q", filepath.Join(testWorkingDirectory, config.SidecarFolderName), sidecarConfig.Home)
		}
	})
}

// A working directory that cannot be found (for example, it was deleted) is ErrSidecarHomeUnknown,
// never a relative Home.
func TestLoadSidecarConfigReturnsHomeUnknownWhenWorkingDirectoryLookupFails(t *testing.T) {
	t.Setenv(config.SidecarHomeEnvName, "")
	t.Setenv(config.SidecarTimeoutEnvName, "")
	lookupFailure := errors.New("getwd: no such file or directory")
	failingWorkingDirectoryLookup := func() (string, error) { return "", lookupFailure }

	sidecarConfig, err := config.LoadSidecarConfigFrom(failingWorkingDirectoryLookup)

	var homeUnknownError *sharederrors.ErrSidecarHomeUnknown
	if !errors.As(err, &homeUnknownError) {
		t.Fatalf("expected ErrSidecarHomeUnknown, got %v (config %+v)", err, sidecarConfig)
	}
	if !errors.Is(err, lookupFailure) {
		t.Errorf("expected the error to keep the lookup failure, got %v", err)
	}
	if sidecarConfig.Home != "" {
		t.Errorf("expected no Home, got %q", sidecarConfig.Home)
	}
}
