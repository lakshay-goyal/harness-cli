package commands

// helpCommand shows every slash command and key.
func newHelpCommand() Command {
	return Command{
		Name:      "/help",
		Aliases:   []string{"/?"},
		HelpLines: []string{"  /help              show this help"},
		Run: func(host Host, _ string) Result {
			host.PrintNotice(HelpText())
			return Result{}
		},
	}
}
