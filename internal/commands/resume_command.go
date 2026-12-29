package commands

// newResumeCommand lets the person pick an earlier chat of this project and go on with it.
func newResumeCommand() Command {
	return Command{
		Name:      "/resume",
		HelpLines: []string{"  /resume            go on with an earlier chat of this project"},
		Run: func(Host, string) Result {
			return Result{Action: ActionResume}
		},
	}
}
