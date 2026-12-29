package config

import (
	"os"
	"path/filepath"
)

// Where the logs are. The interactive screen writes the session log to a file, because a log line would draw over the
// screen (ADR 0009). FORGE_LOG_LEVEL sets how much it holds.
const (
	sessionLogFolder   = "forge/logs"  // inside the person's cache folder
	sessionLogFileName = "session.log" // one file for all projects; every line names its run and project folder
	runsFolderName     = "runs"        // inside the forge folder; one folder for each run
)

// SessionLogFilePath returns the path of the session log. It fails when the person has no cache folder.
func SessionLogFilePath() (string, error) {
	cacheFolder, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cacheFolder, sessionLogFolder, sessionLogFileName), nil
}

// RunsFolderPath returns the absolute path of the folder that holds one folder for each run of this project.
func RunsFolderPath() (string, error) {
	return filepath.Abs(filepath.Join(readEnvOrDefault(ForgeDirectoryEnvName, DefaultForgeDirectory), runsFolderName))
}
