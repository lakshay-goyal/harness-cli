package commands

// logsHost is the optional screen capability /logs uses. The session screen implements it. A blank path means that the
// place is not known.
type logsHost interface {
	LogFilePath() string
	RunsFolderPath() string
}

// newLogsCommand shows where the warnings and errors of the session and the files of its run are.
func newLogsCommand() Command {
	return Command{
		Name:      "/logs",
		HelpLines: []string{"  /logs              show where the log file and the run folders are"},
		Run:       runLogsCommand,
	}
}

func runLogsCommand(host Host, _ string) Result {
	logs, hasLogs := host.(logsHost)
	if !hasLogs {
		host.PrintError("Logs are not available in this session")
		return Result{}
	}
	logFileLine := "Log file: " + logs.LogFilePath() + "\n  Every line names its run (forge_run) and its project folder (project)."
	if logs.LogFilePath() == "" {
		logFileLine = "There is no log file, because this computer has no cache folder."
	}
	host.PrintNotice(logFileLine + "\nRun folders: " + logs.RunsFolderPath() +
		"\n  The folder of a run has the name after forge_run= in the log. This session gets its folder at its first event, such as a model call.")
	return Result{}
}
