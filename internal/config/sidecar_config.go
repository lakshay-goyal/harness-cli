package config

import (
	"os"
	"path/filepath"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
)

// Names and defaults of the sidecar settings.
const (
	sidecarHomeEnvName    = "FORGE_SIDECAR_HOME"
	sidecarTimeoutEnvName = "FORGE_SIDECAR_TIMEOUT"
	defaultSidecarTimeout = 30 * time.Second
	sidecarFolderName     = "sidecars"
)

// SidecarConfig says where the sidecar hosts live and how long a handshake may take.
type SidecarConfig struct {
	// Home is the absolute folder that holds the sidecar hosts (typescript/, python/, protocol/).
	Home string
	// HandshakeTimeout is how long a sidecar may take to answer sidecar.hello.
	HandshakeTimeout time.Duration
}

// LoadSidecarConfig reads FORGE_SIDECAR_HOME and FORGE_SIDECAR_TIMEOUT.
func LoadSidecarConfig() (SidecarConfig, error) {
	return loadSidecarConfigFrom(os.Getwd)
}

// loadSidecarConfigFrom looks up the working directory, so Home can be made absolute, and loads the
// config. A failed lookup is ErrSidecarHomeUnknown: a relative Home would break the "absolute" promise.
func loadSidecarConfigFrom(workingDirectoryLookup func() (string, error)) (SidecarConfig, error) {
	workingDirectory, err := workingDirectoryLookup()
	if err != nil {
		return SidecarConfig{}, sharederrors.NewErrSidecarHomeUnknown(err)
	}
	return loadSidecarConfigWith(os.Executable, isExistingDirectory, workingDirectory)
}

// loadSidecarConfigWith is LoadSidecarConfig with the binary location, the folder check and the
// working directory passed in, so tests can replace them.
func loadSidecarConfigWith(executablePath func() (string, error), isDirectory func(string) bool, workingDirectory string) (SidecarConfig, error) {
	handshakeTimeout, err := readDurationEnvOrDefault(sidecarTimeoutEnvName, defaultSidecarTimeout)
	if err != nil {
		return SidecarConfig{}, err
	}

	sidecarConfig := SidecarConfig{
		Home:             findSidecarHome(executablePath, isDirectory, workingDirectory),
		HandshakeTimeout: handshakeTimeout,
	}
	return sidecarConfig, nil
}

// findSidecarHome picks the sidecar folder: FORGE_SIDECAR_HOME when set, else the sidecars folder
// beside the forge binary when it exists, else ./sidecars. The result is always absolute.
func findSidecarHome(executablePath func() (string, error), isDirectory func(string) bool, workingDirectory string) string {
	homeFromEnvironment := readEnvOrDefault(sidecarHomeEnvName, "")
	if homeFromEnvironment != "" {
		return makeAbsolute(homeFromEnvironment, workingDirectory)
	}

	besideBinary, found := sidecarFolderBesideBinary(executablePath)
	if found && isDirectory(besideBinary) {
		return besideBinary
	}
	return makeAbsolute(sidecarFolderName, workingDirectory)
}

// sidecarFolderBesideBinary returns <dir of the forge binary>/../sidecars. Symbolic links to the
// binary are followed, so a linked install still finds the folder beside the real binary.
// It reports false when the binary location is unknown.
func sidecarFolderBesideBinary(executablePath func() (string, error)) (string, bool) {
	binaryPath, err := executablePath()
	if err != nil || binaryPath == "" {
		return "", false
	}

	resolvedBinaryPath, err := filepath.EvalSymlinks(binaryPath)
	if err == nil {
		binaryPath = resolvedBinaryPath
	}
	return filepath.Join(filepath.Dir(binaryPath), "..", sidecarFolderName), true
}

// makeAbsolute joins a relative path to the working directory and cleans it.
func makeAbsolute(path string, workingDirectory string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Join(workingDirectory, path)
}

// isExistingDirectory reports whether path is a folder on disk.
func isExistingDirectory(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
