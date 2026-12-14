package commands

// exitCommand leaves Forge, reflecting on the conversation first when a reflection is due.
func newExitCommand() Command {
	return Command{
		Name:      "/exit",
		Aliases:   []string{"/quit"},
		HelpLines: []string{"  /exit              leave Forge (offers to save what it learned first)"},
		Run: func(host Host, _ string) Result {
			return Result{Action: ActionQuit}
		},
	}
}
