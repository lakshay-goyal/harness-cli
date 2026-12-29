package agentcommands

import "harness_cli/internal/config"

// LogFilePath returns the file that holds the warnings and errors of the session, or "" without a cache folder.
func (model *SessionModel) LogFilePath() string {
	logFilePath, err := config.SessionLogFilePath()
	if err != nil {
		return ""
	}
	return logFilePath
}

// RunsFolderPath returns the folder with one folder for each run of this project, or "" when it cannot be worked out.
func (model *SessionModel) RunsFolderPath() string {
	runsFolderPath, err := config.RunsFolderPath()
	if err != nil {
		return ""
	}
	return runsFolderPath
}
